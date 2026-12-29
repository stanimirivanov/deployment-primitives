package inputset_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/custody"
	"github.com/stanimirivanov/deployment-primitives/inputset"
	"github.com/stanimirivanov/deployment-primitives/strictjson"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func inputs(t *testing.T) (*os.Root, []inputset.Entry, inputset.Limits) {
	t.Helper()
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { must(t, root.Close()) })
	must(t, root.Mkdir("release", 0700))
	must(t, root.WriteFile("release/tool", []byte("abc"), 0500))
	must(t, root.WriteFile("private", []byte("hello"), 0600))
	length := int64(5)
	return root, []inputset.Entry{
		{Name: "release/tool", SHA256: sha256.Sum256([]byte("abc")), MaxBytes: 3},
		{Name: "private", SHA256: sha256.Sum256([]byte("hello")), Size: &length, MaxBytes: 10},
	}, inputset.Limits{Members: 2, Bytes: 8}
}

func TestWarmVerification(t *testing.T) {
	root, entries, limits := inputs(t)
	set, err := inputset.Verify(t.Context(), root, entries, limits)
	must(t, err)
	defer set.Close()
	must(t, root.WriteFile("private", []byte("HELLO"), 0600))
	for range 2 {
		r, err := set.Open("private")
		must(t, err)
		if _, ok := r.(io.Writer); ok {
			t.Fatal("writable snapshot")
		}
		data, err := io.ReadAll(r)
		must(t, err)
		must(t, r.Close())
		if string(data) != "hello" {
			t.Fatal("verified content changed")
		}
	}
	if r, err := set.Open("release/./tool"); r != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("name alias accepted")
	}
	refuse(t, t.Context(), root, entries, limits, inputset.ErrDigest, 1)
	must(t, root.WriteFile("private", []byte("hello"), 0600))
	restored, err := inputset.Verify(t.Context(), root, entries, limits)
	must(t, err)
	must(t, restored.Close())
}

func refuse(t *testing.T, ctx context.Context, root *os.Root, entries []inputset.Entry, limits inputset.Limits, want error, index int) {
	t.Helper()
	set, err := inputset.Verify(ctx, root, entries, limits)
	failure, ok := errors.AsType[*inputset.Error](err)
	if set != nil || !errors.Is(err, want) || !ok || failure.Index != index || strings.Contains(err.Error(), "private") {
		t.Fatalf("expected refusal %v at %d, got set=%t err=%v", want, index, set != nil, err)
	}
}

func TestValidateBeforeOpening(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]inputset.Entry, *inputset.Limits)
		index  int
	}{
		{"member count", func(_ []inputset.Entry, l *inputset.Limits) { l.Members = 1 }, -1},
		{"negative aggregate", func(_ []inputset.Entry, l *inputset.Limits) { l.Bytes = -1 }, -1},
		{"negative maximum", func(e []inputset.Entry, _ *inputset.Limits) { e[1].MaxBytes = -1 }, 1},
		{"negative exact", func(e []inputset.Entry, _ *inputset.Limits) { *e[1].Size = -1 }, 1},
		{"exact exceeds maximum", func(e []inputset.Entry, _ *inputset.Limits) { *e[1].Size = 11 }, 1},
		{"overflow", func(e []inputset.Entry, l *inputset.Limits) {
			l.Bytes = math.MaxInt64
			e[0].MaxBytes = math.MaxInt64
			e[0].Size = &e[0].MaxBytes
		}, 1},
		{"duplicate", func(e []inputset.Entry, _ *inputset.Limits) { e[1].Name = e[0].Name }, 1},
		{"traversal", func(e []inputset.Entry, _ *inputset.Limits) { e[1].Name = "../private" }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, entries, limits := inputs(t)
			must(t, root.Remove("release/tool"))
			tc.change(entries, &limits)
			refuse(t, t.Context(), root, entries, limits, fs.ErrInvalid, tc.index)
		})
	}
}

func TestRefuseLastMember(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*os.Root, []inputset.Entry, *inputset.Limits) error
		want   error
	}{
		{"missing", func(r *os.Root, _ []inputset.Entry, _ *inputset.Limits) error { return r.Remove("private") }, fs.ErrNotExist},
		{"truncate", func(r *os.Root, e []inputset.Entry, _ *inputset.Limits) error {
			e[1].SHA256 = sha256.Sum256([]byte("hell"))
			return r.WriteFile("private", []byte("hell"), 0600)
		}, io.ErrUnexpectedEOF},
		{"extra", func(r *os.Root, e []inputset.Entry, _ *inputset.Limits) error { *e[1].Size = 4; return nil }, bounded.ErrTooLarge},
		{"member cap", func(r *os.Root, e []inputset.Entry, _ *inputset.Limits) error {
			e[1].Size = nil
			e[1].MaxBytes = 4
			return nil
		}, bounded.ErrTooLarge},
		{"total cap", func(r *os.Root, e []inputset.Entry, l *inputset.Limits) error { l.Bytes = 7; return nil }, bounded.ErrTooLarge},
		{"link", func(r *os.Root, e []inputset.Entry, _ *inputset.Limits) error {
			e[1].Name = "alias"
			return r.Symlink("private", "alias")
		}, custody.ErrUnsafe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, entries, limits := inputs(t)
			must(t, tc.change(root, entries, &limits))
			refuse(t, t.Context(), root, entries, limits, tc.want, 1)
			if _, err := root.Stat("."); err != nil {
				t.Fatal("borrowed root closed")
			}
		})
	}
}

