package process_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

func TestNoTimeToStart(t *testing.T) {
	for _, remaining := range []time.Duration{-time.Second, 100 * time.Millisecond} {
		s := command(t, "mark")
		ctx, cancel := context.WithTimeout(t.Context(), remaining)
		defer cancel()
		r, err := process.Run(ctx, s.spec())
		if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) || !errors.Is(err, context.DeadlineExceeded) || r.Evidence.Authorized || r.Evidence.Created != process.No || r.Evidence.Executed != process.No || r.Stdout() != nil {
			t.Fatalf("started or lost deadline: %v", err)
		}
	}
}

func TestEarlierDeadline(t *testing.T) {
	s := command(t, "blocked")
	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	end, _ := ctx.Deadline()
	r, err := process.Run(ctx, s.spec())
	if time.Now().After(end) || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, process.ErrCleanup) || r.Stdout() != nil {
		t.Fatalf("missed earlier budget: %v", err)
	}
	if _, err := os.Stat(procPath(t, s.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child still present")
	}
}

func TestCancellation(t *testing.T) {
	cause := errors.New(marker)
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	s := command(t, "ready")
	r, w := gate(t)
	s.ExtraFiles = []*os.File{w}
	must(t, r.SetReadDeadline(time.Now().Add(time.Second)))
	reached := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(r, make([]byte, 1))
		cancel(cause)
		reached <- err
	}()
	start := time.Now()
	result, err := process.Run(ctx, s.spec())
	must(t, <-reached)
	if time.Since(start) > 700*time.Millisecond || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) || errors.Is(err, process.ErrCleanup) || result.Stdout() != nil {
		t.Fatal("cancellation lost or delayed")
	}
	private(t, err, fmt.Errorf("outer: %w", err))
	if _, err := os.Stat(procPath(t, s.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child still present")
	}
	s = command(t, "mark")
	_, err = process.Run(ctx, s.spec())
	if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) || !errors.Is(err, cause) {
		t.Fatal("canceled context reached child or lost cause")
	}
}

func TestExitAndSignal(t *testing.T) {
	for _, mode := range []string{"exit", "signal"} {
		s := command(t, mode, marker)
		s.MaxStderr = 128
		r, err := process.Run(t.Context(), s.spec())
		var exit *process.ExitError
		if !errors.As(err, &exit) || r.Stdout() != nil || errors.Is(err, process.ErrStdin) || errors.Is(err, process.ErrStdout) || errors.Is(err, process.ErrStderr) {
			t.Fatalf("missing exit cause: %v", err)
		}
		if mode == "exit" && (!exit.Status.Exited() || exit.Status.ExitStatus() != 137) || mode == "signal" && (!exit.Status.Signaled() || exit.Status.Signal() != syscall.SIGKILL) {
			t.Fatal("exit and signal confused")
		}
		if r.Evidence.Completed != process.Yes || !r.Evidence.CleanupConfirmed || r.Evidence.Executed != process.Unknown {
			t.Fatalf("overstated failed execution %+v", r.Evidence)
		}
		private(t, r, r.Evidence, err, fmt.Errorf("outer: %w", err))
	}
}

func TestLeaderExit(t *testing.T) {
	for _, mode := range []string{"pipes", "closed"} {
		t.Run(mode, func(t *testing.T) {
			s := command(t, mode)
			r, _ := gate(t)
			s.ExtraFiles = []*os.File{r}
			s.Timeout = 1200 * time.Millisecond
			start := time.Now()
			result, err := process.Run(t.Context(), s.spec())
			elapsed := time.Since(start)
			if _, stat := os.Stat(procPath(t, s.Dir)); !errors.Is(stat, os.ErrNotExist) {
				t.Error("surviving grandchild")
			}
			if !errors.Is(err, process.ErrDescendants) || errors.Is(err, process.ErrCleanup) || errors.Is(err, process.ErrTimeout) || result.Stdout() != nil || elapsed > s.Timeout {
				t.Fatalf("early exit after %v: %v", elapsed, err)
			}
		})
	}
}

// Hold the orphan's zombie deliberately. Until the test reaps it, the
// kernel cannot confirm an empty group, even after successful SIGKILL.
func TestCleanupUnconfirmed(t *testing.T) {
	t.Run("overflow", func(t *testing.T) { checkUnconfirmed(t, false) })
	t.Run("late cancellation", func(t *testing.T) { checkUnconfirmed(t, true) })
}

