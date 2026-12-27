package process_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
	r, err := process.Run(t.Context(), s)
	must(t, err)
	if !bytes.Equal(r.Stdout(), s.Stdin) {
		t.Fatal("private input changed")
	}
}

func TestInputRefusedBeforeStart(t *testing.T) {
	s := command(t, "mark")
	s.Stdin = []byte{42}
	r, err := process.Run(t.Context(), s)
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
		r, err := process.Run(t.Context(), s)
		must(t, err)
		if !bytes.Equal(r.Stdout(), s.Stdin) {
			t.Fatal("lost exact stdout")
		}
		s.Stdin = append(s.Stdin, 0)
		r, err = process.Run(t.Context(), s)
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
		r, err := process.Run(t.Context(), s)
		must(t, err)
		if string(r.Stdout()) != "ok" {
			t.Fatal("diagnostics mixed into stdout")
		}
		s.Stdin = append(s.Stdin, 0)
		r, err = process.Run(t.Context(), s)
		if !errors.Is(err, process.ErrStderrLimit) || r.Stdout() != nil {
			t.Fatalf("stderr excess at %d: %v", limit, err)
		}
	}
}

func TestConcurrentPressure(t *testing.T) {
	s := command(t, "pressure")
	s.Stdin = make([]byte, 1<<20)
	s.MaxStdin, s.MaxStdout, s.MaxStderr = 1<<20, 1<<20, 1<<20
	r, err := process.Run(t.Context(), s)
	must(t, err)
	if !bytes.Equal(r.Stdout(), bytes.Repeat([]byte{7}, 1<<20)) {
		t.Fatal("incomplete concurrent output")
	}
	s.MaxStderr--
	r, err = process.Run(t.Context(), s)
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
		rendered := fmt.Sprintf("%v %+v %#v %s", value, value, value, data)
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
	r, err := process.Run(t.Context(), s)
	must(t, err)
	if !bytes.Equal(r.Stdout(), s.Stdin) {
		t.Fatal("missing explicit payload")
	}
	private(t, r, s)
	s.Argv[0] = "diagnostic"
	failure, err := process.Run(t.Context(), s)
	if !errors.Is(err, process.ErrStderrLimit) || failure.Stdout() != nil {
		t.Fatal("missing private failure")
	}
	private(t, failure, err, fmt.Errorf("outer: %w", err))
	s.Dir = filepath.Join(s.Dir, marker)
	_, err = process.Run(t.Context(), s)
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
	r, err := process.Run(t.Context(), s)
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
	result, err := process.Run(t.Context(), s)
	if !errors.Is(err, process.ErrStdin) || result.Stdout() != nil {
		t.Fatalf("unwritten private input: %v", err)
	}
}
