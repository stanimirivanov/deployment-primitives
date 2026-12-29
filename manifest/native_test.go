package manifest_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/inputset"
	"github.com/stanimirivanov/deployment-primitives/manifest"
	"github.com/stanimirivanov/deployment-primitives/process"
)

const namespace = "apiVersion: v1\nkind: Namespace\nmetadata: {name: demo}\n"

var ns = manifest.Identity{APIVersion: "v1", Kind: "Namespace", Name: "demo"}

func profile(engine string) manifest.Profile {
	return manifest.Profile{Engine: engine, Kubernetes: "1.35.0", Expected: []manifest.Identity{ns}, Timeout: 15 * time.Second, Cleanup: 2 * time.Second, MaxBytes: 1 << 20}
}

// Linux amd64 executable and standalone schema digests from FleetIQ 95b2891.
func TestLockedNative(t *testing.T) {
	dir := os.Getenv("MANIFEST_NATIVE_ROOT")
	if dir == "" {
		t.Skip("set MANIFEST_NATIVE_ROOT to the prepared offline fixture")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	entry := func(name, digest string) inputset.Entry {
		b, err := hex.DecodeString(digest)
		if err != nil {
			t.Fatal(err)
		}
		return inputset.Entry{Name: name, SHA256: [32]byte(b), MaxBytes: 256 << 20}
	}
	for engine, pin := range map[string]string{
		"helm":      "b66cb19f2b31f9d427632ea6c4b4a1ff89b74ecaeaee323cd166da41a7af53bd",
		"kustomize": "a5e53d28755098b003ae2b6bff7b1650a411a366a0c800c1ea1b677e0cfff747",
	} {
		t.Run(engine, func(t *testing.T) {
			tools := manifest.Toolset{Root: root, Renderer: entry(engine, pin), Kubeconform: entry("kubeconform", "457722b36e98d7bdbc91525e594951ef5d7ea3a29da2d13b9b28a2fb8a5097b7"),
				Schemas: map[manifest.Type]inputset.Entry{{APIVersion: "v1", Kind: "Namespace"}: entry("schemas/namespace_v1.json", "324fae677b98d1a6d54340db0c334d053e8ffbafceb3f73326e41de2610d5843")}, Limits: inputset.Limits{Members: 3, Bytes: 512 << 20}}

			annotation := func(value string) []byte {
				return []byte(strings.Replace(namespace, "name: demo", "name: demo, annotations: {foo: "+value+"}", 1))
			}
			if got, e := manifest.RenderChecked(t.Context(), tools, annotation("! text"), profile(engine)); !errors.Is(e, manifest.ErrDocuments) || got != nil {
				t.Fatalf("explicit tag: %v", e)
			}
			if _, e := manifest.RenderChecked(t.Context(), tools, annotation("'!'"), profile(engine)); e != nil {
				t.Fatalf("quoted: %v", e)
			}
			bad := namespace + "unknownField: true\n"
			var exit *process.ExitError
			if got, e := manifest.RenderChecked(t.Context(), tools, []byte(bad), profile(engine)); !errors.As(e, &exit) || exit.Status.ExitStatus() != 1 || got != nil {
				t.Fatal("schema violation accepted")
			}
			docs, err := manifest.RenderChecked(t.Context(), tools, []byte(namespace), profile(engine))
			const want = `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"demo"}}`
			if err != nil || len(docs) != 1 || docs[0].Identity != ns || docs[0].Digest != sha256.Sum256([]byte(want)) || string(docs[0].JSON()) != want {
				t.Fatalf("render failed: %v", err)
			}
		})
	}
}
