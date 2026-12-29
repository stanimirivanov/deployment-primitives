// Package identity compares independently supplied identifiers.
package identity

import "strings"

// Result describes evidence only. It never grants access or contains input data.
type Result uint8

const (
	Missing  Result = iota // The evidence is incomplete (also the zero value).
	Mismatch               // At least one shared identifier conflicts.
	Same                   // All supplied identifiers are present and identical.
)

// String returns a fixed diagnostic suitable for public reports.
func (r Result) String() string {
	switch r {
	case Missing:
		return "missing"
	case Mismatch:
		return "mismatch"
	case Same:
		return "same"
	default:
		return "unknown"
	}
}

// Match compares two nonempty sets of required identifiers byte for byte.
// The caller must independently populate the same fixed fields on both sides,
// using "" for unavailable values. A field omitted from both is undetectable.
// Absent fields and blank keys or values count as missing. A known conflict
// takes precedence over missing evidence elsewhere.
//
// Match neither changes nor retains either map. Do not write to them during
// the call. Keep credentials out of both inputs and never log the maps.
func Match(expected, observed map[string]string) Result {
	result := Same
	if len(expected) == 0 || len(expected) != len(observed) {
		result = Missing
	}
	for key, want := range expected {
		got := observed[key]
		if strings.TrimSpace(key) == "" || strings.TrimSpace(want) == "" || strings.TrimSpace(got) == "" {
			result = Missing
			continue
		}
		if got != want {
			return Mismatch
		}
	}
	return result
}
