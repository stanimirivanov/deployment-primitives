package process_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

func refused(t *testing.T, ctx context.Context, s fixture) (process.Evidence, error) {
	t.Helper()
	start := time.Now()
	r, err := process.Run(ctx, s.spec())
	e := r.Evidence
	if err == nil || r.Stdout() != nil || e.Authorized || e.Created != process.No || e.Executed != process.No || e.Completed != process.No || !e.CleanupConfirmed || e.Elapsed <= 0 || e.Elapsed > time.Since(start) {
		t.Fatalf("unexpected refusal: %+v %v", e, err)
	}
	if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) {
		t.Fatal("unexpected child marker")
	}
	return e, err
}

func TestInheritedCleanup(t *testing.T) {
	s := command(t, "mark")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errors.Join(process.ErrCleanup, errors.New(marker)))

	e, err := refused(t, ctx, s)
	private(t, err)
	if !errors.Is(err, process.ErrCleanup) || !errors.Is(err, context.Canceled) || err.Error() != context.Canceled.Error() || e.Overrun != 0 {
		t.Fatalf("parent cancellation attributed to this invocation: %+v %v", e, err)
	}
	result, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !result.Evidence.Authorized || !result.Evidence.CleanupConfirmed || result.Evidence.Completed != process.Yes {
		t.Fatalf("fresh run: %+v", result.Evidence)
	}
}

func TestValidationExpiredDeadline(t *testing.T) {
	s := command(t, "mark")
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	s.Env = append(s.Env, "ONLY="+marker)
	for _, invalid := range []bool{true, false} {
		if !invalid {
			s.Env = s.Env[:1]
		}
		e, err := refused(t, ctx, s)
		private(t, err)
		if strings.Count(err.Error(), context.DeadlineExceeded.Error()) != 1 {
			t.Errorf("deadline reason: %v", err)
		}
		if errors.Is(err, process.ErrInvalid) != invalid || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, process.ErrTimeout) || e.Overrun < time.Second {
			t.Errorf("duplicate=%t: %+v %v", invalid, e, err)
		}
	}
}

// Synchronize cancellation with Run's budget setup without racing a sleep
// against the duration of a descriptor check.
type cancelOnDeadline struct {
	context.Context
	cancel func()
}

func (c cancelOnDeadline) Deadline() (time.Time, bool) {
	go c.cancel()
	<-c.Done()
	return c.Context.Deadline()
}

func TestValidationDescriptorInterruption(t *testing.T) {
	s := command(t, "mark")
	borrowed, _ := gate(t)
	s.ExtraFiles = []*os.File{borrowed, nil}
	original := s.Spec
	s.Timeout, s.Cleanup = 2*time.Nanosecond, time.Nanosecond
	e, err := refused(t, t.Context(), s)
	if !errors.Is(err, process.ErrInvalid) || !errors.Is(err, process.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) || e.Overrun != e.Elapsed-s.Timeout {
		t.Fatalf("descriptor timeout: %+v %v", e, err)
	}

	cause := errors.New(marker)
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	e, err = refused(t, cancelOnDeadline{ctx, func() { cancel(cause) }}, s)
	private(t, err, e)
	if !errors.Is(err, process.ErrInvalid) || !errors.Is(err, process.ErrTimeout) || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) {
		t.Fatalf("concurrent interruption: %+v %v", e, err)
	}

	s.Spec = original
	e, err = refused(t, ctx, s)
	if !errors.Is(err, process.ErrInvalid) || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) || errors.Is(err, process.ErrTimeout) || e.Overrun != 0 {
		t.Fatalf("canceled: %+v %v", e, err)
	}
	s.ExtraFiles = s.ExtraFiles[:1]
	r, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !r.Evidence.Authorized || r.Evidence.Executed != process.Yes {
		t.Fatalf("restored: %+v", r.Evidence)
	}
	_, err = os.Stat(filepath.Join(s.Dir, "started"))
	must(t, err)
	_, err = borrowed.Stat()
	must(t, err)
}

func TestValidationInvalidTiming(t *testing.T) {
	s := command(t, "mark")
	var absent context.Context
	_, err := refused(t, absent, s)
	if err != process.ErrInvalid {
		t.Fatalf("nil context: %v", err)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	cause := errors.New(marker)
	cancel(cause)
	for _, timing := range [][2]time.Duration{{0, 1}, {-1, 1}, {1, 0}, {1, -1}, {1, 1}, {1, 2}} {
		s.Timeout, s.Cleanup = timing[0], timing[1]
		_, err = refused(t, t.Context(), s)
		if err != process.ErrInvalid {
			t.Errorf("timing %v: %v", timing, err)
		}
		_, err = refused(t, ctx, s)
		private(t, err)
		if !errors.Is(err, process.ErrInvalid) || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) || errors.Is(err, process.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("canceled with timing %v: %v", timing, err)
		}
	}
}

func TestValidationCallerCutoff(t *testing.T) {
	s := command(t, "mark")
	s.Timeout, s.Cleanup = time.Hour, 10*time.Minute
	s.ExtraFiles = []*os.File{nil}
	parent, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	ctx, cancel := context.WithCancelCause(parent)
	cause := errors.New(marker)
	cancel(cause)
	e, err := refused(t, ctx, s)
	private(t, err)
	if !errors.Is(err, process.ErrInvalid) || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, process.ErrTimeout) || e.Overrun != 0 {
		t.Fatalf("caller cutoff before deadline: %+v %v", e, err)
	}
}
