package custody_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/custody"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func tree(t *testing.T) (string, *os.Root) {
	t.Helper()
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { must(t, root.Close()) })
	must(t, root.Mkdir("dir", 0755))
	must(t, root.WriteFile("dir/file", []byte("original"), 0644))
	return dir, root
}

func TestAnchoredRead(t *testing.T) {
	dir, root := tree(t)
	must(t, os.Rename(dir, filepath.Join(t.TempDir(), "moved")))
	must(t, os.Mkdir(dir, 0700))
	file, err := custody.OpenRegular(root, "dir/file", nil)
	must(t, err)
	defer file.Close()
	raw, err := io.ReadAll(file)
	must(t, err)
	if string(raw) != "original" {
		t.Fatal("did not follow caller's root")
	}
	must(t, file.Check())
}

func TestRefusals(t *testing.T) {
	dir, root := tree(t)
	must(t, root.Symlink("dir", "alias"))
	must(t, root.Symlink("file", "dir/link"))
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0600))
	must(t, root.WriteFile("other", nil, 0600))
	must(t, root.Link("other", "hard"))
	for _, name := range []string{"alias/file", "dir/link", "dir", "fifo", "hard", "other", ".", "../dir/file", "dir//file", "dir/./file", "dir/file/", "/dir/file", "dir\\file", "dir/../dir/file", "\x00", ""} {
		t.Run(name, func(t *testing.T) {
			f, err := custody.OpenRegular(root, name, nil)
			if f != nil || err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("expected refusal, got %v", err)
			}
		})
	}
	if _, err := custody.OpenRegular(root, "absent", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestOwnerPolicy(t *testing.T) {
	for _, component := range []string{".", "dir", "dir/file"} {
		t.Run(component, func(t *testing.T) {
			_, root := tree(t)
			policy := func(name string, info fs.FileInfo) error {
				if name == component {
					return fs.ErrPermission
				}
				return nil
			}
			if f, err := custody.OpenRegular(root, "dir/file", policy); f != nil || !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("policy ignored: %v", err)
			}
			must(t, root.Chmod(component, 0777))
			if f, err := custody.OpenRegular(root, "dir/file", nil); f != nil || err == nil {
				t.Fatal("writable component accepted")
			}
		})
	}
}

func TestReplacement(t *testing.T) {
	_, root := tree(t)
	f, err := custody.OpenRegular(root, "dir/file", nil)
	must(t, err)
	defer f.Close()
	must(t, root.Rename("dir", "old"))
	must(t, root.Mkdir("dir", 0700))
	must(t, root.Rename("old/file", "dir/file"))
	if err := f.Check(); err == nil {
		t.Fatal("parent replaced with same file")
	}
}
