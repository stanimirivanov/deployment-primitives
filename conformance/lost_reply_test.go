package conformance_test

import "github.com/stanimirivanov/deployment-primitives/identity"

// Compare each independently supplied field so a disagreement cannot
// erase a gap in a different field, or vice versa.
type differences struct {
	conflicts, gaps []string
}

func (d *differences) compare(field, want, got string) {
	switch identity.Match(map[string]string{field: want}, map[string]string{field: got}) {
	case identity.Mismatch:
		d.conflicts = append(d.conflicts, "changed."+field)
	case identity.Missing:
		d.gaps = append(d.gaps, "missing."+field)
	}
}
