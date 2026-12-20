package promptlayer

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// TestHandlePromptUpdate_Attributes: update sets a prompt's attributes alone
// and beside its other fields, as an object and as a string of JSON, get
// returns them, and a refused one changes nothing (#3157).
func TestHandlePromptUpdate_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindPrompt)
	h, store := newTestHandle()
	store.prompts["brief"] = &prompt.Prompt{
		ID: "id-1", Name: "brief", Content: "Write the brief", Scope: prompt.ScopePersonal, OwnerEmail: "user@example.com", Enabled: true,
	}
	ctx := userCtx("user@example.com", "analyst")
	run := func(args string) (string, bool) {
		t.Helper()
		var in managePromptInput
		require.NoError(t, json.Unmarshal([]byte(args), &in))
		in.Name = "brief"
		handle := h.handlePromptUpdate
		if in.Command == "get" {
			handle = h.handlePromptGet
		}
		r, _, err := handle(ctx, in)
		require.NoError(t, err)
		return resultText(r), r.IsError
	}
	text, isErr := run(`{"command": "get"}`)
	require.False(t, isErr, text)
	assert.Regexp(t, `"attributes":\s*\[\]`, text)

	text, isErr = run(`{"add_group": "client-deliverable", "attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2041")
	assert.Equal(t, "Write the brief", store.prompts["brief"].Content)
	text, isErr = run(`{"description": "For a client", "attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2042")
	assert.Equal(t, "For a client", store.prompts["brief"].Description)

	text, isErr = run(`{"description": "Never", "add_group": "project-details"}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "applies to projects")
	assert.Equal(t, "For a client", store.prompts["brief"].Description)
	text, _ = run(`{"command": "get"}`)
	assert.Contains(t, text, "ACME-2042")
	assert.Contains(t, text, "Write the brief")
}
