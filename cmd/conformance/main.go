// Command conformance compares synthetic bounded-input/v1 observations offline.
package main

import (
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"reflect"
	"syscall"

	"github.com/stanimirivanov/deployment-primitives/bounded"
	"github.com/stanimirivanov/deployment-primitives/contracts"
)

const fixtureSHA256 = "ed9fd8cd6d5bd20baa9063b93854b2aa62fabd9fce594545be962106bd05e0ec"

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: conformance OBSERVATIONS.json")
		os.Exit(1)
	}
	if err := compare(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "comparison failed:", err)
		os.Exit(1)
	}
	fmt.Println("bounded-input/v1: 4 cases matched")
}

func compare(path string) error {
	raw := []byte(contracts.BoundedInputV1())
	var fixture struct {
		Cases map[string]struct {
			Expected any `json:"expected"`
		} `json:"cases"`
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != fixtureSHA256 || json.Unmarshal(raw, &fixture) != nil {
		return errors.New("invalid fixture")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return errors.New("cannot read observations")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("cannot read observations")
	}
	data, err := bounded.Read(f, 64<<10)
	if err != nil {
		return errors.New("cannot read observations")
	}
	var observed map[string]any
	if err := json.Unmarshal(data, &observed); err != nil {
		if errors.Is(err, jsontext.ErrDuplicateName) {
			return errors.New("duplicate key")
		}
		return errors.New("invalid observations")
	}
	if observed["version"] != "bounded-input/v1" {
		return errors.New("unsupported version")
	}
	cases, _ := observed["cases"].(map[string]any)
	if len(cases) != len(fixture.Cases) {
		return errors.New("expected exactly the v1 cases")
	}
	for name := range fixture.Cases {
		if _, ok := cases[name]; !ok {
			return errors.New("expected exactly the v1 cases")
		}
	}
	if len(observed) != 2 {
		return errors.New("unexpected fields")
	}
	for _, name := range []string{"empty", "below", "exact", "overflow"} {
		if !reflect.DeepEqual(cases[name], fixture.Cases[name].Expected) {
			return fmt.Errorf("%s: result differs", name)
		}
	}
	return nil
}
