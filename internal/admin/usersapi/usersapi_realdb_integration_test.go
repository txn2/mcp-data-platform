//go:build integration

package usersapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/usersapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const boss = "ada@example.com"

type site struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	steps *undo.Steps
	svc   *people.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	reg := persona.NewRegistry()
	list := func(names ...string) []string { return names }
	for _, p := range []*persona.Persona{
		{Name: "admin", DisplayName: "Administrator", Roles: list("admins"), Priority: 100, Tools: persona.ToolRules{Allow: list("*")}, Connections: persona.ConnectionRules{Allow: list("*")}},
		{Name: "analyst", DisplayName: "Analyst", Roles: list("analysts"), Priority: 40, Tools: persona.ToolRules{Allow: list("trino_*"), Deny: list("trino_execute")}},
		{Name: "finance", DisplayName: "Finance", Roles: list("finance"), Priority: 50, Connections: persona.ConnectionRules{Allow: list("warehouse")}},
		{Name: "store", DisplayName: "Store", Priority: 10, Tools: persona.ToolRules{Allow: list("trino_query")}, Connections: persona.ConnectionRules{Allow: list("ware*")}},
		{Name: "courier", DisplayName: "Courier", Roles: list("couriers"), External: true, Priority: 5},
	} {
		require.NoError(t, reg.Register(p))
	}
	_, err := db.ExecContext(ctx, `INSERT INTO users (email, first_name, last_name, roles, confirmed, email_verified, last_seen_at) VALUES
		('ada@example.com', 'Ada', 'Admin', '["admins"]', true, true, NOW()),
		('ben@example.com', 'Ben', 'Both', '["finance", "analysts"]', true, true, NOW() - INTERVAL '3 days'),
		('cy@example.com', 'Cy', 'Nothing', '["interns"]', true, true, NOW() - INTERVAL '40 days'),
		('dee@example.com', 'Dee', 'Unproven', '[]', true, false, NOW() - INTERVAL '1 year'),
		('kim@example.com', 'Kim', 'Courier', '["couriers"]', true, true, NOW() - INTERVAL '1 hour')`)
	require.NoError(t, err)
	store := people.NewStore(db)
	svc := &people.Service{Store: store, Resolver: people.NewResolver(store), Registry: reg, AdminPersona: "admin", Hold: store.Hold}
	require.NoError(t, svc.Resolver.Reload(ctx))
	served := personaaccess.Inventory{
		Tools:       []personaaccess.Tool{{Name: "trino_query", Kind: "trino"}, {Name: "trino_execute", Kind: "trino"}, {Name: "search"}},
		Connections: []personaaccess.Connection{{Name: "warehouse", Kind: "trino"}},
	}
	s := &site{t: t, db: db, mux: http.NewServeMux(), steps: undo.New(db), svc: svc}
	grants := scriptgrant.NewPostgres(db)
	usersapi.Register(s.mux, func(h http.Handler) http.Handler { return h }, usersapi.Config{
		People: svc, DB: db, AdminPersona: "admin", Inventory: func(context.Context) personaaccess.Inventory { return served },
		Titles: func(context.Context) map[string]string { return map[string]string{"search": "Search"} },
		Keys: func() []auth.APIKeySummary {
			return []auth.APIKeySummary{{Name: "a", UserEmail: "ben.other@example.com"}, {Name: "b", UserEmail: "cy@example.com"}, {Name: "c"}}
		},
		RoleAutomations: grants.RoleScriptNames, AutomationsByRole: grants.CountByRole,
		Author: func(*http.Request) string { return boss }, Trail: adminchange.Trail{Steps: s.steps, DB: db},
	})
	return s
}

