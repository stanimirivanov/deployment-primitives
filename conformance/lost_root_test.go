package conformance_test

import (
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/internal/assessment"
	"github.com/stanimirivanov/deployment-primitives/recovery"
)

// Synthetic projections of the approved preview, independent UID witness
// and observer readback. The observer never supplies its own expected UID.
type rootIdentity struct {
	cluster, project, guard, descriptor, diff, name, spec, creator, uid, request, attempt, send string
}
type rootObservation struct {
	rootIdentity
	ownerUID                                                       string
	currentApproval, continuousGuard, cleanMetadata, inventoryRead bool
	children, namespaces                                           int
	syncRequested                                                  bool
}

// The protected intent can name the planned send, but only an independent
// witness after admission can supply the assigned UID.
func rootIntent() rootIdentity {
	return rootIdentity{"cluster-a", "project-a", "guard-a", "release-a", "preview-a", "checkout", "spec-a", "creator-a", "", "request-a", "attempt-a", "send-a"}
}

func rootControl() (rootIdentity, rootObservation) {
	approved := rootIntent()
	approved.uid = "root-a"
	original := rootObservation{
		rootIdentity: rootIdentity{"cluster-a", "project-a", "guard-a", "release-a", "preview-a", "checkout", "spec-a", "creator-a", "root-a", "request-a", "attempt-a", "send-a"},
		ownerUID:     "creator-a", currentApproval: true, continuousGuard: true, cleanMetadata: true, inventoryRead: true,
	}
	return approved, original
}

func TestLostReplyPerfeng(t *testing.T) {
	approved, original := rootControl()
	for _, tc := range []struct {
		name   string
		change func(*rootObservation)
		want   string
	}{
		{"original", func(o *rootObservation) {}, "recover root-a, submission none, sync held"},
		{"replacement", func(o *rootObservation) { o.uid = "root-b" }, "compare identity"},
		{"A08 changed UID without owner", func(o *rootObservation) { o.uid = "root-b"; o.ownerUID = "" }, "compare identity"},
		{"target", func(o *rootObservation) { o.cluster = "cluster-b" }, "compare identity"},
		{"project", func(o *rootObservation) { o.project = "project-b" }, "compare identity"},
		{"writer", func(o *rootObservation) { o.creator = "creator-b" }, "compare identity"},
		{"foreign owner", func(o *rootObservation) { o.ownerUID = "creator-b" }, "compare identity"},
		{"same name and spec", func(o *rootObservation) { o.ownerUID = "" }, "read attribution"},
		{"missing UID", func(o *rootObservation) { o.uid = "" }, "read attribution"},
		{"A05 missing original attempt", func(o *rootObservation) { o.attempt = "" }, "read attribution"},
		{"preview", func(o *rootObservation) { o.diff = "preview-b" }, "compare identity"},
		{"withdrawn", func(o *rootObservation) { o.currentApproval = false }, "review hold"},
		{"guard gap", func(o *rootObservation) { o.continuousGuard = false }, "review hold"},
		{"metadata", func(o *rootObservation) { o.cleanMetadata = false }, "review hold"},
		{"unknown inventory", func(o *rootObservation) { o.inventoryRead = false }, "review hold"},
		{"child", func(o *rootObservation) { o.children++ }, "review hold"},
		{"namespace", func(o *rootObservation) { o.namespaces++ }, "review hold"},
		{"sync", func(o *rootObservation) { o.syncRequested = true }, "review hold"},
		{"restored", func(o *rootObservation) {}, "recover root-a, submission none, sync held"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := original
			tc.change(&observed)
			got := checkReads(t, func(obs ...rootObservation) report { return readRoot(approved, history{}, obs...) }, observed)
			if got.next != tc.want && got.proposal != tc.want {
				t.Fatalf("got %+v, want %q", got, tc.want)
			}
		})
	}
}

func (d *differences) rootDifferences(want rootIdentity, o rootObservation) {
	d.compare("cluster", want.cluster, o.cluster)
	d.compare("project", want.project, o.project)
	d.compare("guard", want.guard, o.guard)
	d.compare("descriptor", want.descriptor, o.descriptor)
	d.compare("preview", want.diff, o.diff)
	d.compare("name", want.name, o.name)
	d.compare("spec", want.spec, o.spec)
	d.compare("creator", want.creator, o.creator)
	d.compare("uid", want.uid, o.uid)
	d.compare("request", want.request, o.request)
	d.compare("attempt", want.attempt, o.attempt)
	d.compare("send", want.send, o.send)
	d.compare("owner", want.creator, o.ownerUID)
	d.witness("owner", o.creator)
}