func TestCancellationAndCleanup(t *testing.T) {
	root, entries, limits := inputs(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	refuse(t, ctx, root, entries, limits, context.Canceled, -1)

	// Force late refusal repeatedly and check the process's descriptor budget.
	descriptors := func() int {
		files, err := os.ReadDir("/proc/self/fd")
		must(t, err)
		return len(files)
	}
	before := descriptors()
	entries[1].SHA256 = [32]byte{}
	for range 20 {
		refuse(t, t.Context(), root, entries, limits, inputset.ErrDigest, 1)
	}
	if after := descriptors(); after > before {
		t.Fatalf("open descriptors grew from %d to %d", before, after)
	}
}

func TestLifetime(t *testing.T) {
	root, entries, limits := inputs(t)
	set, err := inputset.Verify(t.Context(), root, entries, limits)
	must(t, err)
	a, err := set.Open("release/tool")
	must(t, err)
	b, err := set.Open("release/tool")
	must(t, err)
	data, err := io.ReadAll(a)
	must(t, err)
	if string(data) != "abc" {
		t.Fatal("reader crossed member boundary")
	}
	must(t, a.Close())
	if _, err := a.Read(make([]byte, 1)); !errors.Is(err, fs.ErrClosed) {
		t.Fatal(err)
	}
	var first [1]byte
	if n, err := b.Read(first[:]); n != 1 || err != nil || first[0] != 'a' {
		t.Fatal("closing one view affected another")
	}
	must(t, set.Close())
	must(t, set.Close())
	if _, err := b.Read(make([]byte, 1)); !errors.Is(err, fs.ErrClosed) {
		t.Fatal(err)
	}
	must(t, b.Close())
	if r, err := set.Open("private"); r != nil || !errors.Is(err, fs.ErrClosed) {
		t.Fatal("opened closed set")
	}
}

func TestSetCloseOverridesEOF(t *testing.T) {
	root, entries, _ := inputs(t)
	must(t, root.WriteFile("empty", nil, 0600))
	entries = append(entries, inputset.Entry{Name: "empty", SHA256: sha256.Sum256(nil)})
	set, err := inputset.Verify(t.Context(), root, entries, inputset.Limits{Members: 3, Bytes: 8})
	must(t, err)
	defer set.Close()
	empty, err := set.Open("empty")
	must(t, err)
	defer empty.Close()
	exhausted, err := set.Open("release/tool")
	must(t, err)
	defer exhausted.Close()
	data, err := io.ReadAll(exhausted)
	must(t, err)
	if string(data) != "abc" {
		t.Fatal("unexpected data before close")
	}
	must(t, set.Close())
	for name, r := range map[string]io.Reader{"empty": empty, "exhausted": exhausted} {
		t.Run(name, func(t *testing.T) {
			if n, err := r.Read(make([]byte, 1)); n != 0 || !errors.Is(err, fs.ErrClosed) {
				t.Errorf("Read after set close returned %d, %v", n, err)
			}
			if data, err := io.ReadAll(r); len(data) != 0 || !errors.Is(err, fs.ErrClosed) {
				t.Errorf("ReadAll after set close returned %d bytes, %v", len(data), err)
			}
		})
	}
}

func TestExactEmpty(t *testing.T) {
	root, _, _ := inputs(t)
	must(t, root.WriteFile("empty", nil, 0600))
	var zero int64
	e := inputset.Entry{Name: "empty", SHA256: sha256.Sum256(nil), Size: &zero}
	set, err := inputset.Verify(t.Context(), root, []inputset.Entry{e}, inputset.Limits{Members: 1})
	must(t, err)
	defer set.Close()
	r, err := set.Open("empty")
	must(t, err)
	defer r.Close()
	data, err := io.ReadAll(r)
	must(t, err)
	if len(data) != 0 {
		t.Fatal("unexpected data")
	}
}

// A missing final newline leaves valid JSON but changes the reviewed selection.
func TestCompleteSelectionBeforeUse(t *testing.T) {
	root, entries, limits := inputs(t)
	const complete = "{}\n"
	size := int64(len(complete))
	entries[1] = inputset.Entry{Name: "private", SHA256: sha256.Sum256([]byte(complete)), Size: &size, MaxBytes: size}
	uses := 0
	use := func() error {
		set, err := inputset.Verify(t.Context(), root, entries, limits)
		if err != nil {
			if set != nil {
				t.Fatal("partial selection escaped")
			}
			return err
		}
		defer set.Close()
		r, err := set.Open("private")
		must(t, err)
		raw, err := bounded.Read(r, size)
		must(t, err)
		must(t, r.Close())
		_, err = strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: size, MaxDepth: 1})
		must(t, err)
		uses++
		return nil
	}
	for _, step := range []struct {
		name, data string
		want       error
		uses       int
	}{
		{"cold incomplete", "{}", io.ErrUnexpectedEOF, 0},
		{"complete", complete, nil, 1},
		{"warm complete", complete, nil, 2},
		{"warm incomplete", "{}", io.ErrUnexpectedEOF, 2},
		{"restored", complete, nil, 3},
	} {
		must(t, root.WriteFile("private", []byte(step.data), 0600))
		if err := use(); !errors.Is(err, step.want) || uses != step.uses {
			t.Fatalf("%s: got %v and %d uses, want %v and %d", step.name, err, uses, step.want, step.uses)
		}
	}
}
