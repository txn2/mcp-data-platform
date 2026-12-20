package sitetool

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// sent is a call's arguments as they arrive.
func sent(t *testing.T, args string) Input {
	t.Helper()
	var in Input
	require.NoError(t, json.Unmarshal([]byte(args), &in))
	return in
}

// TestUpdate_Attributes: update sets a site's attributes alone and beside its
// other settings, as an object and as a string of JSON, get returns them, and
// a refusal of either half changes neither (#3157).
func TestUpdate_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindSite)
	f := newFixture()
	createSite(t, f)
	held := func() string {
		t.Helper()
		raw, err := json.Marshal(call(t, f, admin(), Input{Command: CmdGet, Site: siteName})["attributes"])
		require.NoError(t, err)
		return string(raw)
	}
	assert.Equal(t, "[]", held())

	out := call(t, f, admin(), sent(t, `{"command": "update", "site": "`+siteName+`", "add_group": "client-deliverable",
		"attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}}`))
	assert.Equal(t, siteName, out["name"])
	assert.NotEmpty(t, out["attributes"])
	assert.Contains(t, held(), "ACME-2041")

	out = call(t, f, admin(), sent(t, `{"command": "update", "site": "`+siteName+`", "description": "Spring launch",
		"attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"}`))
	assert.Equal(t, "Spring launch", out["description"])
	assert.Contains(t, held(), "ACME-2042")

	refused := refusal(t, f, admin(), sent(t, `{"command": "update", "site": "`+siteName+`", "description": "Never", "add_group": "project-details"}`))
	assert.Contains(t, refused, "applies to projects")
	refused = refusal(t, f, admin(), sent(t, `{"command": "update", "site": "`+siteName+`", "main_environment": "staging",
		"attributes": {"client-deliverable": {"billing-code": "ACME-2043"}}}`))
	assert.NotContains(t, refused, "ACME-2043")
	st, _ := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})["site"].(map[string]any)
	assert.Equal(t, "Spring launch", st["description"])
	assert.NotContains(t, held(), "ACME-2043")

	missing := sent(t, `{"command": "update", "site": "nowhere", "add_group": "client-deliverable"}`)
	assert.Contains(t, refusal(t, f, admin(), missing), "no such site")
	stranger := sent(t, `{"command": "update", "site": "`+siteName+`", "add_group": "client-deliverable"}`)
	assert.Contains(t, refusal(t, f, ctxAs("stranger@example.com", false, ""), stranger), site.ErrNotAllowed.Error())

	out = call(t, f, admin(), sent(t, `{"command": "update", "site": "`+siteName+`", "remove_group": "client-deliverable", "clear_values": true}`))
	assert.Equal(t, []any{}, out["attributes"])
}
