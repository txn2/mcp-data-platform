package vendortemplates

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
)

// The page names the systems the steps use, and says which of them the
// reader cannot use without saying whether such a connection exists.
func TestAbout(t *testing.T) {
	flow := scriptflow.Derive(`def main():
    rows = platform.query("SELECT body FROM tickets", connection = "warehouse")
    platform.execute("INSERT INTO copy SELECT 1", connection = "warehouse")
    platform.call("api_invoke_endpoint", {"connection": "billing", "method": "GET", "path": "/charges"})
    platform.call("api_invoke_endpoint", {"connection": "vl-prod", "method": "POST", "path": "/embed"})
    platform.notify("ops", "Done", "It is done")
`)
	require.True(t, flow.OK)
	h := &handler{cfg: Config{Usable: func(context.Context, []string) []connreach.Connection {
		return []connreach.Connection{{Name: "warehouse", Description: "Sales."}, {Name: "vl-prod", Description: "Customers."}}
	}}}
	got := h.about(t.Context(), Caller{}, flow, []string{"vl-prod"})
	require.Len(t, got.Systems, 3)
	assert.Equal(t, "warehouse", got.Systems[0].Name)
	assert.Equal(t, "Sales.", got.Systems[0].Description)
	assert.Len(t, got.Systems[0].Steps, 2)
	assert.False(t, got.Systems[0].CannotUse)
	assert.Equal(t, "billing", got.Systems[1].Name)
	assert.True(t, got.Systems[1].CannotUse)
	assert.Equal(t, messages, got.Systems[2].Name)
	assert.False(t, got.Systems[2].CannotUse)
	assert.Equal(t, []Choice{{Name: "vl-prod", Description: "Customers."}}, got.Choices)
	assert.Len(t, got.StepNames, len(flow.Nodes))
}

// A copy has a name people read, and the one in code is made from it.
func TestUse_Names(t *testing.T) {
	e := newEnv()
	const path = "/api/v1/portal/vendor-templates/vectorline/embed_table/use"
	rec := e.do(http.MethodPost, path, `{"display_name":" Embed tickets ","connection":"vl-prod"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var u Used
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &u))
	assert.Equal(t, "embed-tickets", u.Name)
	assert.Equal(t, "Embed tickets", e.adopted[0].DisplayName)

	rec = e.do(http.MethodPost, path, `{"display_name":"Embed","name":"own_name","connection":"vl-prod"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "own_name", e.adopted[1].Name)

	rec = e.do(http.MethodPost, path, `{"display_name":"Taken","connection":"vl-prod"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "exists")
	assert.Len(t, e.adopted, 2)
}