func checkUnconfirmed(t *testing.T, late bool) {
	const setChildSubreaper = 36
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, setChildSubreaper, 1, 0, 0, 0, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	defer syscall.Syscall6(syscall.SYS_PRCTL, setChildSubreaper, 0, 0, 0, 0, 0)
	s := command(t, "overflow")
	s.MaxStdout = 0
	r, _ := gate(t)
	s.ExtraFiles = []*os.File{r}
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	cause := errors.New(marker)
	observed := make(chan bool, 1)
	if late {
		go func() {
			for ctx.Err() == nil {
				pid, err := os.ReadFile(filepath.Join(s.Dir, "pid"))
				if err == nil {
					leader, readErr := os.ReadFile(filepath.Join(s.Dir, "leader"))
					_, leaderErr := os.Stat(filepath.Join("/proc", string(leader)))
					stat, err := os.ReadFile(filepath.Join("/proc", string(pid), "stat"))
					if readErr == nil && errors.Is(leaderErr, os.ErrNotExist) && err == nil && strings.Contains(string(stat), ") Z ") {
						cancel(cause)
						observed <- true
						return
					}
				}
				time.Sleep(time.Millisecond)
			}
			observed <- false
		}()
	}
	start := time.Now()
	result, err := process.Run(ctx, s.spec())
	elapsed := time.Since(start)
	cancel(nil)
	expected, readErr := strconv.Atoi(filepath.Base(procPath(t, s.Dir)))
	must(t, readErr)
	var status syscall.WaitStatus
	pid, waitErr := syscall.Wait4(expected, &status, syscall.WNOHANG, nil)
	must(t, waitErr)
	if expected != pid || status.Signal() != syscall.SIGKILL {
		t.Fatal("stalled descendant was not killed")
	}
	if late && (!(<-observed) || !errors.Is(err, cause) || !errors.Is(err, context.Canceled) || strings.Count(err.Error(), context.Canceled.Error()) != 1) {
		t.Fatal("lost cancellation after observed overflow")
	}
	private(t, err)
	var exit *process.ExitError
	if result.Evidence.CleanupConfirmed || result.Evidence.Completed != process.Yes || !errors.Is(err, process.ErrStdoutLimit) || !errors.Is(err, process.ErrCleanup) || !errors.As(err, &exit) || exit.Status.Signal() != syscall.SIGKILL || result.Stdout() != nil || elapsed < s.Cleanup || elapsed > s.Timeout {
		t.Fatalf("missing combined outcome after %v: %v", elapsed, err)
	}
}

func TestOnlyOwnedGroupStops(t *testing.T) {
	sentinel := exec.CommandContext(t.Context(), child)
	sentinel.Args = []string{"sentinel"}
	sentinel.Env = []string{}
	reader, release := gate(t)
	sentinel.Stdin = reader
	reply, out := gate(t)
	sentinel.Stdout = out
	must(t, reply.SetReadDeadline(time.Now().Add(4*time.Second)))
	must(t, sentinel.Start())
	defer func() {
		release.Close()
		if sentinel.ProcessState == nil {
			sentinel.Wait()
		}
	}()
	lines := bufio.NewScanner(reply)
	if !lines.Scan() || lines.Text() != "ready" {
		t.Fatal("sentinel did not start")
	}

	s := command(t, "stall")
	gateReader, _ := gate(t)
	ready, notify := gate(t)
	s.ExtraFiles = []*os.File{gateReader, notify}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	must(t, ready.SetReadDeadline(time.Now().Add(time.Second)))
	reached := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(ready, make([]byte, 1))
		cancel()
		reached <- err
	}()
	start := time.Now()
	result, err := process.Run(ctx, s.spec())
	must(t, <-reached)
	if time.Since(start) > time.Second || !errors.Is(err, context.Canceled) || errors.Is(err, process.ErrCleanup) || result.Stdout() != nil {
		t.Fatalf("canceled group: %v", err)
	}
	if _, stat := os.Stat(procPath(t, s.Dir)); !errors.Is(stat, os.ErrNotExist) {
		t.Fatal("surviving grandchild")
	}
	_, err = release.WriteString("!")
	must(t, err)
	if !lines.Scan() || lines.Text() != "alive" {
		t.Fatal("unrelated child lost")
	}
	must(t, sentinel.Wait())
}

