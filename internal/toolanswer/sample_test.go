package toolanswer

import (
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSampleHoldsItsContract(t *testing.T) {
	s := set()
	for _, tc := range []struct{ tool, action string }{{"write", "make"}, {"write", ""}, {"plain", ""}, {"plain", "anything"}} {
		out, err := s.Sample(tc.tool, tc.action)
		require.NoError(t, err, tc)
		checked, err := s.Check(tc.tool, map[string]any{"action": tc.action}, out)
		assert.True(t, checked, tc)
		assert.NoError(t, err, "a sample used unchanged passes the check: %v", tc)
	}
	out, err := s.Sample("write", "make")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"id": "", "count": 0.0, "ratio": 0.0, "rows": []any{}}, out, "every required field, empty, and nothing else")
}

func TestSampleOverriddenStillPasses(t *testing.T) {
	s := set()
	out, err := s.Sample("write", "make")
	require.NoError(t, err)
	out["count"] = 7.0
	out["rows"] = []any{map[string]any{"name": "x"}}
	_, err = s.Check("write", map[string]any{"action": "make"}, out)
	assert.NoError(t, err)
}

func TestSampleRefusesUnknownToolOrAction(t *testing.T) {
	s := set()
	_, err := s.Sample("nothing", "get")
	require.Error(t, err)
	assert.Equal(t, "tool nothing declares no answer to start from; the tools that do are plain, write", err.Error())
	_, err = s.Sample("write", "drop")
	require.Error(t, err)
	assert.Equal(t, "tool write declares an answer for action make, (none), not drop", err.Error())
	_, err = (*Set)(nil).Sample("", "")
	assert.EqualError(t, err, "tool (none) declares no answer to start from; the tools that do are ")
}

func TestSampleValues(t *testing.T) {
	c := any("fixed")
	assert.Equal(t, "fixed", sample(&jsonschema.Schema{Const: &c}))
	assert.Equal(t, "a", sample(&jsonschema.Schema{Type: "string", Enum: []any{"a", "b"}}))
	assert.Equal(t, false, sample(&jsonschema.Schema{Type: "boolean"}))
	assert.Equal(t, "", sample(&jsonschema.Schema{Types: []string{"null", "string"}}))
	assert.Nil(t, sample(&jsonschema.Schema{Type: "null"}))
	assert.Equal(t, map[string]any{}, sample(&jsonschema.Schema{Ref: "#/$defs/x"}))
	assert.Equal(t, map[string]any{}, sample(nil))
	assert.Equal(t, map[string]any{}, sample(&jsonschema.Schema{}))
}

func TestLiveSample(t *testing.T) {
	l := Live{Kits: lister{contractKit{}}}
	out, err := l.Sample("plain", "")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"name": ""}, out)
}

func TestRefusalNamesSampleAndError(t *testing.T) {
	_, err := set().Check("write", map[string]any{"action": "make"}, map[string]any{"id": "a"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `lacks "count", "ratio", "rows"`)
	assert.Contains(t, err.Error(), `testing.sample("write", "make")`)
	assert.Contains(t, err.Error(), "error=")
	_, err = set().Check("plain", nil, map[string]any{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `testing.sample("plain")`)
}
