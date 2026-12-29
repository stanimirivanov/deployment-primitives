package process

import (
	"os"
	"syscall"
)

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

// Keep each borrowed fd valid across ForkExec. File.Fd can change blocking
// mode and closing a duplicate can release POSIX locks, including on a FIFO.
// Only the child should duplicate these handles.
func withFiles(files []*os.File, fds []uintptr, launch func([]uintptr) error) error {
	if len(files) == 0 {
		return launch(fds)
	}
	conn, err := files[0].SyscallConn()
	if err != nil {
		return ErrStart
	}
	var result error
	err = conn.Control(func(fd uintptr) {
		result = withFiles(files[1:], append(fds, fd), launch)
	})
	if err != nil {
		return ErrStart
	}
	return result
}
