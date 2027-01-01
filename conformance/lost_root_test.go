package conformance_test

import (
	"strings"
	"testing"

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

func rootControl() (rootIdentity, rootObservation) {
	approved := rootIdentity{"cluster-a", "project-a", "guard-a", "release-a", "preview-a", "checkout", "spec-a", "creator-a", "root-a", "request-a", "attempt-a", "send-a"}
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

func readRoot(want rootIdentity, h history, observations ...rootObservation) report {
	var d differences
	// A negative read still needs a complete, independently retained binding.
	d.rootDifferences(want, rootObservation{rootIdentity: want, ownerUID: want.creator})
	if h.ack != nil && strings.TrimSpace(want.creator) == "" {
		d.witness("owner", h.ack.Writer)
	}
	var proofs []recovery.Binding
	for _, o := range observations {
		d.rootDifferences(want, o)
		proofs = append(proofs, o.binding())
		d.require(o.currentApproval, "stale.approval")
		d.require(o.continuousGuard, "guard.gap")
		d.require(o.cleanMetadata, "metadata")
		d.require(o.inventoryRead, "inventory")
		d.require(o.children == 0, "children")
		d.require(o.namespaces == 0, "namespaces")
		d.require(!o.syncRequested, "sync")
	}
	state := d.evidence(want.binding(), h, proofs)
	r := report{request: want.request, attempt: want.attempt, effect: want.uid, state: state, reasons: d.reasons(),
		authority: "held", references: "PRoot-v1", prohibited: "create,adopt,replace,sync,grant,reserve,child,namespace,progress"}
	if h.reconstructed {
		r.references += "/reconstructed"
	}
	switch {
	case state == recovery.Conflicting:
		return r.answer("reconcile-conflict", "compare identity", "")
	case len(d.gaps) > 0:
		return r.answer("recover-evidence", "read attribution", "")
	case state == recovery.Inconclusive:
		return r.answer("repeat-observation", "repeat observer read", "")
	case state == recovery.Missing:
		if h.unsent && h.writersExcluded {
			return r.answer("review-before-execution", "review original session", "")
		}
		return r.answer("recover-evidence", "read root history", "")
	case len(d.holds) > 0:
		return r.answer("reestablish-authority", "review hold", "")
	default:
		r.authority = "current"
		return r.answer("recover-original-result", "recheck approval, guard, inventory and sync", "recover "+want.uid+", submission none, sync held")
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
		repeat: "repeat observer read", absence: "read root history", review: "review original session", attribution: "read attribution", conflict: "compare identity",
	}
	checks.run(t)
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
