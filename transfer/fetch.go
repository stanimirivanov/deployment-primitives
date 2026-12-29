// Package transfer fetches one bounded HTTPS representation through an explicit transport.
package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/stanimirivanov/deployment-primitives/bounded"
)

type Source struct {
	URL string
	// Allow must approve each resolved destination before contact.
	Allow func(url.URL) bool
	// Authorization applies only to the initial origin, until an origin change.
	Authorization string
}

// Format keeps private locations and authorization out of diagnostics.
func (Source) Format(w fmt.State, _ rune)   { fmt.Fprint(w, "[redacted source]") }
func (Source) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type Limits struct {
	Bytes     int64
	Timeout   time.Duration
	Redirects int
}

var ErrTransfer = errors.New("transfer refused")

// Fetch requires a context-aware RoundTripper with a Close that interrupts
// blocked reads. It neither follows redirects inside a client nor uses defaults.
func Fetch(ctx context.Context, client http.RoundTripper, source Source, limits Limits) ([]byte, error) {
	if client == nil || source.Allow == nil || limits.Bytes < 0 || limits.Timeout <= 0 || limits.Redirects < 0 {
		return nil, ErrTransfer
	}
	ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	u, err := url.Parse(source.URL)
	for remaining := limits.Redirects; ; remaining-- {
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || ctx.Err() != nil || !source.Allow(*u) {
			return nil, ErrTransfer
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil || ctx.Err() != nil {
			return nil, ErrTransfer
		}
		req.Header.Set("Accept-Encoding", "identity")
		if source.Authorization != "" {
			req.Header.Set("Authorization", source.Authorization)
		}
		res, err := client.RoundTrip(req)
		if res == nil || res.Body == nil {
			return nil, ErrTransfer
		}
		if err != nil || ctx.Err() != nil {
			res.Body.Close()
			return nil, ErrTransfer
		}
		switch res.StatusCode {
		case 301, 302, 303, 307, 308:
			locations := res.Header.Values("Location")
			if res.Body.Close() != nil || remaining == 0 || len(locations) != 1 || locations[0] == "" {
				return nil, ErrTransfer
			}
			next, e := u.Parse(locations[0])
			if e != nil {
				return nil, ErrTransfer
			}
			if next.Host != u.Host {
				source.Authorization = ""
			}
			u = next
		case 200:
			return read(ctx, res, limits.Bytes)
		default:
			res.Body.Close()
			return nil, ErrTransfer
		}
	}
}

func read(ctx context.Context, r *http.Response, max int64) ([]byte, error) {
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { r.Body.Close(); close(closed) })
	var buf bytes.Buffer
	size := r.ContentLength
	lengths := r.Header.Values("Content-Length")
	valid := size >= -1 && size <= max && !r.Uncompressed && len(r.Header.Values("Content-Encoding")) == 0 && len(r.Header.Values("Content-Range")) == 0 &&
		(len(lengths) == 0 || len(lengths) == 1 && size >= 0 && lengths[0] == strconv.FormatInt(size, 10))
	if valid {
		n, err := bounded.Copy(ctx, &buf, r.Body, max)
		valid = err == nil && (size < 0 || size == n)
	}
	if !stop() {
		<-closed
		return nil, ErrTransfer
	}
	if r.Body.Close() != nil || ctx.Err() != nil || !valid {
		return nil, ErrTransfer
	}
	return buf.Bytes(), nil
}
