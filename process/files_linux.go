package process

import (
	"os"
	"syscall"
)

// os.StartProcess calls File.Fd, which switches Go-created pipes to blocking
// mode. Wrap a nonblocking descriptor in a separate File that was already
// nonblocking at creation.
func borrow(file *os.File) (*os.File, error) {
	// Closing any duplicate of a regular file can drop POSIX record locks.
	info, err := file.Stat()
	if err != nil || info.Mode().IsRegular() {
		return file, err
	}
	conn, err := file.SyscallConn()
	if err != nil {
		return nil, err
	}
	var errno syscall.Errno
	var duplicate uintptr
	err = conn.Control(func(fd uintptr) {
		var flags uintptr
		flags, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0)
		if errno == 0 && flags&syscall.O_NONBLOCK != 0 {
			duplicate, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_DUPFD_CLOEXEC, 3)
		}
	})
	if err != nil {
		return nil, err
	}
	if errno != 0 {
		return nil, errno
	}
	if duplicate != 0 {
		return os.NewFile(duplicate, "extra"), nil
	}
	return file, nil
}

func readOnly(f *os.File) bool {
	conn, err := f.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = conn.Control(func(fd uintptr) {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0)
		ok = errno == 0 && flags&syscall.O_ACCMODE == syscall.O_RDONLY
	})
	return err == nil && ok
}
