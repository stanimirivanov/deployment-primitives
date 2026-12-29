// Package durable publishes private local records beneath an acquired lock.
package durable

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"syscall"
	"unsafe"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/internal/guard"
	"github.com/stanimirivanov/deployment-primitives/lock"
)

var (
	ErrConflict  = errors.New("different record already exists")
	ErrUncertain = errors.New("record visible but durability uncertain")
)

func open(dir *os.File, name string) (*os.File, error) {
	fd, err := syscall.Openat(int(dir.Fd()), name, syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	if _, err := guard.Private(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Read checks custody and returns at most limit bytes, or no bytes on failure.
func Read(h *lock.Handle, name string, limit int64) ([]byte, error) {
	var data []byte
	err := guard.With(h, name, func(dir *os.File) error {
		f, err := open(dir, name)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err = bounded.Read(f, limit)
		return err
	})
	return data, err
}

// CreateOnce fails with os.ErrExist even for an identical existing record.
func CreateOnce(h *lock.Handle, name string, data []byte) error {
	return guard.With(h, name, func(dir *os.File) error { return publish(dir, name, data, false, nil) })
}

// ReplaceLocked creates or atomically updates a mutable journal.
func ReplaceLocked(h *lock.Handle, name string, data []byte) error {
	return guard.With(h, name, func(dir *os.File) error { return publish(dir, name, data, true, nil) })
}

// RetainIdentical returns true on successful readback of an existing record.
// Re-sync the file and directory in case the original writer was interrupted.
func RetainIdentical(h *lock.Handle, name string, data []byte) (bool, error) {
	retained := false
	err := guard.With(h, name, func(dir *os.File) error {
		f, err := open(dir, name)
		if errors.Is(err, os.ErrNotExist) {
			return publish(dir, name, data, false, nil)
		}
		if err != nil {
			return err
		}
		defer f.Close()
		b, err := bounded.Read(f, int64(len(data)))
		if errors.Is(err, bounded.ErrTooLarge) || err == nil && !bytes.Equal(b, data) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if err := f.Sync(); err != nil {
			return errors.Join(ErrUncertain, err)
		}
		if err := dir.Sync(); err != nil {
			return errors.Join(ErrUncertain, err)
		}
		retained = true
		return nil
	})
	return retained, err
}

// checkpoint is supplied only by interruption tests.
func publish(dir *os.File, name string, data []byte, replace bool, checkpoint func(string) error) error {
	if checkpoint == nil {
		checkpoint = func(string) error { return nil }
	}
	var prior *syscall.Stat_t
	if replace {
		old, err := open(dir, name)
		if err == nil {
			st, err := guard.Private(old)
			old.Close()
			if err != nil {
				return err
			}
			prior = &st
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	tmp := ".stage-" + rand.Text()
	d := int(dir.Fd())
	fd, err := syscall.Openat(d, tmp, syscall.O_CLOEXEC|syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL, 0600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), tmp)
	published := false
	defer func() {
		if !published {
			f.Close()
			syscall.Unlinkat(d, tmp)
		}
	}()
	if err := checkpoint("created"); err != nil {
		return err
	}
	if prior != nil {
		if err := f.Chown(-1, int(prior.Gid)); err != nil {
			return err
		}
	}
	if err := f.Chmod(0600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := checkpoint("written"); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := checkpoint("synced"); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := checkpoint("closed"); err != nil {
		return err
	}
	if replace {
		err = syscall.Renameat(d, tmp, d, name)
	} else {
		err = noReplace(d, tmp, name)
	}
	if err != nil {
		return err
	}
	published = true
	if err := checkpoint("published"); err != nil {
		return errors.Join(ErrUncertain, err)
	}
	if err := dir.Sync(); err != nil {
		return errors.Join(ErrUncertain, err)
	}
	if err := checkpoint("committed"); err != nil {
		return errors.Join(ErrUncertain, err)
	}
	return nil
}

// Linux amd64 renameat2 with RENAME_NOREPLACE. syscall lacks a wrapper.
// Both names are validated single components without embedded NUL.
func noReplace(d int, src, dst string) error {
	const renameat2 = 316
	const noReplace = 1
	a, _ := syscall.BytePtrFromString(src)
	b, _ := syscall.BytePtrFromString(dst)
	_, _, errno := syscall.Syscall6(renameat2, uintptr(d), uintptr(unsafe.Pointer(a)), uintptr(d), uintptr(unsafe.Pointer(b)), noReplace, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
