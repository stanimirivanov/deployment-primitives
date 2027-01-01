// Package assessment compares checked observations of one original effect.
// It produces a read description and a conditional recommendation only.
package assessment

import (
	"maps"
	"slices"
	"strings"

	"github.com/stanimirivanov/deployment-primitives/effects"
	"github.com/stanimirivanov/deployment-primitives/identity"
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
	RequestDigest, Version        string
	Pending, Terminal, Incomplete bool
}

// Observation supplies known identifiers even when the caller cannot
// independently verify the effect. The zero value is partial evidence.
type Observation struct {
	recovery.Binding
	Verified bool
}

// Input contains independent, validated facts. Current is the caller's
// positive finding about current approval and exclusion of other writers.
// Absent requires a completed authoritative negative observation. With no
// proofs, a missing or interrupted observation is never evidence of absence.
// If both flags are set, a separate read was interrupted.
// NoDispatch and WritersExcluded are separate, affirmative findings.
type Input struct {
	Original                                recovery.Binding
	Accepted                                *recovery.Binding
	Observations                            []Observation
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
	refreshVersion := reasons["missing.version"] || reasons["stale.version"]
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
	case reasons["terminal"] || (reasons["not-pending"] && !refreshVersion):
		return r.read("progress", "hold")
	case refreshVersion || reasons["missing.progress"] || reasons["incomplete.progress"] || reasons["missing.progress-request"]:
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
	if p.Incomplete {
		reasons["incomplete.progress"] = true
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

// A field can contradict an earlier witness even when absent from intent.
// Never fill the original binding with an observed value.
type witnesses struct {
	known         map[string]string
	reasons       map[string]bool
	conflict, gap bool
}

func (w *witnesses) observe(b recovery.Binding) map[string]string {
	fields := map[string]string{
		"request": b.RequestDigest, "target": b.Target, "writer": b.Writer,
		"uid": b.UID, "attempt": b.Attempt,
	}
	for field, value := range fields {
		if strings.TrimSpace(value) == "" {
			w.reasons["missing."+field] = true
			w.gap = true
		} else if prior, ok := w.known[field]; ok && prior != value {
			w.reasons["changed."+field] = true
			w.conflict = true
		} else {
			w.known[field] = value
		}
	}
	return fields
}

// Classify each proof against the untouched intent and acknowledgement.
// Additional observations and product findings can only restrict a match.
func classify(in Input, reasons map[string]bool) (recovery.EvidenceState, bool) {
	w := witnesses{known: make(map[string]string), reasons: reasons, conflict: in.Conflict, gap: in.AttributionGap}
	if in.Conflict {
		reasons["native.conflict"] = true
	}
	if in.AttributionGap {
		reasons["missing.attribution"] = true
	}
	original := w.observe(in.Original)
	var accepted map[string]string
	if in.Accepted != nil {
		accepted = w.observe(*in.Accepted)
		if identity.Match(accepted, accepted) == identity.Missing {
			reasons["missing.ack"] = true
		}
	}
	interrupted := in.Interrupted || (len(in.Observations) == 0 && !in.Absent)
	obs := recovery.Observations{Accepted: in.Accepted, Interrupted: interrupted}
	state := recovery.Classify(in.Original, obs)
	if state == recovery.Conflicting {
		reasons["changed.ack"] = true
		w.conflict = true
	}
	if interrupted {
		reasons["interrupted"] = true
	}
	if len(in.Observations) == 0 && in.Accepted != nil {
		reasons["ack-only"] = true
	}
	established := in.PreviouslyVerified
	incomplete := false
	for i := range in.Observations {
		row := &in.Observations[i]
		fields := w.observe(row.Binding)
		if !row.Verified {
			reasons["partial.observation"] = true
			w.gap = true
		} else if identity.Match(original, fields) == identity.Same {
			established = true
		}
		obs.Proof = &row.Binding
		state = recovery.Classify(in.Original, obs)
		w.conflict = w.conflict || state == recovery.Conflicting
		incomplete = incomplete || state == recovery.Inconclusive
		if accepted != nil && identity.Match(accepted, fields) == identity.Mismatch {
			reasons["changed.binding"] = true
		}
	}
	if in.Absent {
		reasons["absent"] = true
		if established {
			w.conflict = true
			reasons["changed.existence"] = true
		}
	}
	if in.NoDispatch && (established || identity.Match(original, accepted) == identity.Same) {
		w.conflict = true
		reasons["changed.dispatch"] = true
	}
	if p := in.Progress; p != nil && strings.TrimSpace(p.RequestDigest) != "" && w.known["request"] != "" && p.RequestDigest != w.known["request"] {
		w.conflict = true
		reasons["changed.request"] = true
	}
	switch {
	case w.conflict:
		return recovery.Conflicting, w.gap
	case w.gap || incomplete:
		return recovery.Inconclusive, w.gap
	default:
		return state, false
	}
}
