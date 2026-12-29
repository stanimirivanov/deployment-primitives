package process_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stanimirivanov/deployment-primitives/process"
)

// Selected observations from Infrastructure e914a20, AssessCreation.
// Consumer policy stays outside the runner.
func TestHostObservations(t *testing.T) {
	s := command(t, "kubectl", "version", "--client", "-o", "json")
	s.Env = []string{"DOCKER_CONTEXT=default", "KIND_EXPERIMENTAL_PROVIDER=docker"}
	s.Timeout, s.MaxStdout, s.MaxStderr = 8*time.Second, 1<<20, 256<<10
	run := func() string {
		t.Helper()
		result, err := process.Run(t.Context(), s.WithInvocation(s.Argv, s.Dir, s.Env, s.Stdin))
		must(t, err)
		private(t, result)
		return strings.TrimSpace(string(result.Stdout()))
	}
	var client struct {
		ClientVersion    struct{ GitVersion string }
		KustomizeVersion string
	}
	if json.Unmarshal([]byte(run()), &client) != nil || client.ClientVersion.GitVersion != "v1.35.0" || client.KustomizeVersion != "v5.7.1" {
		t.Fatal("client probe rejected")
	}
	s.Argv = []string{"docker", "context", "inspect", "default", "--format", "{{json .Endpoints.docker.Host}}"}
	var endpoint string
	if json.Unmarshal([]byte(run()), &endpoint) != nil || endpoint != "unix:///"+marker {
		t.Fatal("local endpoint rejected")
	}
	s.Argv = []string{"docker", "--context", "default", "stats", "--no-stream", "--format", "{{.CPUPerc}} {{.MemUsage}}"}
	if run() != "20.00% 2GiB / 12GiB" {
		t.Fatal("capacity observation changed")
	}
}

// FleetIQ 3060355, OpenToolset and versionMatches. The receiving adapter
// must bind each Program to its retained descriptor before this call.
func TestVerifierVersions(t *testing.T) {
	s := command(t)
	root := s.Dir
	s.Dir = filepath.Join(root, "work")
	must(t, os.Mkdir(s.Dir, 0700))
	s.Timeout, s.MaxStdout, s.MaxStderr = 120*time.Second, 16<<20, 16<<20
	s.Env = []string{
		"PATH=/dev/null", "HOME=" + root + "/home", "LANG=C", "LC_ALL=C",
		"XDG_DATA_HOME=/dev/null", "XDG_CONFIG_HOME=" + root + "/xdg-config", "XDG_CACHE_HOME=" + root + "/xdg-cache",
		"KUBECONFIG=" + root + "/unused-kubeconfig", "HELM_PLUGINS=" + root + "/no-plugins",
		"HELM_CONFIG_HOME=" + root + "/helm-config", "HELM_CACHE_HOME=" + root + "/helm-cache", "HELM_DATA_HOME=" + root + "/helm-data",
	}
	for _, test := range []struct {
		name    string
		args    []string
		pattern string
		accept  bool
	}{
		{"conftest", []string{"--version"}, `^Conftest: 0\.71\.1(\s|$)`, true},
		{"helm", []string{"version", "--short"}, `^v4\.3\.1(\+|$)`, true},
		{"kustomize", []string{"version"}, `^v5\.8\.3$`, true},
		{"kubeconform", []string{"-v"}, `^v0\.8\.0$`, true},
		{"conftest", []string{"--version"}, `^Conftest: 0\.71\.1(\s|$)`, false},
	} {
		if !test.accept {
			must(t, os.WriteFile(filepath.Join(s.Dir, "mismatch"), nil, 0600))
		}
		s.Argv = append([]string{filepath.Join(root, test.name)}, test.args...)
		result, err := process.Run(t.Context(), s.WithInvocation(s.Argv, s.Dir, s.Env, s.Stdin))
		must(t, err)
		if regexp.MustCompile(test.pattern).MatchString(strings.TrimSpace(string(result.Stdout()))) != test.accept {
			t.Fatalf("%s version verdict changed", test.name)
		}
	}
}

// A synthetic private byte exchange for the probe contract only.
// Perfeng 8895513 CheckHost has no execution step.
func TestPrivateProbe(t *testing.T) {
	s := command(t, "echo")
	s.Timeout = 90 * time.Second
	s.Env = []string{"PATH=/nonexistent", "HOME=/nonexistent", "LANG=C"}
	s.Stdin = []byte(`{"spec":{"resourceAttributes":{"name":"synthetic-private-42"}}}`)
	s.MaxStdin = 1024
	result, err := process.Run(t.Context(), s.WithInvocation(s.Argv, s.Dir, s.Env, s.Stdin))
	must(t, err)
	private(t, s.spec(), result)
	if string(result.Stdout()) != string(s.Stdin) {
		t.Fatal("probe input changed")
	}
}
