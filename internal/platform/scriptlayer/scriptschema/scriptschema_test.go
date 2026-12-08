package scriptschema

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resolved is a schema read the way the MCP server reads it.
func resolved(t *testing.T, schema any) *jsonschema.Resolved {
	t.Helper()
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	var s jsonschema.Schema
	require.NoError(t, json.Unmarshal(raw, &s))
	r, err := s.Resolve(nil)
	require.NoError(t, err)
	return r
}

func TestManageAcceptsItsCommandsAndNothingElse(t *testing.T) {
	r := resolved(t, Manage([]string{"get", "patch"}))
	assert.NoError(t, r.Validate(map[string]any{"command": "get", "name": "daily", "owner_email": "ann@example.com"}))
	assert.NoError(t, r.Validate(map[string]any{"command": "patch", "name": "daily", "discard_pending": true}))
	assert.Error(t, r.Validate(map[string]any{"name": "daily"}), "command is required")
	assert.Error(t, r.Validate(map[string]any{"command": "erase"}), "a command there is not")
	assert.Error(t, r.Validate(map[string]any{"command": "get", "unknown": "daily"}), "an argument there is not")
	assert.Error(t, r.Validate(map[string]any{"command": "get", "name": 3}), "a name that is not text")
}

func TestRunNamesItsScriptAndItsWaits(t *testing.T) {
	r := resolved(t, Run(30, 120))
	assert.NoError(t, r.Validate(map[string]any{"name": "daily", "args": map[string]any{"n": 1}, "wait_seconds": -1}))
	assert.Error(t, r.Validate(map[string]any{"args": map[string]any{}}), "name is required")
	assert.Error(t, r.Validate(map[string]any{"name": "daily", "include_state": "some"}))
	assert.Error(t, r.Validate(map[string]any{"name": "daily", "source": "x"}))
	raw, err := json.Marshal(Run(30, 120))
	require.NoError(t, err)
	assert.Contains(t, string(raw), "default 30, maximum 120")
}
