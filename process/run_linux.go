// Package process supervises caller-selected native tools on Linux amd64.
package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Spec describes one noninteractive invocation. The caller must protect the
// approved native executable against writes and keep all handles and inputs
// valid and unchanged until Run returns.
type Spec struct {
	Executable *os.File   // Read-only pin, passed just after the extra files.
	ExtraFiles []*os.File // Borrowed in order at child descriptors 3, 4, ...
	input      func() invocation

	// Independent byte limits. Zero permits only an empty stream.
	MaxStdin, MaxStdout, MaxStderr int64

	// Cleanup is reserved inside the earlier of Timeout and the context
	// deadline. Both durations must be positive and Cleanup < Timeout.
	Timeout, Cleanup time.Duration
}

type invocation struct {
	argv  []string
	dir   string
	env   []string
	stdin []byte
}

// WithInvocation returns a copy with literal argv (including argv[0]), an
// absolute directory, unique KEY=value entries and private stdin. Nil env
// means empty. The slices remain borrowed. Run checks limits before copying.
func (s Spec) WithInvocation(argv []string, dir string, env []string, stdin []byte) Spec {
	s.input = func() invocation { return invocation{argv, dir, env, stdin} }
	return s
}

type request struct {
	Spec
	invocation
}

// Observation distinguishes unavailable evidence from a proven negative.
type Observation uint8

const (
	Unknown Observation = iota
	No
	Yes
)

// Evidence reports what Run observed, even on failure. Completed refers to
// a terminal leader status. Executed is Yes only with launch acknowledgment
// and a clean leader exit. Neither proves an application effect.
type Evidence struct {
	Authorized                   bool
	Created, Executed, Completed Observation
	CleanupConfirmed             bool
	Elapsed, Overrun             time.Duration
}

// Result holds private output. Formatting and JSON omit its contents.
// A closure keeps bytes out of structural formatting. Go skips Format
// on unexported fields and can dereference pointers for mismatched verbs.
type Result struct {
	Evidence Evidence
	stdout   func() []byte
}

// Stdout returns the complete, caller-owned bytes on success and nil on failure.
func (r Result) Stdout() []byte {
	if r.stdout == nil {
		return nil
	}
	return r.stdout()
}

func (Result) Format(w fmt.State, _ rune) { fmt.Fprint(w, "[private command result]") }
func (Spec) Format(w fmt.State, _ rune)   { fmt.Fprint(w, "[private command]") }
func (Spec) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

var (
	ErrInvalid     = errors.New("invalid command specification")
	ErrStart       = errors.New("command launch failed")
	ErrStdinLimit  = errors.New("stdin exceeds limit")
	ErrStdoutLimit = errors.New("stdout exceeds limit")
	ErrStderrLimit = errors.New("stderr exceeds limit")
	ErrStdin       = errors.New("stdin write failed")
	ErrStdout      = errors.New("stdout read failed")
	ErrStderr      = errors.New("stderr read failed")
	ErrTimeout     = errors.New("command time budget exhausted")
	ErrDescendants = errors.New("command left descendants")
	ErrCleanup     = errors.New("command cleanup unconfirmed")
)

// ExitError reports the leader's actual wait status, including signals
// received during cleanup. ExitStatus is meaningful only when Exited is true.
type ExitError struct{ Status syscall.WaitStatus }

func (e *ExitError) Error() string {
	if e.Status.Signaled() {
		return fmt.Sprintf("command killed by signal %d", e.Status.Signal())
	}
	return fmt.Sprintf("command exited with status %d", e.Status.ExitStatus())
}

type budget struct {
	ctx         context.Context
	end, cutoff time.Time
	timeout     error
	cleanupEnd  time.Time
}

func (b budget) check() error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	if !time.Now().Before(b.cutoff) {
		return b.timeout
	}
	return nil
}

