package identity_test

import (
	"fmt"
	"maps"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/identity"
)

func TestSameNameJobReplacement(t *testing.T) {
	expected := map[string]string{"name": "migration", "uid": "job-1"}
	observed := map[string]string{"name": "migration", "uid": "job-2"}
	if got := identity.Match(expected, observed); got != identity.Mismatch {
		t.Fatalf("replacement returned %v", got)
	}
	observed["uid"] = "job-1"
	if got := identity.Match(expected, observed); got != identity.Same {
		t.Fatalf("original returned %v", got)
	}
}

func TestIncompleteEvidence(t *testing.T) {
	var zero identity.Result
	if zero != identity.Missing {
		t.Fatal("zero result must indicate missing evidence")
	}
	for _, tc := range []struct {
		name string
		a, b map[string]string
		want identity.Result
	}{
		{"nil", nil, nil, identity.Missing},
		{"empty", map[string]string{}, map[string]string{}, identity.Missing},
		{"absent", map[string]string{"uid": "1"}, nil, identity.Missing},
		{"different fields", map[string]string{"uid": "1"}, map[string]string{"name": "1"}, identity.Missing},
		{"blank key", map[string]string{" ": "a"}, map[string]string{" ": "a"}, identity.Missing},
		{"empty value", map[string]string{"uid": ""}, map[string]string{"uid": ""}, identity.Missing},
		{"blank value", map[string]string{"uid": "a"}, map[string]string{"uid": "\t "}, identity.Missing},
		{"exact bytes", map[string]string{"uid": "a"}, map[string]string{"uid": "a "}, identity.Mismatch},
		{"known conflict", map[string]string{"uid": "a", "name": "job"}, map[string]string{"uid": "b"}, identity.Mismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := identity.Match(tc.a, tc.b); got != tc.want {
				t.Errorf("forward got %q, want %q", got, tc.want)
			}
			if got := identity.Match(tc.b, tc.a); got != tc.want {
				t.Errorf("reverse got %q, want %q", got, tc.want)
			}
		})
	}
}

// These are caller projections from synthetic registrations and independent
// observations. A writer's local role and permissions are outside Match.
func TestAccessPaths(t *testing.T) {
	for _, tc := range []struct {
		path                 string
		registered, observed map[string]string
	}{
		{"provider",
			map[string]string{"cluster": "demo", "uid": "target-1", "daemon": "engine-1", "endpoint": "https://demo.invalid", "ca": "ca-1"},
			map[string]string{"cluster": "demo", "uid": "target-1", "daemon": "engine-1", "endpoint": "https://demo.invalid", "ca": "ca-1"}},
		{"foundations",
			map[string]string{"context": "demo", "uid": "target-1", "endpoint": "https://demo.invalid", "ca": "ca-1", "writer": "storage-writer", "writerUID": "actor-1"},
			map[string]string{"context": "demo", "uid": "target-1", "endpoint": "https://demo.invalid", "ca": "ca-1", "writer": "storage-writer", "writerUID": "actor-1"}},
		{"preparation",
			map[string]string{"context": "demo", "uid": "target-1", "endpoint": "https://demo.invalid", "ca": "ca-1", "writer": "roles-writer", "writerUID": "actor-2", "claimUID": "claim-1"},
			map[string]string{"context": "demo", "uid": "target-1", "endpoint": "https://demo.invalid", "ca": "ca-1", "writer": "roles-writer", "writerUID": "actor-2", "claimUID": "claim-1"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			check := func(want identity.Result, diagnostic string) {
				t.Helper()
				registration, observation := maps.Clone(tc.registered), maps.Clone(tc.observed)
				got := identity.Match(tc.registered, tc.observed)
				if got != want || fmt.Sprint(got) != diagnostic {
					t.Fatal("unexpected comparison or diagnostic")
				}
				if !maps.Equal(registration, tc.registered) || !maps.Equal(observation, tc.observed) {
					t.Fatal("input modified")
				}
			}
			check(identity.Same, "same")
			for key, value := range tc.registered {
				t.Run(key, func(t *testing.T) {
					tc.observed[key] = "replacement"
					check(identity.Mismatch, "mismatch")
					delete(tc.observed, key)
					check(identity.Missing, "missing")
					tc.observed[key] = value
					check(identity.Same, "same")
				})
			}
		})
	}
}
