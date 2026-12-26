//go:build integration

package personaapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personaapi"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// asJSON is v as a request's body.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	out, err := json.Marshal(v)
	require.NoError(t, err)
	return string(out)
}

func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return out
}

func TestEachPartHasItsLimits_RealDB(t *testing.T) {
	s := newSite(t)
	type obj = map[string]any
	about := func(name, text string) obj {
		return obj{"about": obj{"display_name": name, "description": text, "for": "internal"}}
	}
	paths := obj{"connection": "shop", "action": "allow", "paths": numbered("/p", 1001)}
	for says, body := range map[string]obj{
		"The name has more than":         about(strings.Repeat("ä", 1001), ""),
		"The description has more than":  about("Analyst", strings.Repeat("a", 100001)),
		"Choose at most":                 {"roles": numbered("role", 1001)},
		"Type a pattern.":                {"rules": obj{"allow_tools": []string{" "}}},
		"Use a pattern in place of":      {"rules": obj{"deny_connections": numbered("c", 5001)}},
		"A rule can name":                {"api_routes": []obj{paths}},
		"The description is larger than": {"description": obj{"mode": "add", "text": strings.Repeat("a", 1<<18)}},
	} {
		send := asJSON(t, body)
		var said problem
		require.Equal(t, 400, s.call("PATCH", "/analyst", send, "", &said), says)
		assert.Contains(t, said.Detail, says)
		require.Equal(t, 400, s.call("POST", "/analyst/check", send, "", &said), "%s: a check refuses what a save does", says)
	}
	before := s.page("analyst")
	assert.Equal(t, "Analyst", before.DisplayName, "nothing of it was saved")

	// The same pattern twice is one, and what is long already stays.
	var changed personaapi.Changed
	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"rules":{"allow_tools":["trino_*"," search ","search"]}}`, "", &changed))
	assert.Equal(t, []string{"trino_*", "search"}, changed.Persona.AllowTools)
	for _, c := range [][3]string{
		{"PATCH", "/analyst", `{`},
		{"POST", "/analyst/check", `{`},
		{"POST", "/analyst/members", `{`},
		{"POST", "/new", `{`},
		{"GET", "/analyst/members?sort=color", ""},
		{"GET", "/list?sort=color", ""},
		{"GET", "/analyst/page?sort=color", ""},
		{"POST", "/analyst/members", asJSON(t, obj{"people": numbered("a@example.com", 201)})},
	} {
		assert.Equal(t, 400, s.call(c[0], c[1], c[2], "", nil), c[1])
	}
	for _, c := range [][3]string{
		{"GET", "/gone/page", ""},
		{"GET", "/gone/removal", ""},
		{"PATCH", "/gone", `{}`},
		{"POST", "/gone/check", `{}`},
		{"GET", "/gone/members/cy@example.com", ""},
		{"GET", "/analyst/members/eli@example.com", ""},
		{"POST", "/analyst/members", `{"people":["nobody@example.com"]}`},
	} {
		assert.Equal(t, 404, s.call(c[0], c[1], c[2], "", nil), c[1])
	}
}

func TestWhatThePeopleOfAPersonaCanDoInThePortal_RealDB(t *testing.T) {
	s := newSite(t)
	var changed personaapi.Changed
	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"portal":{"portal":{"assets":"own","external":true,"uploads":true},"sharing":true,"messages":false}}`, "", &changed))
	saved, ok := s.reg.Get("analyst")
	require.True(t, ok)
	assert.Equal(t, persona.PortalOwn, saved.Portal.Assets)
	assert.False(t, saved.Portal.External, "whom it is for says that, not the portal's part")
	assert.Nil(t, saved.Portal.Uploads, "uploads are for external people")
	assert.True(t, *saved.AllowSharing)

	var made personaapi.Page
	require.Equal(t, 201, s.call("POST", "/new", `{"name":"driver","display_name":"Driver","for":"external","roles":["drivers"]}`, "", &made))
	saved, ok = s.reg.Get("driver")
	require.True(t, ok)
	assert.True(t, saved.External)
	assert.Equal(t, persona.PortalShared, saved.Portal.Assets, "external people start with what is shared with them")
	assert.False(t, *saved.Portal.Search)
	assert.False(t, *saved.AllowSharing)
	require.Equal(t, 400, s.call("POST", "/new", `{"name":"copy","display_name":"Copy","for":"internal","from":"gone"}`, "", nil))
	for name, says := range map[string]string{"": "Type a short name.", "list": "uses this short name itself", "analyst": "Another persona has this name.", strings.Repeat("a", 500): "more than"} {
		var got personaapi.Available
		require.Equal(t, 200, s.call("GET", "/name-available?name="+name, "", "", &got))
		assert.False(t, got.Available)
		assert.Contains(t, got.Reason, says)
	}
}

// The role a deployment maps to a persona is told on its page, whether anybody
// has it or not.
func TestThePageTellsWhichRolesAreMapped_RealDB(t *testing.T) {
	s := newSite(t)
	assert.Equal(t, []personaapi.Role{{Role: "bi", Gives: []personaapi.Ref{}}}, s.page("analyst").Mapped)
	_, err := s.db.ExecContext(context.Background(), `UPDATE users SET roles = '["bi"]' WHERE email = 'eli@example.com'`)
	require.NoError(t, err)
	mapped := s.page("analyst").Mapped
	require.Len(t, mapped, 1)
	assert.Equal(t, 1, mapped[0].People)
	assert.Empty(t, s.page("engineer").Mapped)
}

func TestAPersonaThatCannotBeRead_RealDB(t *testing.T) {
	s := newSite(t)
	_, err := s.db.ExecContext(context.Background(), `ALTER TABLE users RENAME TO people_gone`)
	require.NoError(t, err)
	for _, c := range [][3]string{
		{"GET", "/list", ""},
		{"GET", "/roles", ""},
		{"GET", "/compare?a=analyst&b=engineer", ""},
		{"GET", "/analyst/page", ""},
		{"GET", "/analyst/removal", ""},
		{"GET", "/analyst/members", ""},
		{"GET", "/analyst/members/cy@example.com", ""},
		{"GET", "/name-available?name=x", ""},
		{"POST", "/analyst/check", `{}`},
		{"PATCH", "/analyst", `{"roles":[]}`},
		{"POST", "/new", `{"name":"x","display_name":"X","for":"internal"}`},
	} {
		r := httptest.NewRequest(c[0], "/api/v1/admin/personas"+c[1], strings.NewReader(c[2]))
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		assert.Equal(t, http.StatusInternalServerError, w.Code, c[1])
		assert.NotContains(t, w.Body.String(), "relation", c[1])
	}
	kept, _ := s.reg.Get("analyst")
	assert.Equal(t, []string{"analysts"}, kept.Roles)
}