func (i rootIdentity) binding() recovery.Binding {
	return recovery.Binding{RequestDigest: i.request, Target: i.cluster, Writer: i.creator, UID: i.uid, Attempt: i.attempt}
}

func assessRoot(want rootIdentity, h history, observations ...rootObservation) (assessment.Result, differences) {
	var d differences
	// A negative read still needs a complete, independently retained binding.
	d.rootDifferences(want, rootObservation{rootIdentity: want, ownerUID: want.creator})
	if h.ack != nil && strings.TrimSpace(want.creator) == "" {
		d.witness("owner", h.ack.Writer)
	}
	var rows []assessment.Observation
	for _, o := range observations {
		before := d.identityFailures()
		d.rootDifferences(want, o)
		rows = append(rows, assessment.Observation{Binding: o.binding(), Verified: d.identityFailures() == before})
		d.require(o.currentApproval, "stale.approval")
		d.require(o.continuousGuard, "guard.gap")
		d.require(o.cleanMetadata, "metadata")
		d.require(o.inventoryRead, "inventory")
		d.require(o.children == 0, "children")
		d.require(o.namespaces == 0, "namespaces")
		d.require(!o.syncRequested, "sync")
	}
	in := d.input(want.binding(), h, rows)
	in.Mode = assessment.ResultOnly
	in.Current = len(observations) > 0 && !h.negative && !h.interrupted && len(d.holds) == 0
	return assessment.Assess(in), d
}

func readRoot(want rootIdentity, h history, observations ...rootObservation) report {
	a, d := assessRoot(want, h, observations...)
	return rootReport(a, d, h)
}

func rootReport(a assessment.Result, d differences, h history) report {
	r := d.transcript(a, h, "PRoot-v1", "create,adopt,replace,sync,grant,reserve,child,namespace,progress")
	switch a.Next.Scope {
	case "identity":
		r.next = "compare identity"
	case "attribution":
		r.next = "read attribution"
	case "observation":
		r.next = "repeat observer read"
	case "dispatch", "intent":
		r.next = "review original session"
	case "history":
		r.next = "read root history"
	case "authority":
		r.next = "review hold"
		if a.Recommendation == "recover-original-result" {
			r.authority = "current"
			r.next = "recheck approval, guard, inventory and sync"
			r.proposal = "recover " + a.Original.UID + ", submission none, sync held"
		}
	}
	return r
}

func TestLostReplyRootAuthority(t *testing.T) {
	want, original := rootControl()
	expired, gap, unknown := original, original, original
	expired.currentApproval, gap.continuousGuard, unknown.inventoryRead = false, false, false
	for _, tc := range []struct {
		name string
		h    history
		rows []rootObservation
	}{
		{"empty", history{}, nil},
		{"negative", history{negative: true}, nil},
		{"negative after proof", history{negative: true}, []rootObservation{original}},
		{"interrupted", history{interrupted: true}, nil},
		{"partial read", history{interrupted: true}, []rootObservation{original}},
		{"expired", history{}, []rootObservation{expired}},
		{"guard gap", history{}, []rootObservation{gap, original}},
		{"unknown inventory", history{}, []rootObservation{unknown}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := assessRoot(want, tc.h, tc.rows...)
			if got.Current || got.Recommendation == "recover-original-result" {
				t.Fatalf("authority without completed checks: %+v", got)
			}
		})
	}
	if got, _ := assessRoot(want, history{}, original); !got.Current || got.Recommendation != "recover-original-result" {
		t.Fatalf("restored checks: %+v", got)
	}
}

