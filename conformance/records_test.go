package conformance_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
)

// These are independently specified values, never a source for encoding the
// fixtures. Only the original file can carry the writer's exact byte identity.
func recordValues() map[string]map[string]any {
	owner := map[string]any{
		"format": "isolated-local-owner.v1", "consumer": "sandbox", "name": "sandbox-local",
		"context": "kind-sandbox-local", "dockerContext": "default", "httpsPort": "18443",
		"profile": "isolated-network-local", "phase": "ready", "endpoint": "unix:///private-marker",
		"profileDigest": "sha256:7c3fec90227a128cc6143dcff83e62d3c5cd4a64c1467f046e566575441d89de",
		"nonce":         "b0d8f12d-42ad-4eea-9303-ffaba205b01b", "incarnation": "b0d8f12d-42ad-4eea-9303-ffaba205b01c",
		"nodeIds": map[string]any{
			"sandbox-local-control-plane": strings.Repeat("b", 64),
			"sandbox-local-worker":        strings.Repeat("a", 64),
		},
	}
	k := map[string]any{"label": "café<&>", "value": json.Number("1.0")}
	p := map[string]any{"note": "雪<&>", "version": json.Number("1")}
	private := map[string]any{
		"version": json.Number("1"), "target": "demo/local", "kubeSystemUid": "cluster-1",
		"attemptDigest": strings.Repeat("a", 64), "jobUid": "job-1", "podUid": "pod-1",
	}
	published := map[string]any{
		"format": "fleetiq-release-request.v1", "id": "request-1",
		"candidate": "sha256:" + strings.Repeat("b", 64), "candidateCommit": strings.Repeat("c", 40),
		"environment": "demo", "clusterUid": "cluster-1", "expectedCurrent": nil,
		"created": "2026-01-01T00:00:00Z", "expires": "2026-01-01T00:15:00Z",
	}
	return map[string]map[string]any{
		"k-owner": owner, "k-journal": k, "k-registered": k,
		"p-retained": p, "p-compact": p, "f-private": private, "f-published": published,
	}
}

func TestStoredRecords(t *testing.T) {
	values := recordValues()
	for _, tc := range []struct {
		file, suffix, digest string
	}{
		{"k-owner", "", "37cc36c8774ece8de2cdac1b37f29e87184c88a5aae98f0fe8a92903b0498edc"},
		{"k-journal", "", "53bf1bd5585c3d098c51041ed434d3e1463f6d2ff6631250c1cc91c57eb3a9fc"},
		{"k-registered", "", "20c87a35da631eb2c731dfa0cd523f31e7f2c0cdc15a5e9704a5b9db2fa6994b"},
		{"p-retained", "", "88560bce15f574f68a0db896d9f311b0d1ac503ab68a571c77afb0046a1c2223"},
		{"p-retained", "\n", "b2c0a0aed7a03b5b1ae17b5a1977a0ba65171f23b583d390a0435658e10707de"},
		{"p-compact", "", "7a9c591b441b7597c81cee2b74d509408684456be9035dafa5dfd2c2c48abedb"},
		{"p-compact", "\n", "307574d4042dc0599a0359ba4dd3ab9aea825d8bb76be50957096a88f09991ef"},
		{"f-private", "", "d4dea75bb991d32ba6cbc6bd81a0494243a72afa0ff5f92646b61d47ab3de279"},
		{"f-published", "", "e07d6356b0252be5a3a8f66200a795eecf14481e29110cdff9c89b76d3b3707a"},
	} {
		name := tc.file
		if tc.suffix != "" {
			name += "-plus-lf"
		}
		t.Run(name, func(t *testing.T) {
			stored, err := os.ReadFile("testdata/records-v1/" + tc.file + ".json")
			if err != nil {
				t.Fatal(err)
			}
			stored = append(stored, tc.suffix...)
			if fmt.Sprintf("%x", sha256.Sum256(stored)) != tc.digest {
				t.Fatal("unreviewed fixture")
			}
			limits := strictjson.Limits{MaxBytes: int64(len(stored)), MaxDepth: 8}
			raw, err := bounded.Read(bytes.NewReader(stored), limits.MaxBytes)
			if err != nil {
				t.Fatal(err)
			}
			got, err := strictjson.DecodeObject(raw, limits)
			if err != nil || !reflect.DeepEqual(got, values[tc.file]) {
				t.Fatalf("decoded %#v, %v", got, err)
			}
			if !bytes.Equal(raw, stored) || fmt.Sprintf("%x", sha256.Sum256(raw)) != tc.digest {
				t.Fatal("stored bytes or digest changed")
			}
			// A semantically identical file cannot inherit a reviewed digest.
			changed := append(raw, ' ')
			limits.MaxBytes++
			again, err := strictjson.DecodeObject(changed, limits)
			if err != nil || !reflect.DeepEqual(again, values[tc.file]) || fmt.Sprintf("%x", sha256.Sum256(changed)) == tc.digest {
				t.Fatal("whitespace control failed")
			}
		})
	}
}

