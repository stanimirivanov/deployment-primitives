// Package interrupt preserves cancellation identity at the command and render boundaries.
package interrupt

import (
	"context"
	"errors"
	"fmt"
)

// Join adds the public context reason once. Check invocation-local evidence
// before calling Join, since the parent cause can match a local sentinel.
func Join(ctx context.Context, err error) error {
	reason := ctx.Err()
	if reason == nil {
		return err
	}
	// A nested command already recorded this context's interruption.
	if _, ok := errors.AsType[*interruption](err); ok {
		return err
	}
	if !errors.Is(err, reason) {
		err = errors.Join(err, reason)
	}
	cause := context.Cause(ctx)
	return &interruption{err, func(target error) bool { return errors.Is(cause, target) }}
}

// Only public errors are unwrapped. A closure also keeps the private cause
// out of structural formatting when embedded in an unexported field.
type interruption struct {
	public  error
	matches func(error) bool
}

func (e *interruption) Error() string              { return e.public.Error() }
func (e *interruption) Format(w fmt.State, _ rune) { fmt.Fprint(w, e.Error()) }
func (e *interruption) Unwrap() error              { return e.public }
func (e *interruption) Is(target error) bool       { return e.matches(target) }
