package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstalledComparison(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "conformance")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	sample, err := os.ReadFile("../../conformance/sample.json")
	if err != nil {
		t.Fatal(err)
	}
	compare := func(t *testing.T, data []byte, code int, stdout, stderr string) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "observed.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, "observed.json")
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/nonexistent"}
		var out, diagnostic bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostic
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || out.String() != stdout || diagnostic.String() != stderr {
			t.Fatalf("got %v stdout %q stderr %q", err, out.String(), diagnostic.String())
		}
	}
	compare(t, sample, 0, "bounded-input/v1: 4 cases matched\n", "")
	for _, tc := range []struct{ name, from, to, reason string }{
		{"empty", `"payload_hex": ""`, `"payload_hex": "00"`, "empty: result differs"},
		{"below", "4100ff", "4101ff", "below: result differs"},
		{"exact", "41000d0a", "41000a", "exact: result differs"},
		{"overflow", `"too_large"`, `"ok","payload_hex":"41000d0aff"`, "overflow: result differs"},
		{"unexpected payload", `"too_large"`, `"too_large","payload_hex":""`, "overflow: result differs"},
		{"null", `"payload_hex": ""`, `"payload_hex": null`, "empty: result differs"},
		{"missing", `"overflow": {"status": "too_large"},`, "", "expected exactly the v1 cases"},
		{"extra", `"cases": {`, `"cases": {"x": {},`, "expected exactly the v1 cases"},
		{"duplicate", `"cases": {`, `"cases": {"exact": {},`, "duplicate key"},
		{"nested duplicate", `"too_large"`, `"too_large","stat\u0075s":"too_large"`, "duplicate key"},
		{"extra field", `"cases"`, `"limit":4,"cases"`, "unexpected fields"},
		{"version", "bounded-input/v1", "bounded-input/v2", "unsupported version"},
		{"case alias", `"version"`, `"Version"`, "unsupported version"},
		{"trailing", "}\n}", "}\n} {}", "invalid observations"},
		{"invalid UTF-8", "4100ff", "\xff", "invalid observations"},
		{"oversized", "4100ff", string(bytes.Repeat([]byte("a"), 65536)), "cannot read observations"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := bytes.Replace(sample, []byte(tc.from), []byte(tc.to), 1)
			if bytes.Equal(data, sample) {
				t.Fatal("mutation missed")
			}
			compare(t, data, 1, "", "comparison failed: "+tc.reason+"\n")
		})
	}
}

func TestAlteredFixture(t *testing.T) {
	// Rebuild with each damaged embedded contract in an isolated module.
	dir := t.TempDir()
	for _, name := range []string{"contracts", "cmd/conformance", "bounded"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS("../../"+name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go.mod", "conformance/sample.json"} {
		data, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "contracts/bounded-input-v1.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, from, to string }{
		{"limit", `"limit": 4`, `"limit": 5`},
		{"short overflow", "41000d0aff", "41000d0a"},
		{"inconsistent expectation", "41000d0a", "41000a0d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := bytes.Replace(raw, []byte(tc.from), []byte(tc.to), 1)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(t.TempDir(), "conformance")
			build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binary, "./cmd/conformance")
			build.Dir = dir
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build: %v %s", err, out)
			}
			cmd := exec.Command(binary, "sample.json")
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/nonexistent"}
			out, err := cmd.Output()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || len(out) != 0 || string(exit.Stderr) != "comparison failed: invalid fixture\n" {
				t.Fatalf("invalid fixture: %v %s", err, out)
			}
		})
	}
}
