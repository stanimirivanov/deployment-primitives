package oci_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/stanimirivanov/deployment-primitives/oci"
	"io"
	"slices"
	"testing"
)

type store map[string][]byte

func (s store) put(media, body string) oci.Descriptor {
	d := oci.Descriptor{MediaType: media, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body))), Size: int64(len(body))}
	s[d.Digest] = []byte(body)
	return d
}
func (s store) open(_ context.Context, d oci.Descriptor) (io.ReadCloser, string, error) {
	b, ok := s[d.Digest]
	if !ok {
		return nil, "", io.ErrUnexpectedEOF
	}
	return io.NopCloser(bytes.NewReader(b)), d.MediaType, nil
}
func desc(d oci.Descriptor) string {
	return fmt.Sprintf(`{"mediaType":%q,"digest":%q,"size":%d}`, d.MediaType, d.Digest, d.Size)
}
func TestGraph(t *testing.T) {
	for _, types := range [][3]string{
		{oci.Manifest, "application/vnd.perfeng.release.config.v2+json", "application/vnd.oci.image.layer.v1.tar+gzip"},
		{oci.Manifest, "application/vnd.cncf.helm.config.v1+json", "application/vnd.cncf.helm.chart.content.v1.tar+gzip"},
		{oci.DockerManifest, "application/vnd.docker.container.image.v1+json", "application/vnd.docker.image.rootfs.diff.tar.gzip"},
	} {
		s := store{}
		cfg := s.put(types[1], "{}")
		layer := s.put(types[2], "data")
		manifest := func(layers string) oci.Descriptor {
			return s.put(types[0], fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":%s,"layers":[%s]}`, types[0], desc(cfg), layers))
		}
		m := manifest(desc(layer))
		index := func(child oci.Descriptor) oci.Descriptor {
			d := desc(child)
			return s.put(oci.Index, fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[%s,"platform":{"os":"linux","architecture":"amd64"}}]}`, oci.Index, d[:len(d)-1]))
		}
		root := index(m)
		want := []oci.Descriptor{root, m, cfg, layer}
		p := oci.Policy{Root: root, Platform: oci.Platform{OS: "linux", Architecture: "amd64"}, Configs: []string{types[1]}, Layers: []string{types[2]}, Members: 4, MemberBytes: 2048, TotalBytes: root.Size + m.Size + 6}
		run := func(d oci.Descriptor, q oci.Policy, open oci.Source, ok bool) {
			t.Helper()
			inv, err := oci.VerifyGraph(t.Context(), open, d, q)
			if (err == nil) != ok || ok && !slices.Equal(inv.Members(), want) || !ok && len(inv.Members()) != 0 {
				t.Fatal(types, inv, err)
			}
		}
		run(root, p, s.open, true)
		for i := range 7 {
			q := p
			switch i {
			case 0:
				q.Platform.OS = "other"
			case 1:
				q.Members--
			case 2:
				q.TotalBytes--
			case 3:
				q.MemberBytes = 1
			case 4:
				q.Configs = q.Layers
			case 5:
				q.Root = m
			case 6:
				q.Layers = nil
			}
			run(root, q, s.open, false)
		}
		for _, data := range []string{"dAta", "dat", "data!"} {
			s[layer.Digest] = []byte(data)
			run(root, p, s.open, false)
		}
		delete(s, layer.Digest)
		run(root, p, s.open, false)
		s[layer.Digest] = []byte("data")
		run(root, p, func(c context.Context, d oci.Descriptor) (io.ReadCloser, string, error) {
			r, _, e := s.open(c, d)
			return r, "text/plain", e
		}, false)
		for _, layers := range []string{"", desc(layer) + "," + desc(layer), desc(layer)[:len(desc(layer))-1] + "," + `"size":4}`} {
			bad := index(manifest(layers))
			q := p
			q.Root = bad
			q.Members = 10
			q.TotalBytes = 8192
			run(bad, q, s.open, false)
		}
		run(root, p, s.open, true)
	}
}

func TestReferrer(t *testing.T) {
	const bundle = "application/vnd.dev.sigstore.bundle.v0.3+json"
	s := store{}
	cfg := s.put("application/vnd.oci.empty.v1+json", "{}")
	blob := s.put("application/vnd.oci.image.layer.v1.tar+gzip", "blob")
	proof := s.put(bundle, "recorded")
	document := func(layer oci.Descriptor, extra string) oci.Descriptor {
		return s.put(oci.Manifest, fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":%s,"layers":[%s]%s}`, oci.Manifest, desc(cfg), desc(layer), extra))
	}
	root := document(blob, "")
	p := oci.Policy{Root: root, Configs: []string{cfg.MediaType}, Layers: []string{blob.MediaType}, MemberBytes: 2048, TotalBytes: 4096, Members: 3}
	inv, err := oci.VerifyGraph(t.Context(), s.open, root, p)
	if err != nil {
		t.Fatal(err)
	}
	inv.Members()[0] = blob
	p.Subject = inv
	p.ArtifactType = bundle
	p.Layers = []string{bundle}
	for _, subject := range []oci.Descriptor{root, blob, root} {
		p.Root = document(proof, fmt.Sprintf(`,"subject":%s,"artifactType":%q`, desc(subject), bundle))
		got, err := oci.VerifyGraph(t.Context(), s.open, p.Root, p)
		if (err == nil) != (subject == root) || err == nil && got.Root() != p.Root {
			t.Fatal(err, got)
		}
	}
}
