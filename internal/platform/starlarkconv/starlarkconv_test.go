package starlarkconv

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
)

func TestToStarlark_Scalars(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, "None"},
		{"bool", true, "True"},
		{"string", "x", `"x"`},
		{"int", 7, "7"},
		{"int64", int64(7), "7"},
		{"whole float becomes an int", float64(42), "42"},
		{"fractional float stays a float", 1.5, "1.5"},
		{"huge float stays a float", 1e300, "1e+300"},
		{"list", []any{int64(1), "a"}, `[1, "a"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToStarlark(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.String())
		})
	}
}

// TestToStarlark_DictKeysAreSorted is the determinism guarantee at the
// conversion boundary: Go map iteration is randomized, so an unsorted
// conversion would give a script a different insertion order every run and
// json.encode would follow it.
func TestToStarlark_DictKeysAreSorted(t *testing.T) {
	in := map[string]any{"z": int64(1), "a": int64(2), "m": int64(3)}
	for range 25 {
		got, err := ToStarlark(in)
		require.NoError(t, err)
		assert.Equal(t, `{"a": 2, "m": 3, "z": 1}`, got.String())
	}
}

func TestToStarlark_Refusals(t *testing.T) {
	_, err := ToStarlark(struct{ A int }{1})
	assert.ErrorContains(t, err, "unsupported value of type")

	// Nesting is bounded rather than recursed to a stack overflow.
	deep := any("leaf")
	for range maxConvertDepth + 2 {
		deep = []any{deep}
	}
	_, err = ToStarlark(deep)
	assert.ErrorContains(t, err, "nests deeper than")

	deepDict := any("leaf")
	for range maxConvertDepth + 2 {
		deepDict = map[string]any{"k": deepDict}
	}
	_, err = ToStarlark(deepDict)
	assert.ErrorContains(t, err, "nests deeper than")
}

func TestFromStarlark_RoundTrip(t *testing.T) {
	in := map[string]any{
		"s": "x", "n": int64(3), "f": 1.5, "b": true, "none": nil,
		"list": []any{int64(1), map[string]any{"k": "v"}},
	}
	sv, err := ToStarlark(in)
	require.NoError(t, err)
	back, err := FromStarlark(sv)
	require.NoError(t, err)
	assert.Equal(t, in, back)
}

func TestFromStarlark_Refusals(t *testing.T) {
	_, err := FromStarlark(starlark.Tuple{starlark.String("a")})
	assert.ErrorContains(t, err, "cannot leave the script")

	d := starlark.NewDict(1)
	require.NoError(t, d.SetKey(starlark.MakeInt(1), starlark.String("v")))
	_, err = FromStarlark(d)
	assert.ErrorContains(t, err, "keys must be strings")

	nested := starlark.NewDict(1)
	require.NoError(t, nested.SetKey(starlark.String("k"), starlark.Tuple{}))
	_, err = FromStarlark(nested)
	assert.ErrorContains(t, err, `key "k"`)

	list := starlark.NewList([]starlark.Value{starlark.Tuple{}})
	_, err = FromStarlark(list)
	assert.ErrorContains(t, err, "cannot leave the script")

	// An integer past 64 bits has no Go counterpart to carry it.
	huge, err := starlark.Call(&starlark.Thread{}, starlark.Universe["int"], starlark.Tuple{starlark.String("9" + "0000000000000000000")}, nil)
	require.NoError(t, err)
	_, err = FromStarlark(huge)
	assert.ErrorContains(t, err, "does not fit in 64 bits")
}

func TestSortedSet(t *testing.T) {
	assert.Equal(t, []string{"a", "b", "c"}, SortedSet(map[string]bool{"c": true, "a": true, "b": true}))
}

// Arguments is a tool call's argument set from the dict a script passed: an
// empty set for none, string keys only.
func TestArguments(t *testing.T) {
	got, err := Arguments(nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{}, got)

	d := starlark.NewDict(1)
	require.NoError(t, d.SetKey(starlark.String("n"), starlark.MakeInt(2)))
	got, err = Arguments(d)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"n": int64(2)}, got)

	bad := starlark.NewDict(1)
	require.NoError(t, bad.SetKey(starlark.MakeInt(1), starlark.None))
	_, err = Arguments(bad)
	require.Error(t, err)
}

func TestDictOrNone(t *testing.T) {
	d := DictOrNone(map[string]any{"b": "x", "a": 1, "bad": struct{}{}})
	assert.Equal(t, `{"a": 1, "b": "x", "bad": None}`, d.String())
	assert.Equal(t, 0, DictOrNone(nil).Len())
}

// A tool's number arrives as the MCP SDK decodes it (json.Number from 1.9): an
// integer past 2^53 is that integer in the script, not the float nearest it.
func TestToStarlark_ReadsAJSONNumber(t *testing.T) {
	for in, want := range map[json.Number]string{
		"9007199254740993": "9007199254740993", "12345678901234567890": "12345678901234567890",
		"42": "42", "1e2": "100", "1.5": "1.5",
	} {
		got, err := ToStarlark(in)
		if err != nil || got.String() != want {
			t.Errorf("ToStarlark(%s) = %v, %v; want %s", in, got, err, want)
		}
	}
	if _, err := ToStarlark(json.Number("1e999")); err == nil {
		t.Error("a number outside a float64's range converted")
	}
}
