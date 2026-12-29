// Package kubeobserve reads controller evidence for original single-attempt Jobs.
// It cannot establish a business effect or authorize a retry.
package kubeobserve

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/stanimirivanov/deployment-primitives/identity"
)

// Observation summarizes a read without exposing object data or transport errors.
type Observation uint8

const (
	Unknown Observation = iota
	Absent
	Stale
	Pending
	Succeeded
	Failed
	Malformed
)

// Key binds a namespaced Job to its independently recorded UID.
type Key struct{ Namespace, Name, UID string }

func (k Key) fields() map[string]string {
	return map[string]string{"namespace": k.Namespace, "name": k.Name, "uid": k.UID}
}

// Job is a validated batch/v1 Job projection. Preserve all condition rows.
type Job struct {
	Key                                    Key
	Active, Terminating, Succeeded, Failed int32
	UncountedPods                          bool
	Conditions                             []Condition
}

// Condition retains the exact Kubernetes type and status strings.
type Condition struct{ Type, Status string }

// ErrAbsent and ErrMalformed must be returned directly, only for definitive
// absence and invalid objects respectively. All other errors are inconclusive.
var (
	ErrAbsent    = errors.New("job absent")
	ErrMalformed = errors.New("invalid job")
)

// Reader returns a snapshot, then blocks for each subsequent update. It must
// honor ctx, report interrupted watches as errors and leave snapshots stable.
// The caller owns stream cleanup.
type Reader func(ctx context.Context, namespace, name string) (Job, error)

func expired(ctx context.Context) bool {
	d, ok := ctx.Deadline()
	return !ok || ctx.Err() != nil || !time.Now().Before(d)
}

// ObserveJob reads once under the caller's required deadline.
func ObserveJob(ctx context.Context, read Reader, key Key) Observation {
	if read == nil || expired(ctx) {
		return Unknown
	}
	expected := key.fields()
	if strings.TrimSpace(key.Namespace) == "" || strings.TrimSpace(key.Name) == "" || strings.TrimSpace(key.UID) == "" {
		return Malformed
	}
	job, err := read(ctx, key.Namespace, key.Name)
	if expired(ctx) {
		return Unknown
	}
	switch err {
	case ErrAbsent:
		return Absent
	case ErrMalformed:
		return Malformed
	case nil:
	default:
		return Unknown
	}
	switch identity.Match(expected, job.Key.fields()) {
	case identity.Missing:
		return Malformed
	case identity.Mismatch:
		return Stale
	}
	return job.verdict()
}

func (j Job) verdict() Observation {
	if j.Active < 0 || j.Terminating < 0 || j.Failed < 0 || j.Succeeded < 0 || j.Succeeded > 1 {
		return Malformed
	}
	states := make(map[string]string)
	for _, c := range j.Conditions {
		if c.Type == "" || strings.TrimSpace(c.Type) != c.Type || states[c.Type] != "" {
			return Malformed
		}
		switch c.Status {
		case "True", "False", "Unknown":
			states[c.Type] = c.Status
		default:
			return Malformed
		}
	}
	complete := states["Complete"] == "True"
	failed := states["Failed"] == "True"
	failureTarget := states["FailureTarget"] == "True"
	if (failed || failureTarget) && (complete || states["SuccessCriteriaMet"] == "True") {
		return Malformed
	}
	if (complete || failed) && (j.Active != 0 || j.Terminating != 0 || j.UncountedPods) {
		return Malformed
	}
	if complete && (j.Succeeded != 1 || j.Failed != 0 || states["Suspended"] == "True" || states["SuccessCriteriaMet"] == "False") {
		return Malformed
	}
	if (failed || failureTarget) && j.Succeeded != 0 {
		return Malformed
	}
	for _, kind := range []string{"Complete", "Failed", "FailureTarget", "Suspended", "SuccessCriteriaMet"} {
		if states[kind] == "Unknown" {
			return Unknown
		}
	}
	switch {
	case failed || failureTarget:
		return Failed
	case complete:
		return Succeeded
	default:
		return Pending
	}
}

// WaitRollout follows one Job stream under the original deadline. Only
// Pending permits another read. Never reopen a dropped watch by name.
func WaitRollout(ctx context.Context, next Reader, key Key) Observation {
	for {
		result := ObserveJob(ctx, next, key)
		if result != Pending {
			return result
		}
	}
}
