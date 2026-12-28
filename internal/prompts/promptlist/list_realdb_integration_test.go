//go:build integration

package promptlist

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users (email, first_name, last_name, no_access) VALUES
			('priya@example.com', 'Priya', 'Shah', FALSE), ('jordan@example.com', 'Jordan', 'Lee', FALSE), ('pat@example.com', 'Pat', 'Gone', TRUE)`,
		`INSERT INTO prompt_collections (id, name, description, created_by) VALUES ('10000000-0000-0000-0000-000000000001', 'Weekly', 'Mondays', 'priya@example.com')`,
		`INSERT INTO prompts (id, name, display_name, description, content, scope, personas, owner_email, source, status, collection_id, tags, created_at) VALUES
			('00000000-0000-0000-0000-000000000001', 'weekly', 'Weekly sales', 'Sums up', 'Read the harbor table', 'personal', '{}', 'priya@example.com', 'operator', 'draft', '10000000-0000-0000-0000-000000000001', '{sales}', NOW()),
			('00000000-0000-0000-0000-000000000002', 'stock', 'Stock', '', 'x', 'personal', '{}', 'jordan@example.com', 'operator', 'draft', '10000000-0000-0000-0000-000000000001', '{}', NOW() - INTERVAL '30 days'),
			('00000000-0000-0000-0000-000000000003', 'monthly', 'Monthly report', '', 'x', 'global', '{}', 'pat@example.com', 'operator', 'approved', NULL, '{sales}', NOW()),
			('00000000-0000-0000-0000-000000000004', 'opening', 'Opening', '', 'x', 'persona', '{store}', 'jordan@example.com', 'operator', 'approved', NULL, '{}', NOW()),
			('00000000-0000-0000-0000-000000000005', 'portal-help', 'Help', '', 'x', 'global', '{}', '', 'system', 'approved', NULL, '{}', NOW()),
			('00000000-0000-0000-0000-000000000006', 'secret', 'Secret of Jordan', '', 'harbor', 'personal', '{}', 'jordan@example.com', 'operator', 'draft', '10000000-0000-0000-0000-000000000001', '{}', NOW())`,
		`UPDATE prompts SET review_requested = TRUE, requested_scope = 'persona', requested_personas = '{store}', request_message = 'Good one' WHERE name = 'stock'`,
		`INSERT INTO prompt_versions (prompt_id, version, content, author, status, note) VALUES ('00000000-0000-0000-0000-000000000003', 2, 'y', 'priya@example.com', 'draft', 'Names five')`,
		`INSERT INTO portal_shares (id, prompt_id, token, created_by, shared_with_email, permission) VALUES
			('s1', '00000000-0000-0000-0000-000000000002', 't1', 'jordan@example.com', 'Priya@example.com', 'viewer')`,
		`INSERT INTO audit_logs (id, timestamp, tool_name, success, event_kind, parameters) VALUES
			('e1', NOW(), 'prompt', TRUE, 'prompt_serve', '{"prompt_id":"00000000-0000-0000-0000-000000000001"}'),
			('e2', NOW() - INTERVAL '70 days', 'prompt', TRUE, 'prompt_serve', '{"prompt_id":"00000000-0000-0000-0000-000000000003"}')`,
	} {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
}

func ask(t *testing.T, s *Store, v Viewer, admin bool, query string) *Page {
	t.Helper()
	in, err := ReadAsked(httptest.NewRequest("GET", "/x?"+query, nil), admin, s.Runs)
	require.NoError(t, err)
	page, err := s.List(context.Background(), v, admin, in)
	require.NoError(t, err)
	return page
}

func names(p *Page) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.Name)
	}
	return out
}

func values(p *Page, filter string) map[string]int {
	out := map[string]int{}
	for _, v := range p.Filters[filter] {
		out[v.Value] = v.Count
	}
	return out
}

func TestAPersonsList_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	s := &Store{DB: db, Runs: true}
	priya := Viewer{Email: "Priya@example.com", Persona: "analyst"}

	mine := ask(t, s, priya, false, "show=mine")
	assert.Equal(t, []string{"stock", "weekly"}, names(mine))
	assert.Equal(t, map[string]int{"all": 4, ShowMine: 2, ShowLibrary: 2}, mine.Shows)
	assert.Equal(t, map[string]int{"10000000-0000-0000-0000-000000000001": 2}, values(mine, "collection"), "the prompt of another person is not counted")
	assert.Equal(t, map[string]int{"priya@example.com": 1, "jordan@example.com": 1}, values(mine, "owner"))
	assert.Equal(t, map[string]int{forShared: 1, forOwner: 1}, values(mine, "for"))
	assert.Equal(t, map[string]int{useNever: 1, useRecent: 1}, values(mine, filterUse))
	shared := mine.Items[0]
	assert.Equal(t, "jordan@example.com", shared.SharedBy)
	assert.Nil(t, shared.Request, "what waits is the owner's to know")
	assert.Empty(t, shared.SharedWith)
	assert.False(t, shared.MayChange)
	assert.True(t, mine.Items[1].MayChange)

	assert.Equal(t, []string{"portal-help", "monthly"}, names(ask(t, s, priya, false, "show=library")))
	assert.Equal(t, []string{"weekly"}, names(ask(t, s, priya, false, "q=harbor")), "found by its text, and the other person's is not")
	assert.Equal(t, []string{"weekly", "monthly"}, names(ask(t, s, priya, false, "f.tag=sales&sort=-name")))
	assert.Equal(t, []string{"stock", "weekly", "portal-help", "monthly"}, names(ask(t, s, priya, false, "group=collection")))

	store := Viewer{Email: "sam@example.com", Persona: "store+analyst"}
	assert.Equal(t, []string{"portal-help", "monthly", "opening"}, names(ask(t, s, store, false, "")))
	nobody := ask(t, s, Viewer{Persona: "analyst"}, false, "show=mine")
	assert.Empty(t, nobody.Items)

	_, err := ReadAsked(httptest.NewRequest("GET", "/x?show=requests", nil), false, true)
	var refused *listquery.RefusedError
	require.ErrorAs(t, err, &refused)
}

func TestTheListOfTheAdministration_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	s := &Store{DB: db}
	admin := Viewer{Email: "alex@example.com", Everything: true, PersonaName: func(n string) string { return map[string]string{"store": "Store managers"}[n] }}

	all := ask(t, s, admin, true, "")
	assert.Equal(t, map[string]int{"all": 6, ShowRequests: 2, ShowOwnerLeft: 1}, all.Shows)
	assert.False(t, all.UseKnown)
	assert.NotContains(t, all.Filters, filterUse)
	assert.Nil(t, all.Items[0].Runs)

	asked := ask(t, s, admin, true, "show=requests&sort=asked")
	require.Len(t, asked.Items, 2)
	byName := map[string]*Request{}
	titles := map[string]map[string]string{}
	for _, r := range asked.Items {
		byName[r.Name], titles[r.Name] = r.Request, r.PersonaTitles
	}
	assert.Equal(t, map[string]string{"store": "Store managers"}, titles["stock"], "the personas of a request have titles too")
	assert.Equal(t, map[string]string{}, titles["monthly"])
	assert.Equal(t, "Good one", byName["stock"].Message)
	assert.Equal(t, AskPersonas, byName["stock"].Kind)
	assert.Equal(t, "jordan@example.com", byName["stock"].AskedBy)
	assert.Equal(t, AskText, byName["monthly"].Kind)
	assert.Equal(t, 2, byName["monthly"].Version)

	assert.Equal(t, []string{"monthly"}, names(ask(t, s, admin, true, "show=owner-left")))
	assert.Equal(t, []string{"opening"}, names(ask(t, s, admin, true, "q=store+managers")))
	assert.Equal(t, map[string]int{forOwner: 2, forPeople: 1, forEveryone: 2, "store": 1}, values(all, "for"))
}

func TestThePromptsForUseToday_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	run(t, db, `INSERT INTO prompts (id, name, display_name, description, content, scope, personas, owner_email, source, status, enabled) VALUES
		('00000000-0000-0000-0000-000000000011', 'off', 'Off', '', 'x', 'personal', '{}', 'priya@example.com', 'operator', 'draft', FALSE),
		('00000000-0000-0000-0000-000000000012', 'outdated', 'Outdated', '', 'x', 'global', '{}', 'priya@example.com', 'operator', 'deprecated', TRUE),
		('00000000-0000-0000-0000-000000000013', 'replaced', 'Replaced', '', 'x', 'global', '{}', 'priya@example.com', 'operator', 'superseded', TRUE)`)
	s := &Store{DB: db, Runs: true}
	priya, jordan := Viewer{Email: "priya@example.com", Persona: "analyst"}, Viewer{Email: "jordan@example.com", Persona: "store"}

	assert.Equal(t, []string{"outdated", "replaced", "stock", "weekly"}, names(ask(t, s, priya, false, "show=mine&sort=name")))
	page := ask(t, s, priya, false, "usable=true&sort=-runs&per_page=3")
	assert.Equal(t, 4, page.Total, "monthly has a new text that waits, and is used with the old one")
	assert.Len(t, page.Items, 3)
	assert.Equal(t, []string{"stock", "weekly"}, names(ask(t, s, priya, false, "usable=true&show=mine")))
	assert.Equal(t, []string{"portal-help", "monthly"}, names(ask(t, s, priya, false, "usable=true&show=library")))
	assert.Equal(t, []string{"opening", "secret"}, names(ask(t, s, jordan, false, "usable=true&show=mine")), "stock waits for an administrator")

	run(t, db, `UPDATE prompts SET updated_at = NOW() - INTERVAL '1 day' * right(id::text, 2)::int`)
	unlogged := ask(t, &Store{DB: db}, priya, false, "usable=true&sort=-runs")
	assert.Equal(t, []string{"weekly", "stock", "monthly", "portal-help"}, names(unlogged), "the last changed first where runs are not recorded")
	assert.False(t, unlogged.UseKnown)

	priya.Everything = true
	assert.Equal(t, 9, ask(t, s, priya, false, "").Total)
	assert.Equal(t, 4, ask(t, s, priya, false, "usable=true").Total, "an administrator has no more for use than anyone else")

	_, err := ReadAsked(httptest.NewRequest("GET", "/x?usable=no", nil), false, true)
	var refused *listquery.RefusedError
	require.ErrorAs(t, err, &refused)
}
