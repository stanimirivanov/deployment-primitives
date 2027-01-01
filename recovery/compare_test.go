package recovery_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/recovery"
)

func ExampleCompareEvidence() {
	// Protected original and independently verified readback, respectively.
	original := recovery.Binding{RequestDigest: "request-a", Target: "cluster-a", Writer: "creator-a", UID: "root-a", Attempt: "attempt-a"}
	observed := recovery.Binding{RequestDigest: "request-a", Target: "cluster-a", Writer: "creator-a", UID: "root-a", Attempt: "attempt-a"}
	proof, err := recovery.NewEvidence(recovery.VerifiedObservation, "observer", observed)
	if err != nil {
		return
	} // Hold on malformed evidence.
	result := recovery.CompareEvidence(original, proof)
	if result.State == recovery.Matching && result.Next == recovery.ReadAuthority && len(result.Reasons) == 0 {
		fmt.Println("check current authority", result.References)
	}
	// Output: check current authority [observer]
}

func ExampleCompareEvidence_absence() {
	b := recovery.Binding{RequestDigest: "request-a", Target: "db-a", Writer: "writer-a", UID: "migration-a", Attempt: "attempt-a"}
	fmt.Println(recovery.CompareEvidence(b).Next)
	negative, err := recovery.NewEvidence(recovery.ConfirmedAbsence, "ledger", recovery.Binding{})
	if err != nil {
		return
	}
	fmt.Println(recovery.CompareEvidence(b, negative).Next)
	// Output:
	// observation
	// history
}

func TestCheckedEvidence(t *testing.T) {
	b := recovery.Binding{RequestDigest: "a", Target: "b", Writer: "c", UID: "d", Attempt: "e"}
	for _, kind := range []recovery.EvidenceKind{0, 255, recovery.ConfirmedAbsence, recovery.InterruptedRead, recovery.PriorEffect, recovery.PriorDispatch, recovery.NoDispatch} {
		if e, err := recovery.NewEvidence(kind, "read", b); err == nil || e != (recovery.Evidence{}) {
			t.Fatal(kind, e, err)
		}
	}
	if _, err := recovery.NewEvidence(recovery.VerifiedObservation, " \t", b); err == nil {
		t.Fatal("blank reference")
	}
	if recovery.Classify(b, recovery.Observations{}) != recovery.Missing {
		t.Fatal("changed legacy behavior")
	}
}

