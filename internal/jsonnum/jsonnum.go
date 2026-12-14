// Package jsonnum gives the numbers of a decoded JSON document the Go types
// the platform's code reads them by.
//
// encoding/json decodes a number to a float64, which every type switch here
// is written for, and which rounds an integer past 2^53. The MCP SDK decodes
// a tool's structured content to json.Number instead (from 1.9.0), which is
// exact and which none of those switches match. Plain takes the first shape
// for every number it holds exactly and keeps json.Number for the integers it
// does not, so a value read either way is the same value.
package jsonnum

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// maxExact is the largest magnitude up to which a float64 holds every integer.
const maxExact = 1 << 53

// Plain replaces, in place, each json.Number in v (a decoded JSON document)
// with the float64 it holds, and leaves an integer a float64 would round as
// the json.Number it is.
func Plain(v any) any {
	switch t := v.(type) {
	case json.Number:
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

func plainNumber(n json.Number) any {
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
func Integer(n json.Number) (*big.Int, bool) {
	s := n.String()
	if len(s) > maxDigits || strings.ContainsAny(s, ".eE") {
		return nil, false
	}
	return new(big.Int).SetString(s, decimal)
}

// Unmarshal decodes a JSON object as Plain does: every integer exact, every
// other number a float64.
func Unmarshal(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("decoding JSON: %w", err)
	}
	if dec.More() {
		return nil, errors.New("decoding JSON: more than one value")
	}
	Plain(out)
	return out, nil
}
