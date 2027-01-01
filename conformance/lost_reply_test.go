package conformance_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/identity"
	"github.com/stanimirivanov/deployment-primitives/recovery"
)

// Compare each independently supplied field so a disagreement cannot
// erase a gap in a different field, or vice versa.
type differences struct {
	conflicts, gaps, holds []string
	witnesses              map[string]string
}

func (d *differences) compare(field, want, got string) {
	if strings.TrimSpace(want) == "" || strings.TrimSpace(got) == "" {
		d.gaps = append(d.gaps, "missing."+field)
	}
	d.witness(field, want, got)
}

// Agreement between witnesses never fills an absent original field.
// The first known value is used solely to detect contradictions.
func (d *differences) witness(field string, values ...string) {
	if d.witnesses == nil {
		d.witnesses = make(map[string]string)
	}
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			continue
		}
		first, ok := d.witnesses[field]
		if !ok {
			d.witnesses[field] = v
		} else if identity.Match(map[string]string{field: first}, map[string]string{field: v}) == identity.Mismatch {
			d.conflicts = append(d.conflicts, "changed."+field)
		}
	}
}

// A zero history means a lost reply. No observations means a failed read
// unless the observer explicitly attests to a completed negative read.
type history struct {
	ack                                       *recovery.Binding
	negative, interrupted, previouslyVerified bool
	unsent, writersExcluded                   bool
	reconstructed, provenanceVerified         bool
}

// Test-only transcript. There is no transport, writer, or executable action.
type report struct {
	request, attempt, effect                           string
	state                                              recovery.EvidenceState
	reasons, authority, next, recommendation, proposal string
	prohibited, references                             string
}

func (d *differences) require(ok bool, reason string) {
	if !ok {
		d.holds = append(d.holds, reason)
	}
}

func (d differences) reasons() string {
	all := append(slices.Clone(d.conflicts), d.gaps...)
	all = append(all, d.holds...)
	slices.Sort(all)
	return strings.Join(slices.Compact(all), ",")
}

// Project the supplied records onto the existing classifier. Additional
// native contradictions and gaps belong to the examples, not the SDK.
func (d *differences) evidence(want recovery.Binding, h history, proofs []recovery.Binding) recovery.EvidenceState {
	if h.reconstructed && !h.provenanceVerified {
		d.gaps = append(d.gaps, "missing.provenance")
	}
	if h.negative && (h.previouslyVerified || len(proofs) > 0) {
		d.conflicts = append(d.conflicts, "changed.existence")
	}
	if h.unsent && (h.ack != nil || len(proofs) > 0 || h.previouslyVerified) {
		d.conflicts = append(d.conflicts, "changed.dispatch")
	}
	interrupted := h.interrupted || len(proofs) == 0 && !h.negative
	if interrupted {
		d.holds = append(d.holds, "interrupted")
	}
	if h.negative && !h.interrupted {
		d.holds = append(d.holds, "absent")
	}
	if len(proofs) == 0 && h.ack != nil {
		d.holds = append(d.holds, "ack-only")
	}
	if h.ack != nil && recovery.Classify(*h.ack, recovery.Observations{Proof: h.ack}) != recovery.Matching {
		d.gaps = append(d.gaps, "missing.ack")
	}
	observation := recovery.Observations{Accepted: h.ack, Interrupted: interrupted}
	// Include even an isolated acknowledgement in the comparison.
	state := recovery.Classify(want, observation)
	if state == recovery.Conflicting {
		d.conflicts = append(d.conflicts, "changed.ack")
	}
	incomplete := false
	for i := range proofs {
		observation.Proof = &proofs[i]
		state = recovery.Classify(want, observation)
		incomplete = incomplete || state == recovery.Inconclusive
		// Check the reply against each proof even if another field has
		// already conflicted. This comparison can only add a refusal.
		if h.ack != nil && recovery.Classify(*h.ack, recovery.Observations{Proof: &proofs[i]}) == recovery.Conflicting {
			d.conflicts = append(d.conflicts, "changed.binding")
		}
	}
	if len(d.conflicts) > 0 {
		return recovery.Conflicting
	}
	if len(d.gaps) > 0 || interrupted || incomplete {
		return recovery.Inconclusive
	}
	return state
}

func (r report) answer(recommendation, next, proposal string) report {
	r.recommendation, r.next, r.proposal = recommendation, next, proposal
	return r
}

// Compare the full result on every repeat, including secondary reasons.
// Native observations are values, so the snapshot contains no shared data.
func checkReads[T comparable](t *testing.T, read func(...T) report, observations ...T) report {
	t.Helper()
	before := slices.Clone(observations)
	got := read(observations...)
	if !slices.Equal(before, observations) || got != read(observations...) || !slices.Equal(before, observations) {
		t.Fatal("assessment changed inputs or result")
	}
	if got.next == "" || got.references == "" || got.prohibited == "" || got.authority == "" {
		t.Fatalf("incomplete readback: %+v", got)
	}
	if got.proposal != "" && (got.state != recovery.Matching || got.authority != "current") {
		t.Fatalf("unqualified proposal: %+v", got)
	}
	return got
}

