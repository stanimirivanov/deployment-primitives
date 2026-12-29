package effects_test

import (
	"errors"
	"testing"

	. "github.com/stanimirivanov/deployment-primitives/effects"
)

func TestPreviewAgainstRecordedRuns(t *testing.T) {
	steps := []Effect{{Prerequisite, "tool", Always}, {Read, "cache", Always}, {Download, "tool", Cold}, {Write, "target", Always}, {Transition, "deleting", Always}, {Remove, "old", Always}, {Proof, "absence", Always}}
	action := Action{"install", steps}
	for _, warm := range []bool{false, true} {
		sel := Selection{"target@v1", warm}
		plan, err := Describe(action, sel)
		if err != nil {
			t.Fatal(err)
		}
		// Observations recorded independently of the description.
		got := []Observation{{Prerequisite, "tool"}, {Read, "cache"}}
		if !warm {
			got = append(got, Observation{Download, "tool"})
		}
		got = append(got, Observation{Write, "target"}, Observation{Transition, "deleting"}, Observation{Remove, "old"}, Observation{Proof, "absence"})
		trace := Trace{"install", sel, got}
		clear(plan.Steps())
		if err := plan.Compare(trace); err != nil {
			t.Fatal(err)
		}
		trace.Selection.Key = "other"
		if plan.Compare(trace) == nil {
			t.Fatal("wrong selection")
		}
		trace.Selection = sel
		for i, step := range steps {
			if warm && step.When == Cold {
				continue
			}
			action.Steps = append(append([]Effect{}, steps[:i]...), steps[i+1:]...)
			incomplete, err := Describe(action, sel)
			if err != nil {
				t.Fatal(err)
			}
			var mismatch *Mismatch
			if !errors.As(incomplete.Compare(trace), &mismatch) || got[mismatch.Index].Scope != step.Scope {
				t.Fatalf("missed %v", step)
			}
		}
		action.Steps = steps
		if plan.Compare(Trace{"install", sel, got[:len(got)-1]}) == nil {
			t.Fatal("missing proof")
		}
	}
}

func TestFrozenSelection(t *testing.T) {
	action := Action{"check", []Effect{{Read, "asset", Warm}, {Proof, "digest", Always}}}
	selected := Selection{"asset@1", true}
	plan, err := Describe(action, selected)
	if err != nil {
		t.Fatal(err)
	}
	action.Steps[0].Scope = "other"
	for _, trace := range []Trace{
		{"check", Selection{"asset@1", false}, []Observation{{Read, "asset"}, {Proof, "digest"}}},
		{"other", selected, []Observation{{Read, "asset"}, {Proof, "digest"}}},
		{"check", selected, []Observation{{Read, "other"}, {Proof, "digest"}}},
		{"check", selected, []Observation{{Proof, "digest"}, {Read, "asset"}}},
		{"check", selected, []Observation{{Read, "asset"}, {Proof, "digest"}, {Proof, "digest"}}},
	} {
		if plan.Compare(trace) == nil {
			t.Fatal(trace)
		}
	}
	if err := plan.Compare(Trace{"check", selected, []Observation{{Read, "asset"}, {Proof, "digest"}}}); err != nil {
		t.Fatal(err)
	}
}
