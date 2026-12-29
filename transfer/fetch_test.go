package transfer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/stanimirivanov/deployment-primitives/transfer"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type round func(*http.Request) (*http.Response, error)

func (f round) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type body struct {
	io.Reader
	closed bool
}

func (b *body) Close() error {
	if b.closed {
		panic("second close")
	}
	b.closed = true
	return nil
}
func TestRedirect(t *testing.T) {
	for _, tc := range []struct {
		host, data string
		calls      int
		ok         bool
	}{
		{"cdn", "abc", 2, true}, {"unknown", "abc", 1, false}, {"cdn", "ab", 2, false}, {"cdn", "abcd", 2, false}, {"cdn", "abc", 2, true},
	} {
		var bodies []*body
		var deadline time.Time
		tr := round(func(r *http.Request) (*http.Response, error) {
			d, ok := r.Context().Deadline()
			if !ok || (!deadline.IsZero() && !deadline.Equal(d)) {
				t.Fatal("deadline")
			}
			deadline = d
			b := &body{Reader: strings.NewReader(tc.data)}
			bodies = append(bodies, b)
			if r.Host == "origin" {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://" + tc.host + "/private"}}, Body: b}, nil
			}
			if r.Host != "cdn" || r.Header.Get("Authorization") != "" {
				t.Fatal("authority")
			}
			return &http.Response{StatusCode: 200, ContentLength: 3, Body: b}, nil
		})
		src := transfer.Source{URL: "https://origin/start", Allow: func(u url.URL) bool { return u.Host == "origin" || u.Host == "cdn" }, Authorization: "synthetic"}
		got, err := transfer.Fetch(t.Context(), tr, src, transfer.Limits{Bytes: 3, Timeout: time.Second, Redirects: 1})
		if (err == nil) != tc.ok || len(bodies) != tc.calls || tc.ok && string(got) != "abc" || !tc.ok && (got != nil || strings.Contains(err.Error(), "private")) {
			t.Fatal(tc, err)
		}
		for _, b := range bodies {
			if !b.closed {
				t.Fatal("leak")
			}
		}
	}
}

type stalled chan struct{}

func (s stalled) Read([]byte) (int, error) { <-s; return 0, io.EOF }
func (s stalled) Close() error             { close(s); return nil }
func TestStall(t *testing.T) {
	s := make(stalled)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr := round(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: s}, nil
	})
	got, err := transfer.Fetch(ctx, tr, transfer.Source{URL: "https://origin", Allow: func(url.URL) bool { return true }}, transfer.Limits{Bytes: 1, Timeout: 50 * time.Millisecond})
	if err == nil || got != nil {
		t.Fatal("late success")
	}
	select {
	case <-s:
	default:
		t.Fatal("body not closed")
	}
}

func TestPrivateSource(t *testing.T) {
	src := transfer.Source{URL: "https://origin/?private", Authorization: "private"}
	var log bytes.Buffer
	slog.New(slog.NewJSONHandler(&log, nil)).Info("transfer", "source", src)
	raw, err := json.Marshal(src)
	if err != nil || strings.Contains(fmt.Sprintf("%v %+v %#v %s %q %x", src, src, src, src, src, src)+string(raw)+log.String(), "private") {
		t.Fatal("source details visible or encoding failed")
	}
}
