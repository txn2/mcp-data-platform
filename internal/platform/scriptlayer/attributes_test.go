package scriptlayer

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// TestUpdate_Attributes: update sets a script's attributes alone and beside
// its other fields, as an object and as a string of JSON, saving no version of
// the source; get returns them; and a refused one changes nothing (#3157).
func TestUpdate_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindAutomation)
	h, _ := newHandle()
	require.False(t, createDaily(t, h).IsError)
	run := func(args string) (string, bool) {
		t.Helper()
		var in manageScriptInput
		require.NoError(t, json.Unmarshal([]byte(args), &in))
		in.Name = "daily"
		res := call(t, h, authorCtx(), in)
		return resultText(res), res.IsError
	}
	get := func() map[string]any {
		t.Helper()
		return resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "daily"}))
	}
	assert.Equal(t, []any{}, get()["attributes"])

	text, isErr := run(`{"command": "update", "add_group": "client-deliverable", "attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2041")
	assert.InDelta(t, 1, get()["version"], 0)
	text, isErr = run(`{"command": "update", "description": "For a client", "attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2042")

	text, isErr = run(`{"command": "update", "description": "Never", "add_group": "project-details"}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "applies to projects")
	text, isErr = run(`{"command": "update", "description": "Never", "status": "approved", "attributes": {"client-deliverable": {"billing-code": "ACME-2043"}}}`)
	assert.True(t, isErr, text)
	got := get()
	assert.Equal(t, "For a client", got["description"])
	held, err := json.Marshal(got["attributes"])
	require.NoError(t, err)
	assert.Contains(t, string(held), "ACME-2042")

	assert.True(t, changesRecord(manageScriptInput{Attributes: json.RawMessage(`{"a": {}}`)}),
		"rename_to is sent without attributes")
}