func TestCompareEvidence(t *testing.T) {
	b := recovery.Binding{RequestDigest: "request-a", Target: "db-a", Writer: "writer-a", UID: "migration-a", Attempt: "attempt-a"}
	unknown := b
	unknown.UID = ""
	foreign := b
	foreign.UID = "other"
	record := func(k recovery.EvidenceKind, id string, binding recovery.Binding) recovery.Evidence {
		t.Helper()
		e, err := recovery.NewEvidence(k, id, binding)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	proof := record(recovery.VerifiedObservation, "p", b)
	other := record(recovery.VerifiedObservation, "q", foreign)
	partial := record(recovery.PartialObservation, "x", b)
	reply := record(recovery.Acknowledgement, "r", b)
	different := record(recovery.Acknowledgement, "d", foreign)
	incomplete := record(recovery.Acknowledgement, "i", unknown)
	none := recovery.Binding{}
	absent := record(recovery.ConfirmedAbsence, "a", none)
	prior := record(recovery.PriorEffect, "h", none)
	stop := record(recovery.InterruptedRead, "s", none)
	sent := record(recovery.PriorDispatch, "t", none)
	unsent := record(recovery.NoDispatch, "u", none)
	collision := record(recovery.Acknowledgement, "p", b)
	type rows = []recovery.Evidence
	type why = []recovery.Reason
	for _, tt := range []struct {
		name     string
		original recovery.Binding
		facts    rows
		state    recovery.EvidenceState
		next     recovery.ReadKind
		reasons  why
		refs     []string
	}{
		{"empty", b, nil, recovery.Inconclusive, recovery.ReadObservation, why{"interrupted"}, nil},
		{"zero", none, nil, recovery.Inconclusive, recovery.ReadAttribution, why{"interrupted", "missing.attempt", "missing.request", "missing.target", "missing.uid", "missing.writer"}, nil},
		{"verified", b, rows{proof}, recovery.Matching, recovery.ReadAuthority, nil, []string{"p"}},
		{"reply and proof", b, rows{reply, proof}, recovery.Matching, recovery.ReadAuthority, nil, []string{"p", "r"}},
		{"no read", b, rows{reply}, recovery.Inconclusive, recovery.ReadObservation, why{"ack-only", "interrupted"}, []string{"r"}},
		{"absence", b, rows{absent}, recovery.Missing, recovery.ReadHistory, why{"absent"}, []string{"a"}},
		{"absence after reply", b, rows{absent, reply}, recovery.Inconclusive, recovery.ReadObservation, why{"absent", "ack-only"}, []string{"a", "r"}},
		{"disappeared", b, rows{absent, prior}, recovery.Conflicting, recovery.ReadIdentity, why{"absent", "changed.existence"}, []string{"a", "h"}},
		{"interrupted", b, rows{proof, stop}, recovery.Inconclusive, recovery.ReadObservation, why{"interrupted"}, []string{"p", "s"}},
		{"partial", b, rows{partial, unsent, absent}, recovery.Inconclusive, recovery.ReadAttribution, why{"absent", "partial.observation"}, []string{"a", "u", "x"}},
		{"unknown original", unknown, rows{proof, other}, recovery.Conflicting, recovery.ReadIdentity, why{"changed.uid", "missing.uid"}, []string{"p", "q"}},
		{"multiple replies", unknown, rows{reply, different, proof}, recovery.Conflicting, recovery.ReadIdentity, why{"changed.ack", "changed.binding", "changed.uid", "missing.uid"}, []string{"d", "p", "r"}},
		{"unknown UID", unknown, rows{absent, unsent}, recovery.Inconclusive, recovery.ReadAttribution, why{"absent", "missing.uid"}, []string{"a", "u"}},
		{"matching reply unsent", b, rows{reply, unsent}, recovery.Conflicting, recovery.ReadIdentity, why{"ack-only", "changed.dispatch", "interrupted"}, []string{"r", "u"}},
		{"foreign reply unsent", b, rows{different, unsent}, recovery.Conflicting, recovery.ReadIdentity, why{"ack-only", "changed.ack", "changed.uid", "interrupted"}, []string{"d", "u"}},
		{"partial reply unsent", b, rows{incomplete, unsent}, recovery.Inconclusive, recovery.ReadAttribution, why{"ack-only", "interrupted", "missing.ack", "missing.uid"}, []string{"i", "u"}},
		{"dispatch", b, rows{sent, unsent}, recovery.Conflicting, recovery.ReadIdentity, why{"changed.dispatch", "interrupted"}, []string{"t", "u"}},
		{"same reference", b, rows{collision, proof}, recovery.Inconclusive, recovery.ReadAttribution, why{"invalid.evidence"}, []string{"p"}},
		{"invalid", b, rows{{}, proof}, recovery.Inconclusive, recovery.ReadAttribution, why{"invalid.evidence"}, []string{"p"}},
		{"contradiction and invalid", b, rows{{}, other}, recovery.Conflicting, recovery.ReadIdentity, why{"changed.uid", "invalid.evidence"}, []string{"q"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := recovery.Comparison{Original: tt.original, State: tt.state, Next: tt.next, Reasons: tt.reasons, References: tt.refs}
			reversed := slices.Clone(tt.facts)
			slices.Reverse(reversed)
			for _, input := range []rows{tt.facts, reversed, slices.Concat(reversed, tt.facts), tt.facts} {
				before := slices.Clone(input)
				got := recovery.CompareEvidence(tt.original, input...)
				if !reflect.DeepEqual(got, want) || !slices.Equal(before, input) {
					t.Fatalf("got %+v, want %+v, input %v", got, want, input)
				}
				clear(got.Reasons)
				clear(got.References)
			}
		})
	}
}
