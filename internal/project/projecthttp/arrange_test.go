package projecthttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestArrangePagesRoute is #3145's route: a lead clears the arrangement and
// the answer carries it; a pin on a page not linked is a 400, as is a body
// that is not the route's JSON; nobody signed in is a 401.
func TestArrangePagesRoute(t *testing.T) {
	h := harness{t: t, srv: server(t)}
	const priya = "priya@example.com"
	code, p := h.do(priya, http.MethodPost, base, CreateRequest{Name: "Acme website"})
	require.Equal(t, http.StatusCreated, code)
	id, _ := p["id"].(string)
	brief, _ := p["brief_page_id"].(string)
	require.NotEmpty(t, brief)

	code, got := h.do(priya, http.MethodPut, base+"/"+id+"/page-arrangement", project.PageArrangement{Order: []string{"kp_x"}})
	require.Equal(t, http.StatusOK, code, got)
	assert.Nil(t, got["pinned_page"])
	assert.Equal(t, []any{}, got["page_order"], "a page not linked is dropped from the order")

	code, _ = h.do(priya, http.MethodPut, base+"/"+id+"/page-arrangement", project.PageArrangement{Pinned: brief})
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = h.do(priya, http.MethodPut, base+"/"+id+"/page-arrangement", map[string]any{"order": "kp_a"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = h.do("", http.MethodPut, base+"/"+id+"/page-arrangement", project.PageArrangement{})
	assert.Equal(t, http.StatusUnauthorized, code)
}
