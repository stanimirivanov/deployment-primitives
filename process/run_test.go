package process_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

func command(t *testing.T, argv ...string) process.Spec {
	t.Helper()
	f, err := os.Open(child)
	must(t, err)
	t.Cleanup(func() { f.Close() })
	return process.Spec{Timeout: 3 * time.Second, Cleanup: 300 * time.Millisecond, MaxStdout: 4096, Executable: f, Argv: argv, Dir: t.TempDir(), Env: []string{"ONLY=one two"}}
}

func TestExactInvocation(t *testing.T) {
	t.Setenv("UNLISTED", "private")
	s := command(t, "observe", "$HOME * ;", "", "two words")
	result, err := process.Run(t.Context(), s)
	must(t, err)
	if string(result.Stdout()) != "[\"observe\" \"$HOME * ;\" \"\" \"two words\"]\n[\"ONLY=one two\"]\n"+s.Dir+"\n" {
		t.Fatal("literal invocation changed")
	}
}

func TestEmptyEnvironment(t *testing.T) {
	t.Setenv("UNLISTED", "private")
	s := command(t, "observe")
	for _, s.Env = range [][]string{nil, {}} {
		result, err := process.Run(t.Context(), s)
		must(t, err)
		if string(result.Stdout()) != "[\"observe\"]\n[]\n"+s.Dir+"\n" {
			t.Fatal("empty allowlist inherited state")
		}
	}
}

func TestPinnedInvocation(t *testing.T) {
	for _, window := range []string{"before pin", "after pin"} {
		t.Run(window, func(t *testing.T) {
			s := command(t, "observe")
			path := filepath.Join(s.Dir, "tool")
			writer, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
			must(t, err)
			defer writer.Close()
			_, err = io.Copy(writer, s.Executable)
			must(t, err)
			swap := func() {
				must(t, os.Remove(path))
				must(t, os.WriteFile(path, []byte("inert replacement"), 0500))
			}
			if window == "before pin" {
				swap()
			}
			s.Executable, err = os.Open(fmt.Sprintf("/proc/self/fd/%d", writer.Fd()))
			must(t, err)
			defer s.Executable.Close()
			must(t, writer.Close())
			if window == "after pin" {
				swap()
			}
			result, err := process.Run(t.Context(), s)
			must(t, err)
			if string(result.Stdout()) != "[\"observe\"]\n[\"ONLY=one two\"]\n"+s.Dir+"\n" {
				t.Fatal("did not run pinned tool")
			}
			if _, err := s.Executable.Stat(); err != nil {
				t.Fatal("borrowed executable closed")
			}
		})
	}
}

func TestBorrowedLock(t *testing.T) {
	s := command(t, "descriptors")
	lock, err := os.Create(filepath.Join(s.Dir, "lock"))
	must(t, err)
	defer lock.Close()
	must(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	r, w := gate(t)
	_, err = w.WriteString("second")
	must(t, err)
	must(t, w.Close())
	s.ExtraFiles = []*os.File{lock, r}
	result, err := process.Run(t.Context(), s)
	must(t, err)
	if string(result.Stdout()) != "second" {
		t.Fatal("descriptor order changed")
	}
	contend := func(want string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), child)
		cmd.Args = []string{"contender"}
		cmd.Dir = s.Dir
		cmd.Env = []string{}
		out, err := cmd.Output()
		must(t, err)
		if string(out) != want {
			t.Fatal("unexpected lock state")
		}
	}
	contend("contended")
	must(t, lock.Close())
	contend("available")
}

func TestDescriptorsOnReturn(t *testing.T) {
	s := command(t, "observe")
	dir := s.Dir
	count := func() int {
		files, err := os.ReadDir("/proc/self/fd")
		must(t, err)
		return len(files)
	}
	before := count()
	for range 10 {
		s.Dir = dir
		_, err := process.Run(t.Context(), s)
		must(t, err)
		s.Dir = filepath.Join(dir, "missing")
		got, err := process.Run(t.Context(), s)
		if !errors.Is(err, process.ErrStart) || got.Stdout() != nil {
			t.Fatal("missing directory must prevent start")
		}
	}
	if count() != before {
		t.Fatal("leaked descriptor")
	}
}

