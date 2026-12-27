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
	Argv       []string   // Includes the literal argv[0].
	Dir        string     // Absolute working directory.
	Env        []string   // Unique KEY=value entries. Nil means empty.
	Stdin      []byte

	// Independent byte limits. Zero permits only an empty stream.
	MaxStdin, MaxStdout, MaxStderr int64

	// Cleanup is reserved inside the earlier of Timeout and the context
	// deadline. Both durations must be positive and Cleanup < Timeout.
	Timeout, Cleanup time.Duration
}

// Result holds private output. Formatting and JSON omit its contents.
type Result struct{ stdout []byte }

// Stdout returns the complete, caller-owned bytes on success and nil on failure.
func (r Result) Stdout() []byte { return r.stdout }

func (Result) Format(w fmt.State, _ rune) { fmt.Fprint(w, "[private command result]") }
func (Spec) Format(w fmt.State, _ rune)   { fmt.Fprint(w, "[private command]") }
func (Spec) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

var (
	ErrInvalid     = errors.New("invalid command specification")
	ErrStart       = errors.New("command did not start")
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

// Run executes the pin in a new session. Tools and their descendants must
// stay in the original group. See README for the required Linux facilities.
// Multiple failures can coexist. Inspect them with errors.Is and errors.As.
// ErrCleanup means stop and reconcile before any dependent operation.
func Run(ctx context.Context, s Spec) (Result, error) {
	end := time.Now().Add(s.Timeout)
	if ctx == nil || !s.valid() {
		return Result{}, ErrInvalid
	}
	if int64(len(s.Stdin)) > s.MaxStdin {
		return Result{}, ErrStdinLimit
	}
	timeout := ErrTimeout
	if deadline, ok := ctx.Deadline(); ok && !deadline.After(end) {
		end, timeout = deadline, context.DeadlineExceeded
	}
	if err := interrupted(ctx); err != nil {
		return Result{}, err
	}
	if time.Until(end) <= s.Cleanup {
		return Result{}, timeout
	}
	if !supported() {
		return Result{}, ErrStart
	}

	// An incomplete cleanup must never leave a writer using caller memory.
	s.Stdin = bytes.Clone(s.Stdin)
	p, err := openPipes()
	if err != nil {
		return Result{}, ErrStart
	}
	leader, g, err := s.start(ctx, p, end, timeout)
	p.closeChild()
	if err != nil {
		p.closeParent()
		return Result{}, err
	}
	defer syscall.Close(int(g))
	out, err := supervise(ctx, leader, g, p, s, end, timeout)
	// Cancellation can also arrive while waiting for the group to disappear.
	if cause := interrupted(ctx); cause != nil {
		return Result{}, errors.Join(err, cause)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{out}, nil
}

func (s Spec) valid() bool {
	if s.Cleanup <= 0 || s.Timeout <= s.Cleanup {
		return false
	}
	if s.MaxStderr < 0 || s.MaxStdout < 0 || s.MaxStdin < 0 || !filepath.IsAbs(s.Dir) || strings.IndexByte(s.Dir, 0) >= 0 || len(s.Argv) == 0 {
		return false
	}
	for _, arg := range s.Argv {
		if strings.IndexByte(arg, 0) >= 0 {
			return false
		}
	}
	keys := make(map[string]bool)
	for _, entry := range s.Env {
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

func (s Spec) start(ctx context.Context, p *pipes, end time.Time, timeout error) (*os.Process, group, error) {
	files := []*os.File{p.input.reader, p.output.writer, p.diagnostic.writer}
	for _, file := range s.ExtraFiles {
		extra, err := borrow(file)
		if err != nil {
			return nil, -1, ErrStart
		}
		if extra != file {
			defer extra.Close()
		}
		files = append(files, extra)
	}
	path := fmt.Sprintf("/proc/self/fd/%d", len(files))
	fd := -1
	attr := &os.ProcAttr{
		Dir: s.Dir, Env: append([]string{}, s.Env...),
		Files: append(files, s.Executable),
		Sys:   &syscall.SysProcAttr{Setsid: true, PidFD: &fd},
	}
	if err := interrupted(ctx); err != nil {
		return nil, -1, err
	}
	if time.Until(end) <= s.Cleanup {
		return nil, -1, timeout
	}
	leader, err := os.StartProcess(path, s.Argv, attr)
	if err != nil {
		return nil, -1, ErrStart
	}
	return leader, group(fd), nil
}

// Preserve errors.Is for caller-defined causes without embedding their text
// or exposing them through Unwrap.
type interruption struct{ reason, cause error }

func (e *interruption) Error() string              { return e.reason.Error() }
func (e *interruption) Format(w fmt.State, _ rune) { fmt.Fprint(w, e.Error()) }
func (e *interruption) Is(target error) bool {
	return errors.Is(e.reason, target) || errors.Is(e.cause, target)
}

func interrupted(ctx context.Context) error {
	if reason := ctx.Err(); reason != nil {
		return &interruption{reason, context.Cause(ctx)}
	}
	return nil
}