func (s *site) call(method, path, body, version string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/admin/people"+path, strings.NewReader(body))
	if version != "" {
		r = r.WithContext(basedon.With(r.Context(), version))
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code >= 400 {
		s.t.Log(method, path, w.Code, w.Body.String())
	}
	if into != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

type problem struct {
	Detail string `json:"detail"`
}

func line(t *testing.T, lines []usersapi.Line, name string) usersapi.Line {
	t.Helper()
	for _, l := range lines {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("no line %q", name)
	return usersapi.Line{}
}

func TestTheListSaysWhatEverybodysAccessIs_RealDB(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	_, err := s.svc.AddAlias(ctx, "ben@example.com", "ben.other@example.com", boss)
	require.NoError(t, err)
	require.NoError(t, s.svc.AssignPersonas(ctx, "dee@example.com", []string{"finance"}, boss))
	require.NoError(t, s.svc.AssignPersonas(ctx, "ben@example.com", []string{"finance", "store"}, boss))
	require.NoError(t, s.svc.AddPerson(ctx, people.NewPerson{Email: "new@example.com", By: boss}))
	require.NoError(t, s.svc.SetNoAccess(ctx, "kim@example.com", true, boss))
	var got usersapi.List
	require.Equal(t, 200, s.call("GET", "/list", "", "", &got))
	assert.Equal(t, 6, got.All, "somebody with two addresses is one user")
	assert.Equal(t, 1, got.WithoutPersona)
	assert.Equal(t, "ada@example.com", got.Users[0].Email, "the last sign-in first")
	assert.Equal(t, "new@example.com", got.Users[5].Email, "never is last")
	by := map[string]usersapi.User{}
	for _, u := range got.Users {
		by[u.Email] = u
	}
	for email, access := range map[string]string{
		"ada@example.com": "has_persona", "cy@example.com": "no_persona", "dee@example.com": "not_confirmed", "kim@example.com": "no_access", "new@example.com": "not_signed_in",
	} {
		assert.Equal(t, access, by[email].Access, email)
	}
	assert.True(t, by["ada@example.com"].Administrator)
	assert.Equal(t, boss, by["kim@example.com"].NoAccess.By)
	ben := by["ben@example.com"]
	require.Len(t, ben.Personas, 2, "the analyst's comes after the finance's")
	assert.Equal(t, []string{"finance"}, ben.Personas[0].Roles)
	assert.True(t, ben.Personas[0].ByHand)
	assert.Empty(t, ben.Personas[1].Roles)
	for query, want := range map[string]int{
		"q=ben.other": 1, "q=store": 1, "q=interns": 1, "f.persona=none": 4, "f.persona=finance": 1, "f.given_by=hand": 1, "f.given_by=role": 2,
		"f.given_by=nothing": 4, "f.last_sign_in=24h": 2, "f.last_sign_in=7d": 1, "f.last_sign_in=older": 1, "f.last_sign_in=never": 1, "f.role=none": 2,
		"f.access=no_access&f.access=no_persona": 2,
	} {
		require.Equal(t, 200, s.call("GET", "/list?"+query, "", "", &got), query)
		assert.Equal(t, want, got.Total, query)
	}
	require.Equal(t, 200, s.call("GET", "/list?sort=-name", "", "", &got))
	assert.Equal(t, "new@example.com", got.Users[0].Email, "without a name the address is shown, and sorted by")
	assert.Equal(t, "kim@example.com", got.Users[1].Email)
	require.Equal(t, 400, s.call("GET", "/list?f.secret=x", "", "", nil))
}

func TestAUserIsFoundByAnyAddress_RealDB(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	_, err := s.svc.AddAlias(ctx, "ben@example.com", "ben.other@example.com", boss)
	require.NoError(t, err)
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('a1', 'x', 'ben@example.com', 'A', 'text/plain', 'b', 'k1'), ('a2', 'x', 'ben.other@example.com', 'B', 'text/plain', 'b', 'k2'), ('a3', 'x', 'cy@example.com', 'C', 'text/plain', 'b', 'k3')`,
		`INSERT INTO scripts (id, name, owner_email) VALUES ('11111111-1111-1111-1111-111111111111', 'close', 'ben@example.com')`,
		`INSERT INTO script_grants (script_id, principal_kind, principal, granted_by) VALUES ('11111111-1111-1111-1111-111111111111', 'role', 'monthly-close', 'x')`,
	} {
		_, err := s.db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	require.NoError(t, s.svc.AddRole(ctx, "ben@example.com", "monthly-close", boss))
	require.NoError(t, s.svc.AssignPersonas(ctx, "ben@example.com", []string{"analyst"}, boss))
	var p usersapi.Page
	require.Equal(t, 200, s.call("GET", "/ben.other@example.com/page?sort=name&q=example.com", "", "", &p))
	assert.Equal(t, listquery.Place{Previous: "ada@example.com", Next: "cy@example.com", Position: 2, Total: 5}, p.Place)
	assert.Equal(t, "ben@example.com", p.Email)
	assert.Equal(t, usersapi.Owns{Assets: 2, Automations: 1, APIKeys: 1}, p.Owns)
	assert.Equal(t, boss, p.Personas[1].AddedBy)
	require.Len(t, p.HereRoles, 1)
	assert.Equal(t, 1, p.HereRoles[0].Automations)
	assert.Empty(t, p.HereRoles[0].Gives)
	require.Len(t, p.SignInRoles, 2)
	assert.Nil(t, p.SignInRoles[0].First)
	assert.Len(t, p.Addresses, 2)
	assert.True(t, p.Addresses[0].Main)
	assert.Equal(t, usersapi.Some{Can: 0, Of: 3}, p.Tools, "one has the tool, the other the connection")

	require.NoError(t, s.svc.AssignPersonas(ctx, "dee@example.com", []string{"finance"}, boss))
	p = usersapi.Page{}
	require.Equal(t, 200, s.call("GET", "/dee@example.com/page", "", "", &p))
	require.Len(t, p.NotCounted, 1)
	assert.Equal(t, "not_confirmed", p.NotCounted[0].Why)
	assert.True(t, p.Addresses[0].NotConfirmed)
	require.Equal(t, 404, s.call("GET", "/gone@example.com/page", "", "", nil))
	require.Equal(t, 404, s.call("GET", "/gone@example.com/use", "", "", nil))
}

// Why a persona given by hand does not count is said for what it is, with No
// access or without: No access is not the reason for one that never counted.
func TestWhyAPersonaGivenByHandDoesNotCount_RealDB(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	why := func(email string) (counts []string, not map[string]string) {
		var p usersapi.Page
		require.Equal(t, 200, s.call("GET", "/"+email+"/page", "", "", &p))
		for _, held := range p.Personas {
			counts = append(counts, held.Name)
		}
		not = map[string]string{}
		for _, u := range p.NotCounted {
			not[u.Persona] = u.Why
		}
		return counts, not
	}
	for _, email := range []string{"cy@example.com", "kim@example.com", "dee@example.com"} {
		require.NoError(t, s.svc.AssignPersonas(ctx, email, []string{"store", "finance"}, boss))
	}
	for _, noAccess := range []bool{false, true} {
		for _, email := range []string{"cy@example.com", "kim@example.com", "dee@example.com"} {
			require.NoError(t, s.svc.SetNoAccess(ctx, email, noAccess, boss))
		}
		counts, not := why("cy@example.com")
		assert.Equal(t, []string{"finance", "store"}, counts, "they count again once No access is ended")
		assert.Empty(t, not)
		counts, not = why("kim@example.com")
		assert.Equal(t, []string{"courier"}, counts)
		assert.Equal(t, map[string]string{"store": "external", "finance": "external"}, not)
		_, not = why("dee@example.com")
		assert.Equal(t, map[string]string{"store": "not_confirmed", "finance": "not_confirmed"}, not)
	}
	require.NoError(t, s.svc.Registry.Unregister("store"))
	counts, not := why("cy@example.com")
	assert.Equal(t, []string{"finance"}, counts)
	assert.Equal(t, map[string]string{"store": "deleted"}, not, "nobody external here")
}

func TestWhySomebodyCannotUseSomething_RealDB(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	require.NoError(t, s.svc.AssignPersonas(ctx, "ben@example.com", []string{"analyst"}, boss))
	use := func(email string) usersapi.Use {
		var u usersapi.Use
		require.Equal(t, 200, s.call("GET", "/"+email+"/use", "", "", &u))
		return u
	}
	u := use("ben@example.com")
	q := line(t, u.Tools, "trino_query")
	assert.False(t, q.Can)
	require.Len(t, q.ToolBy, 1)
	assert.Equal(t, "analyst", q.ToolBy[0].Name)
	assert.Equal(t, "trino_*", q.ToolBy[0].Rule)
	assert.Equal(t, "warehouse", q.Connection)
	assert.Equal(t, "finance", q.ConnectionBy.Name)
	e := line(t, u.Tools, "trino_execute")
	assert.False(t, e.Can)
	assert.Contains(t, e.Not, usersapi.Refuser{Decider: usersapi.Decider{Ref: usersapi.Ref{Name: "analyst", DisplayName: "Analyst"}, Rule: "trino_execute"}, Why: "denies"})
	assert.Equal(t, "Search", line(t, u.Tools, "search").Title)
	assert.True(t, line(t, u.Connections, "warehouse").Can)
	assert.Equal(t, "own", line(t, u.Portal, "assets").Level)

	require.NoError(t, s.svc.AssignPersonas(ctx, "cy@example.com", []string{"store"}, boss))
	q = line(t, use("cy@example.com").Tools, "trino_query")
	assert.True(t, q.Can)
	assert.Equal(t, "store", q.By[0].Name)
	u = use("dee@example.com")
	assert.False(t, line(t, u.Tools, "trino_query").Can)
	assert.Empty(t, u.Portal)
	assert.Equal(t, "external", line(t, use("kim@example.com").Tools, "search").Not[0].Why)
}

func TestAccessIsChangedForSeveralAndTakenBack_RealDB(t *testing.T) {
	s := newSite(t)
	check := func(body string) usersapi.Check {
		var c usersapi.Check
		require.Equal(t, 200, s.call("POST", "/access/check", body, "", &c), body)
		return c
	}
	body := `{"people":["ben@example.com","dee@example.com","kim@example.com"],"add_personas":["store"]}`
	c := check(body)
	assert.Equal(t, 3, c.Changes)
	assert.Equal(t, 1, c.NotConfirmed)
	assert.Equal(t, 1, c.External)
	assert.Nil(t, c.Effect)
	assert.Empty(t, s.svc.Resolver.Assigned("ben@example.com"), "a check changes nothing")
	var done usersapi.Changed
	require.Equal(t, 200, s.call("POST", "/access", body, "", &done))
	assert.Equal(t, 3, done.Changed)
	require.Len(t, done.Users, 3)
	assert.Equal(t, s.svc.Version(done.Users[0].Email), done.Users[0].Version, "the next change needs no other read")
	require.NoError(t, undotest.Take(s.steps, done.Undo.ID, boss))
	assert.Empty(t, s.svc.Resolver.Assigned("ben@example.com"))

	c = check(`{"people":["cy@example.com"],"add_personas":["store"]}`)
	assert.Equal(t, []string{"trino_query"}, c.Effect.Tools.Gains)
	assert.Equal(t, []string{"warehouse"}, c.Effect.Connections.Gains)
	assert.Contains(t, c.Effect.Portal.Gains, "assets")
	c = check(`{"people":["ben@example.com"],"add_roles":["analysts"]}`)
	assert.Equal(t, "finance", c.Effect.Roles[0].First.Name)
	assert.Equal(t, 1, check(`{"people":["cy@example.com"],"add_roles":["admins"]}`).MakesAdministrators)

	var said problem
	all := `{"people":["ada@example.com","ben@example.com"],"no_access":true}`
	c = check(all)
	assert.Contains(t, c.Refused, "At least one administrator is required")
	require.Equal(t, 409, s.call("POST", "/access", all, "", &said))
	assert.Equal(t, c.Refused, said.Detail)
	assert.False(t, s.svc.Resolver.NoAccess("ben@example.com"), "refused for one is refused for all")
	for _, bad := range []string{
		`{"people":[],"no_access":true}`, `{"people":["ben@example.com"]}`, `{"people":["ben@example.com"],"add_personas":["courier"]}`,
		`{"people":["ben@example.com"],"add_roles":["platform-persona:admin"]}`, `{"people":["ben@example.com"],"add_roles":["a b"]}`,
	} {
		assert.Equal(t, 400, s.call("POST", "/access", bad, "", nil), bad)
	}
	require.Equal(t, 404, s.call("POST", "/access", `{"people":["gone@example.com"],"no_access":true}`, "", nil))

	version := s.svc.Version("ben@example.com")
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["ben@example.com"],"add_roles":["analysts-2"]}`, version, &done))
	require.Equal(t, 409, s.call("POST", "/access", `{"people":["ben@example.com"],"no_access":true}`, version, nil), "changed since")
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["ben@example.com"],"no_access":true}`, done.Users[0].Version, nil))
	require.ErrorIs(t, undotest.Take(s.steps, done.Undo.ID, boss), undo.ErrChanged)
}

func TestUsersAreAddedTogether_RealDB(t *testing.T) {
	s := newSite(t)
	_, err := s.svc.AddAlias(context.Background(), "ben@example.com", "ben.other@example.com", boss)
	require.NoError(t, err)
	var seen usersapi.Checked
	require.Equal(t, 200, s.call("POST", "/known", `{"emails":["New@Example.com","new@example.com","nonsense","ben.other@example.com"]}`, "", &seen))
	assert.Equal(t, []string{"new@example.com"}, seen.New)
	assert.Equal(t, []string{"nonsense"}, seen.Wrong)
	require.Len(t, seen.Already, 1)
	assert.Equal(t, "ben@example.com", seen.Already[0].User.Email)
	var added usersapi.Added
	require.Equal(t, 201, s.call("POST", "/new", `{"users":[{"email":"New@Example.com","first_name":"New"},{"email":"ben.other@example.com"}],"personas":["store"]}`, "", &added))
	require.Len(t, added.Added, 1)
	assert.Equal(t, "New", added.Added[0].FirstName)
	assert.Len(t, added.Already, 1)
	require.NoError(t, undotest.Take(s.steps, added.Undo.ID, boss))
	var list usersapi.List
	require.Equal(t, 200, s.call("GET", "/list?q=new@example.com", "", "", &list))
	assert.Zero(t, list.Total)

	require.Equal(t, 201, s.call("POST", "/new", `{"users":[{"email":"one@example.com"},{"email":"two@example.com"}]}`, "", &added))
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["one@example.com"],"add_personas":["store"]}`, "", nil))
	var part *undo.PartError
	require.ErrorAs(t, undotest.Take(s.steps, added.Undo.ID, boss), &part)
	assert.Equal(t, undo.PartError{Left: 1}, *part, "who was given something since stays")
	assert.Equal(t, []string{"store"}, s.svc.Resolver.Assigned("one@example.com"))
	require.Equal(t, 200, s.call("GET", "/list?q=two@example.com", "", "", &list))
	assert.Zero(t, list.Total)
	require.Equal(t, 201, s.call("POST", "/new", `{"users":[{"email":"six@example.com"}]}`, "", &added))
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["six@example.com"],"no_access":true}`, "", nil))
	require.ErrorIs(t, undotest.Take(s.steps, added.Undo.ID, boss), undo.ErrChanged)
	assert.True(t, s.svc.Resolver.NoAccess("six@example.com"))
	long := strings.Repeat("é", 101)
	for _, bad := range []string{
		`{"users":[]}`, `{"users":[{"email":"nonsense"}]}`, `{"users":[{"email":"x@example.com","first_name":"` + long + `"}]}`,
		`{"users":[{"email":"x@example.com"}],"personas":["courier"]}`,
	} {
		assert.Equal(t, 400, s.call("POST", "/new", bad, "", nil), bad)
	}
}