func TestLaunchBudget(t *testing.T) {
	for _, delay := range []time.Duration{0, 25 * time.Millisecond, 300 * time.Millisecond} {
		t.Run(delay.String(), func(t *testing.T) {
			s := command(t, "blocked")
			s.Timeout = 150 * time.Millisecond
			s.Cleanup = 75 * time.Millisecond
			released := make(chan struct{})
			syscall.ForkLock.RLock()
			time.AfterFunc(delay, func() { syscall.ForkLock.RUnlock(); close(released) })
			start := time.Now()
			result, err := process.Run(t.Context(), s.spec())
			elapsed := time.Since(start)
			<-released
			t.Logf("return after %v", elapsed)
			e := result.Evidence
			if !e.Authorized || e.Created != process.Yes || !errors.Is(err, process.ErrTimeout) || result.Stdout() != nil || e.Elapsed > elapsed || e.Overrun != max(0, e.Elapsed-s.Timeout) || e.CleanupConfirmed == errors.Is(err, process.ErrCleanup) {
				t.Errorf("budget evidence %+v after %v: %v", e, elapsed, err)
			}
			if delay >= s.Timeout {
				if e.Overrun < 100*time.Millisecond || e.Executed == process.No {
					t.Fatal("missing launch overrun or unsupported denial of execution")
				}
			} else if elapsed > s.Timeout || !e.CleanupConfirmed || e.Completed != process.Yes {
				t.Fatalf("ordinary timeout: %+v", e)
			} else if _, err := os.Stat(procPath(t, s.Dir)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("surviving child")
			}
		})
	}
}

// A child killed before main leaves no marker. Run serially and check the
// parent's accounting for reaped children as well as the child's file.
func TestLaunchChildAccounting(t *testing.T) {
	faults := func() int64 {
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &usage))
		return usage.Minflt
	}
	// Delayed readers can enter during argument conversion, after a lock
	// precheck. Include an uncontended call and a reader held from entry.
	for _, us := range []int{-1, 0, 250, 450, 650, 850, 1050, 1250, 1450, 1650, 1850, 2050, 2250, 2450, 2650} {
		t.Run(strconv.Itoa(us), func(t *testing.T) {
			s := command(t)
			s.Timeout, s.Cleanup = 150*time.Millisecond, 75*time.Millisecond
			s.MaxStdout, s.Env = 0, nil
			s.Argv = make([]string, 100000)
			s.Argv[0] = "mark"
			spec := s.spec()
			before := faults()
			entered := make(chan time.Time, 1)
			released := make(chan time.Duration, 1)
			if us == 0 {
				syscall.ForkLock.RLock()
			}
			go func() {
				start := <-entered
				if us < 0 {
					released <- 0
					return
				}
				var acquired time.Duration
				if us > 0 {
					for time.Since(start) < time.Duration(us)*time.Microsecond {
						runtime.Gosched()
					}
					syscall.ForkLock.RLock()
					acquired = time.Since(start)
				}
				time.Sleep(300 * time.Millisecond)
				syscall.ForkLock.RUnlock()
				released <- acquired
			}()
			start := time.Now()
			entered <- start
			r, err := process.Run(t.Context(), spec)
			elapsed := time.Since(start)
			acquired := <-released
			// Observe a late reap separately from the measured return.
			until := time.Now().Add(50 * time.Millisecond)
			for err != nil && faults() == before && time.Now().Before(until) {
				time.Sleep(time.Millisecond)
			}
			reaped := faults() > before
			_, stat := os.Stat(filepath.Join(s.Dir, "started"))
			t.Logf("reader delay %v, return after %v, reaped=%t marker=%t timeout=%t cleanupUncertain=%t",
				acquired, elapsed, reaped, stat == nil, errors.Is(err, process.ErrTimeout), errors.Is(err, process.ErrCleanup))
			e := r.Evidence
			if e.Elapsed > elapsed || e.Overrun != max(0, e.Elapsed-s.Timeout) || !e.Authorized || e.Created != process.Yes || !reaped || e.CleanupConfirmed == errors.Is(err, process.ErrCleanup) {
				t.Fatalf("inconsistent launch evidence %+v", e)
			}
			if us < 0 || err == nil {
				if us == 0 || err != nil || stat != nil || e.Executed != process.Yes || e.Completed != process.Yes || e.Overrun != 0 || !e.CleanupConfirmed || len(r.Stdout()) != 0 {
					t.Fatalf("missing successful control %+v", e)
				}
				return
			}
			if !errors.Is(err, process.ErrTimeout) || r.Stdout() != nil || e.Executed == process.No || e.Completed == process.No || e.Overrun < 100*time.Millisecond {
				t.Fatalf("unreported late launch %+v: %v", e, err)
			}
			if e.Completed == process.Unknown && e.CleanupConfirmed {
				t.Fatal("unobserved completion reported clean")
			}
		})
	}
}

