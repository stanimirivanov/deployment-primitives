//go:build h7

package reporting_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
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

// Decode only the pinned Go tool's event format. Require exact member names
// and reject duplicate keys before taking any credit for a passing action.
type testEvent struct {
	Package, Action, Time, Output, OutputType string
	Test                                      jsontext.Value
	Elapsed                                   float64
}

func completions(t *testing.T, suite string, raw []byte) ([]string, int) {
	t.Helper()
	var rows []string
	count := 0
	for line := range bytes.Lines(raw) {
		var event testEvent
		if jsonv2.Unmarshal(line, &event, jsonv2.RejectUnknownMembers(true)) != nil || event.Package == "" {
			t.Fatalf("%s: invalid test event", suite)
		}
		var name string
		if event.Test != nil && (jsonv2.Unmarshal(event.Test, &name) != nil || name == "") {
			t.Fatalf("%s: invalid test name", suite)
		}
		if strings.ContainsAny(event.Package+name, " \t\r\n") {
			t.Fatalf("%s: invalid result identity", suite)
		}
		switch event.Action {
		case "start", "run", "pause", "cont", "output", "bench":
			continue
		case "skip", "pass":
			if name != "" {
				if event.Action == "skip" {
					t.Fatalf("skipped %s %s", event.Package, name)
				}
				count++
			}
			rows = append(rows, event.Package+" "+name+" "+event.Action)
		default:
			t.Fatalf("%s: failed or unknown action %q", suite, event.Action)
		}
	}
	slices.Sort(rows)
	return rows, count
}

// Run only after a failed job step. Keep the original nonzero status and
// report observed failures without copying arbitrary test output into CI.
func TestFailureReport(t *testing.T) {
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	for _, suite := range []string{"root", "race", "cancellation", "cancellation-race"} {
		raw, err := os.ReadFile(filepath.Join(dir, suite))
		if err != nil || len(raw) == 0 {
			t.Logf("%s: no capture", suite)
			continue
		}
		for line := range bytes.Lines(raw) {
			var event struct{ Package, Test, Action string }
			if jsonv2.Unmarshal(line, &event) != nil {
				t.Logf("%s: invalid event", suite)
				continue
			}
			switch event.Action {
			case "fail", "build-fail", "skip":
				t.Logf("%s: %s %q %q", suite, event.Action, event.Package, event.Test)
			}
		}
	}
}

func profile(t *testing.T, suite string) []byte {
	t.Helper()
	dir := os.Getenv("H7_PROFILES")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing profile directory")
	}
	return read(t, filepath.Join(dir, suite))
}

// Bind both suites independently to the reviewed pre-revision inventory,
// including every package result and the exact no-test package exceptions.
func TestProfiles(t *testing.T) {
	const want = 461
	const inventory = "5b00a501de06bc2bee9167cf6096d341dd82c8fc1162213a86708233140d8416"
	var first [32]byte
	for _, suite := range []string{"root", "race"} {
		raw := profile(t, suite)
		sum := sha256.Sum256(raw)
		if suite == "race" && first == sum {
			t.Fatal("repeated profile stream")
		}
		first = sum
		rows, count := completions(t, suite, raw)
		if count != want || len(slices.Compact(slices.Clone(rows))) != len(rows) {
			t.Fatalf("%s: got %d names, expected %d unique completions", suite, count, want)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(rows, "\n")+"\n")))
		if digest != inventory {
			t.Fatalf("%s: unexpected test or package inventory %s", suite, digest)
		}
		for _, row := range rows {
			fmt.Println("H7 result", suite, row)
		}
		fmt.Println("H7 inventory", suite, count, len(rows)-count, digest)
	}
}

// A successful parent cannot supply evidence for an unobserved child.
func requirePasses(t *testing.T, suite string, raw []byte, pkg string, names []string) {
	t.Helper()
	got, _ := completions(t, suite, raw)
	want := []string{pkg + "  pass"}
	for _, name := range names {
		want = append(want, pkg+" "+name+" pass")
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: incomplete or unexpected results %q", suite, got)
	}
}

func TestCancellationObservation(t *testing.T) {
	const pkg = "github.com/stanimirivanov/deployment-primitives/docs/engineering-local/reporting/testdata"
	names := []string{"TestH1", "TestH1/expired", "TestH1/inherited", "TestH1/private", "TestH1/restored", "TestH1Manifest", "TestH1Manifest/restored"}
	var first [32]byte
	for _, suite := range []string{"cancellation", "cancellation-race"} {
		raw := profile(t, suite)
		sum := sha256.Sum256(raw)
		if suite == "cancellation-race" && first == sum {
			t.Fatal("repeated cancellation stream")
		}
		first = sum
		requirePasses(t, suite, raw, pkg, names)
		fmt.Println("H7 cancellation pass", suite, names)
	}
}

func TestInstalledComparator(t *testing.T) {
	dir := filepath.Join(os.Getenv("RUNNER_TEMP"), "bin")
	if !filepath.IsAbs(dir) {
		t.Fatal("missing installation directory")
	}
	sample := read(t, filepath.Join(dir, "sample.json"))
	changed := bytes.Replace(sample, []byte("4100ff"), []byte("4101ff"), 1)
	if err := os.WriteFile(filepath.Join(dir, "changed.json"), changed, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(input string, code int, stdout, stderr string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), filepath.Join(dir, "conformance"), input)
		cmd.Dir, cmd.Env = dir, []string{}
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || out.String() != stdout || diag.String() != stderr {
			t.Fatalf("%s: unexpected comparator exit or streams (%v)", input, err)
		}
	}
	const success = "bounded-input/v1: 4 cases matched\n"
	check("sample.json", 0, success, "")
	check("changed.json", 1, "", "comparison failed: below: result differs\n")
	check("sample.json", 0, success, "")
	fmt.Println("H7 comparator pass refusal restored")
}
