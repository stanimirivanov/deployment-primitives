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
		r, err := process.Run(ctx, s)
		if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) || !errors.Is(err, context.DeadlineExceeded) || r.Stdout() != nil {
			t.Fatalf("started or lost deadline: %v", err)
		}
	}
}

func TestEarlierDeadline(t *testing.T) {
	s := command(t, "blocked")
	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	end, _ := ctx.Deadline()
	r, err := process.Run(ctx, s)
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
	result, err := process.Run(ctx, s)
	must(t, <-reached)
	if time.Since(start) > 700*time.Millisecond || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) || errors.Is(err, process.ErrCleanup) || result.Stdout() != nil {
		t.Fatal("cancellation lost or delayed")
	}
	private(t, err, fmt.Errorf("outer: %w", err))
	if _, err := os.Stat(procPath(t, s.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child still present")
	}
	s = command(t, "mark")
	_, err = process.Run(ctx, s)
	if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) || !errors.Is(err, cause) {
		t.Fatal("canceled context reached child or lost cause")
	}
}

func TestExitAndSignal(t *testing.T) {
	for _, mode := range []string{"exit", "signal"} {
		s := command(t, mode, marker)
		s.MaxStderr = 128
		r, err := process.Run(t.Context(), s)
		var exit *process.ExitError
		if !errors.As(err, &exit) || r.Stdout() != nil || errors.Is(err, process.ErrStdin) || errors.Is(err, process.ErrStdout) || errors.Is(err, process.ErrStderr) {
			t.Fatalf("missing exit cause: %v", err)
		}
		if mode == "exit" && (!exit.Status.Exited() || exit.Status.ExitStatus() != 137) || mode == "signal" && (!exit.Status.Signaled() || exit.Status.Signal() != syscall.SIGKILL) {
			t.Fatal("exit and signal confused")
		}
		private(t, r, err, fmt.Errorf("outer: %w", err))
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
			result, err := process.Run(t.Context(), s)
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
	result, err := process.Run(ctx, s)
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
	if late && (!(<-observed) || !errors.Is(err, cause) || !errors.Is(err, context.Canceled)) {
		t.Fatal("lost cancellation after observed overflow")
	}
	private(t, err)
	var exit *process.ExitError
	if !errors.Is(err, process.ErrStdoutLimit) || !errors.Is(err, process.ErrCleanup) || !errors.As(err, &exit) || exit.Status.Signal() != syscall.SIGKILL || result.Stdout() != nil || elapsed < s.Cleanup || elapsed > s.Timeout {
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
	result, err := process.Run(ctx, s)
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
