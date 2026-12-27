package conformance_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"maps"
	"testing"
)

func TestPodPolicy(t *testing.T) {
	raw := reviewed(t, "../contracts/pod-policy-v1.json", "9cf6d283c658cacebb85dd6eb031d2e585f04ca8557a99ee13e40492ee9c12f3")
	run := reviewed(t, "pod-observations.json", "3a79d040941ab664753bd96a5a791e48f2c8c6531cb93489ce32d45ad1686151")
	if err := comparePolicy(raw, run); err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(run, []byte(`"fleetiq": "pod-context"`), []byte(`"fleetiq": "allow"`), 1)
	if err := comparePolicy(raw, changed); err == nil || err.Error() != "other-uid: decision differs" {
		t.Fatalf("expected other-uid disagreement, got %v", err)
	}
}

func comparePolicy(raw, run []byte) error {
	var fixture struct {
		Version  string `json:"version"`
		Profile  string `json:"profile"`
		Template struct {
			Spec struct {
				Context struct {
					UID int `json:"runAsUser"`
				} `json:"securityContext"`
				Containers []any `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
		Cases map[string]struct {
			Patch    []any             `json:"patch"`
			Expected map[string]string `json:"expected"`
		} `json:"cases"`
	}
	var observed struct {
		Digest string                       `json:"fixture_sha256"`
		Cases  map[string]map[string]string `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		return err
	}
	if err := json.Unmarshal(run, &observed); err != nil {
		return err
	}
	pod := fixture.Template.Spec
	patch := fixture.Cases["control"].Patch
	if fixture.Version != "pod-policy/v1" || fixture.Profile != "Restricted v1.35" || pod.Context.UID != 10001 || len(pod.Containers) != 1 || patch == nil || len(patch) != 0 {
		return fmt.Errorf("invalid Pod control")
	}
	names := []string{"control", "other-uid", "container-uid", "root-override", "missing-uid", "writable-root", "sidecar", "escalation", "missing-seccomp", "localhost-seccomp", "wrong-type", "truncated", "duplicate"}
	if observed.Digest != fmt.Sprintf("%x", sha256.Sum256(raw)) || len(observed.Cases) != len(names) || len(fixture.Cases) != len(names) {
		return fmt.Errorf("wrong fixture or case count")
	}
	for _, name := range names {
		if len(fixture.Cases[name].Expected) != 3 || !maps.Equal(observed.Cases[name], fixture.Cases[name].Expected) {
			return fmt.Errorf("%s: decision differs", name)
		}
	}
	return nil
}
