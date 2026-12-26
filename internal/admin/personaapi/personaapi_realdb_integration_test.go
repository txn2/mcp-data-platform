//go:build integration

package personaapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personaapi"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

const boss = "boss@example.com"

type site struct {
	t     *testing.T
	db    *sql.DB
	mux   *http.ServeMux
	steps *undo.Steps
	svc   *people.Service
	reg   *persona.Registry
	// unfiled is that the configuration file names no persona any more.
	unfiled bool
}

func all(names ...string) persona.ToolRules { return persona.ToolRules{Allow: names} }

func newSite(t *testing.T) *site {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	reg, saved := persona.NewRegistry(), personastore.NewPostgresStore(db)
	file := &persona.Persona{Name: "finance", DisplayName: "Finance", Roles: []string{"finance"}, Priority: 50, Source: personasave.SourceFile}
	require.NoError(t, reg.Register(file))
	for _, p := range []*persona.Persona{
		{Name: "admin", DisplayName: "Administrator", Roles: []string{"admins"}, Priority: 100, Tools: all("*"), Connections: persona.ConnectionRules{Allow: []string{"*"}}},
		{Name: "analyst", DisplayName: "Analyst", Roles: []string{"analysts"}, Priority: 40, Tools: all("trino_*"), Connections: persona.ConnectionRules{Allow: []string{"warehouse"}}},
		{Name: "engineer", DisplayName: "Engineer", Roles: []string{"engineers"}, Priority: 41, Tools: all("s3_*", "trino_*")},
		{Name: "courier", DisplayName: "Courier", Roles: []string{"couriers"}, External: true},
		{Name: "sync", DisplayName: "Shop sync", Roles: []string{"sync"}, ServiceAccount: true, Tools: all("api_invoke_endpoint")},
	} {
		p.Source = personasave.SourceDatabase
		require.NoError(t, saved.Set(ctx, personastore.DefinitionFromPersona(p, boss)))
		require.NoError(t, reg.Register(p))
	}
	_, err := db.ExecContext(ctx, `INSERT INTO users (email, first_name, last_name, roles, confirmed, email_verified) VALUES
		('ada@example.com', 'Ada', 'Admin', '["admins"]', true, true),
		('ben@example.com', 'Ben', 'Both', '["analysts", "engineers"]', true, true),
		('cy@example.com', 'Cy', 'Analyst', '["analysts"]', true, true),
		('dee@example.com', 'Dee', 'Unproven', '[]', true, false),
		('eli@example.com', 'Eli', 'Nobody', '["interns"]', true, true)`)
	require.NoError(t, err)
	store := people.NewStore(db)
	svc := &people.Service{Store: store, Resolver: people.NewResolver(store), Registry: reg, AdminPersona: "admin", Hold: store.Hold}
	require.NoError(t, svc.Resolver.Reload(ctx))
	served := personaaccess.Inventory{
		Tools:       []personaaccess.Tool{{Name: "trino_query", Kind: "trino"}, {Name: "s3_list", Kind: "s3"}, {Name: "search"}},
		Connections: []personaaccess.Connection{{Name: "warehouse", Kind: "trino"}, {Name: "files", Kind: "s3"}},
	}
	inv := func(context.Context) personaaccess.Inventory { return served }
	keys := func() []auth.APIKeySummary {
		return []auth.APIKeySummary{{Name: "a", Roles: []string{"sync"}}, {Name: "b", Roles: []string{"sync"}, Expired: true}, {Name: "c", UserEmail: "cy@example.com"}}
	}
	s := &site{t: t, db: db, mux: http.NewServeMux(), steps: undo.New(db), svc: svc, reg: reg}
	personaapi.Register(s.mux, func(h http.Handler) http.Handler { return h }, personaapi.Config{
		Saver: &personasave.Saver{Registry: reg, Store: saved, AdminPersona: "admin", Keep: svc.KeepAnAdmin, File: func(name string) *persona.Persona {
			if name != file.Name || s.unfiled {
				return nil
			}
			return new(*file)
		}},
		People: svc, Personas: reg, AdminPersona: "admin", RoleMapping: map[string]string{"bi": "analyst"},
		Report:    personaaccess.New(personaaccess.Config{Personas: reg, AdminPersona: "admin", DB: db, People: svc, Keys: keys, Inventory: inv}),
		Inventory: inv, Keys: keys,
		Versions: func(ctx context.Context, name string) ([]configlog.Latest, error) {
			return configlog.Versions(ctx, db, configlog.KindPersona, name)
		},
		Description: func(context.Context) string { return "The platform." }, Instructions: func(context.Context) string { return "Be exact." },
		AutomationsByRole: func(context.Context) (map[string]int, error) { return map[string]int{"analysts": 2, "drivers": 1}, nil },
		Author:            func(*http.Request) string { return boss }, Trail: adminchange.Trail{Steps: s.steps, DB: db},
	})
	return s
}

