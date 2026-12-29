package conformance_test

import "testing"

// Synthetic projections of the approved preview, independent UID witness
// and observer readback. The observer never supplies its own expected UID.
type rootIdentity struct {
	cluster, project, guard, descriptor, diff, name, spec, creator, uid string
}
type rootObservation struct {
	rootIdentity
	ownerUID                                                       string
	currentApproval, continuousGuard, cleanMetadata, inventoryRead bool
	children, namespaces                                           int
	syncRequested                                                  bool
}

func TestLostReplyPerfeng(t *testing.T) {
	approved := rootIdentity{"cluster-a", "project-a", "guard-a", "release-a", "preview-a", "checkout", "spec-a", "creator-a", "root-a"}
	original := rootObservation{
		rootIdentity: rootIdentity{"cluster-a", "project-a", "guard-a", "release-a", "preview-a", "checkout", "spec-a", "creator-a", "root-a"},
		ownerUID:     "creator-a", currentApproval: true, continuousGuard: true, cleanMetadata: true, inventoryRead: true,
	}
	for _, tc := range []struct {
		name   string
		change func(*rootObservation)
		want   string
	}{
		{"original", func(o *rootObservation) {}, "recover root-a, submission none, sync held"},
		{"replacement", func(o *rootObservation) { o.uid = "root-b" }, "compare identity"},
		{"target", func(o *rootObservation) { o.cluster = "cluster-b" }, "compare identity"},
		{"project", func(o *rootObservation) { o.project = "project-b" }, "compare identity"},
		{"writer", func(o *rootObservation) { o.creator = "creator-b" }, "compare identity"},
		{"foreign owner", func(o *rootObservation) { o.ownerUID = "creator-b" }, "compare identity"},
		{"same name and spec", func(o *rootObservation) { o.ownerUID = "" }, "read attribution"},
		{"missing UID", func(o *rootObservation) { o.uid = "" }, "read attribution"},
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
			if got := readRoot(approved, &observed); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := readRoot(approved, nil); got != "repeat observer read" {
		t.Fatal(got)
	}
	approved.uid = ""
	if got := readRoot(approved, &original); got != "read attribution" {
		t.Fatal(got)
	}
}

func readRoot(want rootIdentity, o *rootObservation) string {
	if o == nil {
		return "repeat observer read"
	}
	if want.uid == "" || o.uid == "" || o.ownerUID == "" {
		return "read attribution"
	}
	if o.rootIdentity != want || o.ownerUID != want.creator {
		return "compare identity"
	}
	if !o.currentApproval || !o.continuousGuard || !o.cleanMetadata || !o.inventoryRead || o.children != 0 || o.namespaces != 0 || o.syncRequested {
		return "review hold"
	}
	return "recover " + o.uid + ", submission none, sync held"
}
