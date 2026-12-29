package process_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
		if errors.Is(err, process.ErrInvalid) != invalid || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, process.ErrTimeout) || e.Overrun < time.Second {
			t.Errorf("duplicate=%t: %+v %v", invalid, e, err)
		}
	}
}
