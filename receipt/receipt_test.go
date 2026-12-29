package receipt_test

import (
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/durable"
	"github.com/stanimirivanov/deployment-primitives/lock"
	"github.com/stanimirivanov/deployment-primitives/receipt"
)

var original = receipt.Attempt{Request: "req", Target: "db", Writer: "owner", ID: "one", Phase: receipt.Intent}

const evidence = "{\"intent\":true}\n"

func store(t *testing.T, dir string) receipt.Store {
	h, err := lock.Acquire(t.Context(), lock.Scope{Directory: dir, Name: "receipt.lock", RequireEmpty: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return receipt.Store{Lock: h, Name: "record"}
}

func privateDir(t *testing.T) string {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBinding(t *testing.T) {
	dir := privateDir(t)
	s := store(t, dir)
	for _, raw := range []string{"[]", "{}{}", `{"x":1,"x":2}`} {
		if _, err := s.CommitOnce(original, []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	if retained, err := s.CommitOnce(original, []byte(evidence)); err != nil || retained {
		t.Fatal(err)
	}
	info, err := os.Stat(dir + "/record")
	if err != nil {
		t.Fatal(err)
	}
	expected := receipt.Expected{Attempt: original, SHA256: sha256.Sum256([]byte(evidence))}
	for _, change := range []func(*receipt.Expected){
		func(e *receipt.Expected) { e.Attempt.ID += "2" },
		func(e *receipt.Expected) { e.Attempt.Request += "2" },
		func(e *receipt.Expected) { e.Attempt.Target += "2" },
		func(e *receipt.Expected) { e.Attempt.Writer += "2" },
		func(e *receipt.Expected) { e.Attempt.Phase = receipt.Acknowledgement },
		func(e *receipt.Expected) { e.Attempt.Phase = receipt.Proof },
		func(e *receipt.Expected) { e.SHA256[0]++ },
	} {
		wrong := expected
		change(&wrong)
		if got, err := s.LoadBound(wrong); !errors.Is(err, receipt.ErrBinding) || got != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CommitOnce(original, []byte(evidence+" ")); !errors.Is(err, durable.ErrConflict) {
		t.Fatal(err)
	}
	if retained, err := s.CommitOnce(original, []byte(evidence)); err != nil || !retained {
		t.Fatal(err)
	}
	if got, err := s.LoadBound(expected); err != nil || string(got) != evidence {
		t.Fatal(err)
	}
	after, err := os.Stat(dir + "/record")
	if err != nil || !os.SameFile(info, after) {
		t.Fatal("replaced")
	}
	if err := os.WriteFile(dir+"/record", []byte(`{"Unknown":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadBound(expected); err == nil {
		t.Fatal("malformed envelope")
	}
}

func TestProcesses(t *testing.T) {
	if dir := os.Getenv("RECEIPT_DIR"); dir != "" {
		s := store(t, dir)
		if os.Getenv("READ") == "yes" {
			if _, err := s.CommitOnce(original, []byte(evidence+" ")); !errors.Is(err, durable.ErrConflict) {
				t.Fatal(err)
			}
			got, err := s.LoadBound(receipt.Expected{Attempt: original, SHA256: sha256.Sum256([]byte(evidence))})
			if err != nil || string(got) != evidence {
				t.Fatal(err)
			}
			return
		}
		retained, err := s.CommitOnce(original, []byte(evidence))
		if err != nil {
			t.Fatal(err)
		}
		if retained {
			os.Exit(72)
		}
		os.Exit(73) // lost reply, no deferred lock release
	}
	dir := privateDir(t)
	command := func() *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestProcesses$")
		cmd.Env = []string{"RECEIPT_DIR=" + dir}
		return cmd
	}
	a, b := command(), command()
	for _, cmd := range []*exec.Cmd{a, b} {
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	exits := map[int]int{}
	for _, cmd := range []*exec.Cmd{a, b} {
		cmd.Wait()
		exits[cmd.ProcessState.ExitCode()]++
	}
	if exits[72] != 1 || exits[73] != 1 {
		t.Fatal(exits)
	}
	read := command()
	read.Env = append(read.Env, "READ=yes")
	if out, err := read.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
