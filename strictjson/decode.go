// Package strictjson decodes bounded JSON objects without imposing a record schema.
package strictjson

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"unicode/utf8"
)

// Limits bounds the original byte count and the number of open containers.
// Both limits must be positive. The root counts as depth one. MaxDepth
// cannot exceed the jsontext decoder's ceiling of 10,000.
type Limits struct {
	MaxBytes int64
	MaxDepth int
}

var (
	ErrLimits         = errors.New("invalid JSON limits")
	ErrTooLarge       = errors.New("JSON byte limit exceeded")
	ErrTooDeep        = errors.New("JSON depth limit exceeded")
	ErrDuplicateName  = errors.New("duplicate JSON name")
	ErrNonFinite      = errors.New("non-finite literal in JSON")
	ErrNumberRejected = errors.New("JSON number rejected by caller")
	ErrSyntax         = errors.New("invalid JSON")
	ErrObject         = errors.New("expected JSON object")
)

// DecodeObject accepts one UTF-8 object with unique names at every level.
// On error it returns a nil map and a sentinel that omits all input details.
// It returns objects as map[string]any, arrays as []any, numbers as
// json.Number with their original spelling, and strings, bools and nil as usual.
// It neither retains nor modifies raw. Keep the original bytes for evidence.
func DecodeObject(raw []byte, limits Limits) (map[string]any, error) {
	return DecodeObjectWithNumberCheck(raw, limits, nil)
}

// DecodeObjectWithNumberCheck applies accept to each number token as it is
// read, before checking the root shape. A false result stops decoding with
// ErrNumberRejected and no object. The check must be side-effect free since
// the rest of the input may be invalid. A nil check accepts all JSON numbers.
func DecodeObjectWithNumberCheck(raw []byte, limits Limits, accept func(json.Number) bool) (map[string]any, error) {
	if limits.MaxBytes <= 0 || limits.MaxDepth <= 0 || limits.MaxDepth > 10000 {
		return nil, ErrLimits
	}
	if int64(len(raw)) > limits.MaxBytes {
		return nil, ErrTooLarge
	}
	if !utf8.Valid(raw) {
		return nil, ErrSyntax
	}
	// Check uniqueness ourselves at object close. jsontext's default check
	// would reject a repeated name before parsing its value.
	d := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true))
	v, err := readValue(d, raw, limits.MaxDepth, accept)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimLeft(raw[d.InputOffset():], " \t\n\r")) != 0 {
		return nil, ErrSyntax
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, ErrObject
	}
	return obj, nil
}

func readValue(d *jsontext.Decoder, raw []byte, remaining int, accept func(json.Number) bool) (any, error) {
	if remaining == 0 {
		switch d.PeekKind() {
		case '{', '[':
			return nil, ErrTooDeep
		}
	}
	start := d.InputOffset()
	token, err := d.ReadToken()
	if err != nil {
		return nil, valueError(d, raw[start:])
	}
	switch token.Kind() {
	case '{':
		obj := make(map[string]any)
		duplicate := false
		for {
			name, err := d.ReadToken()
			if err != nil {
				return nil, ErrSyntax
			}
			if name.Kind() == '}' {
				if duplicate {
					return nil, ErrDuplicateName
				}
				return obj, nil
			}
			key := name.String()
			v, err := readValue(d, raw, remaining-1, accept)
			if err != nil {
				return nil, err
			}
			if _, exists := obj[key]; exists {
				duplicate = true
				continue
			}
			obj[key] = v
		}
	case '[':
		arr := []any{}
		for d.PeekKind() != ']' {
			v, err := readValue(d, raw, remaining-1, accept)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		if _, err := d.ReadToken(); err != nil {
			return nil, ErrSyntax
		}
		return arr, nil
	case '"':
		return token.String(), nil
	case '0':
		n := json.Number(token.String())
		if accept != nil && !accept(n) {
			return nil, ErrNumberRejected
		}
		return n, nil
	case 't', 'f':
		return token.Bool(), nil
	case 'n':
		return nil, nil
	default:
		return nil, ErrSyntax
	}
}

// Some record readers distinguish non-finite constants from other bad syntax.
// Classify only a failed value token. Valid exponents keep their spelling and
// the caller chooses the numeric range.
func valueError(d *jsontext.Decoder, rest []byte) error {
	kind, n := d.StackIndex(d.StackDepth())
	rest = bytes.TrimLeft(rest, " \t\r\n")
	if kind == '{' || kind == '[' && n > 0 {
		delim := byte(',')
		if kind == '{' {
			delim = ':'
		}
		if len(rest) == 0 || rest[0] != delim {
			return ErrSyntax
		}
		rest = bytes.TrimLeft(rest[1:], " \t\r\n")
	}
	if end := bytes.IndexAny(rest, " \t\r\n,]}"); end >= 0 {
		rest = rest[:end]
	}
	switch string(rest) {
	case "NaN", "Infinity", "-Infinity":
		return ErrNonFinite
	}
	return ErrSyntax
}
