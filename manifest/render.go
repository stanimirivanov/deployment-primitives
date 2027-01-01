// Package manifest renders reviewed local inputs without admission or activation.
package manifest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stanimirivanov/deployment-primitives/inputset"
	"github.com/stanimirivanov/deployment-primitives/internal/interrupt"
	"github.com/stanimirivanov/deployment-primitives/process"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
)

type Type struct{ APIVersion, Kind string }
type Identity struct{ APIVersion, Kind, Namespace, Name string }
type Document struct {
	Identity Identity
	Digest   [32]byte
	data     func() []byte
}
type Documents []Document

// JSON returns a private copy of the exact checked document.
func (d Document) JSON() []byte {
	if d.data == nil {
		return nil
	}
	return d.data()
}

type Toolset struct {
	Root                  *os.Root
	Renderer, Kubeconform inputset.Entry
	Schemas               map[Type]inputset.Entry
	Limits                inputset.Limits
}
type Profile struct {
	Engine, Kubernetes string
	Expected           []Identity
	Timeout, Cleanup   time.Duration
	MaxBytes           int64
}

var (
	ErrProfile    = errors.New("invalid render selection")
	ErrSchema     = errors.New("invalid or external schema")
	ErrStage      = errors.New("private staging failed")
	ErrDocuments  = errors.New("invalid manifest documents")
	ErrInventory  = errors.New("unexpected manifest inventory")
	ErrValidation = errors.New("incomplete schema validation")
	version       = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

// RenderChecked borrows a trusted selection and a reviewed Helm template or
// Kustomize resource stream. No caller-supplied flags or composition files.
// A successful inventory still requires independent product policy checks.
func RenderChecked(ctx context.Context, tools Toolset, inputs []byte, p Profile) (docs Documents, err error) {
	if ctx == nil {
		return nil, ErrProfile
	}
	if !version.MatchString(p.Kubernetes) || (p.Engine != "helm" && p.Engine != "kustomize") || p.Cleanup <= 0 || p.Timeout <= p.Cleanup || len(inputs) == 0 || int64(len(inputs)) > p.MaxBytes || len(p.Expected) == 0 {
		return nil, interrupt.Join(ctx, ErrProfile)
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	// Observe cancellation after releasing staged resources, before our own
	// cancel. Input verification may stop before a process is ever started.
	defer func() {
		err = interrupt.Join(ctx, err)
		if err != nil {
			docs = nil
		}
	}()
	expected := map[Identity]bool{}
	paths := map[Type]string{}
	entries := []inputset.Entry{tools.Renderer, tools.Kubeconform}
	for _, id := range p.Expected {
		typ := Type{id.APIVersion, id.Kind}
		schema, ok := tools.Schemas[typ]
		if !ok || expected[id] || !valid(id) {
			return nil, ErrProfile
		}
		expected[id] = true
		if _, seen := paths[typ]; !seen {
			paths[typ] = fmt.Sprintf("schema%d.json", len(paths))
			entries = append(entries, schema)
		}
	}
	if len(paths) != len(tools.Schemas) {
		return nil, ErrProfile
	}
	set, err := inputset.Verify(ctx, tools.Root, entries, tools.Limits)
	if err != nil {
		return nil, err
	}
	defer func() {
		if e := set.Close(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	dir, err := os.MkdirTemp("", "manifest-")
	if err != nil {
		return nil, ErrStage
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = errors.Join(err, ErrStage)
		}
	}()
	for typ, path := range paths {
		reader, e := set.Open(tools.Schemas[typ].Name)
		if e != nil {
			return nil, ErrStage
		}
		raw, e := io.ReadAll(reader)
		if reader.Close() != nil || e != nil {
			return nil, ErrStage
		}
		schema, e := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: tools.Limits.Bytes, MaxDepth: 128})
		if e != nil || !local(schema) {
			return nil, ErrSchema
		}
		if os.WriteFile(filepath.Join(dir, path), raw, 0400) != nil {
			return nil, ErrStage
		}
	}
	args, err := stage(dir, inputs, p)
	if err != nil {
		return nil, err
	}
	renderer, err := pin(set, tools.Renderer, dir, "renderer")
	if err != nil {
		return nil, err
	}
	defer renderer.Close()
	validator, err := pin(set, tools.Kubeconform, dir, "validator")
	if err != nil {
		return nil, err
	}
	defer validator.Close()
	run := func(tool *os.File, argv []string) ([]byte, error) {
		spec := process.Spec{Executable: tool, MaxStdout: p.MaxBytes, MaxStderr: p.MaxBytes, Timeout: p.Timeout, Cleanup: p.Cleanup}
		result, e := process.Run(ctx, spec.WithInvocation(argv, dir, []string{"HOME=" + dir, "HELM_NO_PLUGINS=1", "HELM_PLUGINS=" + filepath.Join(dir, "disabled")}, nil))
		if e != nil {
			return nil, e
		}
		return result.Stdout(), nil
	}
	raw, err := run(renderer, args)
	if err != nil {
		return nil, err
	}
	docs, err = parse(raw, p.MaxBytes)
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		if !expected[doc.Identity] {
			return nil, ErrInventory
		}
		delete(expected, doc.Identity)
	}
	if len(expected) != 0 {
		return nil, ErrInventory
	}
	for _, doc := range docs {
		id := doc.Identity
		if os.WriteFile(filepath.Join(dir, "resource.yaml"), doc.JSON(), 0600) != nil {
			return nil, ErrStage
		}
		out, e := run(validator, []string{"kubeconform", "-strict", "-summary", "-output", "json", "-kubernetes-version", p.Kubernetes, "-schema-location", paths[Type{id.APIVersion, id.Kind}], "resource.yaml"})
		if e != nil {
			return nil, e
		}
		if !validated(out) {
			return nil, ErrValidation
		}
	}
	slices.SortFunc(docs, func(a, b Document) int { return strings.Compare(key(a.Identity), key(b.Identity)) })
	return docs, nil
}

func key(id Identity) string {
	return strings.Join([]string{id.APIVersion, id.Kind, id.Namespace, id.Name}, "\x00")
}

// Pin the original execution copy before closing its only writer.
func pin(set *inputset.VerifiedSet, entry inputset.Entry, dir, name string) (*os.File, error) {
	r, err := set.Open(entry.Name)
	if err != nil {
		return nil, ErrStage
	}
	defer r.Close()
	path := filepath.Join(dir, name)
	w, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
	if err != nil {
		return nil, ErrStage
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(w, h), r)
	if err != nil || [32]byte(h.Sum(nil)) != entry.SHA256 {
		w.Close()
		return nil, ErrStage
	}
	f, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", w.Fd()))
	if w.Close() != nil || err != nil || os.Remove(path) != nil {
		if f != nil {
			f.Close()
		}
		return nil, ErrStage
	}
	return f, nil
}