func (s *site) call(method, path, body, version string, into any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/admin/personas"+path, strings.NewReader(body))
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

func (s *site) page(name string) personaapi.Page {
	s.t.Helper()
	var p personaapi.Page
	require.Equal(s.t, 200, s.call("GET", "/"+name+"/page", "", "", &p))
	return p
}

func (s *site) order() []string {
	out := []string{}
	for _, r := range s.page("admin").Order {
		out = append(out, r.Name)
	}
	return out
}

type problem struct {
	Detail string `json:"detail"`
}

func TestTheListCountsWhoReallyHasAPersona_RealDB(t *testing.T) {
	s := newSite(t)
	require.NoError(t, s.svc.AssignPersonas(context.Background(), "cy@example.com", []string{"engineer"}, boss))
	require.NoError(t, s.svc.AssignPersonas(context.Background(), "dee@example.com", []string{"analyst"}, boss))
	var got personaapi.List
	require.Equal(t, 200, s.call("GET", "/list", "", "", &got))
	by := map[string]personaapi.Row{}
	for _, r := range got.Personas {
		by[r.Name] = r
	}
	assert.Equal(t, 1, by["analyst"].People, "ben has the engineer's, which comes first; dee's address is not confirmed")
	assert.Zero(t, by["analyst"].Only, "cy has another")
	assert.Zero(t, by["analyst"].ByHand)
	assert.Equal(t, 2, by["engineer"].People)
	assert.Equal(t, 1, by["engineer"].ByHand)
	assert.Zero(t, by["engineer"].Only)
	assert.Equal(t, 1, by["sync"].APIKeys, "an ended key does not count")
	assert.Equal(t, 1, by["analyst"].APIKeys, "a key without roles has what its owner has")
	assert.Equal(t, 1, by["analyst"].Use.Tools)
	assert.Zero(t, by["engineer"].Use.Tools, "a tool without a connection for it cannot be used")
	assert.Equal(t, "It is set in the configuration file", by["finance"].NotDeletable)
	assert.Nil(t, by["finance"].ChangedAt)
	assert.Equal(t, "This persona is required", by["admin"].NotDeletable)
	assert.Equal(t, boss, by["analyst"].ChangedBy)
	assert.Equal(t, "engineer", got.Personas[0].Name, "the most people first")

	for query, want := range map[string]int{
		"q=engineers": 1, "f.tool=trino_query": 2, "f.tool=none": 4, "f.connection=warehouse": 2, "f.for=external": 1, "f.people=nobody": 2,
		"f.people=program": 1, "f.set_in=file": 1, "f.role=analysts": 1,
	} {
		require.Equal(t, 200, s.call("GET", "/list?"+query, "", "", &got), query)
		assert.Equal(t, want, got.Total, query)
	}
	var roles personaapi.Roles
	require.Equal(t, 200, s.call("GET", "/roles", "", "", &roles))
	assert.Equal(t, "analysts", roles.Roles[0].Role)
	assert.Equal(t, 2, roles.Roles[0].People)
	assert.Equal(t, "Analyst", roles.Roles[0].Gives[0].DisplayName)
	var two personaapi.Comparison
	require.Equal(t, 200, s.call("GET", "/compare?a=analyst&b=courier", "", "", &two))
	assert.Equal(t, []string{"warehouse"}, two.A.Connections)
	assert.Empty(t, two.B.Tools)
	assert.Equal(t, 404, s.call("GET", "/compare?a=analyst&b=gone", "", "", nil))
}

func TestAPartOfAPersonaIsSavedAloneAndTakenBack_RealDB(t *testing.T) {
	s := newSite(t)
	before := s.page("analyst")
	var changed personaapi.Changed
	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"instructions":{"mode":"replace","text":"Only this."}}`, before.Version, &changed))
	assert.Equal(t, "Only this.", changed.Texts.Instructions.Read)
	assert.Equal(t, "The platform.", changed.Texts.Description.Read)
	assert.Equal(t, before.Persona.AllowTools, changed.Persona.AllowTools)
	require.Equal(t, 409, s.call("PATCH", "/analyst", `{"roles":[]}`, before.Version, nil))
	require.NotNil(t, changed.Undo)
	require.NoError(t, undotest.Take(s.steps, changed.Undo.ID, boss))
	assert.Equal(t, "Be exact.", s.page("analyst").Texts.Instructions.Read)

	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"about":{"display_name":"First","description":"","for":"internal"}}`, "", &changed))
	first := changed.Undo.ID
	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"about":{"display_name":"Second","description":"","for":"internal"}}`, "", nil))
	require.ErrorIs(t, undotest.Take(s.steps, first, boss), undo.ErrChanged)
	assert.Equal(t, "Second", s.page("analyst").DisplayName)

	require.Equal(t, 200, s.call("PATCH", "/finance", `{"rules":{"allow_tools":["search"],"deny_tools":[],"allow_connections":[],"deny_connections":[]}}`, "", &changed))
	assert.Equal(t, personaapi.SetBoth, changed.SetIn)
	require.NoError(t, undotest.Take(s.steps, changed.Undo.ID, boss))
	finance := s.page("finance")
	assert.Equal(t, personaapi.SetFile, finance.SetIn, "it follows the file again")
	assert.Empty(t, finance.Persona.AllowTools)
}

func TestTheOrderIsAPlace_RealDB(t *testing.T) {
	s := newSite(t)
	require.Equal(t, []string{"admin", "finance", "engineer", "analyst", "courier", "sync"}, s.order())
	var would personaapi.Effect
	require.Equal(t, 200, s.call("POST", "/analyst/check", `{"order":{"after":"finance"}}`, "", &would))
	assert.Equal(t, 1, would.Gain, "ben gets it, since it comes before the engineer's")
	assert.Empty(t, would.Refused)
	assert.Empty(t, would.Renumbered)
	require.Equal(t, 200, s.call("PATCH", "/analyst", `{"order":{"after":"finance"}}`, "", nil))
	assert.Equal(t, []string{"admin", "finance", "analyst", "engineer", "courier", "sync"}, s.order())

	require.Equal(t, 200, s.call("PATCH", "/engineer", `{"order":{"after":"analyst"}}`, "", nil))
	require.Equal(t, 200, s.call("PATCH", "/courier", `{"order":{"after":"finance"}}`, "", nil))
	require.Equal(t, 200, s.call("PATCH", "/sync", `{"order":{"after":"finance"}}`, "", nil))
	for range 3 { // until there is no number left between two of them
		require.Equal(t, 200, s.call("PATCH", "/courier", `{"order":{"after":"finance"}}`, "", nil))
		require.Equal(t, 200, s.call("PATCH", "/sync", `{"order":{"after":"finance"}}`, "", nil))
	}
	was := s.order()
	assert.Equal(t, []string{"admin", "finance", "sync", "courier", "analyst", "engineer"}, was)
	var changed personaapi.Changed
	require.Equal(t, 200, s.call("PATCH", "/engineer", `{"order":{"after":"sync"}}`, "", &changed))
	assert.Equal(t, []string{"admin", "finance", "sync", "engineer", "courier", "analyst"}, s.order())
	require.NoError(t, undotest.Take(s.steps, changed.Undo.ID, boss))
	assert.Equal(t, was, s.order())

	require.Equal(t, 200, s.call("PATCH", "/engineer", `{"order":{"after":""}}`, "", nil))
	assert.Equal(t, "engineer", s.order()[0])
}

func TestNoChangeOfAPersonaTakesTheLastAdministratorAway_RealDB(t *testing.T) {
	s := newSite(t)
	_, err := s.db.ExecContext(context.Background(), `UPDATE users SET roles = '["admins", "engineers"]' WHERE email = 'ada@example.com'`)
	require.NoError(t, err)
	for _, c := range []struct{ name, body, says string }{
		{"admin", `{"roles":["nobody-has-it"]}`, "Keep a role that someone has"},
		{"engineer", `{"order":{"after":""}}`, "Choose another position"},
	} {
		var would personaapi.Effect
		require.Equal(t, 200, s.call("POST", "/"+c.name+"/check", c.body, "", &would))
		assert.Contains(t, would.Refused, c.says)
		assert.Equal(t, 1, would.AdministratorsNow)
		assert.Zero(t, would.AdministratorsAfter)
		var said problem
		require.Equal(t, 409, s.call("PATCH", "/"+c.name, c.body, "", &said))
		assert.Equal(t, would.Refused, said.Detail)
	}
	var said problem
	require.Equal(t, 400, s.call("PATCH", "/admin", `{"about":{"display_name":"A","description":"","for":"external"}}`, "", &said))
	assert.Contains(t, said.Detail, "always for internal people")

	require.NoError(t, s.svc.AssignPersonas(context.Background(), "cy@example.com", []string{"admin"}, boss))
	require.Equal(t, 200, s.call("PATCH", "/admin", `{"roles":[]}`, "", nil))
	var m personaapi.Member
	require.Equal(t, 200, s.call("GET", "/admin/members/cy@example.com", "", "", &m))
	assert.Equal(t, "At least one administrator is required. Add another person to this persona first.", m.NotRemovable)
	require.Equal(t, 409, s.call("DELETE", "/admin/members/cy@example.com", "", "", nil))
}

// Who a change is about is named for every kind of change, and saving it moves
// exactly those.
func TestAChangeNamesWhoItIsAbout_RealDB(t *testing.T) {
	who := func(first string) personaapi.Who {
		full := map[string]string{"ben": "Ben Both", "cy": "Cy Analyst", "eli": "Eli Nobody"}
		return personaapi.Who{Email: first + "@example.com", Name: full[first]}
	}
	none := []personaapi.Who{}
	for _, c := range []struct {
		name, persona, body string
		gain, lose          []personaapi.Who
	}{
		{"roles", "engineer", `{"roles":["analysts","interns"]}`, []personaapi.Who{who("cy"), who("eli")}, none},
		{"no roles", "analyst", `{"roles":[]}`, none, []personaapi.Who{who("cy")}},
		{"order", "analyst", `{"order":{"after":"finance"}}`, []personaapi.Who{who("ben")}, none},
		{"external", "analyst", `{"about":{"display_name":"Analyst","description":"","for":"external"}}`, []personaapi.Who{who("ben")}, none},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			if c.name == "external" {
				// Of two external personas the first is the only one a person has.
				s.reg.SetCombine(persona.CombineAll)
				_, err := s.db.ExecContext(context.Background(), `UPDATE users SET roles = '["analysts", "couriers"]' WHERE email = 'ben@example.com'`)
				require.NoError(t, err)
			}
			holders := func() []string {
				var got personaapi.Members
				require.Equal(t, 200, s.call("GET", "/"+c.persona+"/members?f.view=everyone", "", "", &got))
				out := []string{}
				for _, m := range got.Members {
					out = append(out, m.Email)
				}
				return out
			}
			before := holders()
			var would personaapi.Effect
			require.Equal(t, 200, s.call("POST", "/"+c.persona+"/check", c.body, "", &would))
			assert.Equal(t, c.gain, would.GainFirst)
			assert.Equal(t, c.lose, would.LoseFirst)
			assert.Equal(t, len(c.gain), would.Gain)
			assert.Equal(t, len(c.lose), would.Lose)
			require.Equal(t, 200, s.call("PATCH", "/"+c.persona, c.body, "", nil))
			want := before
			for _, w := range c.lose {
				want = slices.DeleteFunc(want, func(e string) bool { return e == w.Email })
			}
			for _, w := range c.gain {
				want = append(want, w.Email)
			}
			assert.ElementsMatch(t, want, holders())
		})
	}
}

func TestOnlyTheFirstFiveAreNamed_RealDB(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (email, first_name, last_name, roles, confirmed, email_verified) VALUES
		('z1@example.com', 'Abe', '', '["interns"]', true, true), ('a2@example.com', 'zoe', '', '["interns"]', true, true),
		('fay@example.com', '', '', '["interns"]', true, true), ('d4@example.com', 'Dan', '', '["interns"]', true, true),
		('g5@example.com', 'gus', '', '["interns"]', true, true), ('no@example.com', 'Aaron', '', '["interns"]', true, true)`)
	require.NoError(t, err)
	require.NoError(t, s.svc.SetNoAccess(ctx, "no@example.com", true, boss))
	var would personaapi.Effect
	require.Equal(t, 200, s.call("POST", "/engineer/check", `{"roles":["interns"]}`, "", &would))
	assert.Equal(t, 6, would.Gain, "somebody with No access gets nothing")
	names := []string{}
	for _, w := range would.GainFirst {
		names = append(names, w.Name)
	}
	assert.Equal(t, []string{"Abe", "Dan", "Eli Nobody", "fay@example.com", "gus"}, names)
	assert.Equal(t, []personaapi.Who{{Email: "ben@example.com", Name: "Ben Both"}}, would.LoseFirst)

	require.Equal(t, 200, s.call("PATCH", "/engineer", `{"roles":["interns"]}`, "", nil))
	var got personaapi.Members
	require.Equal(t, 200, s.call("GET", "/engineer/members?f.view=everyone", "", "", &got))
	for i, w := range would.GainFirst {
		assert.Equal(t, w.Email, got.Members[i].Email, "the order of the members list")
	}
}

