package knowledge

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyKnowledgeSchema_ChangeEditsAreTheSharedGrammar holds #2984's
// change edits to textpatch's edit list, not a hand-written copy.
func TestApplyKnowledgeSchema_ChangeEditsAreTheSharedGrammar(t *testing.T) {
	var schema struct {
		Properties struct {
			Changes struct {
				Items struct {
					Required   []string                  `json:"required"`
					Properties map[string]map[string]any `json:"properties"`
				} `json:"items"`
			} `json:"changes"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(applyKnowledgeSchema, &schema))
	edits := schema.Properties.Changes.Items.Properties["edits"]
	assert.Equal(t, "array", edits["type"])
	assert.Equal(t, changeEditsNote, edits["description"])
	items, _ := edits["items"].(map[string]any)
	assert.NotEmpty(t, items["properties"], "each edit's keys are validated")
	assert.Contains(t, schema.Properties.Changes.Items.Properties, "base_version")
	assert.NotContains(t, schema.Properties.Changes.Items.Required, "detail")
}
