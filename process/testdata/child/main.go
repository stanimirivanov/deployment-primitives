// A native test double. No tool lookup or parent environment required.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

func check(err error) {
	if err != nil {
		os.Exit(90)
	}
}

func main() {
	switch os.Args[0] {
	case "kubectl", "docker":
		host()
	case "descriptors":
		check(syscall.Flock(3, syscall.LOCK_EX|syscall.LOCK_NB))
		b, err := io.ReadAll(os.NewFile(4, "data"))
		check(err)
		pinned, err := os.Stat("/proc/self/fd/5")
		check(err)
		self, err := os.Stat("/proc/self/exe")
		check(err)
		if !os.SameFile(pinned, self) {
			os.Exit(93)
		}
		_, err = os.Stdout.Write(b)
		check(err)
	case "record-lock":
		f, err := os.OpenFile("lock", os.O_RDWR, 0)
		check(err)
		l := syscall.Flock_t{Type: syscall.F_WRLCK}
		err = syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &l)
		if err == syscall.EAGAIN || err == syscall.EACCES {
			fmt.Print("contended")
			return
		}
		check(err)
		fmt.Print("available")
	case "contender":
		f, err := os.Open("lock")
		check(err)
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == syscall.EWOULDBLOCK {
			fmt.Print("contended")
			return
		}
		check(err)
		fmt.Print("available")
	case "ready":
		check(os.WriteFile("pid", []byte(fmt.Sprint(os.Getpid())), 0600))
		_, err := os.NewFile(3, "ready").Write([]byte("!"))
		check(err)
		time.Sleep(time.Second)
	case "blocked":
		check(os.WriteFile("pid", []byte(fmt.Sprint(os.Getpid())), 0600))
		time.Sleep(time.Second)
	case "exit":
		fmt.Print(os.Args[1])
		fmt.Fprint(os.Stderr, os.Args[1])
		os.Exit(137)
	case "signal":
		check(syscall.Kill(os.Getpid(), syscall.SIGKILL))
	case "mark":
		check(os.WriteFile("started", nil, 0600))
	case "diagnostic":
		_, err := io.Copy(os.Stderr, os.Stdin)
		check(err)
		fmt.Print("ok")
	case "pressure":
		time.AfterFunc(5*time.Second, func() { os.Exit(91) })
		var wg sync.WaitGroup
		for _, f := range []*os.File{os.Stdout, os.Stderr} {
			wg.Go(func() { _, err := f.Write(bytes.Repeat([]byte{7}, 1<<20)); check(err) })
		}
		wg.Wait()
		n, err := io.Copy(io.Discard, os.Stdin)
		check(err)
		if n != 1<<20 {
			os.Exit(94)
		}
	case "refuse":
		check(os.Stdin.Close())
		time.Sleep(20 * time.Millisecond)
	case "receipt":
		n, err := io.Copy(io.Discard, os.Stdin)
		check(err)
		if n > 0 {
			check(os.WriteFile("received", nil, 0600))
		}
	case "echo":
		_, err := io.Copy(os.Stdout, os.Stdin)
		check(err)
	case "observe":
		dir, err := os.Getwd()
		check(err)
		fmt.Printf("%q\n%q\n%s\n", os.Args, os.Environ(), dir)
	case "sentinel":
		fmt.Println("ready")
		time.AfterFunc(5*time.Second, func() { os.Exit(91) })
		_, err := io.ReadFull(os.Stdin, make([]byte, 1))
		check(err)
		fmt.Println("alive")
	case "pipes", "closed", "overflow", "stall":
		// Wait for the grandchild to start before exiting, even without stdio.
		r, w, err := os.Pipe()
		check(err)
		c := exec.Command("/proc/self/exe")
		c.Args = []string{"grandchild"}
		c.ExtraFiles = []*os.File{w, os.NewFile(3, "gate")}
		if os.Args[0] == "pipes" || os.Args[0] == "stall" {
			c.Stdout, c.Stderr = os.Stdout, os.Stderr
		}
		check(c.Start())
		check(w.Close())
		var pid int
		_, err = fmt.Fscanln(r, &pid)
		check(err)
		check(os.WriteFile("pid", []byte(fmt.Sprint(pid)), 0600))
		if os.Args[0] == "stall" {
			_, err := os.NewFile(4, "ready").Write([]byte("!"))
			check(err)
			time.Sleep(3 * time.Second)
		}
		if os.Args[0] == "overflow" {
			check(os.WriteFile("leader", []byte(fmt.Sprint(os.Getpid())), 0600))
			fmt.Print("!")
			time.Sleep(time.Second)
		}
	case "grandchild":
		time.AfterFunc(5*time.Second, func() { os.Exit(91) })
		_, err := fmt.Fprintln(os.NewFile(3, "ready"), os.Getpid())
		check(err)
		_, err = io.Copy(io.Discard, os.NewFile(4, "gate"))
		check(err)
	default:
		version()
	}
}
