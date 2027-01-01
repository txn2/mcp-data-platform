//go:build integration

package projectwire

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

const (
	sam  = "sam@example.com"
	olga = "olga@example.com"
)

// mounted is projects as the server puts them together, over a real database.
type mounted struct {
	t      *testing.T
	p      *platform.Platform
	routes http.Handler
}

func mount(t *testing.T) mounted {
	t.Helper()
	_, dsn := testdb.NewWithDSN(t)
	on := true
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: &on},
		Resources: platform.ResourcesConfig{Managed: platform.ManagedResourcesCfg{Enabled: &on}},
		Sessions:  platform.SessionsConfig{Handles: platform.SessionHandlesConfig{Enabled: new(bool)}},
		Auth: platform.AuthConfig{APIKeys: platform.APIKeyAuthConfig{Enabled: true, Keys: []platform.APIKeyDef{
			{Key: "key-" + priya, Name: "priya", Email: priya, Roles: []string{"web"}}, {Key: "key-" + sam, Name: "sam", Email: sam, Roles: []string{"web"}},
		}}},
		Personas: platform.PersonasConfig{Definitions: map[string]platform.PersonaDef{
			"web-team": {DisplayName: "Web team", Roles: []string{"web"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}},
			"client":   {DisplayName: "Client", Roles: []string{"client"}, External: true},
			"no-sites": {DisplayName: "No sites", Roles: []string{"no-sites"}, Tools: platform.ToolRulesDef{Allow: []string{"*"}}, Portal: &persona.PortalAccess{Sites: new(bool)}},
		}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	_, err = p.DB().ExecContext(t.Context(), `INSERT INTO users (email, first_name, last_name, source, confirmed, roles) VALUES
		($1, 'Priya', 'Shah', 'test', true, '["web"]'), ($2, 'Sam', 'Ortiz', 'test', true, '["web"]'), ($3, 'Olga', 'Novak', 'test', true, '[]')`, priya, sam, olga)
	require.NoError(t, err)
	require.NoError(t, peoplewire.Service(p).Resolver.Reload(t.Context()))
	mux, steps := http.NewServeMux(), undo.New(p.DB())
	wrap := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := r.Header.Get("X-Who")
			roles := map[string][]string{priya: {"web"}, sam: {"web"}}[who]
			if caller, inside := selfcall.From(r.Context()); inside { // asked by a tool
				who, roles = caller.Email, caller.Roles
			}
			h.ServeHTTP(w, r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: who, Email: who, Roles: roles})))
		})
	}
	notify, err := notifydelivery.New(notifydelivery.Config{DB: p.DB()})
	require.NoError(t, err)
	t.Cleanup(notify.Stop)
	Mount(mux, p, Deps{
		Assigned: AssignedNotices(p, notify),
		Wrap:     wrap, AdminWrap: wrap, IsAdmin: func([]string) bool { return false }, Author: func(*http.Request) string { return "" },
		WritesKnowledge: func([]string) bool { return true }, Steps: steps,
		Portal: func(roles []string) persona.PortalAccess {
			per, _ := p.PersonaRegistry().GetForRoles(roles)
			return per.PortalPermissions(persona.NewToolFilter(nil).FilterTools(per, []string{persona.ToolManageSite}))
		},
	})
	steps.Mount(mux, undo.Portal{SignedIn: wrap, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	return mounted{t: t, p: p, routes: basedon.Guard("/api/v1/", mux)}
}

// ask is a portal route as who, which has to answer want.
func (m mounted) ask(who string, want int, method, path, body string) map[string]any {
	m.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/portal"+path, strings.NewReader(body))
	r.Header.Set("X-Who", who)
	w := httptest.NewRecorder()
	m.routes.ServeHTTP(w, r)
	require.Equal(m.t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
	out := map[string]any{}
	if w.Body.Len() > 0 {
		require.NoError(m.t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	}
	return out
}

func (m mounted) get(who, path string) map[string]any {
	m.t.Helper()
	return m.ask(who, http.StatusOK, http.MethodGet, path, "")
}

// TestProjectsAsTheServerMountsThemRealDB (#3315 to #3329): the pages' routes
// read the people, the pages and the work the platform really has: a team
// through a persona, a page of the project its Member writes though pages of a
// project are kept from everyone else, and a change that is taken back.
func TestProjectsAsTheServerMountsThemRealDB(t *testing.T) {
	m := mount(t)
	made := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Harbor Street","description":"Open the shop."}`)
	id, _ := made["id"].(string)
	at := "/projects/" + id
	assert.Equal(t, m.get(priya, at)["version"], made["version"], "a new project can be saved again without another read")
	assert.Len(t, m.ask(priya, http.StatusOK, http.MethodPost, at+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)["members"], 1)

	list := m.get(sam, "/projects/list?q=priya")
	require.Len(t, list["items"], 1, "found by the name of its Lead")
	row, _ := list["items"].([]any)[0].(map[string]any)
	assert.Equal(t, []any{2.0, "member"}, []any{row["people"], row["role"]})
	assert.Equal(t, 0.0, m.get(olga, "/projects/list")["all"])
	assert.Equal(t, 1.0, m.get(sam, at+"/people?persona=web-team&q=ortiz")["total"])

	page, _ := m.ask(sam, http.StatusOK, http.MethodPost, at+"/pages", `{"title":"Tills","body":"How they work."}`)["id"].(string)
	assert.Equal(t, "How they work.", m.get(priya, at+"/pages/"+page)["body"])
	assert.Len(t, m.get(priya, at+"/pages/list?q=work")["own"], 1)
	assert.Equal(t, 1.0, m.get(priya, at+"/pages/"+page+"/versions/list")["total"])
	m.ask(olga, http.StatusNotFound, http.MethodGet, at+"/pages/"+page, "")

	item := m.ask(sam, http.StatusCreated, http.MethodPost, at+"/work", `{"title":"Order the tills","assignee":"`+sam+`","due":"2026-01-05"}`)
	assert.Equal(t, 1.0, m.get(sam, "/work/list?f.person=me&f.due=late")["total"])
	assert.Equal(t, 1.0, m.get(sam, at+"/header")["late"])
	step, _ := item["undo"].(map[string]any)["id"].(string)
	m.ask(sam, http.StatusOK, http.MethodPost, "/undo/"+step, "")
	assert.Equal(t, 0.0, m.get(sam, at+"/work/list")["all"])

	lines := m.get(priya, at+"/timeline/lines")
	assert.GreaterOrEqual(t, lines["total"], 3.0, "made, a persona added, a page added")
	m.ask(olga, http.StatusNotFound, http.MethodGet, at+"/timeline/lines", "")
}

// TestFilesOfAProjectAsTheServerMountsThemRealDB: a request for a file in a
// project's folder goes to its Lead when whoever put it there is not on the
// team, and is answered for by who changes the project's files.
func TestFilesOfAProjectAsTheServerMountsThemRealDB(t *testing.T) {
	m := mount(t)
	id, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Harbor Street"}`)["id"].(string)
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+id+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)
	_, err := m.p.DB().ExecContext(t.Context(), `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('f1', 'project', $1, 'plans', 'plan.csv', 'plan.csv', '', 'text/csv', 1, 'k', 'mcp://project/' || $1 || '/plans/plan.csv', $2, $2)`, id, olga)
	require.NoError(t, err)
	deps, ok := accessreqwire.Asking(m.p, nil)
	require.True(t, ok)
	got, err := deps.Resolve(t.Context(), accessreq.TargetResource, "f1")
	require.NoError(t, err)
	assert.Equal(t, accessreq.Target{Name: "plan.csv", OwnerEmail: olga, OwnerOut: true, Others: []string{priya}}, got)
	_, err = m.p.DB().ExecContext(t.Context(), `INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, owner_email, expires_at)
		VALUES ('r1', 'resource', 'f1', 'kim', 'kim@example.com', $1, NOW() + INTERVAL '1 day')`, priya)
	require.NoError(t, err)
	for who, want := range map[string]struct {
		roles     []string
		may, asks bool
	}{priya: {[]string{"web"}, true, true}, sam: {[]string{"web"}, true, false}, olga: {nil, false, false}} {
		u := &access.User{UserID: who, Email: who, Roles: want.roles}
		assert.Equal(t, want.may, deps.MayGive(t.Context(), u, accessreq.TargetResource, "f1"), who)
		files, err := deps.Files(t.Context(), u)
		require.NoError(t, err)
		assert.Equal(t, want.asks, len(files) == 1, who)
	}
}
