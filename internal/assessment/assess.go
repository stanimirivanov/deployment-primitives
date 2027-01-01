// Package assessment compares checked observations of one original effect.
// It produces a read description and a conditional recommendation only.
package assessment

import (
	"maps"
	"slices"
	"strconv"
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
	facts, refs := evidence(in)
	return assess(in, recovery.CompareEvidence(in.Original, facts...), refs)
}

func assess(in Input, comparison recovery.Comparison, refs []string) Result {
	reasons := make(map[string]bool)
	if !recognized(in, comparison, refs) {
		reasons["unknown.comparison"] = true
		comparison = recovery.Comparison{State: recovery.Inconclusive}
	}
	state, gap := classify(in, comparison, reasons)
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
	case reasons["unknown.comparison"]:
		return r.read("intent", "hold")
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

// The labels below are local to the offline assessment. They never serve
// as provenance for a product report. Product callers supply their own refs.
func evidence(in Input) ([]recovery.Evidence, []string) {
	var facts []recovery.Evidence
	var refs []string
	add := func(kind recovery.EvidenceKind, ref string, binding recovery.Binding) {
		fact, err := recovery.NewEvidence(kind, ref, binding)
		if err != nil {
			// Keep the invalid entry so even a future mapping error prevents a match.
			fact = recovery.Evidence{}
		}
		facts = append(facts, fact)
		refs = append(refs, ref)
	}
	if in.Accepted != nil {
		add(recovery.Acknowledgement, "reply", *in.Accepted)
	}
	for i, row := range in.Observations {
		kind := recovery.PartialObservation
		if row.Verified {
			kind = recovery.VerifiedObservation
		}
		add(kind, strconv.Itoa(i), row.Binding)
	}
	if in.Absent {
		add(recovery.ConfirmedAbsence, "absence", recovery.Binding{})
	}
	if in.Interrupted {
		add(recovery.InterruptedRead, "interruption", recovery.Binding{})
	}
	if in.PreviouslyVerified {
		add(recovery.PriorEffect, "prior", recovery.Binding{})
	}
	if in.NoDispatch {
		add(recovery.NoDispatch, "unsent", recovery.Binding{})
	}

	slices.Sort(refs)
	return facts, refs
}

// Recognize the complete decision before considering any proposal, including
// a review of non-dispatch. The SDK owns comparison of the identifiers.
func recognized(in Input, c recovery.Comparison, refs []string) bool {
	if c.Original != in.Original || !slices.Equal(c.References, refs) {
		return false
	}
	switch c.State {
	case recovery.Matching:
		if c.Next != recovery.ReadAuthority || len(c.Reasons) != 0 ||
			in.Absent || in.Interrupted || in.NoDispatch || len(in.Observations) == 0 {
			return false
		}
		// A stale result can carry the same labels after a source changes.
		// Bind each positive assertion to the actual input using Classify.
		for _, row := range in.Observations {
			obs := recovery.Observations{Accepted: in.Accepted, Proof: &row.Binding}
			if !row.Verified || recovery.Classify(in.Original, obs) != recovery.Matching {
				return false
			}
		}
		return true
	case recovery.Missing:
		return c.Next == recovery.ReadHistory && slices.Equal(c.Reasons, []recovery.Reason{"absent"}) &&
			in.Absent && !in.Interrupted && !in.PreviouslyVerified && in.Accepted == nil && len(in.Observations) == 0 &&
			recovery.Classify(in.Original, recovery.Observations{}) == recovery.Missing
	case recovery.Conflicting:
		return c.Next == recovery.ReadIdentity && len(c.Reasons) > 0
	case recovery.Inconclusive:
		return (c.Next == recovery.ReadAttribution || c.Next == recovery.ReadObservation) && len(c.Reasons) > 0
	default:
		return false
	}
}

func classify(in Input, result recovery.Comparison, reasons map[string]bool) (recovery.EvidenceState, bool) {
	for _, reason := range result.Reasons {
		reasons[string(reason)] = true
	}
	if in.Conflict {
		reasons["native.conflict"] = true
	}
	if in.AttributionGap {
		reasons["missing.attribution"] = true
	}
	if differentRequest(in) {
		reasons["changed.request"] = true
	}
	gap := in.AttributionGap || result.Next == recovery.ReadAttribution
	switch {
	case in.Conflict || reasons["changed.request"] || result.State == recovery.Conflicting:
		return recovery.Conflicting, gap
	case gap:
		return recovery.Inconclusive, true
	default:
		return result.State, false
	}
}

// Protected progress is product evidence. A foreign request can be known
// even when the intent's own request digest has been lost.
func differentRequest(in Input) bool {
	if in.Progress == nil || strings.TrimSpace(in.Progress.RequestDigest) == "" {
		return false
	}
	differs := func(b recovery.Binding) bool {
		return strings.TrimSpace(b.RequestDigest) != "" && b.RequestDigest != in.Progress.RequestDigest
	}
	if differs(in.Original) || in.Accepted != nil && differs(*in.Accepted) {
		return true
	}
	for _, row := range in.Observations {
		if differs(row.Binding) {
			return true
		}
	}
	return false
}
