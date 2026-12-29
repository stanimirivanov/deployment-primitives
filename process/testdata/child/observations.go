package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

func host() {
	if os.Getenv("DOCKER_CONTEXT") != "default" || os.Getenv("KIND_EXPERIMENTAL_PROVIDER") != "docker" || len(os.Environ()) != 2 {
		os.Exit(95)
	}
	switch {
	case slices.Equal(os.Args, []string{"kubectl", "version", "--client", "-o", "json"}):
		fmt.Println(`{"clientVersion":{"gitVersion":"v1.35.0"},"kustomizeVersion":"v5.7.1"}`)
	case slices.Equal(os.Args, []string{"docker", "context", "inspect", "default", "--format", "{{json .Endpoints.docker.Host}}"}):
		fmt.Println(`"unix:///synthetic-private-42"`)
	case slices.Equal(os.Args, []string{"docker", "--context", "default", "stats", "--no-stream", "--format", "{{.CPUPerc}} {{.MemUsage}}"}):
		fmt.Println("20.00% 2GiB / 12GiB")
	default:
		os.Exit(96)
	}
}

func version() {
	root := filepath.Dir(os.Args[0])
	cwd, err := os.Getwd()
	check(err)
	if cwd != root+"/work" || os.Getenv("PATH") != "/dev/null" || os.Getenv("HELM_PLUGINS") != root+"/no-plugins" || os.Getenv("KUBECONFIG") != root+"/unused-kubeconfig" || len(os.Environ()) != 12 {
		os.Exit(95)
	}
	switch {
	case slices.Equal(os.Args, []string{root + "/conftest", "--version"}):
		if _, err := os.Stat("mismatch"); err == nil {
			fmt.Println("Conftest: 0.71.10")
			return
		}
		fmt.Println("Conftest: 0.71.1\nOPA: 1.0.0")
	case slices.Equal(os.Args, []string{root + "/helm", "version", "--short"}):
		fmt.Println("v4.3.1+g123")
	case slices.Equal(os.Args, []string{root + "/kustomize", "version"}):
		fmt.Println("v5.8.3")
	case slices.Equal(os.Args, []string{root + "/kubeconform", "-v"}):
		fmt.Println("v0.8.0")
	default:
		os.Exit(92)
	}
}
