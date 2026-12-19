package toolschema

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithPatchPropertiesRefusesToRedefineTheSharedGrammar(t *testing.T) {
	// The grammar must read identically on every tool, so a toolkit that
	// redefines one of its names fails the build rather than shipping a tool
	// whose "shared" argument means something else.
	base := []byte(`{"type":"object","properties":{"find":{"type":"string","description":"toolkit wording"}}}`)
	assert.PanicsWithValue(t,
		`textpatch: tool schema redefines shared property "find"`,
		func() { withPatchProperties(base) })
}

func TestWithPatchPropertiesMergesIntoADisjointSchema(t *testing.T) {
	base := []byte(`{"type":"object","properties":{"asset_id":{"type":"string"}}}`)
	merged := withPatchProperties(base)

	var schema map[string]any
	require.NoError(t, json.Unmarshal(merged, &schema))
	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)

	assert.Contains(t, props, "asset_id", "the toolkit's own arguments survive")
	assert.Contains(t, props, "edits")
	assert.Contains(t, props, "find")
}

func TestWithPatchPropertiesPanicsOnABrokenSchema(t *testing.T) {
	assert.Panics(t, func() { withPatchProperties([]byte(`not json`)) })
	assert.Panics(t, func() { withPatchProperties([]byte(`{"type":"object"}`)) })
}

// TestWithRefCapPanicsOnASchemaWithNoReferences pins the authoring guard.
func TestWithRefCapPanicsOnASchemaWithNoReferences(t *testing.T) {
	assert.Panics(t, func() { WithRefCap(json.RawMessage(`{"properties":{}}`), 5) })
	assert.Panics(t, func() { WithRefCap(json.RawMessage(`not json`), 5) })
}

// Every schema is an object whose required arguments it declares, and the
// deployment's reference cap reaches the two that take references.
func TestSchemas(t *testing.T) {
	type object struct {
		Type       string         `json:"type"`
		Required   []string       `json:"required"`
		Properties map[string]any `json:"properties"`
	}
	read := func(t *testing.T, raw json.RawMessage) object {
		t.Helper()
		var o object
		require.NoError(t, json.Unmarshal(raw, &o))
		return o
	}
	for name, raw := range map[string]json.RawMessage{
		"save_asset": SaveAsset, "manage_asset": ManageAsset, "manage_feedback": ManageFeedback,
		"manage_table": ManageTable, "manage_resource": ManageResource,
	} {
		t.Run(name, func(t *testing.T) {
			o := read(t, raw)
			assert.Equal(t, "object", o.Type)
			for _, arg := range o.Required {
				assert.Contains(t, o.Properties, arg)
			}
		})
	}
	for _, raw := range []json.RawMessage{SaveAsset, ManageAsset} {
		refs, ok := read(t, WithRefCap(raw, 7)).Properties["references"].(map[string]any)
		require.True(t, ok)
		assert.EqualValues(t, 7, refs["maxItems"])
		described, ok := refs["description"].(string)
		require.True(t, ok)
		assert.True(t, strings.HasSuffix(described, "At most 7 references per asset; a declaration above that is refused."))
	}
}
