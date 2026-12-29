package scriptreads

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/scriptschema"
)

// Every argument the schema publishes says which commands read it, and names
// only commands there are: a new one cannot be added without its row (#3688).
func TestTable_CoversEveryArgument(t *testing.T) {
	schema, ok := scriptschema.Manage(nil).(map[string]any)
	require.True(t, ok)
	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	for name := range props {
		if name != "command" {
			assert.NotEmpty(t, Table[name], "no command is said to read %s: add it to Table", name)
		}
	}
	for name := range Table {
		assert.Contains(t, props, name, "Table names an argument the schema does not publish")
	}
}

func TestRefusal(t *testing.T) {
	assert.Empty(t, Refusal("handler_set", json.RawMessage(`{"command":"handler_set","kind":"schedule","enabled":false}`)))
	assert.Contains(t, Refusal("handler_set", json.RawMessage(`{"dry_run":true}`)), "handler_set does not take dry_run")
	refused := Refusal("run_draft", json.RawMessage(`{"name":"daily","environment":"prod"}`))
	assert.Contains(t, refused, "run_draft does not take environment")
	assert.Contains(t, refused, "first environment")
	assert.NotContains(t, refused, "prod", "a refusal names no value")
	assert.Empty(t, Refusal("run_draft", json.RawMessage(`{"environment":null}`)))
	assert.NotContains(t, Refusal("run_draft", json.RawMessage(`{"environment":null,"cron":"@daily"}`)), "first environment")
}