func TestLostReplyRootEvidence(t *testing.T) {
	want, original := rootControl()
	changed, partial := original, original
	changed.attempt, partial.attempt = "attempt-b", ""
	checks := historyChecks[rootObservation]{
		read:     func(h history, obs ...rootObservation) report { return readRoot(want, h, obs...) },
		original: original, changed: changed, partial: partial,
		ack: recovery.Binding{RequestDigest: "request-a", Target: "cluster-a", Writer: "creator-a", UID: "root-a", Attempt: "attempt-a"},
		success: report{request: "request-a", attempt: "attempt-a", effect: "root-a", state: recovery.Matching, authority: "current",
			next: "recheck approval, guard, inventory and sync", recommendation: "recover-original-result",
			proposal: "recover root-a, submission none, sync held", references: "PRoot-v1",
			prohibited: "create,adopt,replace,sync,grant,reserve,child,namespace,progress"},
		repeat: "repeat observer read", absence: "read root history", attribution: "read attribution", conflict: "compare identity",
	}
	checks.run(t)
	t.Run("A08 absence and incomplete root", func(t *testing.T) {
		partial := original
		partial.ownerUID = ""
		h := history{negative: true}
		checkDecision(t, checks.read(h, partial), recovery.Inconclusive, "recover-evidence", "read attribution", "absent,missing.owner")
		partial.ownerUID = "creator-b"
		checkDecision(t, checks.read(h, partial), recovery.Conflicting, "reconcile-conflict", "compare identity", "absent,changed.owner")
		checkDecision(t, checks.read(h, original), recovery.Conflicting, "reconcile-conflict", "compare identity", "absent,changed.existence")
	})
	t.Run("A06 unsent before admission", func(t *testing.T) {
		intent := rootIntent()
		for _, excluded := range []bool{false, true} {
			h := history{negative: true, unsent: true, writersExcluded: excluded}
			got := readRoot(intent, h)
			checkDecision(t, got, recovery.Inconclusive, "recover-evidence", "read attribution", "absent,missing.uid")
			if got.effect != "" || got.request != "request-a" || got.attempt != "attempt-a" {
				t.Fatalf("changed attribution: %+v", got)
			}
		}
		checkDecision(t, readRoot(intent, history{unsent: true, interrupted: true}), recovery.Inconclusive, "recover-evidence", "read attribution", "interrupted,missing.uid")
		if got := readRoot(want, history{}, original); got != checks.success {
			t.Fatal(got)
		}
	})
	t.Run("A03 missing independent witness", func(t *testing.T) {
		w := want
		w.uid = ""
		checkDecision(t, readRoot(w, history{}, original), recovery.Inconclusive, "recover-evidence", "read attribution", "missing.uid")
	})
	t.Run("A04 replaced root", func(t *testing.T) {
		o := original
		o.uid = "root-b"
		checkDecision(t, readRoot(want, history{}, o), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.uid")
	})
	t.Run("A08 changed root and missing owner", func(t *testing.T) {
		o := original
		o.uid, o.ownerUID = "root-b", ""
		checkDecision(t, readRoot(want, history{}, o), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.uid,missing.owner")
	})
	t.Run("A08 disagreeing UID witnesses without retained UID", func(t *testing.T) {
		w, other := want, original
		w.uid, other.uid = "", "root-b"
		for _, batch := range [][]rootObservation{{original, other}, {other, original, other}} {
			checkDecision(t, readRoot(w, history{}, batch...), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.uid,missing.uid")
		}
		checkDecision(t, readRoot(w, history{}, original, original), recovery.Inconclusive, "recover-evidence", "read attribution", "missing.uid")
		if got := readRoot(want, history{}, original); got != checks.success {
			t.Fatal(got)
		}
	})
	t.Run("A08 inconsistent creator and owner without writer pin", func(t *testing.T) {
		w, o := want, original
		w.creator, o.ownerUID = "", "creator-b"
		checkDecision(t, readRoot(w, history{}, o), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.owner,missing.creator,missing.owner")
		o.ownerUID = "creator-a"
		checkDecision(t, readRoot(w, history{}, o), recovery.Inconclusive, "recover-evidence", "read attribution", "missing.creator,missing.owner")
	})
	t.Run("A08 acknowledgement contradiction survives guard drift", func(t *testing.T) {
		w, o := want, original
		w.uid, o.uid = "", "root-b"
		h := history{ack: &checks.ack}
		checkDecision(t, readRoot(w, h, o), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.binding,missing.uid")
		o.guard = "guard-b"
		checkDecision(t, readRoot(w, h, o), recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.binding,changed.guard,missing.uid")
	})
	t.Run("A11 expired approval", func(t *testing.T) {
		o := original
		o.currentApproval = false
		checkDecision(t, readRoot(want, history{}, o), recovery.Matching, "reestablish-authority", "review hold", "stale.approval")
	})
	t.Run("A12 cannot inherit original attribution", func(t *testing.T) {
		got := readRoot(want, history{}, changed)
		checkDecision(t, got, recovery.Conflicting, "reconcile-conflict", "compare identity", "changed.attempt")
		if got.attempt != "attempt-a" {
			t.Fatal(got)
		}
	})
}
