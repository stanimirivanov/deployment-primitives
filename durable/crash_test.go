package durable

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/internal/guard"
	"github.com/stanimirivanov/deployment-primitives/lock"
)

func acquire(t *testing.T, dir string) *lock.Handle {
	t.Helper()
	h, err := lock.Acquire(t.Context(), lock.Scope{Directory: dir, Name: "journal.lock"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func TestCrash(t *testing.T) {
	if point := os.Getenv("CRASH_POINT"); point != "" {
		h := acquire(t, os.Getenv("RECORD_DIR"))
		err := guard.With(h, "journal", func(dir *os.File) error {
			return publish(dir, "journal", []byte("new"), os.Getenv("REPLACE") == "yes", func(step string) error {
				if step == point {
					os.Exit(73)
				}
				return nil
			})
		})
		t.Fatalf("no interruption: %v", err)
	}
	for _, replace := range []string{"yes", "no"} {
		for _, point := range []string{"created", "written", "synced", "closed", "published", "committed"} {
			t.Run(replace+"/"+point, func(t *testing.T) {
				dir := t.TempDir()
				if err := os.Chmod(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if replace == "yes" {
					h := acquire(t, dir)
					if err := CreateOnce(h, "journal", []byte("old")); err != nil {
						t.Fatal(err)
					}
					h.Close()
				}
				cmd := exec.Command(os.Args[0], "-test.run=^TestCrash$")
				cmd.Env = []string{"RECORD_DIR=" + dir, "CRASH_POINT=" + point, "REPLACE=" + replace}
				if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 73 {
					t.Fatalf("%v %s", err, out)
				}
				h := acquire(t, dir)
				b, err := Read(h, "journal", 3)
				if point == "published" || point == "committed" {
					if err != nil || string(b) != "new" {
						t.Fatal(string(b), err)
					}
					if retained, err := RetainIdentical(h, "journal", b); !retained || err != nil {
						t.Fatal(err)
					}
				} else if replace == "yes" {
					if err != nil || string(b) != "old" {
						t.Fatal(string(b), err)
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					info, err := entry.Info()
					if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
						t.Fatal(entry, err)
					}
				}
			})
		}
	}
}

func TestLateFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	h := acquire(t, dir)
	for _, point := range []string{"synced", "published", "committed"} {
		err := guard.With(h, point, func(dir *os.File) error {
			return publish(dir, point, []byte("new"), false, func(step string) error {
				if step == point {
					return syscall.EIO
				}
				return nil
			})
		})
		if !errors.Is(err, syscall.EIO) || errors.Is(err, ErrUncertain) != (point != "synced") {
			t.Fatal(point, err)
		}
	}
}
