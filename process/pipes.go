package process

import (
	"context"
	"errors"
	"io"
	"os"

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
	return p, nil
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
