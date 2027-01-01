package assessment

import (
	"slices"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/recovery"
)

func TestRefuseSubstitutedEvidence(t *testing.T) {
	b := recovery.Binding{RequestDigest: "request-a", Target: "target-a", Writer: "writer-a", UID: "uid-a", Attempt: "attempt-a"}
	for _, tc := range []struct {
		name   string
		change func(*Input)
	}{
		{"foreign row", func(in *Input) { in.Observations[0].Attempt = "attempt-b" }},
		{"lost UID", func(in *Input) { in.Observations[0].UID = "" }},
		{"foreign reply", func(in *Input) { in.Accepted.Writer = "writer-b" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ack, read := b, b
			in := Input{Original: b, Accepted: &ack, Observations: []Observation{{Binding: read, Verified: true}}, Mode: ResultOnly, Current: true}
			facts, refs := evidence(in)
			old := recovery.CompareEvidence(b, facts...)
			tc.change(&in)
			if got := assess(in, old, refs); got.Recommendation != "hold" || got.State != recovery.Inconclusive {
				t.Fatal("reused labels after substitution", got)
			}
			ack, in.Observations[0].Binding = b, b
			if got := Assess(in); got.Recommendation != "recover-original-result" {
				t.Fatal("failed restoration", got)
			}
		})
	}
	b.UID = ""
	in := Input{Original: b, Mode: ResultOnly, Absent: true, NoDispatch: true, WritersExcluded: true}
	_, refs := evidence(in)
	missing := recovery.Comparison{Original: b, State: recovery.Missing, Next: recovery.ReadHistory, Reasons: []recovery.Reason{"absent"}, References: refs}
	if got := assess(in, missing, refs); got.Recommendation != "hold" {
		t.Fatal("invented absence without UID", got)
	}
}

func TestRefuseUnexpectedComparison(t *testing.T) {
	b := recovery.Binding{RequestDigest: "request-a", Target: "target-a", Writer: "writer-a", UID: "uid-a", Attempt: "attempt-a"}
	read := recovery.Binding{RequestDigest: "request-a", Target: "target-a", Writer: "writer-a", UID: "uid-a", Attempt: "attempt-a"}
	root := Input{Original: b, Observations: []Observation{{Binding: read, Verified: true}}, Current: true, Mode: ResultOnly}
	migration := root
	migration.Mode = Completion
	migration.ReviewedVersion = "rv-7"
	migration.Progress = &Progress{RequestDigest: "request-a", Version: "rv-7", Pending: true}
	missing := Input{Original: b, Mode: Completion, Absent: true, NoDispatch: true, WritersExcluded: true}
	for _, tc := range []struct {
		name string
		in   Input
		want string
	}{
		{"root", root, "recover-original-result"},
		{"migration", migration, "propose-completion"},
		{"absent", missing, "review-before-execution"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts, refs := evidence(tc.in)
			good := recovery.CompareEvidence(tc.in.Original, facts...)
			for _, fault := range []struct {
				name   string
				change func(*recovery.Comparison)
			}{
				{"unsupported state", func(c *recovery.Comparison) { c.State = 255 }},
				{"unsupported read", func(c *recovery.Comparison) { c.Next = "future" }},
				{"inconsistent read", func(c *recovery.Comparison) { c.Next = recovery.ReadIdentity }},
				{"unsupported reason", func(c *recovery.Comparison) { c.Reasons = []recovery.Reason{"future"} }},
				{"inconsistent reason", func(c *recovery.Comparison) { c.Reasons = []recovery.Reason{"missing.uid"} }},
				{"substitution", func(c *recovery.Comparison) { c.Original.UID = "another" }},
				{"omission", func(c *recovery.Comparison) { c.References = nil }},
				{"wrong reference", func(c *recovery.Comparison) { c.References = []string{"other"} }},
				{"swapped decision", func(c *recovery.Comparison) {
					if c.State == recovery.Missing {
						c.State = recovery.Matching
						c.Next = recovery.ReadAuthority
						c.Reasons = nil
					} else {
						c.State = recovery.Missing
						c.Next = recovery.ReadHistory
						c.Reasons = []recovery.Reason{"absent"}
					}
				}},
			} {
				t.Run(fault.name, func(t *testing.T) {
					bad := good
					fault.change(&bad)
					got := assess(tc.in, bad, refs)
					if got.Recommendation != "hold" || got.Version != "" || got.State != recovery.Inconclusive || got.Original != b || !slices.Contains(got.Reasons, "unknown.comparison") {
						t.Fatalf("unrecognized decision: %+v", got)
					}
					if restored := Assess(tc.in); restored.Recommendation != tc.want {
						t.Fatal("failed restoration", restored)
					}
				})
			}
		})
	}
}
