// Package assessment compares checked observations of one original effect.
// It produces a read description and a conditional recommendation only.
package assessment

import (
	"maps"
	"slices"
	"strings"

	"github.com/stanimirivanov/deployment-primitives/effects"
	"github.com/stanimirivanov/deployment-primitives/recovery"
)

// Mode selects the requested proposal. The zero value permits neither.
type Mode uint8

const (
	ResultOnly Mode = iota + 1
	Completion
)

// Progress is a protected snapshot. Pending means the active request still
// awaits this exact original effect, with its prerequisites verified.
type Progress struct {
	RequestDigest, Version string
	Pending, Terminal      bool
}

// Input contains independent, validated facts. Current is the caller's
// positive finding about current approval and exclusion of other writers.
// Absent requires a completed authoritative negative observation. With no
// proofs, a missing or interrupted observation is never evidence of absence.
// NoDispatch and WritersExcluded are separate, affirmative findings.
type Input struct {
	Original                                recovery.Binding
	Accepted                                *recovery.Binding
	Proofs                                  []recovery.Binding
	Absent, Interrupted, PreviouslyVerified bool
	NoDispatch, WritersExcluded             bool
	// Native facts can only narrow the result of the common comparison.
	Conflict, AttributionGap bool
	Mode                     Mode
	Current                  bool
	ReviewedVersion          string
	Progress                 *Progress
}

// Result retains the original attribution. Version is populated only for
// a conditional completion proposal. Current echoes the authority input,
// independently of the evidence state. No recommendation grants authority.
type Result struct {
	Original                recovery.Binding
	State                   recovery.EvidenceState
	Current                 bool
	Reasons                 []string
	Next                    effects.Effect
	Recommendation, Version string
}

func (r Result) read(scope, recommendation string) Result {
	r.Next = effects.Effect{Kind: effects.Read, Scope: scope}
	r.Recommendation = recommendation
	return r
}

// Assess is deterministic, performs no I/O and retains no mutable input.
func Assess(in Input) Result {
	reasons := make(map[string]bool)
	state, gap := classify(in, reasons)
	if !in.Current {
		reasons["missing.authority"] = true
	}
	if in.Mode != Completion && in.Mode != ResultOnly {
		reasons["unknown.mode"] = true
	}
	if in.Mode == ResultOnly && (in.Progress != nil || in.ReviewedVersion != "") {
		reasons["unexpected.progress"] = true
	}
	if in.Mode == Completion {
		checkProgress(in, reasons)
	}
	r := Result{Original: in.Original, State: state, Current: in.Current, Reasons: slices.Sorted(maps.Keys(reasons))}
	switch {
	case state == recovery.Conflicting:
		return r.read("identity", "reconcile-conflict")
	case gap:
		return r.read("attribution", "recover-evidence")
	case state == recovery.Inconclusive:
		return r.read("observation", "repeat-observation")
	case state == recovery.Missing:
		if reasons["terminal"] {
			return r.read("progress", "hold")
		}
		if in.NoDispatch && in.WritersExcluded && !reasons["unknown.mode"] && !reasons["unexpected.progress"] {
			return r.read("dispatch", "review-before-execution")
		}
		return r.read("history", "recover-evidence")
	case reasons["unknown.mode"] || reasons["unexpected.progress"]:
		return r.read("intent", "hold")
	case reasons["terminal"] || reasons["not-pending"]:
		return r.read("progress", "hold")
	case reasons["missing.progress"] || reasons["missing.progress-request"] || reasons["missing.version"] || reasons["stale.version"]:
		return r.read("progress", "recover-evidence")
	case !in.Current:
		return r.read("authority", "reestablish-authority")
	case in.Mode == ResultOnly:
		return r.read("authority", "recover-original-result")
	default:
		r.Version = in.Progress.Version
		return r.read("progress", "propose-completion")
	}
}

func checkProgress(in Input, reasons map[string]bool) {
	p := in.Progress
	if p == nil {
		reasons["missing.progress"] = true
		return
	}
	if strings.TrimSpace(p.RequestDigest) == "" {
		reasons["missing.progress-request"] = true
	}
	if strings.TrimSpace(in.ReviewedVersion) == "" || strings.TrimSpace(p.Version) == "" {
		reasons["missing.version"] = true
	} else if p.Version != in.ReviewedVersion {
		reasons["stale.version"] = true
	}
	if p.Terminal {
		reasons["terminal"] = true
	} else if !p.Pending {
		reasons["not-pending"] = true
	}
}

// Classify each proof against the untouched intent and acknowledgement.
// Classify accepts a single proof, so also compare known fields across
// proofs. A witness can contradict another witness but never replace intent.
func classify(in Input, reasons map[string]bool) (recovery.EvidenceState, bool) {
	known := make(map[string]string)
	conflict, gap := in.Conflict, in.AttributionGap
	if conflict {
		reasons["native.conflict"] = true
	}
	if gap {
		reasons["missing.attribution"] = true
	}
	observe := func(field, value string) {
		if strings.TrimSpace(value) == "" {
			reasons["missing."+field] = true
			gap = true
		} else if prior, ok := known[field]; ok && prior != value {
			reasons["changed."+field] = true
			conflict = true
		} else {
			known[field] = value
		}
	}
	record := func(b recovery.Binding) {
		observe("request", b.RequestDigest)
		observe("target", b.Target)
		observe("writer", b.Writer)
		observe("uid", b.UID)
		observe("attempt", b.Attempt)
	}
	record(in.Original)
	if in.Accepted != nil {
		record(*in.Accepted)
	}
	interrupted := in.Interrupted || (len(in.Proofs) == 0 && !in.Absent)
	obs := recovery.Observations{Accepted: in.Accepted, Interrupted: interrupted}
	state := recovery.Classify(in.Original, obs)
	if state == recovery.Conflicting {
		reasons["changed.ack"] = true
		conflict = true
	}
	if interrupted {
		reasons["interrupted"] = true
	}
	if len(in.Proofs) == 0 && in.Accepted != nil {
		reasons["ack-only"] = true
	}
	if in.Absent && !in.Interrupted {
		reasons["absent"] = true
		if in.PreviouslyVerified || len(in.Proofs) != 0 {
			conflict = true
			reasons["changed.existence"] = true
		}
	}
	if in.NoDispatch && (in.PreviouslyVerified || len(in.Proofs) != 0 || in.Accepted != nil) {
		conflict = true
		reasons["changed.dispatch"] = true
	}
	incomplete := false
	for i := range in.Proofs {
		record(in.Proofs[i])
		obs.Proof = &in.Proofs[i]
		state = recovery.Classify(in.Original, obs)
		conflict = conflict || state == recovery.Conflicting
		incomplete = incomplete || state == recovery.Inconclusive
		if in.Accepted != nil && recovery.Classify(*in.Accepted, recovery.Observations{Proof: obs.Proof}) == recovery.Conflicting {
			reasons["changed.binding"] = true
		}
	}
	if in.Progress != nil && strings.TrimSpace(in.Progress.RequestDigest) != "" {
		observe("request", in.Progress.RequestDigest)
	}
	switch {
	case conflict:
		return recovery.Conflicting, gap
	case gap || incomplete:
		return recovery.Inconclusive, gap
	default:
		return state, false
	}
}
