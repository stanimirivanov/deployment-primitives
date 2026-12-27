// Package contracts provides the reviewed input examples to the offline comparator.
package contracts

import _ "embed"

//go:embed bounded-input-v1.json
var input string

// BoundedInputV1 returns the original JSON bytes embedded at build time.
func BoundedInputV1() string { return input }
