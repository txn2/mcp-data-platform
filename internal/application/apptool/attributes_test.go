package apptool

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// TestTool_Attributes: update sets an application's attributes alone, beside
// its other fields and with a rename, as an object and as a string of JSON; get
// returns them; and what is refused changes nothing (#3157).
func TestTool_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindApplication)
	st := &store{apps: map[string]*application.Application{}}
	svc := &appsvc.Service{Store: st, Scripts: scripts{}}
	tool := &Tool{Service: svc, Renamer: &apprename.Renamer{Apps: svc, Store: renames{s: st}, Approvals: &queue{}}}
	owner, other := session(t, tool, pcFor("jane@example.com", false)), session(t, tool, pcFor("joe@example.com", false))
	code := func(v string) map[string]any {
		return map[string]any{"client-deliverable": map[string]any{"billing-code": v}}
	}
	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop", "description": "the shop"})
	require.False(t, isErr, text)
	text, isErr = call(t, owner, map[string]any{"command": "get", "application": "shop"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"attributes":[]`)

	text, isErr = call(t, owner, map[string]any{
		"command": "update", "application": "shop", "add_group": "client-deliverable", "attributes": code("ACME-2041"),
	})
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2041")
	assert.Equal(t, "the shop", st.apps["shop"].Description)
	text, _ = call(t, owner, map[string]any{"command": "get", "application": "shop"})
	assert.Contains(t, text, "ACME-2041")

	asText, err := json.Marshal(code("ACME-2042"))
	require.NoError(t, err)
	text, isErr = call(t, owner, map[string]any{"command": "update", "application": "shop", "attributes": string(asText)})
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2042")

	// The values follow a rename in the database (000323); what the same call
	// sets is written under the new name.
	text, isErr = call(t, owner, map[string]any{"command": "create", "name": "intake", "description": "the intake"})
	require.False(t, isErr, text)
	text, isErr = call(t, owner, map[string]any{
		"command": "update", "application": "intake", "rename_to": "store",
		"add_group": "client-deliverable", "attributes": code("ACME-2043"),
	})
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2043")
	assert.Contains(t, text, `"renamed_from":"intake"`)

	for what, args := range map[string]map[string]any{
		"applies to projects":  {"application": "store", "description": "never", "add_group": "project-details"},
		"applies to projects;": {"application": "store", "rename_to": "never", "add_group": "project-details"},
		"no such application":  {"application": "nowhere", "add_group": "client-deliverable"},
	} {
		args["command"] = "update"
		text, isErr = call(t, owner, args)
		assert.True(t, isErr, what)
		assert.Contains(t, text+";", what)
	}
	text, isErr = call(t, other, map[string]any{"command": "update", "application": "store", "add_group": "client-deliverable"})
	assert.True(t, isErr)
	assert.Contains(t, text, "edited by its owner")
	assert.Equal(t, "the intake", st.apps["store"].Description)
}
