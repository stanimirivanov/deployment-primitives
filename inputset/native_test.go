package inputset_test

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/inputset"
)

// Model a receiving CLI executing a known Go tool. Keep execution authority
// outside inputset and make the substitution windows deterministic.
func TestPinnedTool(t *testing.T) {
	if os.Getenv("D1_TOOL") == "version" {
		fmt.Println("synthetic tool v1")
		os.Exit(0)
	}
	root, _, _ := inputs(t)
	self, err := os.Executable()
	must(t, err)
	original, err := os.Open(self)
	must(t, err)
	source, err := root.OpenFile("tool", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
	must(t, err)
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(source, h), original)
	must(t, err)
	must(t, source.Close())
	must(t, original.Close())
	entry := inputset.Entry{Name: "tool", SHA256: [32]byte(h.Sum(nil)), Size: &size, MaxBytes: size}
	limits := inputset.Limits{Members: 1, Bytes: size}
	set, err := inputset.Verify(t.Context(), root, []inputset.Entry{entry}, limits)
	must(t, err)
	defer set.Close()

	// Replace the source after verification but before the execution copy.
	must(t, root.Rename("private", "tool"))
	t.Run("before pin", func(t *testing.T) { runCopy(t, set, size, true) })
	t.Run("after pin", func(t *testing.T) { runCopy(t, set, size, false) })
	refuse(t, t.Context(), root, []inputset.Entry{entry}, limits, io.ErrUnexpectedEOF, 0)
}

func runCopy(t *testing.T, set *inputset.VerifiedSet, size int64, replaceBeforePin bool) {
	reader, err := set.Open("tool")
	must(t, err)
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	path := filepath.Join(dir, "selected")
	copyFile, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
	must(t, err)
	n, err := io.Copy(copyFile, reader)
	must(t, err)
	must(t, reader.Close())
	selected, err := copyFile.Stat()
	must(t, err)
	if n != size {
		t.Fatal("short execution copy")
	}
	if replaceBeforePin {
		// Swap in an inert file of the same size and mode, without relying on timing.
		other := filepath.Join(dir, "other")
		f, err := os.OpenFile(other, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
		must(t, err)
		must(t, f.Truncate(size))
		must(t, f.Close())
		must(t, os.Rename(other, path))
	}
	// Acquire a read-only handle from the still-open writer, even if its
	// original pathname has already been replaced. Drop write access before exec.
	pinned, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", copyFile.Fd()))
	must(t, err)
	defer pinned.Close()
	actual, err := pinned.Stat()
	must(t, err)
	if !os.SameFile(selected, actual) {
		t.Fatal("pinned the replacement instead of the verified execution copy")
	}
	must(t, copyFile.Close())
	// Replace even the private copy's name after pinning its descriptor.
	must(t, os.Remove(path))
	must(t, os.WriteFile(path, []byte("replacement"), 0500))
	cmd := exec.CommandContext(t.Context(), "/proc/self/fd/3", "-test.run=^TestPinnedTool$")
	cmd.ExtraFiles = []*os.File{pinned}
	cmd.Dir = dir
	cmd.Env = []string{"D1_TOOL=version", "PATH=/nonexistent"}
	out, err := cmd.Output()
	must(t, err)
	if string(out) != "synthetic tool v1\n" {
		t.Fatal("unexpected native result")
	}
}

func TestAbruptExit(t *testing.T) {
	if os.Getenv("D1_TOOL") == "stop" {
		root, err := os.OpenRoot(".")
		must(t, err)
		entry := inputset.Entry{Name: "input", SHA256: sha256.Sum256([]byte("abc")), MaxBytes: 3}
		set, err := inputset.Verify(t.Context(), root, []inputset.Entry{entry}, inputset.Limits{Members: 1, Bytes: 3})
		must(t, err)
		defer set.Close() // deliberately bypassed on process exit
		os.Exit(23)
	}
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, "input"), []byte("abc"), 0600))
	tmp := t.TempDir()
	self, err := os.Executable()
	must(t, err)
	cmd := exec.CommandContext(t.Context(), self, "-test.run=^TestAbruptExit$")
	cmd.Dir = dir
	cmd.Env = []string{"TMPDIR=" + tmp, "D1_TOOL=stop", "PATH=/nonexistent"}
	if out, err := cmd.CombinedOutput(); cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 23 {
		t.Fatalf("expected abrupt exit: %v %s", err, out)
	}
	files, err := os.ReadDir(tmp)
	must(t, err)
	if len(files) != 0 {
		t.Fatal("snapshot left on disk after process exit")
	}
}

func TestConcurrentReplacement(t *testing.T) {
	root, entries, limits := inputs(t)
	done := make(chan error, 1)
	go func() {
		for range 40 {
			for _, content := range []string{"HELLO", "hello"} {
				if err := root.WriteFile("next", []byte(content), 0600); err != nil {
					done <- err
					return
				}
				if err := root.Rename("next", "private"); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	for range 40 {
		set, err := inputset.Verify(t.Context(), root, entries, limits)
		if err != nil {
			if set != nil {
				t.Fatal("returned partial result")
			}
			continue
		}
		reader, err := set.Open("private")
		must(t, err)
		data, err := io.ReadAll(reader)
		must(t, err)
		must(t, reader.Close())
		must(t, set.Close())
		if string(data) != "hello" {
			t.Fatal("released substituted content")
		}
	}
	must(t, <-done)
	restored, err := inputset.Verify(t.Context(), root, entries, limits)
	must(t, err)
	must(t, restored.Close())
}
