//go:build h7

package reporting_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestLive applies the frozen expectations to new observations. The historical
// report revision is never used as the identity of this checkout.
func TestLive(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	head := git("rev-parse", "HEAD")
	if head != os.Getenv("H7_SHA") || git("status", "--porcelain") != "" {
		t.Fatal("wrong or dirty checkout")
	}
	if runtime.Version() != "go1.27.3" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Getenv("GOPROXY") != "off" || os.Getenv("GOWORK") != "off" {
		t.Fatal("unexpected build environment")
	}
	fmt.Println("H7 source", head, git("rev-parse", "HEAD^{tree}"), runtime.Version(), runtime.GOOS, runtime.GOARCH)
	for file, want := range map[string]string{
		"docs/engineering-local/reporting/h6/record.json":                "5120c7d6524f1fbb05b696b08f7b212e7542e24160304830f095b91bcc9f7cac",
		"docs/engineering-local/reporting/h6/results.md":                 "090a4dbc616b936b7f19ae9fe3e332fc76990c1d9ac78b51dee1c7fbbba86316",
		"docs/engineering-local/reporting/h6/testdata/report_test.go":    "6d056afc9e4b5e0b6e7812ff6eed571980ecdf0647b572484b63e85ddfd183bd",
		"docs/engineering-local/reporting/testdata/cancellation_test.go": "3360d8afbe477acfd954f981fe23b309819f6419462299930b8c381ef1922d57",
		"go.mod":                  "5618c2ec8e46d7e8e905e852ae1cd35260ed2662967c5192d5a0adef4ed12c11",
		"go.sum":                  "850da09208eab8055c0f59560ea2765652eef3286db946406e7d48e698cb3c06",
		"manifest/native_test.go": "cef84f9d7faf3f00c6068b9c32baca205f79b197dffc9810192b26a61eceacdf",
	} {
		got := fmt.Sprintf("%x", sha256.Sum256(read(t, filepath.Join(root, file))))
		if got != want {
			t.Fatalf("changed input %s", file)
		}
		fmt.Println("H7 input", file, got)
	}
	dir := t.TempDir()
	native := os.Getenv("MANIFEST_NATIVE_ROOT")
	if !filepath.IsAbs(native) {
		t.Fatal("need staged native inputs")
	}
	changed := t.TempDir()
	for _, path := range []string{"helm", "kustomize", "kubeconform"} {
		if err := os.WriteFile(filepath.Join(changed, path), read(t, filepath.Join(native, path)), 0500); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(changed, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changed, "schemas/namespace_v1.json"), []byte("{}\n"), 0400); err != nil {
		t.Fatal(err)
	}
	invoke := func(name string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-json", "-run", "^TestLockedNative$", "./manifest")
		path := native
		switch name {
		case "fault":
			path = changed
		case "unavailable":
			path = ""
		}
		cmd.Env = append(os.Environ(), "MANIFEST_NATIVE_ROOT="+path)
		return cmd
	}
	var actual []run
	for _, name := range []string{"complete", "fault", "unavailable", "restored"} {
		cmd := invoke(name)
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		events, err := cmd.Output()
		if cmd.ProcessState == nil {
			t.Fatal(err)
		}
		code := cmd.ProcessState.ExitCode()
		if (name == "fault" && code != 1) || (name != "fault" && code != 0) {
			t.Fatalf("%s: unexpected exit %d: %s", name, code, stderr.String())
		}
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), events, 0600); err != nil {
			t.Fatal(err)
		}
		states, messages := observe(t, dir, name)
		verdict, gaps := decide(states)
		actual = append(actual, run{Scenario: name, Verdict: verdict, Exit: code, Outcomes: states, Gaps: gaps, Messages: messages})
	}
	// Recheck the human summary, expected messages, missing rows and terminal
	// actions using the same verifier as a local H6 replay.
	t.Setenv("H6_RUNS", dir)
	if !t.Run("reference", TestReport) || t.Failed() {
		return
	}
	for _, r := range actual {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("H7 control", string(data))
	}
	if git("status", "--porcelain") != "" || git("rev-parse", "HEAD") != head {
		t.Fatal("checkout changed")
	}
	fmt.Println("H7 controls verified", head)
}

// Preserve named outcomes without exposing test output, random fixture paths
// or timings. A missing child cannot borrow its parent's result.
func TestProfiles(t *testing.T) {
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	var first []string
	for _, suite := range []string{"root", "race"} {
		stream := json.NewDecoder(bytes.NewReader(read(t, filepath.Join(dir, suite))))
		var rows []string
		count := 0
		for {
			var e struct{ Package, Test, Action string }
			err := stream.Decode(&e)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			switch e.Action {
			case "fail", "build-fail":
				t.Fatalf("%s failed %s %s", suite, e.Package, e.Test)
			case "skip", "pass":
				if e.Test != "" {
					if e.Action == "skip" {
						t.Fatalf("skipped %s %s", e.Package, e.Test)
					}
					count++
				}
				rows = append(rows, e.Package+" "+e.Test+" "+e.Action)
			}
		}
		want := 460

		slices.Sort(rows)
		if count != want || len(slices.Compact(slices.Clone(rows))) != len(rows) {
			t.Fatalf("%s: got %d names, expected %d unique completions", suite, count, want)
		}
		if suite == "root" {
			first = rows
		}
		if suite == "race" && !slices.Equal(first, rows) {
			t.Fatal("race inventory differs")
		}
		for _, row := range rows {
			fmt.Println("H7 result", suite, row)
		}
		fmt.Printf("H7 inventory %s %d %d %x\n", suite, count, len(rows)-count, sha256.Sum256([]byte(strings.Join(rows, "\n")+"\n")))
	}
}

// Keep #57 visible. Only the four independently witnessed duplicate reasons
// qualify as the known failure. Any additional error invalidates this report.
func TestCancellationObservation(t *testing.T) {
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	status := strings.TrimSpace(string(read(t, filepath.Join(dir, "cancellation.exit"))))
	events := json.NewDecoder(bytes.NewReader(read(t, filepath.Join(dir, "cancellation"))))
	var duplicates, failed, restored []string
	for {
		var event struct{ Action, Test, Output, OutputType string }
		err := events.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch event.Action {
		case "skip", "build-fail":
			t.Fatal("missing cancellation evidence")
		case "fail":
			failed = append(failed, event.Test)
		case "pass":
			if strings.HasSuffix(event.Test, "/restored") {
				restored = append(restored, event.Test)
			}
		case "output":
			if event.OutputType == "error" || event.OutputType == "error-continue" {
				if !strings.HasSuffix(event.Output, ": public reason count 2, want 1\n") {
					t.Fatal("unexpected cancellation failure")
				}
				duplicates = append(duplicates, event.Test)
			}
		}
	}
	if !slices.Equal(restored, []string{"TestH1/restored", "TestH1Manifest/restored"}) {
		t.Fatal("restoration missing")
	}
	want := []string{"TestH1/inherited", "TestH1/private", "TestH1/expired", "TestH1Manifest"}
	if status != "1" || !slices.Equal(duplicates, want) || !slices.Equal(failed, []string{want[0], want[1], want[2], "TestH1", "TestH1Manifest", ""}) {
		t.Fatal("reassess #57 on changed outcome")
	}
	fmt.Println("H7 cancellation fail #57", duplicates, "restored", restored)
}
