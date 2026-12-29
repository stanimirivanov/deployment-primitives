// Package oci verifies a pinned distribution graph against a single selected store.
package oci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
	"io"
	"slices"
	"strings"
)

const (
	Index          = "application/vnd.oci.image.index.v1+json"
	DockerList     = "application/vnd.docker.distribution.manifest.list.v2+json"
	Manifest       = "application/vnd.oci.image.manifest.v1+json"
	DockerManifest = "application/vnd.docker.distribution.manifest.v2+json"
)

var ErrGraph = errors.New("graph verification failed")

type Descriptor struct {
	Digest, MediaType string
	Size              int64
}
type Platform struct{ OS, Architecture, Variant string }
type Policy struct {
	Root Descriptor
	// An index requires exactly one match. Every sibling is verified as well.
	Platform                Platform
	Configs, Layers         []string
	Members                 int
	MemberBytes, TotalBytes int64
	// A referrer must name the root of this previously verified inventory.
	Subject      Inventory
	ArtifactType string
}

// Source opens by digest and reports representation media. It must honor ctx,
// including during reads, and must never implicitly fall back to another store.
type Source func(context.Context, Descriptor) (io.ReadCloser, string, error)
type Inventory struct{ members []Descriptor }

func (i Inventory) Members() []Descriptor { return slices.Clone(i.members) }
func (i Inventory) Root() Descriptor {
	if len(i.members) == 0 {
		return Descriptor{}
	}
	return i.members[0]
}

type walk struct {
	ctx    context.Context
	open   Source
	policy Policy
	seen   map[string]Descriptor
	result Inventory
}

// VerifyGraph returns unique descriptors in first-use order. The member
// budget counts references too. The byte budget counts fetched bytes once.
func VerifyGraph(ctx context.Context, source Source, root Descriptor, p Policy) (Inventory, error) {
	if source == nil || root != p.Root || p.Members <= 0 || p.MemberBytes <= 0 || p.TotalBytes <= 0 {
		return Inventory{}, ErrGraph
	}
	w := walk{ctx: ctx, open: source, policy: p, seen: make(map[string]Descriptor)}
	var ok bool
	switch root.MediaType {
	case Index, DockerList:
		ok = w.index(root)
	case Manifest, DockerManifest:
		ok = p.Platform == (Platform{}) && w.manifest(root)
	}
	if !ok || ctx.Err() != nil {
		return Inventory{}, ErrGraph
	}
	return w.result, nil
}

func (w *walk) fetch(d Descriptor, leaf bool) ([]byte, bool) {
	p := &w.policy
	if w.ctx.Err() != nil || p.Members <= 0 || d.Size < 0 || d.Size > p.MemberBytes || d.MediaType == "" || !validDigest(d.Digest) {
		return nil, false
	}
	p.Members--
	if prior, ok := w.seen[d.Digest]; ok {
		return nil, leaf && prior == d
	}
	if d.Size > p.TotalBytes {
		return nil, false
	}
	p.TotalBytes -= d.Size
	r, media, e := w.open(w.ctx, d)
	if r == nil {
		return nil, false
	}
	if e != nil || media != d.MediaType {
		r.Close()
		return nil, false
	}
	var b bytes.Buffer
	h := sha256.New()
	var dst io.Writer = h
	if !leaf {
		dst = io.MultiWriter(h, &b)
	}
	n, e := bounded.Copy(w.ctx, dst, r, d.Size)
	if r.Close() != nil || e != nil || n != d.Size || fmt.Sprintf("sha256:%x", h.Sum(nil)) != d.Digest {
		return nil, false
	}
	w.seen[d.Digest] = d
	w.result.members = append(w.result.members, d)
	return b.Bytes(), true
}
func validDigest(s string) bool {
	if len(s) != 71 || !strings.HasPrefix(s, "sha256:") {
		return false
	}
	for _, r := range s[7:] {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

type object = map[string]any

func fields(m object, allowed ...string) bool {
	for k := range m {
		if k == "annotations" {
			a, ok := m[k].(object)
			if !ok {
				return false
			}
			for _, v := range a {
				if _, ok := v.(string); !ok {
					return false
				}
			}
		} else if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}
func (w *walk) document(d Descriptor) (object, bool) {
	b, ok := w.fetch(d, false)
	if !ok {
		return nil, false
	}
	m, e := strictjson.DecodeObject(b, strictjson.Limits{MaxBytes: w.policy.MemberBytes, MaxDepth: 16})
	return m, e == nil && m["schemaVersion"] == json.Number("2") && m["mediaType"] == d.MediaType
}
func descriptor(v any, extra ...string) (Descriptor, bool) {
	m, ok := v.(object)
	if !ok || !fields(m, append(extra, "digest", "mediaType", "size")...) {
		return Descriptor{}, false
	}
	digest, _ := m["digest"].(string)
	media, _ := m["mediaType"].(string)
	number, _ := m["size"].(json.Number)
	size, e := number.Int64()
	return Descriptor{digest, media, size}, e == nil && size >= 0 && media != "" && validDigest(digest)
}

func (w *walk) index(d Descriptor) bool {
	selection := w.policy.Platform
	if selection.OS == "" || selection.Architecture == "" {
		return false
	}
	m, ok := w.document(d)
	if !ok || !fields(m, "schemaVersion", "mediaType", "manifests") {
		return false
	}
	children, _ := m["manifests"].([]any)
	if len(children) > w.policy.Members {
		return false
	}
	matches := 0
	for _, v := range children {
		child, ok := descriptor(v, "platform")
		if !ok || child.MediaType != Manifest && child.MediaType != DockerManifest {
			return false
		}
		p, ok := v.(object)["platform"].(object)
		if !ok || !fields(p, "os", "architecture", "variant") {
			return false
		}
		os, _ := p["os"].(string)
		arch, _ := p["architecture"].(string)
		variant, has := p["variant"].(string)
		if os == "" || arch == "" {
			return false
		}
		if _, exists := p["variant"]; exists && !has {
			return false
		}
		if (Platform{os, arch, variant}) == selection {
			matches++
		}
		if !w.manifest(child) {
			return false
		}
	}
	return matches == 1
}
func (w *walk) manifest(d Descriptor) bool {
	m, ok := w.document(d)
	if !ok || !fields(m, "schemaVersion", "mediaType", "config", "layers", "artifactType", "subject") {
		return false
	}
	p := w.policy
	if art, exists := m["artifactType"]; exists || p.ArtifactType != "" {
		if p.ArtifactType == "" || art != p.ArtifactType {
			return false
		}
	}
	subject := p.Subject.Root()
	if v, exists := m["subject"]; exists || subject != (Descriptor{}) {
		ref, ok := descriptor(v)
		if !ok || ref != subject {
			return false
		}
	}
	cfg, ok := descriptor(m["config"], "artifactType")
	if !ok || !slices.Contains(p.Configs, cfg.MediaType) {
		return false
	}
	if a, exists := m["config"].(object)["artifactType"]; exists && (p.ArtifactType == "" || a != p.ArtifactType) {
		return false
	}
	layers, _ := m["layers"].([]any)
	if len(layers) == 0 || len(layers) >= p.Members {
		return false
	}
	if _, ok = w.fetch(cfg, true); !ok {
		return false
	}
	seen := map[string]bool{cfg.Digest: true}
	for _, v := range layers {
		layer, ok := descriptor(v)
		if !ok || seen[layer.Digest] || !slices.Contains(p.Layers, layer.MediaType) {
			return false
		}
		seen[layer.Digest] = true
		if _, ok = w.fetch(layer, true); !ok {
			return false
		}
	}
	return true
}
