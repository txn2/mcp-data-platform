//go:build integration

package sitehistory

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func seed(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'shop', 'jane@example.com', 'jane@example.com'), ('s2', 'other', 'joe@example.com', 'joe@example.com')`,
		`INSERT INTO site_environments (site_id, name, updated_by) VALUES ('s1', 'dev', 'jane@example.com'), ('s1', 'prod', 'jane@example.com')`,
		`INSERT INTO site_deployments (site_id, environment, action, from_release, to_release, actor, decided_by, detail, by_agent, created_at) VALUES
		  ('s1', 'dev', 'publish', 0, 1, 'jane@example.com', '', '', FALSE, NOW() - INTERVAL '3 days'),
		  ('s1', 'prod', 'promote', 0, 1, 'jane@example.com', 'elicitation', '', TRUE, NOW() - INTERVAL '2 days'),
		  ('s1', 'prod', 'offline', 1, 1, 'joe@example.com', '', 'Back soon.', FALSE, NOW() - INTERVAL '1 day'),
		  ('s2', 'dev', 'publish', 0, 1, 'joe@example.com', '', '', FALSE, NOW())`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err)
	}
	s := &Store{DB: db}
	s.Record(t.Context(), site.Change{SiteID: "s1", Kind: site.ChangeAccess, Action: site.ActionShared, Environments: []string{"prod"}, Subject: "pat@example.com", SubjectKind: site.SubjectPerson, Actor: "jane@example.com"})
	s.Record(t.Context(), site.Change{SiteID: "s1", Kind: site.ChangeDomains, Action: site.ActionDomainMove, Environments: []string{"dev", "prod"}, Subject: "www.example.com", SubjectKind: site.SubjectDomain, Detail: "dev", Actor: "jane@example.com"})
	s.Record(t.Context(), site.Change{SiteID: "s1", Kind: site.ChangeSettings, Action: site.ActionDescription, Actor: "jane@example.com"})
	return db, s
}

func ask(t *testing.T, query string) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x?"+query, http.NoBody), Fields())
	require.NoError(t, err)
	return req
}

func TestList_RealDB(t *testing.T) {
	_, s := seed(t)
	all, err := s.List(t.Context(), "s1", Reader{Manages: true}, ask(t, ""))
	require.NoError(t, err)
	assert.Equal(t, 6, all.Total, "releases and changes together, and nothing of another site")
	assert.Equal(t, []listquery.Value{{Value: "jane@example.com", Count: 5}, {Value: "joe@example.com", Count: 1}}, all.Filters["person"])
	promoted := all.Items[4]
	assert.Equal(t, "promote", promoted.Action)
	assert.True(t, promoted.ByAgent)
	assert.Equal(t, "jane@example.com", promoted.ApprovedBy, "answered in the assistant's own window")

	some, err := s.List(t.Context(), "s1", Reader{Manages: true}, ask(t, "f.environment=prod&f.kind=online&f.at=30d&per_page=1"))
	require.NoError(t, err)
	require.Len(t, some.Items, 1)
	assert.Equal(t, "Back soon.", some.Items[0].Detail)
	assert.Equal(t, 6, some.All)
}

// Someone who only opens prod sees and counts what happened there: no access,
// no other environment, and not the name of one a domain came from.
func TestListForAViewer_RealDB(t *testing.T) {
	_, s := seed(t)
	got, err := s.List(t.Context(), "s1", Reader{Environments: []string{"prod"}}, ask(t, ""))
	require.NoError(t, err)
	var actions []string
	for _, e := range got.Items {
		actions = append(actions, e.Action)
	}
	assert.Equal(t, []string{site.ActionDescription, "offline", "promote"}, actions)
	for _, v := range got.Filters["environment"] {
		assert.Equal(t, "prod", v.Value)
	}
	for _, v := range got.Filters["kind"] {
		assert.NotEqual(t, site.ChangeAccess, v.Value)
	}
}

// An environment that is gone keeps its entries, marked, for the managers.
func TestListOfARemovedEnvironment_RealDB(t *testing.T) {
	db, s := seed(t)
	s.Record(t.Context(), site.Change{SiteID: "s1", Kind: site.ChangeSettings, Action: site.ActionEnvAdded, Environments: []string{"training"}, Actor: "jane@example.com"})
	_, err := db.ExecContext(t.Context(), `UPDATE site_deployments SET environment = 'training', removed_at = NOW() WHERE action = 'offline'`)
	require.NoError(t, err)
	got, err := s.List(t.Context(), "s1", Reader{Manages: true}, ask(t, "f.environment=training"))
	require.NoError(t, err)
	require.Len(t, got.Items, 2)
	assert.True(t, got.Items[0].Removed)
	assert.True(t, got.Items[1].Removed)
	got, err = s.List(t.Context(), "s1", Reader{Environments: []string{"training", "prod"}}, ask(t, "f.environment=training"))
	require.NoError(t, err)
	assert.Empty(t, got.Items, "an environment that is gone is nobody's to open")
}
