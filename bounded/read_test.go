package bounded_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/stanimirivanov/deployment-primitives/bounded"
)

func TestRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  io.Reader
		max  int64
		want string
		err  error
	}{
		{"zero", strings.NewReader(""), 0, "", nil},
		{"overflow", strings.NewReader("abc"), 2, "", bounded.ErrTooLarge},
		{"exact with EOF", iotest.DataErrReader(strings.NewReader("abc")), 3, "abc", nil},
		{"no preallocation", strings.NewReader("a"), math.MaxInt64, "a", nil},
		{"negative", strings.NewReader(""), -1, "", bounded.ErrInvalidLimit},
		{"partial failure", io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(io.ErrUnexpectedEOF)), 3, "", io.ErrUnexpectedEOF},
		{"stalled", stalled{}, 1, "", io.ErrNoProgress},
		{"unending interruptions", iotest.ErrReader(syscall.EINTR), 1, "", io.ErrNoProgress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := bounded.Read(tc.src, tc.max)
			if !errors.Is(err, tc.err) || !bytes.Equal(data, []byte(tc.want)) || (err != nil && data != nil) {
				t.Fatalf("got %d bytes, %v", len(data), err)
			}
		})
	}
}

type interruptedReader struct {
	first string
	err   error
	rest  io.Reader
}

func (r *interruptedReader) Read(p []byte) (int, error) {
	if r.err != nil {
		err := r.err
		r.err = nil
		return copy(p, r.first), err
	}
	return r.rest.Read(p)
}

func TestReadJoinedFailure(t *testing.T) {
	src := &interruptedReader{"abc", errors.Join(syscall.EINTR, syscall.EIO), strings.NewReader("")}
	data, err := bounded.Read(src, 3)
	if data != nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("Read = %q, %v; want nil, EIO", data, err)
	}
}

type stalled struct{}

func (stalled) Read([]byte) (int, error) { return 0, nil }

type abortWriter struct{ cancel context.CancelFunc }

func (w abortWriter) Write(p []byte) (int, error) {
	w.cancel()
	return len(p), nil
}

func TestCancelAfterPrefix(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	src := io.MultiReader(strings.NewReader("abc"), strings.NewReader("def"))
	n, err := bounded.Copy(ctx, abortWriter{cancel}, src, 6)
	if n != 3 || !errors.Is(err, context.Canceled) {
		t.Fatalf("copied %d bytes, error %v", n, err)
	}
}
