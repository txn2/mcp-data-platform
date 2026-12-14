package jsonnum

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnmarshal_ReadsEachNumberAsTheCodeReadsIt(t *testing.T) {
	out, err := Unmarshal([]byte(`{"n":42,"f":1.5,"e":1e2,"edge":9007199254740992,"id":9007199254740993,"neg":-9007199254740993,"rows":[{"id":12345678901234567890}],"s":"7","z":null}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"n": 42.0, "f": 1.5, "e": 100.0, "edge": 9007199254740992.0,
		"id": json.Number("9007199254740993"), "neg": json.Number("-9007199254740993"),
		"rows": []any{map[string]any{"id": json.Number("12345678901234567890")}},
		"s":    "7", "z": nil,
	}, out)

	back, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(back), `"id":9007199254740993`, "an integer past 2^53 leaves as it came")
}

func TestUnmarshal_RefusesWhatIsNotOneObject(t *testing.T) {
	for _, in := range []string{``, `[1]`, `{"a":1} {"b":2}`, `{"a":`} {
		_, err := Unmarshal([]byte(in))
		assert.Error(t, err, in)
	}
}

func TestPlain_ReachesRowsHeldAsMaps(t *testing.T) {
	rows := []map[string]any{{"n": json.Number("3")}}
	assert.Equal(t, []map[string]any{{"n": 3.0}}, Plain(rows))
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
