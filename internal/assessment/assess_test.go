package assessment_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/effects"
	"github.com/stanimirivanov/deployment-primitives/internal/assessment"
	"github.com/stanimirivanov/deployment-primitives/recovery"
)

func control() assessment.Input {
	return assessment.Input{
		Original:     recovery.Binding{RequestDigest: "request-a", Target: "target-a", Writer: "writer-a", UID: "effect-a", Attempt: "attempt-a"},
		Observations: []assessment.Observation{{Verified: true, Binding: recovery.Binding{RequestDigest: "request-a", Target: "target-a", Writer: "writer-a", UID: "effect-a", Attempt: "attempt-a"}}},
		Mode:         assessment.Completion, Current: true, ReviewedVersion: "rv-7",
		Progress: &assessment.Progress{RequestDigest: "request-a", Version: "rv-7", Pending: true},
	}
}

func TestLostReplyCompletion(t *testing.T) {
	in := control()
	got := assessment.Assess(in)
	if got.Original != in.Original || got.State != recovery.Matching || got.Recommendation != "propose-completion" || got.Version != "rv-7" || got.Next != (effects.Effect{Kind: effects.Read, Scope: "progress"}) || len(got.Reasons) != 0 {
		t.Fatalf("unrecorded completion: %+v", got)
	}
	in.Progress = nil
	got = assessment.Assess(in)
	if got.State != recovery.Matching || got.Recommendation != "recover-evidence" || got.Version != "" || got.Next.Scope != "progress" {
		t.Fatalf("missing progress: %+v", got)
	}
}

func TestProgressAndAuthority(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		change                       func(*assessment.Input)
		state                        recovery.EvidenceState
		recommendation, read, reason string
	}{
		{"unknown mode", func(in *assessment.Input) { in.Mode = 0 }, recovery.Matching, "hold", "intent", "unknown.mode"},
		{"unknown authority", func(in *assessment.Input) { in.Current = false }, recovery.Matching, "reestablish-authority", "authority", "missing.authority"},
		{"no progress", func(in *assessment.Input) { in.Progress = nil }, recovery.Matching, "recover-evidence", "progress", "missing.progress"},
		{"foreign", func(in *assessment.Input) { in.Progress.RequestDigest = "request-b" }, recovery.Conflicting, "reconcile-conflict", "identity", "changed.request"},
		{"anonymous", func(in *assessment.Input) { in.Progress.RequestDigest = "" }, recovery.Matching, "recover-evidence", "progress", "missing.progress-request"},
		{"no version", func(in *assessment.Input) { in.Progress.Version = " " }, recovery.Matching, "recover-evidence", "progress", "missing.version"},
		{"blank versions", func(in *assessment.Input) { in.ReviewedVersion = " "; in.Progress.Version = " " }, recovery.Matching, "recover-evidence", "progress", "missing.version"},
		{"drift", func(in *assessment.Input) { in.Progress.Version = "rv-8" }, recovery.Matching, "recover-evidence", "progress", "stale.version"},
		{"terminal", func(in *assessment.Input) { in.Progress.Terminal = true }, recovery.Matching, "hold", "progress", "terminal"},
		{"wrong phase", func(in *assessment.Input) { in.Progress.Pending = false }, recovery.Matching, "hold", "progress", "not-pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := control()
			tc.change(&in)
			got := assessment.Assess(in)
			if got.State != tc.state || got.Recommendation != tc.recommendation || got.Next.Kind != effects.Read || got.Next.Scope != tc.read || got.Version != "" || len(got.Reasons) != 1 || got.Reasons[0] != tc.reason {
				t.Fatalf("got %+v", got)
			}
		})
	}
	in := control()
	in.Mode = assessment.ResultOnly
	in.Progress = nil
	in.ReviewedVersion = ""
	if got := assessment.Assess(in); got.Recommendation != "recover-original-result" || got.Next.Scope != "authority" || got.Version != "" {
		t.Fatal(got)
	}
}

