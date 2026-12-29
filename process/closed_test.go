package process_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

// Only the isolated supervisor may lose its standard descriptors or die
// from SIGPIPE. The parent checks its actual exit status.
func TestClosedStandardDescriptors(t *testing.T) {
	for _, mode := range []string{"normal", "stdout", "stderr"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "/proc/self/exe", child, mode)
			cmd.Args[0] = "closed-stdio-supervisor"
			cmd.Dir = t.TempDir()
			cmd.Env = []string{}
			must(t, cmd.Run())
		})
	}
}

func closedSupervisor(path, mode string) int {
	pin, err := os.Open(path)
	if err != nil {
		return 10
	}
	defer pin.Close()
	dir, err := os.Getwd()
	if err != nil {
		return 11
	}
	s := process.Spec{Executable: pin, MaxStdin: 4 << 20, MaxStdout: 16, Timeout: 3 * time.Second, Cleanup: time.Second}
	// Leave two holes so the private stdin writer takes fd 1 or 2.
	fd := 1
	if mode == "stderr" {
		fd = 2
	}
	var saved [2]int
	if mode != "normal" {
		for i, n := range []int{0, fd} {
			saved[i], err = syscall.Dup(n)
			if err != nil {
				return 17
			}
			syscall.CloseOnExec(saved[i])
			defer syscall.Close(saved[i])
		}
		if syscall.Close(0) != nil || syscall.Close(fd) != nil {
			return 12
		}
	}
	refuse := s.WithInvocation([]string{"refuse"}, dir, nil, make([]byte, 4<<20))
	r, err := process.Run(context.Background(), refuse)
	if !errors.Is(err, process.ErrStdin) || !r.Evidence.CleanupConfirmed || r.Evidence.Completed != process.Yes || r.Stdout() != nil {
		return 13
	}
	if mode != "normal" {
		for i, n := range []int{0, fd} {
			if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(n), syscall.F_GETFD, 0); errno != syscall.EBADF {
				return 14
			}
			if syscall.Dup2(saved[i], n) != nil {
				return 15
			}
		}
	}
	r, err = process.Run(context.Background(), s.WithInvocation([]string{"echo"}, dir, nil, []byte("restored")))
	if err != nil || !r.Evidence.CleanupConfirmed || string(r.Stdout()) != "restored" {
		return 16
	}
	return 0
}
