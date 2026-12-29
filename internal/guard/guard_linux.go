// Package guard shares lock lifetimes with durable without exporting descriptors.
package guard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Scope struct {
	Directory    string
	Name         string
	RequireEmpty bool
}
type Handle struct{ state *state }
type state struct {
	sync.Mutex
	scope     Scope
	dir, file *os.File
}

func Leaf(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

func Private(f *os.File) (syscall.Stat_t, error) {
	var s syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &s); err != nil {
		return s, err
	}
	if s.Mode != syscall.S_IFREG|0600 || s.Nlink != 1 || s.Uid != uint32(os.Geteuid()) {
		return s, os.ErrPermission
	}
	return s, nil
}

func openDir(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, os.ErrInvalid
	}
	dir, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(path[1:], "/") {
		fd, err := syscall.Openat(int(dir.Fd()), part, syscall.O_CLOEXEC|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = os.NewFile(uintptr(fd), part)
		var s syscall.Stat_t
		if err := syscall.Fstat(fd, &s); err != nil {
			dir.Close()
			return nil, err
		}
		sticky := s.Uid == 0 && s.Mode&syscall.S_ISVTX != 0
		if (s.Uid != 0 && s.Uid != uint32(os.Geteuid())) || (s.Mode&0022 != 0 && !sticky) {
			dir.Close()
			return nil, os.ErrPermission
		}
	}
	info, err := dir.Stat()
	if err != nil || info.Mode().Perm()&0022 != 0 {
		dir.Close()
		return nil, os.ErrPermission
	}
	return dir, nil
}

func Acquire(ctx context.Context, scope Scope) (*Handle, error) {
	if scope.Name != "" && !Leaf(scope.Name) {
		return nil, os.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := openDir(scope.Directory)
	if err != nil {
		return nil, err
	}
	s := &state{scope: scope, dir: dir, file: dir}
	h := &Handle{s}
	ok := false
	defer func() {
		if !ok {
			h.Close()
		}
	}()
	if scope.Name != "" {
		fd, err := syscall.Openat(int(dir.Fd()), scope.Name, syscall.O_CREAT|syscall.O_APPEND|syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0600)
		if err != nil {
			return nil, err
		}
		s.file = os.NewFile(uintptr(fd), scope.Name)
		if _, err := Private(s.file); err != nil {
			return nil, err
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := syscall.Flock(int(s.file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ok = true
	return h, nil
}

func (s *state) check() error {
	dir, err := openDir(s.scope.Directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	if !same(s.dir, dir) {
		return os.ErrPermission
	}
	if s.file == s.dir {
		return nil
	}
	st, err := Private(s.file)
	if err != nil || s.scope.RequireEmpty && st.Size != 0 {
		return os.ErrPermission
	}
	fd, err := syscall.Openat(int(dir.Fd()), s.scope.Name, syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK|syscall.O_RDONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), s.scope.Name)
	defer f.Close()
	if !same(f, s.file) {
		return os.ErrPermission
	}
	return nil
}
func same(a, b *os.File) bool {
	x, e := a.Stat()
	y, f := b.Stat()
	return e == nil && f == nil && os.SameFile(x, y)
}

func With(h *Handle, name string, fn func(*os.File) error) error {
	if h == nil || h.state == nil {
		return os.ErrClosed
	}
	s := h.state
	s.Lock()
	defer s.Unlock()
	if s.dir == nil {
		return os.ErrClosed
	}
	if !Leaf(name) || name == s.scope.Name {
		return os.ErrInvalid
	}
	if err := s.check(); err != nil {
		return err
	}
	return fn(s.dir)
}

func (h *Handle) Close() error {
	if h == nil || h.state == nil {
		return os.ErrClosed
	}
	s := h.state
	s.Lock()
	defer s.Unlock()
	if s.dir == nil {
		return os.ErrClosed
	}
	var err error
	if s.file != s.dir {
		err = s.file.Close()
	}
	err = errors.Join(err, s.dir.Close())
	s.dir = nil
	return err
}