func TestPeopleAreAddedAndRemovedByHand_RealDB(t *testing.T) {
	s := newSite(t)
	var done personaapi.PeopleChanged
	require.Equal(t, 200, s.call("POST", "/analyst/members", `{"people":["eli@example.com","dee@example.com","ben@example.com"]}`, "", &done))
	assert.Equal(t, 3, done.Changed)
	var got personaapi.Members
	require.Equal(t, 200, s.call("GET", "/analyst/members?f.view=everyone", "", "", &got))
	assert.Equal(t, 3, got.People, "dee's address is not confirmed")
	assert.Equal(t, 3, got.Total)
	require.Equal(t, 200, s.call("GET", "/analyst/members?f.view=not_counted", "", "", &got))
	require.Len(t, got.Members, 1)
	assert.Equal(t, "dee@example.com", got.Members[0].Email)
	require.NoError(t, s.svc.SetNoAccess(context.Background(), "eli@example.com", true, boss))
	_, err := s.svc.AddAlias(context.Background(), "ben@example.com", "ben.other@example.com", boss)
	require.NoError(t, err)
	require.Equal(t, 200, s.call("GET", "/analyst/members?q=cy&per_page=1&among=cy@example.com&among=Ben.Other@example.com&among=dee@example.com&among=eli@example.com&among=gone@example.com", "", "", &got))
	assert.Equal(t, []string{"Ben.Other@example.com", "dee@example.com", "eli@example.com"}, got.Added, "whatever the page shows; cy has it by a role")
	require.Equal(t, 400, s.call("GET", "/analyst/members?"+strings.Repeat("among=a@example.com&", 201), "", "", nil))
	require.NoError(t, s.svc.SetNoAccess(context.Background(), "eli@example.com", false, boss))
	require.Equal(t, 200, s.call("GET", "/analyst/members?q=ben", "", "", &got))
	assert.Empty(t, got.Added)
	ben := got.Members[0]
	assert.Empty(t, ben.Roles, "his role gives it, but the engineer's comes first")
	assert.Equal(t, boss, ben.ByHand.By)
	assert.Equal(t, []personaapi.Ref{{Name: "engineer", DisplayName: "Engineer"}}, ben.Instead)
	require.Equal(t, 200, s.call("GET", "/analyst/members/cy@example.com", "", "", &ben))
	assert.Contains(t, ben.NotRemovable, "The role analysts assigns this persona")

	require.Equal(t, 200, s.call("DELETE", "/analyst/members/ben@example.com", "", "", &done))
	assert.Equal(t, 1, done.Changed)
	require.NoError(t, undotest.Take(s.steps, done.Undo.ID, boss))
	assert.Contains(t, s.svc.Resolver.Assigned("ben@example.com"), "analyst")
	require.Equal(t, 409, s.call("POST", "/courier/members", `{"people":["eli@example.com"]}`, "", nil), "only a role gives an external one")
	require.Equal(t, 400, s.call("POST", "/analyst/members", `{"people":[]}`, "", nil))
	require.Equal(t, 404, s.call("GET", "/gone/members", "", "", nil))
}

