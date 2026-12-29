package provenance_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/stanimirivanov/deployment-primitives/archive"
	"github.com/stanimirivanov/deployment-primitives/oci"
	"github.com/stanimirivanov/deployment-primitives/provenance"
	"github.com/stanimirivanov/deployment-primitives/transfer"
	"io"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

type recording map[string][]byte

func (r recording) RoundTrip(req *http.Request) (*http.Response, error) {
	b, ok := r[req.URL.Path]
	if !ok || req.Method != "GET" {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}, nil
}
func describe(b []byte, media string) oci.Descriptor {
	return oci.Descriptor{MediaType: media, Size: int64(len(b)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(b))}
}
func layer(t *testing.T, content string) []byte {
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	a := tar.NewWriter(g)
	if a.WriteHeader(&tar.Header{Name: "release", Size: int64(len(content))}) != nil {
		t.Fatal("header")
	}
	if _, err := io.WriteString(a, content); err != nil || a.Close() != nil || g.Close() != nil {
		t.Fatal("archive")
	}
	return b.Bytes()
}
func TestRecordedDistribution(t *testing.T) {
	for _, profile := range []struct{ repo, config, media string }{
		{"Perfeng", "application/vnd.perfeng.release.config.v2+json", "application/vnd.oci.image.layer.v1.tar+gzip"},
		{"FleetIQ", "application/vnd.cncf.helm.config.v1+json", "application/vnd.cncf.helm.chart.content.v1.tar+gzip"},
	} {
		t.Run(profile.repo, func(t *testing.T) {
			ctx := t.Context()
			cfg := describe([]byte("{}"), profile.config)
			original := layer(t, "ok")
			l := describe(original, profile.media)
			manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"digest":%q,"size":2,"mediaType":%q},"layers":[{"digest":%q,"size":%d,"mediaType":%q}]}`, oci.Manifest, cfg.Digest, cfg.MediaType, l.Digest, l.Size, l.MediaType))
			root := describe(manifest, oci.Manifest)
			records := recording{"/" + root.Digest: manifest, "/" + cfg.Digest: []byte("{}"), "/" + l.Digest: original}
			p := oci.Policy{Root: root, Configs: []string{profile.config}, Layers: []string{profile.media}, Members: 3, MemberBytes: 2048, TotalBytes: 4096}
			fetch := func(c context.Context, d oci.Descriptor) (io.ReadCloser, string, error) {
				b, e := transfer.Fetch(c, records, transfer.Source{URL: "https://recorded/" + d.Digest, Allow: func(u url.URL) bool { return u.Host == "recorded" }}, transfer.Limits{Bytes: d.Size, Timeout: time.Second})
				if e != nil {
					return nil, "", e
				}
				if d == l {
					var member string
					e = archive.Walk(c, bytes.NewReader(b), archive.Limits{Format: archive.TarGzip, Compressed: 2048, Expanded: 2048, Members: 1, Entry: 2}, func(n string, v []byte) error { member = n + string(v); return nil })
					if e != nil || member != "releaseok" {
						return nil, "", io.ErrUnexpectedEOF
					}
				}
				return io.NopCloser(bytes.NewReader(b)), d.MediaType, nil
			}
			proof := provenance.Facts{Digest: root.Digest, Repository: profile.repo, Revision: "r1", Builder: "workflow", Issued: time.Unix(100, 0)}
			verifier := func(c context.Context, b []byte) (provenance.Facts, error) {
				if string(b) != "recorded" {
					return provenance.Facts{}, io.ErrUnexpectedEOF
				}
				return proof, nil
			}
			for _, bad := range [][]byte{original[:len(original)-1], layer(t, "no")} {
				records["/"+l.Digest] = bad
				if _, e := oci.VerifyGraph(ctx, fetch, root, p); e == nil {
					t.Fatal("changed layer")
				}
			}
			records["/"+l.Digest] = original
			inv, e := oci.VerifyGraph(ctx, fetch, root, p)
			if e != nil || !slices.Equal(inv.Members(), []oci.Descriptor{root, cfg, l}) {
				t.Fatal(inv, e)
			}
			expected := provenance.Expected{Inventory: inv, Repository: profile.repo, Revision: "r1", Builder: "workflow", Earliest: time.Unix(99, 0), Latest: time.Unix(101, 0)}
			good := proof
			for i := range 10 {
				proof = good
				want := provenance.ErrMismatch
				v := verifier
				env := []byte("recorded")
				q := expected
				switch i {
				case 0, 9:
					want = nil
				case 1:
					proof.Digest = l.Digest
				case 2:
					proof.Repository = "other"
				case 3:
					proof.Revision = "old"
				case 4:
					proof.Builder = "other"
				case 5:
					proof.Issued = time.Unix(98, 0)
				case 6:
					v = nil
					want = provenance.ErrUnavailable
				case 7:
					env = nil
					want = provenance.ErrInvalid
				case 8:
					env = []byte("forged")
					want = provenance.ErrInvalid
				}
				got, err := provenance.VerifySubject(ctx, env, q, v)
				if err != want || err != nil && got != (provenance.Facts{}) || err == nil && got != good {
					t.Fatal(i, got, err)
				}
			}
		})
	}
}
