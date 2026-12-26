package wirejson

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Read takes one document and no more, and keeps every digit of an integer.
func TestRead(t *testing.T) {
	var held map[string]any
	require.True(t, Read([]byte(`{"id": 9007199254740993, "n": 3, "price": 1.5}`), &held))
	assert.Equal(t, map[string]any{"id": json.Number("9007199254740993"), "n": 3.0, "price": 1.5}, held)

	var s section
	require.True(t, Read([]byte(`{"id": "a", "items": ["x"]}`), &s))
	assert.Equal(t, section{ID: "a", Items: []string{"x"}}, s)

	for _, raw := range []string{``, `{`, `{} {}`, `not json`, `[]`} {
		var v map[string]any
		assert.False(t, Read([]byte(raw), &v), raw)
	}
}

func TestPlain_KeepsANumberAFloatCannotHold(t *testing.T) {
	for _, n := range []json.Number{"1e999", json.Number(strings.Repeat("9", maxDigits+1))} {
		assert.Equal(t, n, Plain(n))
	}
}

func TestInteger(t *testing.T) {
	for in, want := range map[json.Number]bool{"12": true, "-3": true, "1.0": false, "1e3": false, "x": false, json.Number(strings.Repeat("1", maxDigits+1)): false} {
		_, ok := Integer(in)
		assert.Equal(t, want, ok, in)
	}
}
