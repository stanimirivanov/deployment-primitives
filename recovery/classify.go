// Package recovery compares evidence of one original effect without performing I/O.
package recovery

import "github.com/stanimirivanov/deployment-primitives/identity"

// Binding identifies one effect. Callers validate and canonicalize identifiers
// and digest formats independently. Leave unknown fields empty.
type Binding struct {
	RequestDigest, Target, Writer, UID, Attempt string
}

func (b Binding) fields() map[string]string {
	return map[string]string{"request": b.RequestDigest, "target": b.Target, "writer": b.Writer, "uid": b.UID, "attempt": b.Attempt}
}

// Observations separates a possibly lost acknowledgement from independent
// effect proof. Set Interrupted on any gap in the required observation.
type Observations struct {
	Accepted, Proof *Binding
	Interrupted     bool
}

// EvidenceState describes evidence only. No state authorizes another write.
type EvidenceState uint8

const (
	Inconclusive EvidenceState = iota
	Missing
	Conflicting
	Matching
)

// Classify gives known conflicts priority over gaps. Only complete independent
// proof can match, even when the acceptance reply was lost.
func Classify(intent Binding, observations Observations) EvidenceState {
	expected := intent.fields()
	accepted, proof := observations.Accepted, observations.Proof
	if accepted == nil && proof == nil && !observations.Interrupted && identity.Match(expected, expected) == identity.Same {
		return Missing
	}
	incomplete := observations.Interrupted || proof == nil
	for _, record := range []*Binding{accepted, proof} {
		if record == nil {
			continue
		}
		switch identity.Match(expected, record.fields()) {
		case identity.Mismatch:
			return Conflicting
		case identity.Missing:
			incomplete = true
		}
	}
	// The intent may lack a field that both observations supply.
	if accepted != nil && proof != nil && identity.Match(accepted.fields(), proof.fields()) == identity.Mismatch {
		return Conflicting
	}
	if incomplete {
		return Inconclusive
	}
	return Matching
}