func TestANewPersonaStartsFromAnother_RealDB(t *testing.T) {
	s := newSite(t)
	var made personaapi.Page
	require.Equal(t, 201, s.call("POST", "/new", `{"name":"team","display_name":"Team","for":"internal","from":"analyst","roles":["interns"]}`, "", &made))
	assert.Equal(t, []string{"trino_*"}, made.Persona.AllowTools)
	assert.Equal(t, []string{"interns"}, made.Roles)
	assert.Equal(t, 1, made.People)
	for body, says := range map[string]string{
		`{"name":"team","display_name":"T","for":"internal","roles":[]}`:                       "A persona with this name already exists.",
		`{"name":"Team","display_name":"T","for":"internal","roles":[]}`:                       "Use only lowercase letters",
		`{"name":"list","display_name":"T","for":"internal","roles":[]}`:                       "This ID is reserved.",
		`{"name":"t2","display_name":"","for":"internal","roles":[]}`:                          "Enter a name.",
		`{"name":"t2","display_name":"T","for":"","roles":[]}`:                                 "who the persona is for",
		`{"name":"t2","display_name":"T","for":"internal","roles":["platform-persona:admin"]}`: "Roles can contain",
		`{"name":"t2","display_name":"T","for":"internal","from":"courier","roles":[]}`:        "external people",
	} {
		var said problem
		assert.GreaterOrEqual(t, s.call("POST", "/new", body, "", &said), 400, body)
		assert.Contains(t, said.Detail, says, body)
	}
	require.Equal(t, 201, s.call("POST", "/new", `{"name":"bare","display_name":"Bare","for":"internal","roles":[]}`, "", &made))
	assert.Empty(t, made.Persona.AllowTools)
	assert.Equal(t, "own", made.Persona.Portal.Assets)
}

