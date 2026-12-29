package bounded_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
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
	first  string
	err    error
	rest   io.Reader
	closed bool
	reads  int
}

func (r *interruptedReader) Close() error {
	r.closed = true
	return nil
}

func (r *interruptedReader) Read(p []byte) (int, error) {
	r.reads++
	if r.first != "" || r.err != nil {
		first, err := r.first, r.err
		r.first, r.err = "", nil
		return copy(p, first), err
	}
	return r.rest.Read(p)
}

type ioFailure struct{}

func (ioFailure) Error() string        { return "interrupted I/O failure" }
func (ioFailure) Is(target error) bool { return target == syscall.EIO }
func (ioFailure) Unwrap() error        { return syscall.EINTR }

func TestInterruptedReads(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		wantErr error
	}{
		{"joined", errors.Join(syscall.EINTR, syscall.EIO), syscall.EIO},
		{"reversed", errors.Join(syscall.EIO, syscall.EINTR), syscall.EIO},
		{"wrapped join", fmt.Errorf("read: %w", errors.Join(syscall.EINTR, syscall.EIO)), syscall.EIO},
		{"failure alone", syscall.EIO, syscall.EIO},
		{"custom Is", ioFailure{}, syscall.EIO},
		{"custom Is first", errors.Join(ioFailure{}, syscall.EINTR), syscall.EIO},
		{"custom Is last", errors.Join(syscall.EINTR, ioFailure{}), syscall.EIO},
		{"bare", syscall.EINTR, nil},
		{"wrapped", fmt.Errorf("read: %w", syscall.EINTR), nil},
		{"interruptions only", errors.Join(syscall.EINTR, syscall.EINTR), nil},
		{"restored", nil, nil},
	} {
		for _, prefix := range []string{"", "a", "abc"} {
			t.Run(fmt.Sprintf("%s/%d bytes", tc.name, len(prefix)), func(t *testing.T) {
				newSource := func() *interruptedReader {
					return &interruptedReader{first: prefix, err: tc.err, rest: strings.NewReader("abc"[len(prefix):])}
				}
				src := newSource()
				data, err := bounded.Read(src, 3)
				if !errors.Is(err, tc.wantErr) || src.closed {
					t.Errorf("Read error = %v, want %v; closed = %t", err, tc.wantErr, src.closed)
				}
				wantStage := "abc"
				if tc.wantErr != nil {
					wantStage = prefix
					if data != nil {
						t.Errorf("Read returned %q on failure", data)
					}
				} else if string(data) != "abc" {
					t.Fatalf("Read = %q, want abc", data)
				}

				src = newSource()
				var stage bytes.Buffer
				n, err := bounded.Copy(t.Context(), &stage, src, 3)
				if !errors.Is(err, tc.wantErr) || src.closed {
					t.Fatalf("Copy error = %v, want %v; closed = %t", err, tc.wantErr, src.closed)
				}
				if n != int64(len(wantStage)) || stage.String() != wantStage {
					t.Fatalf("Copy staged %d bytes %q, want %q", n, stage.String(), wantStage)
				}
			})
		}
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

type incomplete struct{}

func (incomplete) Error() string        { return "incomplete" }
func (incomplete) Is(target error) bool { return target == io.ErrUnexpectedEOF }
func (incomplete) Unwrap() error        { return syscall.EINTR }

type claimedInterrupt struct{}

func (claimedInterrupt) Error() string        { return "claimed interruption" }
func (claimedInterrupt) Is(target error) bool { return target == syscall.EINTR }

func TestAmbiguousRead(t *testing.T) {
	for name, failure := range map[string]error{
		"incomplete":  incomplete{},
		"nested":      fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", incomplete{})),
		"first":       errors.Join(incomplete{}, syscall.EINTR),
		"last":        errors.Join(syscall.EINTR, incomplete{}),
		"custom leaf": claimedInterrupt{},
	} {
		t.Run(name, func(t *testing.T) {
			source := func() *interruptedReader {
				return &interruptedReader{first: "{}", err: failure, rest: strings.NewReader("")}
			}
			r := source()
			data, err := bounded.Read(r, 3)
			if err != failure || data != nil || r.reads != 1 || r.closed {
				t.Errorf("Read = %q, %v after %d reads, closed=%t", data, err, r.reads, r.closed)
			}
			r = source()
			var stage bytes.Buffer
			n, err := bounded.Copy(t.Context(), &stage, r, 3)
			if err != failure || n != 2 || stage.String() != "{}" || r.reads != 1 || r.closed {
				t.Errorf("Copy = %d, %v staged %q after %d reads, closed=%t", n, err, stage.String(), r.reads, r.closed)
			}
		})
	}
}

func TestUseOnlyAfterAcquisition(t *testing.T) {
	for _, api := range []string{"Read", "Copy"} {
		t.Run(api, func(t *testing.T) {
			uses := 0
			acquire := func(src io.Reader) error {
				var raw []byte
				if api == "Read" {
					data, err := bounded.Read(src, 3)
					if err != nil {
						return err
					}
					raw = data
				} else {
					var stage bytes.Buffer
					if _, err := bounded.Copy(t.Context(), &stage, src, 3); err != nil {
						return err
					}
					raw = stage.Bytes()
				}
				_, err := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: 3, MaxDepth: 1})
				if err == nil {
					uses++
				}
				return err
			}
			if err := acquire(strings.NewReader("{}\n")); err != nil || uses != 1 {
				t.Fatalf("complete: %v, uses=%d", err, uses)
			}
			bad := &interruptedReader{first: "{}", err: incomplete{}, rest: strings.NewReader("")}
			if err := acquire(bad); !errors.Is(err, io.ErrUnexpectedEOF) || uses != 1 {
				t.Fatalf("incomplete: %v, uses=%d", err, uses)
			}
			retry := errors.Join(syscall.EINTR, fmt.Errorf("read: %w", syscall.EINTR))
			good := &interruptedReader{first: "{}", err: retry, rest: strings.NewReader("\n")}
			if err := acquire(good); err != nil || uses != 2 || good.reads != 3 {
				t.Fatalf("restored: %v, uses=%d, reads=%d", err, uses, good.reads)
			}
		})
	}
}
