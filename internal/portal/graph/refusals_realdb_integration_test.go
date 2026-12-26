//go:build integration

package graph_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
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

func TestTheNetworkNeedsASignInAndAReference_RealDB(t *testing.T) {
	mux, _ := linked(t, all)
	assert.Equal(t, http.StatusUnauthorized, ask(t, mux, "", "/everything", nil))
	var p struct{ Detail string }
	assert.Equal(t, http.StatusBadRequest, ask(t, mux, "ann", "/everything?ref=p1", &p))
	assert.Equal(t, "ref must be a reference such as mcp:knowledge_page:kp_1", p.Detail)
}

// When a part cannot be read there is no drawing: one with items missing would
// say that nothing is linked there. The answer has no word of the database.
func TestNoHalfDrawing_RealDB(t *testing.T) {
	refused := func(t *testing.T, mux http.Handler) {
		t.Helper()
		var p struct{ Detail string }
		assert.Equal(t, http.StatusInternalServerError, ask(t, mux, "ann", "/everything", &p))
		assert.Equal(t, "the graph could not be read", p.Detail)
	}
	for part, table := range map[string]string{
		"the pages": "portal_knowledge_pages", "the links": "prompt_script_attachments", "what was deleted": "resources",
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

func TestADeletedPageThatIsLinkedStays_RealDB(t *testing.T) {
	mux, db := linked(t, all)
	_, err := db.Exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'p2'`)
	require.NoError(t, err)
	var d graph.Network
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything", &d))
	at := nodes(d.Nodes)
	assert.Equal(t, graph.Deleted, at[page+"p2"].State)
	assert.Empty(t, at[page+"p1"].State)
}

// With more items than fit, the ones nearest to a page are kept, an item that
// was asked for is always there, and the answer says that there are more.
func TestMoreItemsThanFit_RealDB(t *testing.T) {
	mux, db := linked(t, all)
	for _, q := range []string{
		`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, entity_urn, source) SELECT 'm' || n, 'p1', 'catalog', 'mcp:tag:t' || n, 'inline' FROM generate_series(1, 1400) n`,
		`INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind) SELECT 'mcp:dataset:(trino,w,a.far.t' || n || ')', 'mcp:dataset:(trino,w,a.far.t' || n + 1 || ')', 'sql' FROM generate_series(1, 400) n`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err)
	}
	const last = "mcp:dataset:(trino,w,a.far.t401)"
	var d graph.Network
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything", &d))
	assert.True(t, d.Cut)
	require.Len(t, d.Nodes, 1500)
	at := nodes(d.Nodes)
	for n := range 1400 {
		require.Contains(t, at, fmt.Sprintf("mcp:tag:t%d", n+1))
	}
	assert.NotContains(t, at, last)
	for _, e := range d.Edges {
		require.Contains(t, at, e.From)
		require.Contains(t, at, e.To, "no link leads to an item that is not in the answer")
	}
	d = graph.Network{}
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything?ref="+url.QueryEscape(last), &d))
	assert.Equal(t, last, d.Nodes[0].Ref)
	assert.Contains(t, nodes(d.Nodes), "mcp:dataset:(trino,w,a.far.t400)", "with what it is linked with")
	assert.Len(t, d.Nodes, 1500)
}

// Items the caller cannot open do not take the place of those they can.
func TestHiddenItemsLeaveRoom_RealDB(t *testing.T) {
	mux, db := linked(t, func(r *http.Request, refs []string) (map[string]graph.Node, error) {
		out, _ := all(r, refs)
		maps.DeleteFunc(out, func(ref string, _ graph.Node) bool { return strings.Contains(ref, ":hidden") })
		return out, nil
	})
	_, err := db.Exec(`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, entity_urn, source)
		SELECT k || n, 'p1', 'catalog', 'mcp:tag:' || k || n, 'inline' FROM generate_series(1, 1300) n, unnest(ARRAY['hidden','open']) k`)
	require.NoError(t, err)
	var d graph.Network
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything", &d))
	assert.Len(t, d.Nodes, 1303)
	assert.False(t, d.Cut)
	assert.Equal(t, 1300, nodes(d.Nodes)[page+"p1"].Hidden)
}
