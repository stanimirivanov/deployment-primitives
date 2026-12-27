package strictjson_test

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/strictjson"
)

func TestExactValues(t *testing.T) {
	raw := []byte(" \n" + `{"n":1,"N":1.0,"flag":true,"empty":null,"list":[false,"1",{},[],{"\u006e":-0.00E+07},9007199254740993,1e1000]}` + "\r\n")
	want := map[string]any{
		"n": json.Number("1"), "N": json.Number("1.0"), "flag": true, "empty": nil,
		"list": []any{false, "1", map[string]any{}, []any{}, map[string]any{"n": json.Number("-0.00E+07")}, json.Number("9007199254740993"), json.Number("1e1000")},
	}
	got, err := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: int64(len(raw)), MaxDepth: 3})
	clear(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v", got, err)
	}
	if _, found := got["missing"]; found {
		t.Fatal("absent field present")
	}
}

func refuse(t *testing.T, raw string, limits strictjson.Limits, want error) {
	t.Helper()
	got, err := strictjson.DecodeObject([]byte(raw), limits)
	if got != nil || !errors.Is(err, want) {
		t.Fatalf("got %#v, %v, want nil, %v", got, err, want)
	}
}

func TestLimits(t *testing.T) {
	const raw = `{"é":[{}]}`
	limits := strictjson.Limits{MaxBytes: 11, MaxDepth: 3}
	if _, err := strictjson.DecodeObject([]byte(raw), limits); err != nil {
		t.Fatal(err)
	}
	refuse(t, raw+" ", limits, strictjson.ErrTooLarge)
	refuse(t, raw+"\xff", limits, strictjson.ErrTooLarge)
	refuse(t, `{"a":[[[]]]}`, strictjson.Limits{MaxBytes: 12, MaxDepth: 3}, strictjson.ErrTooDeep)
	limits.MaxDepth = 2
	refuse(t, raw, limits, strictjson.ErrTooDeep)
	limits.MaxBytes = 1 << 20
	refuse(t, `{"a":`+strings.Repeat("[", 500000), limits, strictjson.ErrTooDeep)
	for _, invalid := range []strictjson.Limits{
		{}, {MaxBytes: -1, MaxDepth: 1}, {MaxBytes: 0, MaxDepth: 1},
		{MaxBytes: 2, MaxDepth: -1}, {MaxBytes: 2}, {MaxBytes: 2, MaxDepth: 10001},
	} {
		refuse(t, "{}", invalid, strictjson.ErrLimits)
	}
}

func TestOneObject(t *testing.T) {
	limits := strictjson.Limits{MaxBytes: 512, MaxDepth: 8}
	for _, raw := range []string{"[]", "true", "1", "null", `"{}"`} {
		refuse(t, raw, limits, strictjson.ErrObject)
	}
	for _, raw := range []string{"", " ", "{", "[]!", "{} {}", "{}null", "{}x", "{}\x00", `{"a":1,}`, `{"a":[1,]}`, `{"a":01}`, `{"a":1e}`,
		"\xef\xbb\xbf{}", `{"a":"\ud800"}`, `{"\udc00":0}`, "{\"a\":\"\xff\"}", "{\"\xc0\x80\":0}"} {
		refuse(t, raw, limits, strictjson.ErrSyntax)
	}
}

func TestDuplicateNames(t *testing.T) {
	limits := strictjson.Limits{MaxBytes: 512, MaxDepth: 8}
	refuse(t, `{"a":1,"a":}`, limits, strictjson.ErrSyntax)
	refuse(t, `{"a":1,"a":NaN}`, limits, strictjson.ErrNonFinite)
	refuse(t, `{"a":1,"a":[[[[[[[[]]]]]]]]}`, limits, strictjson.ErrTooDeep)
	for _, raw := range []string{
		`{"private":0,"private":1}`, `{"a":[{"private":0,"\u0070rivate":1}]}`,
		`{"\ud834\udd1e":1,"𝄞":2}`, `{"":null,"":true}`,
	} {
		refuse(t, raw, limits, strictjson.ErrDuplicateName)
	}
	obj, err := strictjson.DecodeObject([]byte(`{"a":{"x":1},"b":{"x":2},"é":1,"e\u0301":2}`), limits)
	if err != nil || len(obj) != 4 {
		t.Fatalf("distinct names refused: %v", err)
	}
}

