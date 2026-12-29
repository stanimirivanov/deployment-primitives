package process

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/stanimirivanov/deployment-primitives/bounded"
)

type pipe struct{ reader, writer *os.File }
type pipes struct{ input, output, diagnostic pipe }

func openPipes() (*pipes, error) {
	p := new(pipes)
	for _, pair := range []*pipe{&p.input, &p.output, &p.diagnostic} {
		r, w, err := os.Pipe()
		if err != nil {
			p.closeChild()
			p.closeParent()
			return nil, err
		}
		pair.reader, pair.writer = r, w
	}
	if err := p.input.moveStandardWriter(); err != nil {
		p.closeChild()
		p.closeParent()
		return nil, err
	}
	return p, nil
}

// On EPIPE, os.File.Write raises SIGPIPE for fd 1 or 2 even when the
// descriptor is a private pipe. Move only our own stdin writer, preserving
// nonblocking mode and leaving the caller's signal policy untouched.
func (p *pipe) moveStandardWriter() error {
	conn, err := p.writer.SyscallConn()
	if err != nil {
		return err
	}
	var dup uintptr
	var errno syscall.Errno
	err = conn.Control(func(fd uintptr) {
		if fd == 1 || fd == 2 {
			dup, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_DUPFD_CLOEXEC, 3)
		}
	})
	if err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	if dup != 0 {
		err = p.writer.Close()
		p.writer = os.NewFile(dup, "private stdin")
	}
	return err
}

func (p *pipes) closeChild() {
	p.input.reader.Close()
	p.output.writer.Close()
	p.diagnostic.writer.Close()
}

func (p *pipes) closeParent() {
	p.input.writer.Close()
	p.output.reader.Close()
	p.diagnostic.reader.Close()
}

type transfer struct {
	stdout []byte
	err    error
}

func (p *pipes) exchange(stdin []byte, maxStdout, maxStderr int64) <-chan transfer {
	done := make(chan transfer, 3)
	go func() {
		_, err := p.input.writer.Write(stdin)
		p.input.writer.Close()
		if err != nil {
			err = ErrStdin
		}
		done <- transfer{err: err}
	}()
	go func() {
		data, err := bounded.Read(p.output.reader, maxStdout)
		p.output.reader.Close()
		done <- transfer{data, streamError(err, ErrStdoutLimit, ErrStdout)}
	}()
	go func() {
		_, err := bounded.Copy(context.Background(), io.Discard, p.diagnostic.reader, maxStderr)
		p.diagnostic.reader.Close()
		done <- transfer{err: streamError(err, ErrStderrLimit, ErrStderr)}
	}()
	return done
}

func streamError(err, limit, readFailure error) error {
	if errors.Is(err, bounded.ErrTooLarge) {
		return limit
	}
	if err != nil {
		return readFailure
	}
	return nil
}