func checkDecision(t *testing.T, got report, state recovery.EvidenceState, recommendation, next, reasons string) {
	t.Helper()
	if got.state != state || got.recommendation != recommendation || got.next != next || got.reasons != reasons || got.proposal != "" || got.authority != "held" {
		t.Fatalf("got %+v, want state %v, %s, %s, reasons %q and no proposal", got, state, recommendation, next, reasons)
	}
}

// Both owners specified the same distinctions for missing observations.
// Keep their concrete proof records and expected reads separate.
type historyChecks[T comparable] struct {
	read                                           func(history, ...T) report
	original, changed, partial                     T
	ack                                            recovery.Binding
	success                                        report
	repeat, absence, review, attribution, conflict string
}

func (c historyChecks[T]) run(t *testing.T) {
	t.Helper()
	read := func(h history, obs ...T) report {
		t.Helper()
		return checkReads(t, func(batch ...T) report { return c.read(h, batch...) }, obs...)
	}
	for _, tc := range []struct {
		name string
		h    history
	}{
		{"A01 acknowledged", history{ack: &c.ack}},
		{"A02 lost acknowledgement", history{}},
		{"A17 repeat", history{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := c.ack
			if got := read(tc.h, c.original); got != c.success || c.ack != before {
				t.Fatalf("got %+v, want %+v and unchanged acknowledgement", got, c.success)
			}
		})
	}
	t.Run("A06 completed negative", func(t *testing.T) {
		checkDecision(t, read(history{negative: true}), recovery.Missing, "recover-evidence", c.absence, "absent")
		checkDecision(t, read(history{negative: true, previouslyVerified: true}), recovery.Conflicting, "reconcile-conflict", c.conflict, "absent,changed.existence")
		checkDecision(t, read(history{negative: true, unsent: true}), recovery.Missing, "recover-evidence", c.absence, "absent")
		checkDecision(t, read(history{negative: true, unsent: true, writersExcluded: true}), recovery.Missing, "review-before-execution", c.review, "absent")
		checkDecision(t, read(history{negative: true, ack: &c.ack}), recovery.Inconclusive, "repeat-observation", c.repeat, "absent,ack-only")
	})
	t.Run("A07 interrupted", func(t *testing.T) {
		checkDecision(t, read(history{}), recovery.Inconclusive, "repeat-observation", c.repeat, "interrupted")
		checkDecision(t, read(history{interrupted: true}, c.original), recovery.Inconclusive, "repeat-observation", c.repeat, "interrupted")
		checkDecision(t, read(history{interrupted: true}, c.partial), recovery.Inconclusive, "recover-evidence", c.attribution, "interrupted,missing.attempt")
	})
	t.Run("A05 incomplete acknowledgement", func(t *testing.T) {
		ack := c.ack
		ack.Attempt = ""
		checkDecision(t, read(history{ack: &ack}, c.original), recovery.Inconclusive, "recover-evidence", c.attribution, "missing.ack")
	})
	t.Run("A08 acknowledgement conflict and gap", func(t *testing.T) {
		ack := c.ack
		ack.Writer = "writer-b"
		checkDecision(t, read(history{ack: &ack}, c.partial), recovery.Conflicting, "reconcile-conflict", c.conflict, "changed.ack,changed.binding,missing.attempt")
	})
	t.Run("A09 duplicate", func(t *testing.T) {
		if got := read(history{}, c.original, c.original); got != c.success {
			t.Fatalf("duplicate: %+v", got)
		}
	})
	t.Run("A10 reordered", func(t *testing.T) {
		first := read(history{}, c.changed, c.partial, c.original)
		checkDecision(t, first, recovery.Conflicting, "reconcile-conflict", c.conflict, "changed.attempt,missing.attempt")
		if got := read(history{}, c.original, c.partial, c.changed, c.changed); got != first {
			t.Fatalf("reordered: %+v", got)
		}
	})
	t.Run("A15 restored", func(t *testing.T) {
		if got := read(history{}, c.partial); got.state != recovery.Inconclusive || got.proposal != "" {
			t.Fatal(got)
		}
		if got := read(history{}, c.original); got != c.success {
			t.Fatal(got)
		}
	})
	t.Run("A16 reconstruction", func(t *testing.T) {
		checkDecision(t, read(history{reconstructed: true}, c.original), recovery.Inconclusive, "recover-evidence", c.attribution, "missing.provenance")
		want := c.success
		want.references += "/reconstructed"
		if got := read(history{reconstructed: true, provenanceVerified: true}, c.original); got != want {
			t.Fatal(got)
		}
	})
}
