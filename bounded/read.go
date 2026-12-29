// Package bounded limits bytes consumed at the reader boundary.
package bounded

import (
	"bytes"
	"context"
	"errors"
	"io"
	"syscall"
)

var (
	ErrTooLarge     = errors.New("input exceeds limit")
	ErrInvalidLimit = errors.New("negative byte limit")
)

// Read returns the entire input or no bytes on failure. It never closes r.
func Read(r io.Reader, max int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := Copy(context.Background(), &buf, r, max); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Copy streams up to max bytes into private staging, probing one extra byte
// for overflow. The caller must discard staging on any error. Cancellation
// is checked between reads and cannot interrupt a blocking Read or Write.
func Copy(ctx context.Context, dst io.Writer, src io.Reader, max int64) (int64, error) {
	if max < 0 {
		return 0, ErrInvalidLimit
	}
	buf := make([]byte, 32*1024)
	var total int64
	stalls := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		// Compare before adding one so even MaxInt64 is a valid budget.
		if left := max - total; left < int64(len(buf)) {
			buf = buf[:left+1]
		}
		n, err := src.Read(buf)
		if n < 0 || n > len(buf) {
			return total, errors.New("invalid reader count")
		}
		if int64(n) > max-total {
			return total, ErrTooLarge
		}
		if n > 0 {
			stalls = 0
			written, writeErr := dst.Write(buf[:n])
			total += int64(written)
			if writeErr != nil {
				return total, writeErr
			}
			if written != n {
				return total, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return total, ctx.Err()
		}
		if err != nil && !onlyInterrupts(err) {
			return total, err
		}
		if n == 0 {
			stalls++
			if stalls >= 100 {
				return total, io.ErrNoProgress
			}
		}
	}
}

// Only literal EINTR leaves prove interruption. A custom Is can report
// additional failures invisible in the unwrap tree, even on a single branch.
func onlyInterrupts(err error) bool {
	for {
		switch e := err.(type) {
		case syscall.Errno:
			return e == syscall.EINTR
		case interface{ Is(error) bool }:
			return false
		case interface{ Unwrap() error }:
			err = e.Unwrap()
		case interface{ Unwrap() []error }:
			causes := e.Unwrap()
			for _, cause := range causes {
				if !onlyInterrupts(cause) {
					return false
				}
			}
			return len(causes) > 0
		default:
			return false
		}
	}
}