// Run executes the pin in a new session. Tools and their descendants must
// stay in the original group. See README for the required Linux facilities.
// Multiple failures can coexist. Inspect them with errors.Is and errors.As.
// ErrCleanup means stop and reconcile before any dependent operation.
func Run(ctx context.Context, spec Spec) (result Result, err error) {
	start := time.Now()
	validTiming := spec.Cleanup > 0 && spec.Cleanup < spec.Timeout
	end := start.Add(spec.Timeout)
	timeout := ErrTimeout
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok && !deadline.After(end) {
			end, timeout = deadline, context.DeadlineExceeded
		}
	}
	b := &budget{ctx: ctx, end: end, cutoff: end.Add(-spec.Cleanup), timeout: timeout}
	e := Evidence{Created: No, Executed: No, Completed: No}
	defer func() {
		e.CleanupConfirmed = !errors.Is(err, ErrCleanup)
		now := time.Now()
		if ctx != nil {
			if validTiming && !now.Before(b.cutoff) && !errors.Is(err, timeout) {
				err = errors.Join(err, timeout)
			}
			if cause := interrupted(ctx); cause != nil {
				err = errors.Join(err, cause)
			}
		}
		if err != nil {
			result.stdout = nil
		}
		e.Elapsed = now.Sub(start)
		e.Overrun = max(0, now.Sub(end))
		result.Evidence = e
	}()
	if !validTiming || spec.input == nil {
		return Result{}, ErrInvalid
	}
	s := request{spec, spec.input()}
	if ctx == nil || !s.valid() {
		return Result{}, ErrInvalid
	}
	if int64(len(s.stdin)) > s.MaxStdin {
		return Result{}, ErrStdinLimit
	}

	if err := b.check(); err != nil {
		return Result{}, err
	}
	if !supported() {
		return Result{}, ErrStart
	}

	// An incomplete cleanup must never leave a writer using caller memory.
	s.stdin = bytes.Clone(s.stdin)
	p, err := openPipes()
	if err != nil {
		return Result{}, ErrStart
	}
	leader, g, err := s.start(b, p, &e)
	p.closeChild()
	if leader == 0 {
		p.closeParent()
		return Result{}, err
	}
	defer syscall.Close(int(g))
	out, err := supervise(b, leader, g, p, s, &e, err)
	if err != nil {
		return Result{}, err
	}
	return Result{stdout: func() []byte { return out }}, nil
}

func (s request) valid() bool {
	if s.MaxStderr < 0 || s.MaxStdout < 0 || s.MaxStdin < 0 || !filepath.IsAbs(s.dir) || strings.IndexByte(s.dir, 0) >= 0 || len(s.argv) == 0 {
		return false
	}
	for _, arg := range s.argv {
		if strings.IndexByte(arg, 0) >= 0 {
			return false
		}
	}
	keys := make(map[string]bool)
	for _, entry := range s.env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" || strings.IndexByte(entry, 0) >= 0 || keys[key] {
			return false
		}
		keys[key] = true
	}
	info, err := s.Executable.Stat()
	if err != nil || !info.Mode().IsRegular() || !readOnly(s.Executable) {
		return false
	}
	for _, file := range s.ExtraFiles {
		if _, err := file.Stat(); err != nil {
			return false
		}
	}
	return true
}

// Preserve errors.Is for caller-defined causes without embedding their text
// or exposing them through Unwrap.
type interruption struct {
	reason  error
	matches func(error) bool
}

func (e *interruption) Error() string              { return e.reason.Error() }
func (e *interruption) Format(w fmt.State, _ rune) { fmt.Fprint(w, e.Error()) }
func (e *interruption) Is(target error) bool {
	return errors.Is(e.reason, target) || e.matches(target)
}

func interrupted(ctx context.Context) error {
	if reason := ctx.Err(); reason != nil {
		cause := context.Cause(ctx)
		return &interruption{reason, func(target error) bool { return errors.Is(cause, target) }}
	}
	return nil
}

func (s request) start(b *budget, p *pipes, e *Evidence) (int, group, error) {
	// Only change the blocking mode of our own child-side pipe ends.
	fds := make([]uintptr, 3, 4+len(s.ExtraFiles))
	fds[0], fds[1], fds[2] = p.input.reader.Fd(), p.output.writer.Fd(), p.diagnostic.writer.Fd()
	files := append(append([]*os.File{}, s.ExtraFiles...), s.Executable)
	path := fmt.Sprintf("/proc/self/fd/%d", 3+len(s.ExtraFiles))
	leader, fd := 0, -1
	err := withFiles(files, fds, func(all []uintptr) error {
		attr := &syscall.ProcAttr{
			Dir: s.dir, Env: s.env, Files: all,
			Sys: &syscall.SysProcAttr{Setsid: true, PidFD: &fd},
		}
		if err := b.check(); err != nil {
			return err
		}
		e.Authorized = true
		pid, err := syscall.ForkExec(path, s.argv, attr)
		stop := b.check()
		e.Created, e.Executed, e.Completed = Unknown, Unknown, Unknown
		if err != nil {
			return errors.Join(ErrStart, stop)
		}
		leader = pid
		e.Created = Yes
		if stop != nil {
			return b.terminate(group(fd), stop)
		}
		return nil
	})
	return leader, group(fd), err
}
