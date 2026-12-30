package process_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

func TestPrivateInput(t *testing.T) {
	s := command(t, "echo")
	s.Stdin = []byte("private\x00\xff\n")
	s.MaxStdin = int64(len(s.Stdin))
	r, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !bytes.Equal(r.Stdout(), s.Stdin) {
		t.Fatal("private input changed")
	}
}

func TestInputRefusedBeforeStart(t *testing.T) {
	s := command(t, "mark")
	s.Stdin = []byte{42}
	r, err := process.Run(t.Context(), s.spec())
	if _, stat := os.Stat(filepath.Join(s.Dir, "started")); !errors.Is(stat, os.ErrNotExist) || !errors.Is(err, process.ErrStdinLimit) || r.Stdout() != nil {
		t.Fatal("oversized input reached child or lost cause")
	}
}

func TestStdoutLimit(t *testing.T) {
	for _, limit := range []int64{0, 4} {
		s := command(t, "echo")
		s.MaxStdout = limit
		s.Stdin = bytes.Repeat([]byte{0xff}, int(limit))
		s.MaxStdin = limit + 1
		r, err := process.Run(t.Context(), s.spec())
		must(t, err)
		if !bytes.Equal(r.Stdout(), s.Stdin) {
			t.Fatal("lost exact stdout")
		}
		s.Stdin = append(s.Stdin, 0)
		r, err = process.Run(t.Context(), s.spec())
		if !errors.Is(err, process.ErrStdoutLimit) || r.Stdout() != nil {
			t.Fatalf("stdout excess at %d: %v", limit, err)
		}
	}
}

func TestStderrLimit(t *testing.T) {
	for _, limit := range []int64{0, 7} {
		s := command(t, "diagnostic")
		s.MaxStderr = limit
		s.Stdin = bytes.Repeat([]byte{0xff}, int(limit))
		s.MaxStdin = limit + 1
		r, err := process.Run(t.Context(), s.spec())
		must(t, err)
		if string(r.Stdout()) != "ok" {
			t.Fatal("diagnostics mixed into stdout")
		}
		s.Stdin = append(s.Stdin, 0)
		r, err = process.Run(t.Context(), s.spec())
		if !errors.Is(err, process.ErrStderrLimit) || r.Stdout() != nil {
			t.Fatalf("stderr excess at %d: %v", limit, err)
		}
	}
}

func TestConcurrentPressure(t *testing.T) {
	s := command(t, "pressure")
	s.Stdin = make([]byte, 1<<20)
	s.MaxStdin, s.MaxStdout, s.MaxStderr = 1<<20, 1<<20, 1<<20
	r, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !bytes.Equal(r.Stdout(), bytes.Repeat([]byte{7}, 1<<20)) {
		t.Fatal("incomplete concurrent output")
	}
	s.MaxStderr--
	r, err = process.Run(t.Context(), s.spec())
	if !errors.Is(err, process.ErrStderrLimit) || r.Stdout() != nil {
		t.Fatalf("concurrent excess: %v", err)
	}
}

const marker = "synthetic-private-42"

func private(t *testing.T, values ...any) {
	t.Helper()
	for _, value := range values {
		data, err := json.Marshal(value)
		must(t, err)
		var log bytes.Buffer
		slog.New(slog.NewTextHandler(&log, nil)).Info("command", "value", value)
		rendered := fmt.Sprintf("%v %+v %#v %s %q %x %s %s", value, value, value, value, value, value, data, log.String())
		secret := []byte(marker)
		for _, form := range []string{marker, fmt.Sprint(secret), fmt.Sprintf("%#v", secret), fmt.Sprintf("%x", secret), base64.StdEncoding.EncodeToString(secret)} {
			if strings.Contains(rendered, form) {
				t.Fatalf("private marker in %T", value)
			}
		}
	}
}

