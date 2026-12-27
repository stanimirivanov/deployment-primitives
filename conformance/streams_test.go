package conformance_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"reflect"
	"syscall"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/bounded"
)

func reviewed(t *testing.T, path, digest string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		t.Fatal("unreviewed fixture", path)
	}
	return data
}

func TestBoundedInput(t *testing.T) {
	raw := reviewed(t, "../contracts/bounded-input-v1.json", "ed9fd8cd6d5bd20baa9063b93854b2aa62fabd9fce594545be962106bd05e0ec")
	reviewed(t, "sample.json", "d9e4430d762d26f1aaa40815ea1c8edaa1e358617e3e20e691ffbc63add83a4b")
	var fixture struct {
		Version string `json:"version"`
		Limit   int64  `json:"limit"`
		Cases   map[string]struct {
			Input    string            `json:"input_hex"`
			Expected map[string]string `json:"expected"`
		} `json:"cases"`
	}
	if json.Unmarshal(raw, &fixture) != nil || fixture.Version != "bounded-input/v1" || fixture.Limit != 4 || len(fixture.Cases) != 4 {
		t.Fatal("invalid fixture")
	}
	for name, size := range map[string]int{"empty": 0, "below": 3, "exact": 4, "overflow": 5} {
		c, ok := fixture.Cases[name]
		data, err := hex.DecodeString(c.Input)
		if !ok || err != nil || len(data) != size || hex.EncodeToString(data) != c.Input {
			t.Fatal("invalid input", name)
		}
		got, err := bounded.Read(bytes.NewReader(data), fixture.Limit)
		if size > 4 {
			if !errors.Is(err, bounded.ErrTooLarge) || got != nil || !reflect.DeepEqual(c.Expected, map[string]string{"status": "too_large"}) {
				t.Fatal("invalid refusal", name)
			}
		} else if err != nil || !bytes.Equal(data, got) || !reflect.DeepEqual(c.Expected, map[string]string{"status": "ok", "payload_hex": c.Input}) {
			t.Fatal("invalid result", name)
		}
	}
}

type streamCase struct {
	Size     *int   `json:"size"`
	Delta    int    `json:"limit_delta"`
	First    int    `json:"first_read"`
	Then     string `json:"then"`
	Expected string `json:"expected"`
}

type splitReader struct {
	*bytes.Reader
	test     *testing.T
	limit    int
	scenario streamCase
	events   []any
}

func (r *splitReader) Read(p []byte) (int, error) {
	if len(p) > r.limit+1-int(r.Size())+r.Len() {
		r.test.Fatal("read requested beyond detection byte")
	}
	if len(r.events) == 0 && r.scenario.First > 0 {
		p = p[:min(len(p), r.scenario.First)]
	}
	if len(r.events) == 1 && r.scenario.Then != "" {
		r.events = append(r.events, r.scenario.Then)
		if r.scenario.Then == "EINTR" {
			return 0, syscall.EINTR
		}
		return 0, syscall.EIO
	}
	n, err := r.Reader.Read(p)
	r.events = append(r.events, n)
	return n, err
}

func TestStreams(t *testing.T) {
	raw := reviewed(t, "../contracts/bounded-stream-v1.json", "58978def756918b5b28de21798bda41f18924f938c1b65d2d6d2b55716fe500b")
	var fixture struct {
		Version string                `json:"version"`
		Limits  []int                 `json:"limits"`
		Pattern string                `json:"repeat_hex"`
		Cases   map[string]streamCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	pattern, err := hex.DecodeString(fixture.Pattern)
	if err != nil || string(pattern) != "DP02-private\x00\xff\r\n" || fixture.Version != "bounded-stream/v1" || !reflect.DeepEqual(fixture.Limits, []int{65536, 16777216, 33554432}) || len(fixture.Cases) != 8 {
		t.Fatal("invalid stream fixture")
	}
	data := bytes.Repeat(pattern, ((32<<20)+8192)/len(pattern))
	for _, limit := range fixture.Limits {
		for name, c := range fixture.Cases {
			t.Run(fmt.Sprintf("%d/%s", limit, name), func(t *testing.T) {
				size := limit + c.Delta
				if c.Size != nil {
					size = *c.Size
				}
				r := &splitReader{Reader: bytes.NewReader(data[:size]), test: t, limit: limit, scenario: c}
				got, err := bounded.Read(r, int64(limit))
				consumed := min(size, limit+1)
				switch c.Expected {
				case "same_bytes":
					if err != nil || !bytes.Equal(got, data[:size]) {
						t.Fatalf("payload differs: %v", err)
					}
				case "too_large":
					if !errors.Is(err, bounded.ErrTooLarge) || got != nil {
						t.Fatal("expected overflow")
					}
				case "io_error":
					consumed = 17
					if !errors.Is(err, syscall.EIO) || got != nil {
						t.Fatal("expected EIO")
					}
				default:
					t.Fatal("unknown expectation")
				}
				if size-r.Len() != consumed {
					t.Fatal("unexpected stream consumption")
				}
				events := map[string][]any{"empty": {0}, "short": {17, 14, 0}, "interrupted": {17, "EINTR", 14, 0}, "io_error": {17, "EIO"}}
				if want, ok := events[name]; ok && !reflect.DeepEqual(r.events, want) {
					t.Fatalf("read events %v", r.events)
				}
			})
		}
	}
}
