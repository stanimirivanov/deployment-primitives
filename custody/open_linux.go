// Package custody opens read-only regular files beneath a caller-owned Linux root.
package custody

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

var (
	ErrUnsafe  = errors.New("unsafe input")
	ErrChanged = errors.New("input changed")
)

// Policy may impose additional restrictions on the root ("."), each
// directory and the file. It cannot waive the baseline checks.
type Policy func(name string, info fs.FileInfo) error

// ValidName accepts canonical slash-separated relative member names.
func ValidName(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\\x00")
}

// File owns its descriptor, but borrows the caller's root until Check.
type File struct {
	file   *os.File
	root   *os.Root
	name   string
	policy Policy
	chain  []fs.FileInfo
}

func (f *File) Read(p []byte) (int, error) { return f.file.Read(p) }
func (f *File) Close() error               { return f.file.Close() }

// OpenRegular checks every component. Root.Open by itself permits links.
// O_PATH pins each object without opening a device or waiting on a FIFO.
func OpenRegular(root *os.Root, name string, policy Policy) (*File, error) {
	if root == nil || !ValidName(name) {
		return nil, fs.ErrInvalid
	}
	pin, chain, err := walk(root, name, policy)
	if err != nil {
		return nil, err
	}
	defer pin.Close()
	// Resolve only the pinned regular file, never its original name.
	file, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", pin.Fd()))
	if err != nil {
		return nil, ErrUnsafe
	}
	info, err := file.Stat()
	if err != nil || !unchanged(chain[len(chain)-1], info) {
		file.Close()
		return nil, ErrChanged
	}
	return &File{file, root, name, policy, chain}, nil
}

// Check revalidates the name, parent identities and file metadata after
// reading. The caller must independently verify the content digest.
func (f *File) Check() error {
	pin, chain, err := walk(f.root, f.name, f.policy)
	if err != nil {
		return ErrChanged
	}
	defer pin.Close()
	for i, info := range chain {
		if !unchanged(f.chain[i], info) {
			return ErrChanged
		}
	}
	return nil
}

func unchanged(before, after fs.FileInfo) bool {
	a, b := before.Sys().(*syscall.Stat_t), after.Sys().(*syscall.Stat_t)
	return os.SameFile(before, after) && a.Mode == b.Mode && a.Uid == b.Uid && a.Gid == b.Gid &&
		(before.IsDir() || a.Size == b.Size && a.Ctim == b.Ctim && a.Mtim == b.Mtim)
}

func walk(root *os.Root, name string, policy Policy) (*os.File, []fs.FileInfo, error) {
	current, err := root.Open(".")
	if err != nil {
		return nil, nil, ErrUnsafe
	}
	var chain []fs.FileInfo
	prefix := "."
	remaining := name
	for {
		info, err := current.Stat()
		if err != nil || !safe(info, remaining != "") {
			current.Close()
			return nil, nil, ErrUnsafe
		}
		if policy != nil {
			if err := policy(prefix, info); err != nil {
				current.Close()
				return nil, nil, err
			}
		}
		chain = append(chain, info)
		if remaining == "" {
			return current, chain, nil
		}
		component, tail, _ := strings.Cut(remaining, "/")
		remaining = tail
		if prefix == "." {
			prefix = component
		} else {
			prefix += "/" + component
		}
		const oPath = 0x200000 // Linux O_PATH, absent from syscall on amd64.
		fd, err := syscall.Openat(int(current.Fd()), component, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		current.Close()
		if err != nil {
			if errors.Is(err, syscall.ENOENT) {
				return nil, nil, fs.ErrNotExist
			}
			return nil, nil, ErrUnsafe
		}
		current = os.NewFile(uintptr(fd), component)
	}
}

func safe(info fs.FileInfo, dir bool) bool {
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != 0 && stat.Uid != uint32(os.Geteuid()) || info.Mode()&(0022|os.ModeSetuid|os.ModeSetgid) != 0 {
		return false
	}
	if dir {
		return info.IsDir()
	}
	return info.Mode().IsRegular() && stat.Nlink == 1
}