func TestPrivateEvidence(t *testing.T) {
	s := command(t, "echo", marker)
	s.Env = []string{"VALUE=" + marker}
	s.Stdin = []byte(marker)
	s.MaxStdin = int64(len(s.Stdin))
	r, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !bytes.Equal(r.Stdout(), s.Stdin) {
		t.Fatal("missing explicit payload")
	}
	private(t, r, s.spec())
	s.Argv[0] = "diagnostic"
	failure, err := process.Run(t.Context(), s.spec())
	if !errors.Is(err, process.ErrStderrLimit) || failure.Stdout() != nil {
		t.Fatal("missing private failure")
	}
	private(t, failure, err, fmt.Errorf("outer: %w", err))
	s.Dir = filepath.Join(s.Dir, marker)
	_, err = process.Run(t.Context(), s.spec())
	if !errors.Is(err, process.ErrStart) {
		t.Fatal("expected start failure")
	}
	private(t, err, fmt.Errorf("outer: %w", err))
}

func TestBlockedInput(t *testing.T) {
	s := command(t, "blocked")
	s.Timeout, s.Cleanup = 500*time.Millisecond, 200*time.Millisecond
	s.Stdin = make([]byte, 4<<20)
	s.MaxStdin = int64(len(s.Stdin))
	start := time.Now()
	r, err := process.Run(t.Context(), s.spec())
	elapsed := time.Since(start)
	if !errors.Is(err, process.ErrTimeout) || errors.Is(err, process.ErrCleanup) || r.Stdout() != nil || elapsed > s.Timeout {
		t.Fatalf("unread input took %v: %v", elapsed, err)
	}
	if _, err := os.Stat(procPath(t, s.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child still present")
	}
}

func TestShortInput(t *testing.T) {
	s := command(t, "observe")
	s.Stdin = make([]byte, 4<<20)
	s.MaxStdin = int64(len(s.Stdin))
	result, err := process.Run(t.Context(), s.spec())
	if !errors.Is(err, process.ErrStdin) || result.Stdout() != nil {
		t.Fatalf("unwritten private input: %v", err)
	}
}

func TestWrappedResult(t *testing.T) {
	s := command(t, "echo")
	s.Stdin = []byte(marker)
	s.MaxStdin = int64(len(s.Stdin))
	r, err := process.Run(t.Context(), s.spec())
	must(t, err)
	if !bytes.Equal(r.Stdout(), s.Stdin) {
		t.Fatal("missing explicit payload")
	}
	private(t, r, &r, struct{ Result process.Result }{r}, struct{ result process.Result }{r})
}

func TestWrappedSpec(t *testing.T) {
	s := command(t, "observe", marker)
	s.Env = []string{"VALUE=" + marker}
	s.Stdin = []byte(marker)
	s.Dir = filepath.Join(s.Dir, marker)
	spec := s.spec()
	private(t, spec, &spec, struct{ Spec process.Spec }{spec}, struct{ spec process.Spec }{spec})
}

func TestInvocationRequired(t *testing.T) {
	f := command(t, "observe")
	set := f.spec()
	_ = set.WithInvocation([]string{"mark"}, f.Dir, nil, nil)
	r, err := process.Run(t.Context(), set)
	must(t, err)
	if string(r.Stdout()) != "[\"observe\"]\n[\"ONLY=one two\"]\n"+f.Dir+"\n" {
		t.Fatal("invocation replaced original")
	}
	for _, missing := range []process.Spec{{}, f.Spec} {
		r, err := process.Run(t.Context(), missing)
		if !errors.Is(err, process.ErrInvalid) || r.Stdout() != nil {
			t.Fatal("accepted missing invocation")
		}
	}
}

type privateCause string

func (c privateCause) Error() string { return string(c) }

func TestWrappedCancellation(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cause := privateCause(marker)
	cancel(cause)
	_, err := process.Run(ctx, command(t, "mark").spec())
	var disclosed privateCause
	if !errors.Is(err, cause) || !errors.Is(err, context.Canceled) || errors.As(err, &disclosed) || err.Error() != context.Canceled.Error() {
		t.Fatalf("expected one cancellation and a private, matchable cause: %v", err)
	}
	private(t, err, struct{ failure error }{err})
}
