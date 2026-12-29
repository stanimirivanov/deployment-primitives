package process

import (
	"os"
	"syscall"
	"time"
)

// Linux UAPI on amd64. A clone-time pidfd still refers to the same group
// after its leader is reaped, even if the numeric ID is later recycled.
type group int

func (g group) signal(sig syscall.Signal) syscall.Errno {
	const (
		pidfdSendSignal    = 424
		signalProcessGroup = 1 << 2
	)
	_, _, errno := syscall.Syscall6(pidfdSendSignal, uintptr(g), uintptr(sig), 0, signalProcessGroup, 0, 0)
	return errno
}

// Test for group signalling before launch. Signal zero performs a query.
// Our PID need not be a group leader, in which case there is no such group.
func supported() bool {
	const pidfdOpen = 434
	fd, _, err := syscall.Syscall(pidfdOpen, uintptr(os.Getpid()), 0, 0)
	if err != 0 {
		return false
	}
	defer syscall.Close(int(fd))
	status := group(fd).signal(0)
	return status == 0 || status == syscall.ESRCH
}

func (g group) afterLeader() error {
	switch g.signal(0) {
	case syscall.ESRCH:
		return nil
	case 0:
		return ErrDescendants
	default:
		return ErrCleanup
	}
}

// Orphans may still be awaiting reaping. Only ESRCH proves disappearance.
func (g group) gone(expired <-chan time.Time) bool {
	for g.signal(0) != syscall.ESRCH {
		select {
		case <-expired:
			return false
		case <-time.After(time.Millisecond):
		}
	}
	return true
}