func TestNonFiniteLiterals(t *testing.T) {
	limits := strictjson.Limits{MaxBytes: 512, MaxDepth: 8}
	for _, raw := range []string{`{"x":NaN}`, `{"x":[1, -Infinity]}`, `{"x":[Infinity]}`, "NaN"} {
		refuse(t, raw, limits, strictjson.ErrNonFinite)
	}
	for _, raw := range []string{`{"x":NaNx}`, `{"x" Infinity}`, `{"x":--Infinity}`, `{"x":1eInfinity}`} {
		refuse(t, raw, limits, strictjson.ErrSyntax)
	}
}

func TestMaximumDepth(t *testing.T) {
	limits := strictjson.Limits{MaxBytes: 30000, MaxDepth: 10000}
	raw := `{"a":` + strings.Repeat("[", 9999) + "0" + strings.Repeat("]", 9999) + "}"
	if _, err := strictjson.DecodeObject([]byte(raw), limits); err != nil {
		t.Fatal(err)
	}
	refuse(t, strings.Replace(raw, "0", "[]", 1), limits, strictjson.ErrTooDeep)
}

func FuzzDecodeObject(f *testing.F) {
	for _, raw := range []string{
		`{"n":1.00e+2,"nested":[null,false,"\ud834\udd1e"]}`, `{"k":1,"\u006b":2}`,
		`{"x":1,"x":1e1000}`, `[{"x":1,"\u0078":2},1e1000]`, `{"n":1,"n":}`,
		"{\"a\":\"\xff\"}", `{"a":[{}]}`, `{"a":NaN}`, `{} {}`, "null", "",
	} {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		original := bytes.Clone(raw)
		got, err := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: 4096, MaxDepth: 32})
		if !bytes.Equal(raw, original) || (err != nil) != (got == nil) {
			t.Fatal("input changed or partial result")
		}
		if err != nil {
			return
		}
		if !jsontext.Value(raw).IsValid() {
			t.Fatal("accepted invalid JSON")
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var want map[string]any
		if err := dec.Decode(&want); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("decoded values differ")
		}
	})
}

func TestNumberCheckBeforeShape(t *testing.T) {
	limits := strictjson.Limits{MaxBytes: 512, MaxDepth: 8}
	accept := func(n json.Number) bool { return n != "-0.00E+07" }
	for _, raw := range []string{
		`-0.00E+07`, `[{"n":-0.00E+07}]`, `{"ok":1,"values":[1,{"n":-0.00E+07}]}`,
	} {
		got, err := strictjson.DecodeObjectWithNumberCheck([]byte(raw), limits, accept)
		if got != nil || err != strictjson.ErrNumberRejected {
			t.Fatalf("got %#v, %v, want no object and rejected number", got, err)
		}
	}
	got, err := strictjson.DecodeObjectWithNumberCheck([]byte(`{"n":1e1000,"text":"-0.00E+07"}`), limits, accept)
	if err != nil || got["n"] != json.Number("1e1000") || got["text"] != "-0.00E+07" {
		t.Fatalf("got %#v, %v", got, err)
	}
}

func TestInputChecksBeforeNumberCheck(t *testing.T) {
	raw := []byte(`{"n":1,"text":"` + "\xff" + `"}`)
	for _, tc := range []struct {
		maxBytes int64
		want     error
	}{
		{int64(len(raw) - 1), strictjson.ErrTooLarge},
		{int64(len(raw)), strictjson.ErrSyntax},
	} {
		limits := strictjson.Limits{MaxBytes: tc.maxBytes, MaxDepth: 1}
		got, err := strictjson.DecodeObjectWithNumberCheck(raw, limits, func(json.Number) bool {
			t.Fatal("number check ran on invalid input")
			return false
		})
		if got != nil || err != tc.want {
			t.Fatalf("got %#v, %v, want nil, %v", got, err, tc.want)
		}
	}
}
