package reporting_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/inputset"
	"github.com/stanimirivanov/deployment-primitives/manifest"
	"github.com/stanimirivanov/deployment-primitives/process"
)

// A recorded renderer and validator speak the same fixture protocol as
// manifest/render_test.go. The held renderer announces its PID before cancellation.
func TestMain(m *testing.M) {
	switch os.Args[0] {
	case "child":
		if os.WriteFile("started", []byte("yes"), 0600) != nil {
			os.Exit(3)
		}
		fmt.Print("ok")
	case "helm":
		b, err := os.ReadFile("chart/templates/resource.yaml")
		if err != nil {
			os.Exit(4)
		}
		if strings.HasPrefix(string(b), "/") {
			f, err := os.OpenFile(string(b), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				os.Exit(5)
			}
			_, err = fmt.Fprintln(f, os.Getpid())
			if f.Close() != nil || err != nil {
				os.Exit(5)
			}
			fmt.Print("private-output")
			time.Sleep(15 * time.Second)
			os.Exit(6)
		}
		os.Stdout.Write(b)
	case "kubeconform":
		fmt.Print(`{"summary":{"valid":1,"invalid":0,"errors":0,"skipped":0}}`)
	default:
		os.Exit(m.Run())
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func reason(t *testing.T, err, kind, cause error) {
	t.Helper()
	if !errors.Is(err, kind) || !errors.Is(err, cause) {
		t.Error("lost identity")
	}
	msg := fmt.Sprint(err)
	if strings.Contains(msg, "private-") {
		t.Error("disclosed private detail")
	}
	if n := strings.Count(msg, kind.Error()); n != 1 {
		t.Errorf("public reason count %d, want 1", n)
	}
}

func TestH1(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	check(t, err)
	file, err := os.Open(exe)
	check(t, err)
	defer file.Close()
	spec := process.Spec{Executable: file, Timeout: 5 * time.Second, Cleanup: time.Second, MaxStdout: 16, MaxStderr: 256}
	spec = spec.WithInvocation([]string{"child"}, dir, nil, nil)
	for _, tc := range []struct {
		name  string
		cause error
	}{
		{"inherited", process.ErrCleanup}, {"private", errors.New("private-cause")}, {"expired", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ctx context.Context
			if tc.cause == context.DeadlineExceeded {
				c, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
				defer stop()
				ctx = c
			} else {
				c, cancel := context.WithCancelCause(t.Context())
				cancel(tc.cause)
				ctx = c
			}
			var before, after syscall.Rusage
			check(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &before))
			result, err := process.Run(ctx, spec)
			check(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &after))
			e := result.Evidence
			if before != after || e.Authorized || e.Created != process.No || e.Executed != process.No || !e.CleanupConfirmed || result.Stdout() != nil {
				t.Error("unexpected child activity, output or cleanup")
			}
			if _, err := os.Stat(filepath.Join(dir, "started")); !errors.Is(err, os.ErrNotExist) {
				t.Error("child started")
			}
			// Deliberately drop the cause only in the observer control.
			if os.Getenv("H1_LOSE_CAUSE") == "1" && tc.name == "inherited" {
				err = ctx.Err()
			}
			reason(t, err, ctx.Err(), tc.cause)
		})
	}
	t.Run("restored", func(t *testing.T) {
		out, err := process.Run(t.Context(), spec)
		check(t, err)
		b, err := os.ReadFile(filepath.Join(dir, "started"))
		check(t, err)
		if string(b) != "yes" || string(out.Stdout()) != "ok" || out.Evidence.Completed != process.Yes || !out.Evidence.CleanupConfirmed {
			t.Fatal("child did not complete cleanly")
		}
	})
}

func TestH1Manifest(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	check(t, err)
	defer root.Close()
	exe, err := os.Executable()
	check(t, err)
	bin, err := os.ReadFile(exe)
	check(t, err)
	put := func(name string, b []byte) inputset.Entry {
		check(t, os.WriteFile(filepath.Join(dir, name), b, 0600))
		return inputset.Entry{Name: name, SHA256: sha256.Sum256(b), MaxBytes: 32 << 20}
	}
	typ := manifest.Type{APIVersion: "v1", Kind: "Namespace"}
	tools := manifest.Toolset{Root: root, Renderer: put("helm", bin), Kubeconform: put("check", bin), Schemas: map[manifest.Type]inputset.Entry{typ: put("schema", []byte("{}"))}, Limits: inputset.Limits{Members: 3, Bytes: 64 << 20}}
	id := manifest.Identity{APIVersion: "v1", Kind: "Namespace", Name: "demo"}
	p := manifest.Profile{Engine: "helm", Kubernetes: "1.35.0", Expected: []manifest.Identity{id}, Timeout: 8 * time.Second, Cleanup: time.Second, MaxBytes: 1 << 20}
	ready := filepath.Join(dir, "ready")
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done := make(chan int, 1)
	go func() {
		for ctx.Err() == nil {
			var pid int
			if b, err := os.ReadFile(ready); err == nil {
				if _, err := fmt.Sscan(string(b), &pid); err == nil && pid > 0 && b[len(b)-1] == '\n' {
					cancel(process.ErrCleanup)
					done <- pid
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
		done <- 0
	}()
	docs, err := manifest.RenderChecked(ctx, tools, []byte(ready), p)
	cancel(nil)
	pid := <-done
	if pid == 0 || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || docs != nil {
		t.Error("renderer start, reaping or withheld output unconfirmed")
	}
	reason(t, err, context.Canceled, process.ErrCleanup)
	t.Run("restored", func(t *testing.T) {
		docs, err := manifest.RenderChecked(t.Context(), tools, []byte("apiVersion: v1\nkind: Namespace\nmetadata: {name: demo}\n"), p)
		check(t, err)
		if len(docs) != 1 || docs[0].Identity != id || string(docs[0].JSON()) != `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"demo"}}` {
			t.Fatal("wrong restored inventory")
		}
	})
}
