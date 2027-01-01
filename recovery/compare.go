package recovery

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/stanimirivanov/deployment-primitives/identity"
)

// EvidenceKind identifies the role of one independently sourced fact.
// Zero and unrecognized values are invalid.
type EvidenceKind uint8

const (
	Acknowledgement     EvidenceKind = iota + 1 // A reply, never independent effect proof.
	PartialObservation                          // Use known fields only to find contradictions.
	VerifiedObservation                         // The caller independently checked this effect.
	ConfirmedAbsence                            // A completed authoritative negative read.
	InterruptedRead                             // A required observation did not complete.
	PriorEffect                                 // Independent historical verification of this effect.
	PriorDispatch                               // Positive evidence of an earlier send.
	NoDispatch                                  // Positive proof that no send took place.
)

// Evidence is an immutable fact about one original effect. Construct it
// with NewEvidence. Its zero value prevents a match.
type Evidence struct {
	kind    EvidenceKind
	ref     string
	binding Binding
}

// NewEvidence checks the role and shape of an observation. Supply a
// nonblank, nonsecret reference unique to this fact within the assessment.
// For history and read status, supply an empty Binding. For replies and
// observations, leave unknown fields empty so known conflicts survive.
//
// The caller must validate provenance, identifiers and attribution before
// constructing facts. This function cannot establish independence.
func NewEvidence(kind EvidenceKind, ref string, b Binding) (Evidence, error) {
	valid := false
	switch kind {
	case Acknowledgement, PartialObservation, VerifiedObservation:
		valid = true
	case ConfirmedAbsence, InterruptedRead, PriorEffect, PriorDispatch, NoDispatch:
		valid = b == (Binding{})
	}
	if !valid || strings.TrimSpace(ref) == "" {
		return Evidence{}, errors.New("invalid recovery evidence")
	}
	return Evidence{kind, ref, b}, nil
}

// Reason is a stable diagnostic identifier. See docs/recovery/v1/interface.md
// for the vocabulary. Withhold proposals on unfamiliar results.
type Reason string

// ReadKind describes the next question. It does not authorize an action.
type ReadKind string

const (
	ReadIdentity    ReadKind = "identity"    // Reconcile conflicting records.
	ReadAttribution ReadKind = "attribution" // Recover missing identifiers or provenance.
	ReadObservation ReadKind = "observation" // Repeat the independent read.
	ReadHistory     ReadKind = "history"     // Investigate confirmed absence.
	ReadAuthority   ReadKind = "authority"   // Check current product-specific preconditions.
)

// Comparison retains the original binding without filling unknown fields.
// Reasons and References are sorted, unique and owned by the caller.
type Comparison struct {
	Original   Binding
	State      EvidenceState
	Reasons    []Reason
	Next       ReadKind
	References []string
}

// CompareEvidence compares bounded, independently checked facts for one
// effect. It performs no I/O, retains no input and can be called concurrently
// with immutable inputs. Empty observations are inconclusive. Only an explicit
// negative read supports Missing. Repeats and order have no significance.
// Different facts under one reference or the zero Evidence prevent a match.
// Products retain native validation, authority, progress and execution.
func CompareEvidence(original Binding, records ...Evidence) Comparison {
	c := comparison{fields: make(map[string]witnesses), reasons: make(map[Reason]bool)}
	expected := original.fields()
	c.observe(0, expected)
	refs := make(map[string]Evidence)
	for _, e := range records {
		if e.kind == 0 {
			c.missing("invalid.evidence")
			continue
		}
		if prev, ok := refs[e.ref]; ok && prev != e {
			c.missing("invalid.evidence")
		}
		refs[e.ref] = e
		switch e.kind {
		case Acknowledgement:
			c.reply = true
			fields := e.binding.fields()
			c.observe(e.kind, fields)
			if identity.Match(expected, fields) == identity.Same {
				c.accepted = true
			}
		case PartialObservation, VerifiedObservation:
			c.rows = true
			c.observe(e.kind, e.binding.fields())
			if e.kind == PartialObservation {
				c.missing("partial.observation")
			} else if Classify(original, Observations{Proof: &e.binding}) == Matching {
				c.verified = true
			}
		case ConfirmedAbsence:
			c.absent = true
			c.reasons["absent"] = true
		case InterruptedRead:
			c.interrupted = true
		case PriorEffect:
			c.prior = true
		case PriorDispatch:
			c.sent = true
		case NoDispatch:
			c.unsent = true
		}
	}
	state, next := c.resolve()
	return Comparison{Original: original, State: state, Next: next,
		Reasons: slices.Sorted(maps.Keys(c.reasons)), References: slices.Sorted(maps.Keys(refs))}
}

type comparison struct {
	fields                                   map[string]witnesses
	reasons                                  map[Reason]bool
	conflict, gap                            bool
	reply, accepted, rows, verified          bool
	absent, interrupted, prior, sent, unsent bool
}

func (c *comparison) missing(reason Reason) {
	c.gap = true
	c.reasons[reason] = true
}
func (c *comparison) changed(reason Reason) {
	c.conflict = true
	c.reasons[reason] = true
}

// Remember disagreement as well as a witness. A reply received after two
// different rows must disagree with at least one, in either input order.
type witnesses struct {
	original, reply, row      string
	repliesDiffer, rowsDiffer bool
}

func (c *comparison) observe(kind EvidenceKind, fields map[string]string) {
	for key, value := range fields {
		if strings.TrimSpace(value) == "" {
			c.missing(Reason("missing." + key))
			if kind == Acknowledgement {
				c.missing("missing.ack")
			}
			continue
		}
		w := c.fields[key]
		switch kind {
		case 0:
			w.original = value
		case Acknowledgement:
			w.repliesDiffer = w.repliesDiffer || w.reply != "" && w.reply != value
			w.reply = value
		default:
			w.rowsDiffer = w.rowsDiffer || w.row != "" && w.row != value
			w.row = value
		}
		c.fields[key] = w
		ackConflict := w.repliesDiffer || w.original != "" && w.reply != "" && w.reply != w.original
		crossConflict := w.reply != "" && w.row != "" && (w.rowsDiffer || w.repliesDiffer || w.row != w.reply)
		if ackConflict {
			c.changed("changed.ack")
		}
		if crossConflict {
			c.changed("changed.binding")
		}
		if ackConflict || crossConflict || w.rowsDiffer || w.original != "" && w.row != "" && w.row != w.original {
			c.changed(Reason("changed." + key))
		}
	}
}

func (c *comparison) resolve() (EvidenceState, ReadKind) {
	if !c.rows && !c.absent {
		c.interrupted = true
	}
	if c.interrupted {
		c.reasons["interrupted"] = true
	}
	if c.reply && !c.rows {
		c.reasons["ack-only"] = true
	}
	if c.absent && (c.prior || c.verified) {
		c.changed("changed.existence")
	}
	if c.unsent && (c.prior || c.sent || c.verified || c.accepted) {
		c.changed("changed.dispatch")
	}
	switch {
	case c.conflict:
		return Conflicting, ReadIdentity
	case c.gap:
		return Inconclusive, ReadAttribution
	case c.interrupted || c.reply && !c.verified:
		return Inconclusive, ReadObservation
	case c.absent:
		return Missing, ReadHistory
	case c.verified:
		return Matching, ReadAuthority
	default:
		return Inconclusive, ReadObservation
	}
}
