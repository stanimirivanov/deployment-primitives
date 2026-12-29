package process_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

var child string

func TestMain(m *testing.M) {
	if os.Args[0] == "closed-stdio-supervisor" && len(os.Args) == 3 {
		os.Exit(closedSupervisor(os.Args[1], os.Args[2]))
	}
	dir, err := os.MkdirTemp("", "process-test-")
	if err != nil {
		panic(err)
	}
	child = filepath.Join(dir, "child")
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", child, "./testdata/child")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func gate(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	must(t, err)
	t.Cleanup(func() { r.Close(); w.Close() })
	return r, w
}

func procPath(t *testing.T, dir string) string {
	t.Helper()
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	must(t, err)
	return filepath.Join("/proc", string(pid))
}

func TestStandardLibraryLifetime(t *testing.T) {
	for _, mode := range []string{"pipes", "closed"} {
		t.Run(mode, func(t *testing.T) {
			r, w := gate(t)
			cmd := exec.CommandContext(t.Context(), child)
			cmd.Args = []string{mode}
			cmd.Dir = t.TempDir()
			cmd.Env = []string{}
			cmd.ExtraFiles = []*os.File{r}
			cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
			cmd.WaitDelay = 100 * time.Millisecond
			err := cmd.Run()
			if mode == "pipes" && !errors.Is(err, exec.ErrWaitDelay) || mode == "closed" && err != nil {
				t.Fatalf("Wait: %v", err)
			}
			proc := procPath(t, cmd.Dir)
			if _, err := os.Stat(proc); err != nil {
				t.Fatal("missing grandchild at Wait")
			}
			must(t, w.Close())
			end := time.Now().Add(time.Second)
			for {
				if _, err := os.Stat(proc); errors.Is(err, os.ErrNotExist) {
					break
				}
				if time.Now().After(end) {
					t.Fatal("grandchild was not reaped")
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

func TestStandardLibraryInvocation(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), child)
	cmd.Args = []string{"observe", "literal *"}
	cmd.Dir = t.TempDir()
	cmd.Env = []string{}
	data, err := cmd.Output()
	must(t, err)
	if string(data) != fmt.Sprintf("[\"observe\" \"literal *\"]\n[]\n%s\n", cmd.Dir) {
		t.Fatal("unexpected observation")
	}
}
