// Package provenance compares independently authenticated facts with a
// caller's selection. It neither approves releases nor chooses trust roots.
package provenance

import (
	"bytes"
	"context"
	"errors"
	"github.com/stanimirivanov/deployment-primitives/oci"
	"strings"
	"time"
)

var (
	ErrInvalid     = errors.New("invalid proof")
	ErrUnavailable = errors.New("verifier unavailable")
	ErrMismatch    = errors.New("proof does not match selection")
)

type Expected struct {
	Inventory                     oci.Inventory
	Repository, Revision, Builder string
	Earliest, Latest              time.Time
}
type Facts struct {
	Digest, Repository, Revision, Builder string
	Issued                                time.Time
}

// Verifier adapts the owner's maintained verifier. Authenticate the exact
// envelope and all returned facts, including time. Reject ambiguous subjects.
// Return ErrUnavailable for missing tooling. Never infer facts from Expected.
type Verifier func(context.Context, []byte) (Facts, error)

// VerifySubject requires a bounded envelope and an inclusive validity window.
func VerifySubject(ctx context.Context, envelope []byte, expected Expected, verify Verifier) (Facts, error) {
	if err := ctx.Err(); err != nil {
		return Facts{}, err
	}
	if len(bytes.TrimSpace(envelope)) == 0 {
		return Facts{}, ErrInvalid
	}
	if verify == nil {
		return Facts{}, ErrUnavailable
	}
	root := expected.Inventory.Root()
	if root.Digest == "" || strings.TrimSpace(expected.Repository) == "" || strings.TrimSpace(expected.Revision) == "" || strings.TrimSpace(expected.Builder) == "" || expected.Earliest.IsZero() || expected.Latest.IsZero() || expected.Latest.Before(expected.Earliest) {
		return Facts{}, ErrMismatch
	}
	f, err := verify(ctx, bytes.Clone(envelope))
	if ctx.Err() != nil {
		return Facts{}, ctx.Err()
	}
	if errors.Is(err, ErrUnavailable) {
		return Facts{}, ErrUnavailable
	}
	if err != nil {
		return Facts{}, ErrInvalid
	}
	if f.Digest != root.Digest || f.Repository != expected.Repository || f.Revision != expected.Revision || f.Builder != expected.Builder || f.Issued.IsZero() || f.Issued.Before(expected.Earliest) || f.Issued.After(expected.Latest) {
		return Facts{}, ErrMismatch
	}
	return f, nil
}
