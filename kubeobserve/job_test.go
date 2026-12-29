package kubeobserve_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	k "github.com/stanimirivanov/deployment-primitives/kubeobserve"
)

var original = k.Key{Namespace: "fixture", Name: "migrate", UID: "first"}

func completed() k.Job {
	return k.Job{Key: original, Succeeded: 1, Conditions: []k.Condition{{Type: "Complete", Status: "True"}}}
}

func TestOriginalJob(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct {
		uid  string
		want k.Observation
	}{
		{"first", k.Succeeded}, {"replacement", k.Stale}, {"", k.Malformed},
	} {
		read := func(_ context.Context, namespace, name string) (k.Job, error) {
			if namespace != "fixture" || name != "migrate" {
				t.Fatal("wrong selection")
			}
			job := completed()
			job.Key.UID = tc.uid
			return job, nil
		}
		if got := k.ObserveJob(ctx, read, original); got != tc.want {
			t.Errorf("UID %q: got %v want %v", tc.uid, got, tc.want)
		}
	}
}

func TestControllerEvidence(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	add := func(kind, status string) func(*k.Job) {
		return func(j *k.Job) { j.Conditions = append(j.Conditions, k.Condition{Type: kind, Status: status}) }
	}
	for _, tc := range []struct {
		name string
		edit func(*k.Job)
		want k.Observation
	}{
		{"count alone", func(j *k.Job) { j.Conditions = nil }, k.Pending},
		{"running", func(j *k.Job) { *j = k.Job{Key: original, Active: 1} }, k.Pending},
		{"failed", func(j *k.Job) { j.Conditions[0].Type = "Failed"; j.Succeeded = 0; j.Failed = 1 }, k.Failed},
		{"conflict", add("Failed", "True"), k.Malformed},
		{"target", add("FailureTarget", "True"), k.Malformed},
		{"suspended", add("Suspended", "True"), k.Malformed},
		{"criteria", add("SuccessCriteriaMet", "False"), k.Malformed},
		{"duplicate", add("Complete", "False"), k.Malformed},
		{"padded", add(" Failed", "True"), k.Malformed},
		{"invalid status", add("Other", "true"), k.Malformed},
		{"empty", add("", "False"), k.Malformed},
		{"unknown", func(j *k.Job) { j.Conditions[0].Status = "Unknown" }, k.Unknown},
		{"uncertain failure", add("Failed", "Unknown"), k.Unknown},
		{"inactive failure", add("Failed", "False"), k.Succeeded},
		{"active", func(j *k.Job) { j.Active = 1 }, k.Malformed},
		{"terminating", func(j *k.Job) { j.Terminating = 1 }, k.Malformed},
		{"uncounted", func(j *k.Job) { j.UncountedPods = true }, k.Malformed},
		{"failed pod", func(j *k.Job) { j.Failed = 1 }, k.Malformed},
		{"negative", func(j *k.Job) { j.Failed = -1 }, k.Malformed},
		{"no success", func(j *k.Job) { j.Succeeded = 0 }, k.Malformed},
		{"multiple", func(j *k.Job) { j.Succeeded = 2 }, k.Malformed},
	} {
		j := completed()
		tc.edit(&j)
		read := func(context.Context, string, string) (k.Job, error) { return j, nil }
		if got := k.ObserveJob(ctx, read, original); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestWaitRollout(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want k.Observation
	}{
		{"complete", nil, k.Succeeded}, {"replacement", nil, k.Stale}, {"drop", context.Canceled, k.Unknown}, {"absent", k.ErrAbsent, k.Absent}, {"bad object", k.ErrMalformed, k.Malformed}, {"late", nil, k.Unknown},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		calls := 0
		read := func(got context.Context, _, _ string) (k.Job, error) {
			if got != ctx {
				t.Fatal("changed observation budget")
			}
			calls++
			switch calls {
			case 1:
				return k.Job{Key: original}, nil
			case 2:
				j := completed()
				if tc.name == "replacement" {
					j.Key.UID = "second"
				}
				if tc.name == "late" {
					cancel()
				}
				return j, tc.err
			default:
				t.Fatal("unexpected retry")
				return k.Job{}, nil
			}
		}
		got := k.WaitRollout(ctx, read, original)
		cancel()
		if got != tc.want || calls != 2 {
			t.Errorf("%s: got %v after %d reads, want %v after two", tc.name, got, calls, tc.want)
		}
	}
}

func TestRefuseBeforeRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	read := func(context.Context, string, string) (k.Job, error) { t.Fatal("unexpected read"); return k.Job{}, nil }
	missing := original
	missing.UID = ""
	if k.ObserveJob(ctx, read, missing) != k.Malformed {
		t.Fatal("missing UID")
	}
	if k.WaitRollout(context.Background(), read, original) != k.Unknown {
		t.Fatal("unbounded wait")
	}
	cancel()
	if k.WaitRollout(ctx, read, original) != k.Unknown {
		t.Fatal("canceled wait")
	}
}

func TestLateCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		calls := 0
		read := func(ctx context.Context, _, _ string) (k.Job, error) {
			calls++
			if calls == 1 {
				time.Sleep(14 * time.Second)
				return k.Job{Key: original}, nil
			}
			<-ctx.Done()
			return completed(), nil
		}
		if got := k.WaitRollout(ctx, read, original); got != k.Unknown || calls != 2 || time.Since(start) != 15*time.Second {
			t.Fatalf("got %v after %v (%d reads)", got, time.Since(start), calls)
		}
	})
}
