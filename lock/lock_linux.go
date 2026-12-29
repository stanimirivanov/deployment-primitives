// Package lock acquires exclusive local Linux flocks.
package lock

import (
	"context"
	"github.com/stanimirivanov/deployment-primitives/internal/guard"
)

// Scope selects an absolute controlled Directory. An empty Name locks the
// directory itself. Otherwise Name selects a persistent 0600 lock leaf.
// RequireEmpty rejects a nonempty named lock without truncating it.
type Scope = guard.Scope

// Handle holds the lock until Close. Copies share the same lifetime.
type Handle = guard.Handle

// Acquire observes cancellation while waiting. The caller owns the lock
// after success, even if the acquisition context subsequently expires.
func Acquire(ctx context.Context, scope Scope) (*Handle, error) { return guard.Acquire(ctx, scope) }
