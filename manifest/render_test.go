package manifest_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/inputset"
	"github.com/stanimirivanov/deployment-primitives/manifest"
	"github.com/stanimirivanov/deployment-primitives/process"
)

// A recorded renderer and validator run as separate bounded native children.
func TestMain(m *testing.M) {
	switch os.Args[0] {
	case "helm":
		if len(os.Environ()) != 3 || strings.Join(os.Args[1:], " ") != "template checked ./chart --kube-version 1.35.0" {
			os.Exit(3)
		}
		raw, err := os.ReadFile("chart/templates/resource.yaml")
		if err != nil {
			os.Exit(4)
		}
		os.Stdout.Write(raw)
		if string(raw) == "overflow" {
			fmt.Print("!")
		}
	case "kubeconform":
		raw, err := os.ReadFile("resource.yaml")
		if err != nil {
			os.Exit(5)
		}
		if strings.Contains(string(raw), "skip-demo") {
			fmt.Print(`{"summary":{"valid":1,"invalid":0,"errors":0,"skipped":1}}`)
			return
		}
		fmt.Print(`{"summary":{"valid":1,"invalid":0,"errors":0,"skipped":0}}`)
	default:
		os.Exit(m.Run())
	}
}

func TestRenderChecked(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, b []byte) inputset.Entry {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
		return inputset.Entry{Name: name, SHA256: sha256.Sum256(b), MaxBytes: 32 << 20}
	}
	typ := manifest.Type{APIVersion: "v1", Kind: "Namespace"}
	tools := manifest.Toolset{Root: root, Renderer: put("helm", bin), Kubeconform: put("check", bin), Schemas: map[manifest.Type]inputset.Entry{}, Limits: inputset.Limits{Members: 3, Bytes: 64 << 20}}
	p := profile("helm")
	check := func(raw string, want error) manifest.Documents {
		t.Helper()
		docs, err := manifest.RenderChecked(t.Context(), tools, []byte(raw), p)
		if !errors.Is(err, want) || (err != nil && docs != nil) {
			t.Fatalf("got %v, want %v", err, want)
		}
		return docs
	}
	restore := func() {
		tools.Schemas[typ] = put("schema", []byte(`{"definitions":{"item":{}},"$ref":"#/definitions/item"}`))
		docs := check(namespace, nil)
		if len(docs) != 1 || docs[0].Identity != ns {
			t.Fatal("inventory")
		}
	}
	restore()
	for _, s := range []string{`{"properties":{"x":[{"$ref":"https://invalid.example"}]}}`, `{"$dynamicRef":"file:///x"}`, `{"$id":"http://invalid.example","$ref":"#"}`, `{"$ref":"#","$ref":"#"}`} {
		tools.Schemas[typ] = put("schema", []byte(s))
		check(namespace, manifest.ErrSchema)
	}
	restore()
	put("schema", []byte("{}"))
	check(namespace, inputset.ErrDigest)
	restore()
	put("helm", []byte("substitute"))
	check(namespace, inputset.ErrDigest)
	put("helm", bin)
	restore()
	p.Engine = "plugin"
	check(namespace, manifest.ErrProfile)
	p.Engine = "kustomize"
	for _, input := range []string{
		namespace + "value: 12:34:56\n", namespace + "value: !<%21> {}\n",
		namespace + "value: ! 123\n",
		namespace + "value: {label: é, other: ! text}\n",
		namespace + "spec: [",
		namespace + "metadata: {}\n",
		namespace + "value: on\n",
		namespace + "value: &a 1\nother: *a\n",
		namespace + "value: 0123\n",
		namespace + "value: {1: abc}\n",
		namespace + "value: !!str 1\n",
		namespace + "---\n",
		strings.Replace(namespace, "Namespace", "Kustomization", 1), strings.Replace(namespace, "name: demo", "name: demo, annotations: {config.kubernetes.io/function: plugin}", 1),
	} {
		check(input, manifest.ErrDocuments)
	}
	p.Engine = "helm"
	check(namespace+"value: ['123', '!']\n", nil)
	check(namespace+"---\n"+namespace, manifest.ErrInventory)
	check(namespace+"---\n"+strings.Replace(namespace, "demo", "extra", 1), manifest.ErrInventory)
	check(namespace+"extra: skip-demo\n", manifest.ErrValidation)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if docs, err := manifest.RenderChecked(ctx, tools, []byte(namespace), p); !errors.Is(err, context.Canceled) || docs != nil {
		t.Fatal("cancellation lost")
	}
	cause := errors.New("private reason")
	parent, stop := context.WithCancelCause(t.Context())
	stop(cause)
	docs, err := manifest.RenderChecked(parent, tools, []byte(namespace), p)
	var entry *inputset.Error
	if docs != nil || !errors.As(err, &entry) || !errors.Is(err, cause) || !errors.Is(err, context.Canceled) ||
		strings.Count(err.Error(), context.Canceled.Error()) != 1 || strings.Contains(err.Error(), cause.Error()) {
		t.Fatalf("pre-render cancellation lost or disclosed its cause: %v", err)
	}
	invalid := p
	invalid.Engine = "plugin"
	if docs, err := manifest.RenderChecked(nil, tools, []byte(namespace), invalid); docs != nil || err != manifest.ErrProfile {
		t.Fatal("expected nil context refusal")
	}
	private := errors.Join(cause, process.ErrCleanup)
	canceled, cancelCause := context.WithCancelCause(t.Context())
	cancelCause(private)
	expired, release := context.WithDeadlineCause(t.Context(), time.Unix(1, 0), private)
	defer release()
	for _, interrupted := range []context.Context{canceled, expired} {
		for _, bad := range []manifest.Profile{invalid, p} {
			// Refuse either the engine at preflight or the missing schema later.
			docs, err := manifest.RenderChecked(interrupted, manifest.Toolset{}, []byte(namespace), bad)
			if docs != nil || !errors.Is(err, manifest.ErrProfile) || !errors.Is(err, interrupted.Err()) ||
				!errors.Is(err, cause) || !errors.Is(err, process.ErrCleanup) ||
				strings.Count(err.Error(), interrupted.Err().Error()) != 1 || strings.Contains(err.Error(), cause.Error()) {
				t.Fatalf("profile refusal for %s lost or disclosed cancellation: %v", bad.Engine, err)
			}
		}
	}
	restore()
	p.MaxBytes = int64(len(namespace) - 1)
	check(namespace, manifest.ErrProfile)
	p = profile("helm")
	p.Expected = append(p.Expected, manifest.Identity{APIVersion: "v1", Kind: "Namespace", Name: "alpha"})
	check(namespace, manifest.ErrInventory)
	docs = check(namespace+"---\n"+strings.Replace(namespace, "demo", "alpha", 1), nil)
	if len(docs) != 2 || docs[0].Identity.Name != "alpha" || docs[1].Identity != ns {
		t.Fatal("order")
	}
	docs[0].JSON()[0] = '?'
	if docs[0].JSON()[0] != '{' {
		t.Fatal("mutable result")
	}
	p = profile("helm")
	p.MaxBytes = 8
	check("overflow", process.ErrStdoutLimit)
	p = profile("helm")
	restore()
}