func TestLaunchContentionWithEarlierContext(t *testing.T) {
	for _, mode := range []string{"deadline", "canceled", "start failure"} {
		t.Run(mode, func(t *testing.T) {
			s := command(t, "mark")
			if mode == "start failure" {
				s.Dir = filepath.Join(s.Dir, "missing")
			}
			s.Stdin = make([]byte, 4<<20)
			s.MaxStdin = int64(len(s.Stdin))
			s.Cleanup = 75 * time.Millisecond
			// Leave room for the race-instrumented 4 MiB copy before the
			// cleanup cutoff. The parent still expires before the command.
			ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
			defer cancel()
			want := context.DeadlineExceeded
			if mode == "canceled" {
				want = context.Canceled
			}
			deadline, _ := ctx.Deadline()
			released := make(chan struct{})
			syscall.ForkLock.RLock()
			go func() {
				defer close(released)
				defer syscall.ForkLock.RUnlock()
				if mode == "canceled" {
					// Run copies stdin before authorizing the launch. In this
					// serial test ForkExec is the only writer. A pending writer
					// blocks new readers while our read lock keeps it queued.
					for ctx.Err() == nil && syscall.ForkLock.TryRLock() {
						syscall.ForkLock.RUnlock()
						time.Sleep(time.Millisecond)
					}
					cancel()
				}
				// Keep the original 150 ms hold beyond the parent deadline.
				time.Sleep(time.Until(deadline.Add(150 * time.Millisecond)))
			}()
			start := time.Now()
			result, err := process.Run(ctx, s.spec())
			returned := time.Now()
			<-released
			e := result.Evidence
			if !returned.After(deadline) || !e.Authorized || e.Overrun < 100*time.Millisecond || e.Elapsed > returned.Sub(start) || !errors.Is(err, want) || !errors.Is(err, context.DeadlineExceeded) || e.CleanupConfirmed == errors.Is(err, process.ErrCleanup) || result.Stdout() != nil || errors.Is(err, process.ErrStdin) {
				t.Errorf("wrong late outcome %+v: %v", e, err)
			}
			if mode == "start failure" {
				if !errors.Is(err, process.ErrStart) || e.Created != process.Unknown || e.Executed != process.Unknown || e.Completed != process.Unknown {
					t.Fatalf("unproved start details %+v", e)
				}
			} else if e.Created != process.Yes || e.Executed == process.No {
				t.Fatalf("lost authorized launch %+v", e)
			}
		})
	}
}

func TestAuthorization(t *testing.T) {
	s := command(t, "mark")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, err := process.Run(ctx, s.spec())
	e := r.Evidence
	if !errors.Is(err, context.Canceled) || e.Authorized || e.Created != process.No || e.Executed != process.No || e.Completed != process.No || !e.CleanupConfirmed || e.Elapsed <= 0 || e.Overrun != 0 {
		t.Fatalf("refusal: %+v %v", e, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refusal reached child")
	}
}

// Hold submission across cancellation and unwind many borrowed references.
// The child acknowledges private bytes independently of returned stdout.
func TestDelayedDescriptorRelease(t *testing.T) {
	s := command(t, "receipt")
	s.Stdin = []byte(marker)
	s.MaxStdin = int64(len(s.Stdin))
	r, w := gate(t)
	s.ExtraFiles = make([]*os.File, 8192)
	for i := range s.ExtraFiles {
		s.ExtraFiles[i] = r
	}
	flags := func() uintptr {
		conn, err := r.SyscallConn()
		must(t, err)
		var mode uintptr
		must(t, conn.Control(func(fd uintptr) { mode, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0) }))
		return mode
	}
	before := flags()
	if before&syscall.O_NONBLOCK == 0 {
		t.Fatal("blocking fixture")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	syscall.ForkLock.RLock()
	time.AfterFunc(150*time.Millisecond, cancel)
	released := make(chan struct{})
	time.AfterFunc(300*time.Millisecond, func() { syscall.ForkLock.RUnlock(); close(released) })
	result, err := process.Run(ctx, s.spec())
	<-released
	e := result.Evidence
	if !e.Authorized || e.Created != process.Yes || e.Executed == process.No || e.Completed != process.Yes || !e.CleanupConfirmed || !errors.Is(err, context.Canceled) || errors.Is(err, process.ErrTimeout) || errors.Is(err, process.ErrStdin) || result.Stdout() != nil || flags() != before {
		t.Fatalf("delayed release %+v: %v", e, err)
	}
	path := filepath.Join(s.Dir, "received")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected private input receipt")
	}
	result, err = process.Run(t.Context(), s.spec())
	must(t, err)
	if _, err := os.Stat(path); err != nil || result.Evidence.Executed != process.Yes || flags() != before {
		t.Fatal("restored receipt or descriptor state missing")
	}
	must(t, r.Close())
	if _, err := w.Write([]byte{1}); !errors.Is(err, syscall.EPIPE) {
		t.Fatal("retained pipe reader")
	}
}
