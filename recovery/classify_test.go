package recovery_test

import (
	"testing"

	"github.com/stanimirivanov/deployment-primitives/recovery"
)

func TestLostReply(t *testing.T) {
	intent := recovery.Binding{RequestDigest: "digest", Target: "cluster", Writer: "principal", UID: "original", Attempt: "first"}
	observed := recovery.Binding{RequestDigest: "digest", Target: "cluster", Writer: "principal", UID: "original", Attempt: "first"}
	if got := recovery.Classify(intent, recovery.Observations{Proof: &observed}); got != recovery.Matching {
		t.Fatalf("independent proof after lost reply: %v", got)
	}
}

func TestEvidenceGaps(t *testing.T) {
	b := recovery.Binding{RequestDigest: "digest", Target: "cluster", Writer: "principal", UID: "original", Attempt: "first"}
	partial := b
	partial.Writer = " \t"
	replacement := b
	replacement.Writer = "other"
	for _, tc := range []struct {
		name         string
		intent       recovery.Binding
		observations recovery.Observations
		want         recovery.EvidenceState
	}{
		{"absence", b, recovery.Observations{}, recovery.Missing},
		{"failed read", b, recovery.Observations{Interrupted: true}, recovery.Inconclusive},
		{"accepted only", b, recovery.Observations{Accepted: &b}, recovery.Inconclusive},
		{"partial acceptance", b, recovery.Observations{Accepted: &partial, Proof: &b}, recovery.Inconclusive},
		{"partial proof", b, recovery.Observations{Proof: &partial}, recovery.Inconclusive},
		{"interrupted", b, recovery.Observations{Proof: &b, Interrupted: true}, recovery.Inconclusive},
		{"unknown writer", partial, recovery.Observations{Proof: &b}, recovery.Inconclusive},
		{"stale writer", b, recovery.Observations{Accepted: &replacement, Proof: &b}, recovery.Conflicting},
		{"disagree across gap", partial, recovery.Observations{Accepted: &replacement, Proof: &b, Interrupted: true}, recovery.Conflicting},
		{"complete", b, recovery.Observations{Accepted: &b, Proof: &b}, recovery.Matching},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := recovery.Classify(tc.intent, tc.observations); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// These recorded traces model the caller boundary, not installed adapters.
// A dropped reply leaves only the target's independent record on restart.
func TestResume(t *testing.T) {
	for _, owner := range []struct {
		name           string
		intent, record recovery.Binding
	}{
		{"K3 saved apply", recovery.Binding{"plan-hash", "registration", "provider", "resource-1", "apply-7"}, recovery.Binding{"plan-hash", "registration", "provider", "resource-1", "apply-7"}},
		{"P3 root create", recovery.Binding{"manifest-hash", "cluster", "creator", "root-1", "create-3"}, recovery.Binding{"manifest-hash", "cluster", "creator", "root-1", "create-3"}},
		{"F4 migration", recovery.Binding{"migration-hash", "database", "runner", "job-1", "transaction-5"}, recovery.Binding{"migration-hash", "database", "runner", "job-1", "transaction-5"}},
	} {
		for _, fault := range []struct {
			point             string
			requests, effects int
			want              recovery.EvidenceState
		}{
			{"before send", 0, 0, recovery.Missing},
			{"after acceptance", 1, 0, recovery.Inconclusive},
			{"lost reply", 1, 1, recovery.Matching},
			{"during observation", 1, 1, recovery.Inconclusive},
		} {
			t.Run(owner.name+"/"+fault.point, func(t *testing.T) {
				var requests, effects int
				var ack, stored *recovery.Binding
				send := func() {
					requests++
					if fault.point == "after acceptance" {
						ack = &owner.record
						return
					}
					effects++
					saved := owner.record
					stored = &saved
					// No reply reaches the caller.
				}
				if fault.point != "before send" {
					send()
				}
				resume := func(interrupted bool) recovery.EvidenceState {
					return recovery.Classify(owner.intent, recovery.Observations{Accepted: ack, Proof: stored, Interrupted: interrupted})
				}
				for range 2 {
					if got := resume(fault.point == "during observation"); got != fault.want {
						t.Fatalf("resume got %v want %v", got, fault.want)
					}
				}
				if stored != nil {
					original := *stored
					for _, change := range []func(*recovery.Binding){
						func(b *recovery.Binding) { b.UID = "replacement" },
						func(b *recovery.Binding) { b.Attempt = "later" },
						func(b *recovery.Binding) { b.RequestDigest += "x" },
						func(b *recovery.Binding) { b.Target += " " },
						func(b *recovery.Binding) { b.Writer = "stale" },
					} {
						change(stored)
						if resume(false) != recovery.Conflicting {
							t.Fatal("changed binding did not conflict")
						}
						*stored = original
					}
					stored.UID = ""
					if resume(false) != recovery.Inconclusive {
						t.Fatal("name without UID")
					}
					*stored = original
					if resume(false) != recovery.Matching {
						t.Fatal("original proof not recovered")
					}
				}
				if requests != fault.requests || effects != fault.effects {
					t.Fatalf("requests=%d effects=%d", requests, effects)
				}
			})
		}
	}
}
