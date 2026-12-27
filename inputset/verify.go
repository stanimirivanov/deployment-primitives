// Package inputset verifies caller-selected local files as a complete set.
package inputset

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/custody"
)

// Entry describes one member using independently trusted metadata.
type Entry struct {
	Name     string
	SHA256   [32]byte
	Size     *int64 // nil if only the upper bound is known
	MaxBytes int64
}

// Limits bounds the member count and total verified bytes.
type Limits struct {
	Members int
	Bytes   int64
}

var (
	ErrDigest  = errors.New("digest mismatch")
	ErrStorage = errors.New("snapshot unavailable")
)

// Error identifies a zero-based entry index or -1 for a set-wide error.
// Map the index to a safe display name in the receiving application.
type Error struct {
	Index int
	Err   error
}

func (e *Error) Error() string {
	if e.Index < 0 {
		return "input set: " + e.Err.Error()
	}
	return fmt.Sprintf("input %d: %v", e.Index, e.Err)
}
func (e *Error) Unwrap() error { return e.Err }

type span struct{ offset, size int64 }

// VerifiedSet owns one anonymous file. Close it when all readers are done.
type VerifiedSet struct {
	mu      sync.RWMutex
	file    *os.File
	members map[string]span
}

// Verify borrows root and returns either every snapshot or a nil set.
// It never consults previous verifications or acquires missing members.
func Verify(ctx context.Context, root *os.Root, entries []Entry, limits Limits) (*VerifiedSet, error) {
	if err := ctx.Err(); err != nil {
		return nil, &Error{-1, err}
	}
	if root == nil || len(entries) == 0 || len(entries) > limits.Members || limits.Bytes < 0 {
		return nil, &Error{-1, fs.ErrInvalid}
	}
	knownBudget := limits.Bytes
	members := make(map[string]span, len(entries))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, &Error{i, err}
		}
		_, duplicate := members[e.Name]
		if duplicate || !custody.ValidName(e.Name) || e.MaxBytes < 0 {
			return nil, &Error{i, fs.ErrInvalid}
		}
		if e.Size != nil {
			if *e.Size < 0 || *e.Size > min(knownBudget, e.MaxBytes) {
				return nil, &Error{i, fs.ErrInvalid}
			}
			knownBudget -= *e.Size
		}
		members[e.Name] = span{}
	}
	scratch, err := newSnapshot()
	if err != nil {
		return nil, &Error{-1, ErrStorage}
	}
	set := &VerifiedSet{file: scratch, members: members}
	var offset int64
	for i, e := range entries {
		n, err := stage(ctx, root, scratch, e, limits.Bytes-offset)
		if err != nil {
			set.Close()
			return nil, &Error{i, err}
		}
		set.members[e.Name] = span{offset, n}
		offset += n
	}
	if err := ctx.Err(); err != nil {
		set.Close()
		return nil, &Error{-1, err}
	}
	return set, nil
}

func stage(ctx context.Context, root *os.Root, dst *os.File, e Entry, remaining int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	src, err := custody.OpenRegular(root, e.Name, nil)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	h := sha256.New()
	maximum := min(e.MaxBytes, remaining)
	if e.Size != nil {
		maximum = min(maximum, *e.Size)
	}
	n, err := bounded.Copy(ctx, io.MultiWriter(dst, h), src, maximum)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if errors.Is(err, bounded.ErrTooLarge) {
			return 0, err
		}
		return 0, ErrStorage
	}
	if err := src.Check(); err != nil {
		return 0, err
	}
	if e.Size != nil && n != *e.Size {
		return 0, io.ErrUnexpectedEOF
	}
	if [32]byte(h.Sum(nil)) != e.SHA256 {
		return 0, ErrDigest
	}
	return n, nil
}

// Open returns an independent read-only view, valid until the reader or set closes.
func (s *VerifiedSet) Open(name string) (io.ReadCloser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.file == nil {
		return nil, fs.ErrClosed
	}
	member, ok := s.members[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return &reader{owner: s, section: io.NewSectionReader(s.file, member.offset, member.size)}, nil
}

// Close invalidates all views and releases the temporary storage. It is idempotent.
func (s *VerifiedSet) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	if err != nil {
		return ErrStorage
	}
	return nil
}

type reader struct {
	mu      sync.Mutex
	owner   *VerifiedSet
	section *io.SectionReader
}

func (r *reader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.section == nil {
		return 0, fs.ErrClosed
	}
	// SectionReader can return EOF without consulting the underlying file.
	r.owner.mu.RLock()
	defer r.owner.mu.RUnlock()
	if r.owner.file == nil {
		return 0, fs.ErrClosed
	}
	n, err := r.section.Read(p)
	if errors.Is(err, fs.ErrClosed) {
		return n, fs.ErrClosed
	}
	if err != nil && err != io.EOF {
		return n, ErrStorage
	}
	return n, err
}

func (r *reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.section = nil
	r.owner = nil
	return nil
}