// Compare an exact, synthetic selection for each owner. A changed field must
// reach the local comparison. A lexical refusal must expose no fields at all.
func TestOwnerRefusals(t *testing.T) {
	values := recordValues()
	for _, tc := range []struct {
		file, name, from, to string
		decodeErr            error
	}{
		{"k-owner", "nested duplicate", `"nodeIds":{`, `"nodeIds":{"sandbox-local-\u0077orker":0,`, strictjson.ErrDuplicateName},
		{"k-owner", "case alias", `"phase"`, `"Phase"`, nil},
		{"k-owner", "numeric port", `"18443"`, `18443`, nil},
		{"p-retained", "duplicate", `"version"`, `"v\u0065rsion":1,"version"`, strictjson.ErrDuplicateName},
		{"p-retained", "decimal", `"version": 1`, `"version": 1.0`, nil},
		{"p-retained", "boolean", `"version": 1`, `"version": true`, nil},
		{"p-retained", "null", `"version": 1`, `"version": null`, nil},
		{"p-retained", "missing", ",\n  \"version\": 1", "", nil},
		{"p-retained", "extra alias", `"version": 1`, `"Version": 1,"version": 1`, nil},
		{"f-private", "duplicate", `"podUid"`, `"podUid":"other","podUid"`, strictjson.ErrDuplicateName},
		{"f-private", "boolean uid", `"pod-1"`, `false`, nil},
		{"f-published", "missing nullable", `"expectedCurrent": null,`, "", nil},
		{"f-published", "case alias", `"clusterUid"`, `"clusterUID"`, nil},
	} {
		t.Run(tc.file+"/"+tc.name, func(t *testing.T) {
			stored, err := os.ReadFile("testdata/records-v1/" + tc.file + ".json")
			if err != nil {
				t.Fatal(err)
			}
			limits := strictjson.Limits{MaxBytes: 16 << 10, MaxDepth: 8}
			changed := bytes.Replace(stored, []byte(tc.from), []byte(tc.to), 1)
			if bytes.Equal(changed, stored) || values[tc.file] == nil {
				t.Fatal("invalid control")
			}
			got, err := strictjson.DecodeObject(changed, limits)
			if err != tc.decodeErr || (err != nil && got != nil) {
				t.Fatalf("got %v, want %v", err, tc.decodeErr)
			}
			if err == nil && (got == nil || reflect.DeepEqual(got, values[tc.file])) {
				t.Fatal("expected a distinct object for the local schema check")
			}
		})
	}
}

