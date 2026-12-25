package wirejson

import (
	"bytes"
	stdjson "encoding/json"
	"math/big"
	"strings"
)

// Read decodes raw, one JSON document, into v, and reports whether it could. In
// a map an integer past 2^53 keeps every digit, as a json.Number.
func Read(raw []byte, v any) bool {
	dec := stdjson.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(v) != nil || dec.More() {
		return false
	}
	if m, ok := v.(*map[string]any); ok {
		Plain(*m)
	}
	return true
}

// maxExact is the largest magnitude up to which a float64 holds every integer.
const maxExact = 1 << 53

// Plain replaces, in place, each json.Number in v (a decoded JSON document)
// with the float64 it holds, and leaves an integer a float64 would round as
// the json.Number it is.
func Plain(v any) any {
	switch t := v.(type) {
	case stdjson.Number:
		return plainNumber(t)
	case map[string]any:
		for k, e := range t {
			t[k] = Plain(e)
		}
	case []any:
		for i, e := range t {
			t[i] = Plain(e)
		}
	case []map[string]any:
		for _, e := range t {
			Plain(e)
		}
	}
	return v
}

func plainNumber(n stdjson.Number) any {
	if i, ok := Integer(n); ok && i.CmpAbs(big.NewInt(maxExact)) > 0 {
		return n
	}
	f, err := n.Float64()
	if err != nil {
		return n
	}
	return f
}

// maxDigits bounds the integer literal Integer parses: big.Int parsing costs
// more than linear time in the digits, and no number a platform tool returns
// has more.
const maxDigits = 400

// decimal is the base a JSON number is written in.
const decimal = 10

// Integer is n as an integer, when it is written as one: digits with an
// optional sign, no fraction and no exponent.
func Integer(n stdjson.Number) (*big.Int, bool) {
	s := n.String()
	if len(s) > maxDigits || strings.ContainsAny(s, ".eE") {
		return nil, false
	}
	return new(big.Int).SetString(s, decimal)
}