func TestInvalidInvocation(t *testing.T) {
	s := command(t, "observe")
	closed, err := os.Open(child)
	must(t, err)
	must(t, closed.Close())
	for name, change := range map[string]func(*process.Spec){
		"negative stdin":    func(s *process.Spec) { s.MaxStdin = -1 },
		"negative stdout":   func(s *process.Spec) { s.MaxStdout = -1 },
		"negative stderr":   func(s *process.Spec) { s.MaxStderr = -1 },
		"no timeout":        func(s *process.Spec) { s.Timeout = 0 },
		"no cleanup":        func(s *process.Spec) { s.Cleanup = 0 },
		"no work time":      func(s *process.Spec) { s.Cleanup = s.Timeout },
		"nul environment":   func(s *process.Spec) { s.Env = []string{"A=\x00"} },
		"relative cwd":      func(s *process.Spec) { s.Dir = "." },
		"implicit cwd":      func(s *process.Spec) { s.Dir = "" },
		"no argv":           func(s *process.Spec) { s.Argv = nil },
		"nul argument":      func(s *process.Spec) { s.Argv = []string{"observe", "\x00"} },
		"bad env":           func(s *process.Spec) { s.Env = []string{"HOME"} },
		"duplicate env":     func(s *process.Spec) { s.Env = []string{"A=1", "A=2"} },
		"empty key":         func(s *process.Spec) { s.Env = []string{"=value"} },
		"no executable":     func(s *process.Spec) { s.Executable = nil },
		"closed executable": func(s *process.Spec) { s.Executable = closed },
		"closed handle":     func(s *process.Spec) { s.ExtraFiles = []*os.File{closed} },
		"nil handle":        func(s *process.Spec) { s.ExtraFiles = []*os.File{nil} },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := s
			change(&invalid)
			r, err := process.Run(t.Context(), invalid)
			if !errors.Is(err, process.ErrInvalid) || r.Stdout() != nil {
				t.Fatalf("expected refusal, got %v", err)
			}
		})
	}
}

func TestBorrowedPipeRetainsMode(t *testing.T) {
	s := command(t, "observe")
	reader, _ := gate(t)
	s.ExtraFiles = []*os.File{reader}
	flags := func() uintptr {
		conn, err := reader.SyscallConn()
		must(t, err)
		var mode uintptr
		var errno syscall.Errno
		must(t, conn.Control(func(fd uintptr) { mode, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0) }))
		if errno != 0 {
			t.Fatal(errno)
		}
		return mode
	}
	before := flags()
	_, err := process.Run(t.Context(), s)
	must(t, err)
	if flags() != before {
		t.Fatal("borrowed descriptor flags changed")
	}
}

func TestOnlyReadOnlyExecutable(t *testing.T) {
	s := command(t, "mark")
	writer, err := os.OpenFile(filepath.Join(s.Dir, "tool"), os.O_CREATE|os.O_RDWR, 0500)
	must(t, err)
	defer writer.Close()
	_, err = io.Copy(writer, s.Executable)
	must(t, err)
	s.Executable = writer
	r, err := process.Run(t.Context(), s)
	if !errors.Is(err, process.ErrInvalid) || r.Stdout() != nil {
		t.Fatalf("writable handle: %v", err)
	}
}

func TestRecordLockRetained(t *testing.T) {
	s := command(t, "observe")
	lock, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NONBLOCK, 0600)
	must(t, err)
	defer lock.Close()
	must(t, syscall.FcntlFlock(lock.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK}))
	s.ExtraFiles = []*os.File{lock}
	_, err = process.Run(t.Context(), s)
	must(t, err)
	s.Argv = []string{"record-lock"}
	s.ExtraFiles = nil
	result, err := process.Run(t.Context(), s)
	must(t, err)
	if string(result.Stdout()) != "contended" {
		t.Fatal("borrow released record lock")
	}
	must(t, lock.Close())
	result, err = process.Run(t.Context(), s)
	must(t, err)
	if string(result.Stdout()) != "available" {
		t.Fatal("record lock outlived caller release")
	}
}
