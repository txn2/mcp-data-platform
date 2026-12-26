//go:build integration

package graph_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/graph"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// drawings are the routes that read the graph.
var drawings = []string{
	"/around?ref=" + page + "p1", "/everything", "/way?from=" + page + "p1&to=" + url.QueryEscape(orders), "/reach?ref=" + page + "p1",
}

// linked is p1, which refers to p2 and to the table orders, with a named that
// answers what a test wants.
func linked(t *testing.T, named graph.Named) (*http.ServeMux, *sql.DB) {
	t.Helper()
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags) VALUES ('p1','p1','Returns','','','["sales"]'), ('p2','p2','Counting','','','[]')`,
		`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, ref_page_id, source) VALUES ('r1','p1','knowledge_page','p2','inline')`,
		`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, entity_urn, source) VALUES ('r2','p1','catalog','` + orders + `','inline')`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	mux := http.NewServeMux()
	graph.Mount(graph.Config{Lists: http.NotFoundHandler(), Store: &graph.Store{DB: db, Named: named}})(mux, access.New(access.Config{}))
	return mux, db
}

// all names every reference.
func all(_ *http.Request, refs []string) (map[string]graph.Node, error) {
	out := map[string]graph.Node{}
	for _, ref := range refs {
		out[ref] = graph.Node{Name: ref}
	}
	return out, nil
}

func TestEveryRouteNeedsASignInAndAnItem_RealDB(t *testing.T) {
	mux, _ := linked(t, all)
	for _, path := range drawings {
		assert.Equal(t, http.StatusUnauthorized, ask(t, mux, "", path, nil), path)
	}
	for path, param := range map[string]string{
		"/around": "ref", "/reach?ref=p1": "ref", "/way?to=" + page + "p1": "from", "/way?from=" + page + "p1&to=p2": "to",
	} {
		var p struct{ Detail string }
		assert.Equal(t, http.StatusBadRequest, ask(t, mux, "ann", path, &p), path)
		assert.Equal(t, param+" must be a reference such as mcp:knowledge_page:kp_1", p.Detail)
	}
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ann", "/reach?ref="+page+"none", nil))
}

// When a part cannot be read there is no drawing: one with items missing would
// say that nothing is linked there. The answer has no word of the database.
func TestNoHalfDrawing_RealDB(t *testing.T) {
	refused := func(t *testing.T, mux http.Handler) {
		t.Helper()
		for _, path := range drawings {
			var p struct{ Detail string }
			assert.Equal(t, http.StatusInternalServerError, ask(t, mux, "ann", path, &p), path)
			assert.Equal(t, "the graph could not be read", p.Detail, path)
		}
	}
	for part, table := range map[string]string{
		"the pages": "portal_knowledge_pages", "the links": "prompt_script_attachments", "what was deleted": "portal_collections",
	} {
		t.Run(part, func(t *testing.T) {
			mux, db := linked(t, all)
			_, err := db.Exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
			require.NoError(t, err)
			refused(t, mux)
		})
	}
	t.Run("the names", func(t *testing.T) {
		mux, _ := linked(t, func(*http.Request, []string) (map[string]graph.Node, error) {
			return nil, errors.New("no answer from 10.0.0.7")
		})
		refused(t, mux)
	})
	t.Run("the links between the items of the last step", func(t *testing.T) {
		var db *sql.DB
		var mux *http.ServeMux
		mux, db = linked(t, func(r *http.Request, refs []string) (map[string]graph.Node, error) {
			_, err := db.Exec(`ALTER TABLE prompt_script_attachments RENAME TO gone`)
			require.NoError(t, err)
			return all(r, refs)
		})
		var p struct{ Detail string }
		assert.Equal(t, http.StatusInternalServerError, ask(t, mux, "ann", drawings[0], &p))
		assert.Equal(t, "the graph could not be read", p.Detail)
	})
}

// Whoever closed the page is not told anything, and it is no fault.
func TestSomebodyLeft_RealDB(t *testing.T) {
	mux, _ := linked(t, all)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/knowledge-pages/graph/everything", http.NoBody)
	ctx, leave := context.WithCancel(access.ContextWithUser(r.Context(), &access.User{UserID: "ann"}))
	leave()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r.WithContext(ctx))
	assert.Empty(t, w.Body.String())
}

func TestADeletedPageStaysInTheDrawing_RealDB(t *testing.T) {
	mux, db := linked(t, all)
	_, err := db.Exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'p2'`)
	require.NoError(t, err)
	var d graph.Drawing
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?ref="+page+"p1", &d))
	at := nodes(d.Nodes)
	assert.Equal(t, graph.Deleted, at[page+"p2"].State)
	assert.Empty(t, at[page+"p1"].State)
}

// An item with more links than a drawing holds says that there is more.
func TestMoreThanADrawingHolds_RealDB(t *testing.T) {
	mux, db := linked(t, all)
	_, err := db.Exec(`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, entity_urn, source)
		SELECT 'm' || n, 'p1', 'catalog', 'mcp:tag:t' || n, 'inline' FROM generate_series(1, 6100) n`)
	require.NoError(t, err)
	var d graph.Drawing
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?ref="+page+"p1", &d))
	assert.True(t, d.Cut)
	assert.Len(t, d.Nodes, 1500)
	at := nodes(d.Nodes)
	for _, e := range d.Edges {
		require.Contains(t, at, e.From)
		require.Contains(t, at, e.To, "no link leads to an item that is not drawn")
	}
	var n graph.Reach
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/reach?ref="+page+"p1", &n))
	assert.True(t, n.More)
	assert.False(t, strings.Contains(d.Nodes[0].Ref, "tag"), "the item in the middle comes first")
}
