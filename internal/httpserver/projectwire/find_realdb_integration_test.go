//go:build integration

package projectwire

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/namesearch"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

const found = "Harbor"

// callerOf is somebody as search knows them.
func callerOf(who string, roles ...string) knowledge.Caller {
	return knowledge.Caller{UserID: who, Email: who, Roles: roles}
}

// finding is what a search by words answers who, as source and id, and the
// sources it counts or names as missing.
func (m mounted) finding(c knowledge.Caller, words string) (hits, hints []string) {
	m.t.Helper()
	res, err := m.p.KnowledgeRouter().Search(m.t.Context(), knowledge.Query{
		Intent: words, ByWords: true, Person: true, Limit: 50, Caller: c,
		Sources: []string{namesearch.Projects, namesearch.Sites, namesearch.Applications, namesearch.Collections},
	})
	require.NoError(m.t, err)
	hits = []string{}
	for _, g := range res.Groups {
		for _, h := range g.Hits {
			hits = append(hits, h.Source+" "+h.Ref)
		}
	}
	for _, cov := range res.Coverage {
		hints = append(hints, cov.Source)
	}
	return hits, append(hints, res.Failed...)
}

// TestFoundByNameRealDB (#3588): each kind is found by who opens it, by the rule
// of its own list, and leaves no trace for anybody else.
func TestFoundByNameRealDB(t *testing.T) {
	m := mount(t)
	made := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Harbor Street","description":"Open the shop."}`)
	id, _ := made["id"].(string)
	m.exec(`INSERT INTO sites (id, name, description, owner_email, created_by) VALUES ('st1', 'harbor-shop', 'The public shop.', $1, $1)`, priya)
	m.exec(`INSERT INTO applications (id, name, description, owner_email, created_by) VALUES ('app1', 'harbor-orders', 'Takes orders.', $1, $1)`, priya)
	m.exec(`INSERT INTO scripts (name, description, owner_email) VALUES ('nightly-stock', 'Counts the stock.', $1)`, priya)
	m.exec(`INSERT INTO application_parts (application_id, kind, part_id, added_by) SELECT 'app1', 'script', id::text, $1 FROM scripts WHERE name = 'nightly-stock'`, priya)
	m.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', $1, $1, 'Plan', 'text/csv', '', ''), ('a2', $2, $2, 'Other', 'text/csv', '', '')`, priya, olga)
	m.exec(`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', $1, $1, 'Harbor plans')`, priya)
	m.exec(`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('cs1', 'c1', 'All', 0)`)
	m.exec(`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1', 'cs1', 'a1', 0), ('i2', 'cs1', 'a2', 1)`)

	owner := callerOf(priya, "web")
	hits, _ := m.finding(owner, found)
	assert.ElementsMatch(t, []string{"projects " + id, "sites harbor-shop", "applications harbor-orders", "collections c1"}, hits)
	hits, _ = m.finding(owner, "nightly")
	assert.Equal(t, []string{"applications harbor-orders"}, hits, "an application by the name of its automation")

	// Somebody of the same persona, on no team: what everybody of it opens.
	hits, hints := m.finding(callerOf(sam, "web"), found)
	assert.Equal(t, []string{"applications harbor-orders"}, hits)
	assert.Equal(t, []string{"applications"}, hints, "nothing is said of the rest")

	// On the team, then taken off it.
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+id+"/members", `{"members":[{"email":"`+sam+`","role":"member"}]}`)
	hits, _ = m.finding(callerOf(sam, "web"), found)
	assert.Contains(t, hits, "projects "+id)
	m.ask(priya, http.StatusNoContent, http.MethodDelete, "/projects/"+id+"/members?email="+sam, "")
	hits, _ = m.finding(callerOf(sam, "web"), found)
	assert.NotContains(t, hits, "projects "+id)

	// An external persona, and one without Sites.
	hits, hints = m.finding(callerOf("client@example.com", "client"), found)
	assert.Empty(t, hits)
	assert.Empty(t, hints)
	m.exec(`UPDATE sites SET owner_email = $1`, olga)
	hits, hints = m.finding(callerOf(olga, "no-sites"), found)
	assert.NotContains(t, hits, "sites harbor-shop")
	assert.NotContains(t, hints, "sites")

	// Read by its reference by who opens it, and by nobody else.
	r := m.p.KnowledgeRouter()
	doc, err := r.Fetch(t.Context(), "mcp:collection:c1", owner)
	require.NoError(t, err)
	assert.Equal(t, "Harbor plans", doc.Title)
	assert.Equal(t, []knowledge.DocumentRef{{Reference: "mcp:asset:a1", Type: "asset"}}, doc.References, "an asset they cannot open is not named")
	for _, ref := range []string{"mcp:project:" + id, "mcp:collection:c1", "mcp:site:harbor-shop"} {
		_, err = r.Fetch(t.Context(), ref, callerOf(sam, "web"))
		require.ErrorIs(t, err, knowledge.ErrNotFound, ref)
	}
	_, err = r.Fetch(t.Context(), "mcp:application:harbor-orders", callerOf("client@example.com", "client"))
	require.ErrorIs(t, err, knowledge.ErrNotFound)

	// A new name is found at once, and the old one is gone.
	m.exec(`UPDATE projects SET name = 'Quay Road' WHERE id = $1`, id)
	hits, _ = m.finding(owner, "Quay")
	assert.Equal(t, []string{"projects " + id}, hits)
	hits, _ = m.finding(owner, "Street")
	assert.Empty(t, hits)

	// A kind that cannot be read is named to who uses it.
	m.exec(`ALTER TABLE applications RENAME TO applications_gone`)
	_, hints = m.finding(owner, "Quay")
	assert.Contains(t, hints, "applications")
	_, hints = m.finding(callerOf("client@example.com", "client"), "Quay")
	assert.Empty(t, hints)
}