func TestTheRulesAreLimited_RealDB(t *testing.T) {
	s := newSite(t)
	long := strings.Repeat("a", 201)
	for body, says := range map[string]string{
		`{"rules":{"allow_tools":["` + long + `"]}}`:                                  "200 characters",
		`{"rules":{"allow_tools":["a b"]}}`:                                           "Patterns cannot contain spaces or commas.",
		`{"rules":{"allow_tools":["a[b"]}}`:                                           "is not a valid pattern",
		`{"instructions":{"mode":"add","text":"` + strings.Repeat("é", 17000) + `"}}`: "larger than 32 KB",
		`{"instructions":{"mode":"x","text":"a"}}`:                                    "how the text is used",
		`{"order":{"after":"gone"}}`:                                                  "Choose a persona.",
		`{"api_routes":[{"connection":"","action":"allow"}]}`:                         "",
	} {
		var said problem
		assert.Equal(t, 400, s.call("PATCH", "/analyst", body, "", &said), body[:min(len(body), 60)])
		assert.Contains(t, said.Detail, says)
	}
}

func TestRemovingAPersonaSaysWhatHappens_RealDB(t *testing.T) {
	s := newSite(t)
	var out personaapi.Removal
	require.Equal(t, 200, s.call("GET", "/engineer/removal", "", "", &out))
	assert.Equal(t, 1, out.People)
	assert.Equal(t, 1, out.Lose)
	assert.Equal(t, []personaapi.Who{{Email: "ben@example.com", Name: "Ben Both"}}, out.LoseFirst)
	assert.Empty(t, out.GainFirst)
	assert.Zero(t, out.NoOther, "ben gets the analyst's in its place")
	assert.False(t, out.ToFile)
	require.Equal(t, 200, s.call("PATCH", "/finance", `{"roles":["interns"]}`, "", nil))
	require.Equal(t, 200, s.call("GET", "/finance/removal", "", "", &out))
	assert.True(t, out.ToFile)
	assert.Equal(t, 1, out.Lose)
	assert.Equal(t, []string{"interns"}, out.RolesGone)
	assert.Equal(t, []string{"finance"}, out.RolesBack)
}

// A name whose persona was deleted says before and after creating who the new
// one reaches at once.
func TestANameSaysWhoItWouldReach_RealDB(t *testing.T) {
	s := newSite(t)
	_, err := s.db.ExecContext(context.Background(), `INSERT INTO user_personas (email, persona, assigned_by) VALUES ('eli@example.com', 'harbor', 'ada@example.com')`)
	require.NoError(t, err)
	require.NoError(t, s.svc.Resolver.Reload(context.Background()))
	var got personaapi.Available
	require.Equal(t, 200, s.call("GET", "/name-available?name=harbor", "", "", &got))
	assert.True(t, got.Available)
	require.NotNil(t, got.References)
	assert.Equal(t, []string{"eli@example.com"}, got.References.People)
	got = personaapi.Available{}
	require.Equal(t, 200, s.call("GET", "/name-available?name=drivers", "", "", &got))
	assert.True(t, got.Available)
	assert.Nil(t, got.References)
	var made personaapi.Page
	require.Equal(t, 201, s.call("POST", "/new", `{"name":"harbor","display_name":"Harbor","for":"internal"}`, "", &made))
	assert.Equal(t, 1, made.People)
}