func TestPositiveEvidenceRequiresAttribution(t *testing.T) {
	in := control()
	in.Absent, in.NoDispatch = true, true
	row := &in.Observations[0]
	row.Verified = false
	check := func(state recovery.EvidenceState, reasons ...string) {
		t.Helper()
		got := assessment.Assess(in)
		if got.State != state || got.Version != "" || !slices.Equal(got.Reasons, reasons) {
			t.Fatalf("got %+v, want state %d reasons %v", got, state, reasons)
		}
	}
	check(recovery.Inconclusive, "absent", "partial.observation")
	row.Target = "target-b"
	check(recovery.Conflicting, "absent", "changed.target", "partial.observation")
	row.Verified = true
	check(recovery.Conflicting, "absent", "changed.target")
	row.Target = ""
	check(recovery.Inconclusive, "absent", "missing.target")
	row.Target = "target-a"
	check(recovery.Conflicting, "absent", "changed.dispatch", "changed.existence")
	in.Absent, in.NoDispatch = false, false
	if got := assessment.Assess(in); got.Recommendation != "propose-completion" || got.Version != "rv-7" {
		t.Fatalf("restored: %+v", got)
	}
}

func TestObservationOrder(t *testing.T) {
	in := control()
	a, b := in.Observations[0], in.Observations[0]
	in.Original.Target = ""
	b.Target = "target-b"
	b.Writer = ""
	in.Progress.Version = ""
	for _, proofs := range [][]assessment.Observation{{a, b}, {b, a}, {b, b, a, a}} {
		in.Observations = proofs
		before := slices.Clone(proofs)
		progress := *in.Progress
		got := assessment.Assess(in)
		if got.State != recovery.Conflicting || got.Recommendation != "reconcile-conflict" || got.Version != "" || !slices.Equal(got.Reasons, []string{"changed.target", "missing.target", "missing.version", "missing.writer"}) {
			t.Fatal(got)
		}
		if !reflect.DeepEqual(got, assessment.Assess(in)) || !slices.Equal(before, proofs) || *in.Progress != progress {
			t.Fatal("input mutation or unstable result")
		}
	}
}

func TestForeignProgressCannotBeIgnored(t *testing.T) {
	in := control()
	in.Mode = assessment.ResultOnly
	in.Progress.RequestDigest = "request-b"
	if r := assessment.Assess(in); r.State != recovery.Conflicting || r.Recommendation != "reconcile-conflict" || r.Version != "" {
		t.Fatal(r)
	}
}