// Exercise only the target fragment from the selection controls. Perfeng
// rejects overflowing decimals even where the field itself requires text.
func TestPerfengTarget(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"target":{"kubeVersion":"1"}}`, "ok"},
		{`{"target":{"kubeVersion":"1","apiVersions":[]}}`, "ok"},
		{`{"target":{"kubeVersion":"1","apiVersions":["v1","apps/v1"]}}`, "ok"},
		{`{"target":{"kubeVersion":"1","apiVersions":[true]}}`, "schema"},
		{`{"target":{"kubeVersion":"1","apiVersions":["v1",""]}}`, "schema"},
		{`{"target":{"kubeVersion":"1","apiVersions":[1.25]}}`, "schema"},
		{`{"target":{"kubeVersion":"1","apiVersions":null}}`, "schema"},
		{`{"target":{"kubeVersion":"1","KubeVersion":"1"}}`, "schema"},
		{`{"target":{"kubeVersion":1}}`, "schema"},
		{`{"target":{"kubeVersion":"1","kubeVersion":"2"}}`, "duplicate-json-field"},
		{`{"target":{"kubeVersion":NaN}}`, "non-finite-json-number"},
		{`{"target":{"kubeVersion":1e1000}}`, "non-finite-json-number"},
		{`{"target":{"kubeVersion":"1","apiVersions":[1e1000]}}`, "non-finite-json-number"},
		{`{"target":{"kubeVersion":false},"other":[{"n":-1.0E+400}]}`, "non-finite-json-number"},
		{`1e1000`, "non-finite-json-number"},
		{`[1e1000]`, "non-finite-json-number"},
		{`{"target":{"kubeVersion":` + strings.Repeat("9", 400) + `}}`, "schema"},
		{`{"target":{"kubeVersion":"1e1000"},"other":1e-1000}`, "ok"},
		{`1.5`, "json-object-required"},
		{`{"target":`, "invalid-json"},
		{`[]`, "json-object-required"},
	} {
		if got := targetResult([]byte(tc.raw)); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.raw, got, tc.want)
		}
	}
}

func TestPerfengRefusalOrder(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"invalid encoding after overflow", `{"n":1e1000,"text":"` + "\xff" + `"}`, "invalid-json"},
		{"invalid encoding before overflow", `{"text":"` + "\xff" + `","n":1e1000}`, "invalid-json"},
		{"invalid encoding after duplicate", `{"x":1,"x":2}` + "\xff", "invalid-json"},
		{"syntax after overflow", `{"n":1e1000,"text":}`, "non-finite-json-number"},
		{"syntax before overflow", `{"text":,"n":1e1000}`, "invalid-json"},
		{"duplicate value overflows", `{"x":1,"x":1e1000}`, "non-finite-json-number"},
		{"duplicate in root array", `[{"x":1,"x":1e1000}]`, "non-finite-json-number"},
		{"nested duplicate literal", `{"outer":[{"x":1,"x":NaN}]}`, "non-finite-json-number"},
		{"escaped duplicate value", `{"x":1,"\u0078":-Infinity}`, "non-finite-json-number"},
		{"open duplicate before overflow", `{"x":1,"x":2,"other":[1e1000]}`, "non-finite-json-number"},
		{"closed duplicate before overflow", `{"inner":{"x":1,"\u0078":2},"n":1e1000}`, "duplicate-json-field"},
		{"overflow before duplicate", `{"n":1e1000,"inner":{"x":1,"x":2}}`, "non-finite-json-number"},
		{"missing duplicate value", `{"n":1,"n":}`, "invalid-json"},
		{"malformed escaped duplicate", `{"outer":[{"x":1,"\u0078":[0,]}]}`, "invalid-json"},
		{"unclosed duplicate", `{"x":1,"x":2`, "invalid-json"},
		{"open duplicate before syntax error", `{"n":1,"n":2,"x":}`, "invalid-json"},
		{"closed duplicate before syntax error", `[{"x":1,"x":2},]`, "duplicate-json-field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := targetResult([]byte(tc.raw)); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// Perfeng's parse_float rule applies throughout the document. Integer
// tokens bypass floating-point conversion, regardless of their magnitude.
func perfengNumber(n json.Number) bool {
	if !strings.ContainsAny(n.String(), ".eE") {
		return true
	}
	_, err := n.Float64()
	return err == nil
}

func targetResult(raw []byte) string {
	limits := strictjson.Limits{MaxBytes: 4096, MaxDepth: 8}
	obj, err := strictjson.DecodeObjectWithNumberCheck(raw, limits, perfengNumber)
	switch err {
	case strictjson.ErrSyntax:
		return "invalid-json"
	case strictjson.ErrObject:
		return "json-object-required"
	case strictjson.ErrNonFinite, strictjson.ErrNumberRejected:
		return "non-finite-json-number"
	case strictjson.ErrDuplicateName:
		return "duplicate-json-field"
	case nil:
	default:
		return "unexpected error"
	}
	target, _ := obj["target"].(map[string]any)
	if version, ok := target["kubeVersion"].(string); !ok || version == "" {
		return "schema"
	}
	if versions, present := target["apiVersions"]; present {
		items, ok := versions.([]any)
		if !ok || len(target) != 2 {
			return "schema"
		}
		for _, item := range items {
			if text, ok := item.(string); !ok || text == "" {
				return "schema"
			}
		}
	} else if len(target) != 1 {
		return "schema"
	}
	return "ok"
}

func TestEnvelopeLimit(t *testing.T) {
	const limit = 2 << 20
	limits := strictjson.Limits{MaxBytes: limit, MaxDepth: 1}
	raw := append([]byte("{}"), bytes.Repeat([]byte(" "), limit-2)...)
	if _, err := strictjson.DecodeObject(raw, limits); err != nil {
		t.Fatal(err)
	}
	if obj, err := strictjson.DecodeObject(append(raw, 0xff), limits); obj != nil || err != strictjson.ErrTooLarge {
		t.Fatalf("oversized envelope: %v", err)
	}
}