func TestInterruptedAndAbsent(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		change               func(*assessment.Input)
		state                recovery.EvidenceState
		recommendation, read string
		reasons              []string
	}{
		{"lost reply", func(in *assessment.Input) {}, recovery.Matching, "propose-completion", "progress", nil},
		{"target", func(in *assessment.Input) { in.Observations[0].Target = "target-b" }, recovery.Conflicting, "reconcile-conflict", "identity", []string{"changed.target"}},
		{"writer", func(in *assessment.Input) { in.Observations[0].Writer = "writer-b" }, recovery.Conflicting, "reconcile-conflict", "identity", []string{"changed.writer"}},
		{"reply only", func(in *assessment.Input) { in.Accepted = &in.Observations[0].Binding; in.Observations = nil }, recovery.Inconclusive, "repeat-observation", "observation", []string{"ack-only", "interrupted"}},
		{"interrupted", func(in *assessment.Input) { in.Interrupted = true }, recovery.Inconclusive, "repeat-observation", "observation", []string{"interrupted"}},
		{"gap outranks interruption", func(in *assessment.Input) { in.Interrupted = true; in.Original.Attempt = "" }, recovery.Inconclusive, "recover-evidence", "attribution", []string{"interrupted", "missing.attempt"}},
		{"negative", func(in *assessment.Input) { in.Observations = nil; in.Absent = true }, recovery.Missing, "recover-evidence", "history", []string{"absent"}},
		{"disappeared", func(in *assessment.Input) { in.Observations = nil; in.Absent = true; in.PreviouslyVerified = true }, recovery.Conflicting, "reconcile-conflict", "identity", []string{"absent", "changed.existence"}},
		{"no dispatch only", func(in *assessment.Input) { in.Observations = nil; in.Absent = true; in.NoDispatch = true }, recovery.Missing, "recover-evidence", "history", []string{"absent"}},
		{"excluded", func(in *assessment.Input) {
			in.Observations = nil
			in.Absent = true
			in.NoDispatch = true
			in.WritersExcluded = true
		}, recovery.Missing, "review-before-execution", "dispatch", []string{"absent"}},
		{"contradictory dispatch", func(in *assessment.Input) { in.NoDispatch = true }, recovery.Conflicting, "reconcile-conflict", "identity", []string{"changed.dispatch"}},
		{"native gap", func(in *assessment.Input) { in.AttributionGap = true }, recovery.Inconclusive, "recover-evidence", "attribution", []string{"missing.attribution"}},
		{"native conflict and missing progress", func(in *assessment.Input) { in.Conflict = true; in.Progress = nil }, recovery.Conflicting, "reconcile-conflict", "identity", []string{"missing.progress", "native.conflict"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := control()
			tc.change(&in)
			got := assessment.Assess(in)
			if got.State != tc.state || got.Recommendation != tc.recommendation || got.Next.Kind != effects.Read || got.Next.Scope != tc.read || !slices.Equal(got.Reasons, tc.reasons) || got.Original != in.Original || got.Current != in.Current || (got.Version != "" && tc.recommendation != "propose-completion") {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestPreserveContradictionsAcrossInterruptions(t *testing.T) {
	in := control()
	// A completed negative is independently supplied. A separate interrupted
	// observation cannot erase its contradiction with the verified effect.
	in.Absent = true
	in.Interrupted = true
	in.Current = false
	in.Progress.Incomplete = true
	in.Progress.Version = "rv-8"
	got := assessment.Assess(in)
	reasons := []string{"absent", "changed.existence", "incomplete.progress", "interrupted", "missing.authority", "stale.version"}
	if got.State != recovery.Conflicting || got.Recommendation != "reconcile-conflict" || !slices.Equal(got.Reasons, reasons) || got.Version != "" {
		t.Fatal(got)
	}
}

func TestReplyAndRestoration(t *testing.T) {
	in := control()
	good := assessment.Assess(in)
	ack := in.Observations[0].Binding
	in.Accepted = &ack
	if !reflect.DeepEqual(good, assessment.Assess(in)) {
		t.Fatal("lost reply changed independently verified result")
	}
	ack.Writer = "writer-b"
	ack.UID = ""
	before := ack
	got := assessment.Assess(in)
	if got.State != recovery.Conflicting || !slices.Equal(got.Reasons, []string{"changed.ack", "changed.binding", "changed.writer", "missing.ack", "missing.uid"}) || got.Version != "" {
		t.Fatal(got)
	}
	got.Reasons[0] = "mutated"
	if before != ack || assessment.Assess(in).Reasons[0] != "changed.ack" {
		t.Fatal("shared input or output storage")
	}
	ack = in.Observations[0].Binding
	if !reflect.DeepEqual(good, assessment.Assess(in)) {
		t.Fatal("restoration failed")
	}
}

func TestFailClosed(t *testing.T) {
	for _, in := range []assessment.Input{{}, {Mode: assessment.Completion}, {Mode: assessment.ResultOnly}} {
		got := assessment.Assess(in)
		if got.State != recovery.Inconclusive || got.Next.Kind != effects.Read || got.Recommendation != "recover-evidence" || got.Version != "" {
			t.Fatal(got)
		}
	}
	in := control()
	in.Progress.Terminal = true
	in.Observations = nil
	in.Absent, in.NoDispatch, in.WritersExcluded = true, true, true
	if got := assessment.Assess(in); got.Recommendation != "hold" || got.Version != "" {
		t.Fatal(got)
	}
	in = control()
	in.Progress.Incomplete = true
	if got := assessment.Assess(in); got.Recommendation != "recover-evidence" || got.Version != "" || got.State != recovery.Matching {
		t.Fatal(got)
	}
}
