//go:build integration

package graph_test

import (
	"context"
	"encoding/json"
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
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	nightly = "11111111-1111-4111-8111-111111111111"
	why     = "22222222-2222-4222-8222-222222222222"
	orders  = "mcp:dataset:(trino,warehouse,hive.sales.orders)"
	daily   = "mcp:dataset:(trino,warehouse,hive.sales.daily_orders)"
	old     = "mcp:dataset:(trino,warehouse,hive.sales.old)"
	never   = "mcp:dataset:(trino,warehouse,hive.sales.never)"
	sale    = "mcp:glossary_term:4f33945c-7081-4d9a-b877-c3f4d60cfcfa"
	page    = "mcp:knowledge_page:"
)

// open has these links: p1 refers to p2, to the term sale (by its key, and
// by the one it had before) and to the table orders; p2 refers to old, a table that is gone, and
// never, which the catalog does not know; the automation reads orders and makes
// a1 and a2; a1 reads orders; daily is made from orders; the prompt uses the
// automation; p3 is a page of a project and refers to p1; p4 is linked with
// nothing; a3, deleted by ann, is on p2.
func open(t *testing.T) *http.ServeMux {
	db := testdb.New(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO projects (id, name, created_by) VALUES ('j1','Stores','x')`)
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags, project_id) VALUES
		('p1','p1','Returns','','','["sales"]',NULL), ('p2','p2','Counting','','','[]',NULL), ('p3','p3','Plan','','','["secret"]','j1'), ('p4','p4','Alone','','','[]',NULL)`)
	exec(`INSERT INTO catalog_entities (kind, reference, connection_kind, connection_name, path, name, removed_at, slug) VALUES
		('dataset',$1,'trino','warehouse','hive.sales.orders','orders',NULL,''), ('dataset',$2,'trino','warehouse','hive.sales.daily_orders','daily_orders',NULL,''),
		('dataset',$3,'trino','warehouse','hive.sales.old','old',NOW(),''), ('glossary_term',$4,'','','','Sale',NULL,'sale')`, orders, daily, old, sale)
	exec(`INSERT INTO catalog_former_keys (kind, key, reference, entity_id) SELECT 'glossary_term','selling',reference, id FROM catalog_entities WHERE reference = $1`, sale)
	exec(`INSERT INTO scripts (id, name, owner_email) VALUES ($1,'nightly','ann@example.com')`, nightly)
	exec(`INSERT INTO prompts (id, name, content, owner_email) VALUES ($1,'why','Why?','ann@example.com')`, why)
	for id, gone := range map[string]string{"a1": "NULL", "a2": "NULL", "a3": "NOW()"} {
		exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, tags, size_bytes, provenance, deleted_at)
			VALUES ($1,'ann','ann@example.com','Asset ' || $1,'text/csv','b','k','[]',1,'{}',`+gone+`)`, id)
	}
	ref := func(id, from, target, column, value, source string) {
		exec(`INSERT INTO knowledge_page_entity_refs (id, page_id, target_type, `+column+`, source) VALUES ($1,$2,$3,$4,$5)`, id, from, target, value, source)
	}
	ref("r1", "p1", "knowledge_page", "ref_page_id", "p2", "inline")
	ref("r2", "p1", "catalog", "entity_urn", "mcp:glossary_term:selling", "inline")
	ref("r8", "p1", "catalog", "entity_urn", "mcp:glossary_term:sale", "manual")
	ref("r3", "p1", "catalog", "entity_urn", orders, "manual")
	ref("r4", "p2", "catalog", "entity_urn", old, "promoted")
	ref("r5", "p2", "catalog", "entity_urn", never, "inline")
	ref("r6", "p3", "knowledge_page", "ref_page_id", "p1", "inline")
	ref("r7", "p2", "asset", "asset_id", "a3", "inline")
	exec(`INSERT INTO catalog_aspects (entity_id, aspect, value, version, written_by) SELECT id, 'tags', '["daily"]', 1, 'ann' FROM catalog_entities WHERE reference = $1`, orders)
	exec(`INSERT INTO content_producers (target_kind, target_id, producer_kind, producer_id) VALUES ('asset','a1','script',$1), ('asset','a2','script',$1)`, nightly)
	exec(`INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind, writer_ref) VALUES ($1,'mcp:asset:a1','script','mcp:script:' || $3), ($1,$2,'sql','')`, orders, daily, nightly)
	exec(`INSERT INTO portal_asset_sources (asset_id, connection, kind, target) VALUES ('a2','Warehouse','sql','sales.orders'), ('a2','warehouse','sql','daily_orders')`)
	exec(`INSERT INTO prompt_script_attachments (prompt_id, script_ref) VALUES ($1, 'mcp:script:' || $2)`, why, nightly)

	knowledgepage.SetProjectScope(func(ctx context.Context) knowledgepage.ProjectAccess {
		u := access.GetUser(ctx)
		return knowledgepage.ProjectAccess{All: u == nil || u.UserID == "ann"}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	mux := http.NewServeMux()
	graph.Mount(graph.Config{
		Lists: http.NotFoundHandler(),
		Store: &graph.Store{DB: db, Named: func(r *http.Request, refs []string) (map[string]graph.Node, error) {
			out := map[string]graph.Node{}
			for _, ref := range refs {
				_, kind, _ := strings.Cut(ref, ":")
				kind, _, _ = strings.Cut(kind, ":")
				mine := access.GetUser(r.Context()).UserID == "ann"
				if ref != "mcp:asset:a3" && (mine || !strings.HasPrefix(ref, "mcp:asset:")) {
					out[ref] = graph.Node{Kind: kind, Name: "name of " + ref}
				}
			}
			return out, nil
		}},
	})(mux, access.New(access.Config{}))
	return mux
}

func ask(t *testing.T, mux http.Handler, user, path string, into any) int {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/knowledge-pages/graph"+path, http.NoBody)
	if user != "" {
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: user, Email: user + "@example.com"}))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func nodes(in []graph.Node) map[string]graph.Node {
	out := map[string]graph.Node{}
	for _, n := range in {
		out[n.Ref] = n
	}
	return out
}

func has(t *testing.T, edges []graph.Edge, from, to string, how ...string) {
	t.Helper()
	assert.Contains(t, edges, graph.Edge{From: from, To: to, How: how})
}

func TestAround_RealDB(t *testing.T) {
	mux := open(t)
	var d graph.Drawing
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?ref="+page+"p1", &d))
	at := nodes(d.Nodes)
	assert.Len(t, at, 5)
	assert.Equal(t, "Returns", at[page+"p1"].Name)
	assert.Equal(t, []string{"sales"}, at[page+"p1"].Tags)
	has(t, d.Edges, page+"p1", page+"p2", "text")
	has(t, d.Edges, page+"p1", sale, "hand", "text")
	has(t, d.Edges, page+"p1", orders, "hand")
	has(t, d.Edges, page+"p3", page+"p1", "text")
	assert.Len(t, d.Edges, 4)

	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?steps=2&ref="+url.QueryEscape(orders), &d))
	script := "mcp:script:" + nightly
	has(t, d.Edges, script, orders, "reads")
	has(t, d.Edges, script, "mcp:asset:a1", "makes")
	has(t, d.Edges, "mcp:asset:a1", orders, "reads")
	has(t, d.Edges, "mcp:asset:a2", orders, "reads")
	has(t, d.Edges, daily, orders, "made_from")
	has(t, d.Edges, "mcp:prompt:"+why, script, "uses")
	assert.NotContains(t, d.Edges, graph.Edge{From: "mcp:asset:a2", To: daily, How: []string{"reads"}}, "a name without its schema could be any table")
	assert.Equal(t, 2, nodes(d.Nodes)[page+"p2"].Step)

	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?ref="+page+"p2", &d))
	at = nodes(d.Nodes)
	assert.Equal(t, "deleted", at[old].State)
	assert.Equal(t, "unknown", at[never].State)
	assert.Equal(t, graph.Node{Ref: "mcp:asset:a3", Kind: "asset", Name: "Asset a3", State: "deleted", Step: 1}, at["mcp:asset:a3"])
}

// A tag that is on a table and that nobody defined is there; one that is on
// nothing any more was deleted.
func TestATagWithoutAnEntry_RealDB(t *testing.T) {
	mux := open(t)
	for ref, state := range map[string]string{"mcp:tag:daily": "", "mcp:tag:unused": "deleted"} {
		var d graph.Drawing
		require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/around?ref="+ref, &d))
		assert.Equal(t, state, nodes(d.Nodes)[ref].State, ref)
	}
}

func TestAroundForAnotherMember_RealDB(t *testing.T) {
	mux := open(t)
	var d graph.Drawing
	require.Equal(t, http.StatusOK, ask(t, mux, "ben", "/around?steps=3&ref="+page+"p1", &d))
	at := nodes(d.Nodes)
	assert.NotContains(t, at, page+"p3")
	assert.NotContains(t, at, "mcp:asset:a1")
	assert.Equal(t, 1, at[page+"p1"].Hidden, "a page of a project he is not in is counted and not named")
	assert.Equal(t, 2, at[orders].Hidden)
	assert.Zero(t, at[page+"p2"].Hidden, "a deleted asset of someone else is nothing to ask access for")
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ben", "/around?ref="+page+"p3", nil))
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ben", "/around?ref="+page+"none", nil))
	assert.Equal(t, http.StatusBadRequest, ask(t, mux, "ben", "/around?ref=p1", nil))
	assert.Equal(t, http.StatusUnauthorized, ask(t, mux, "", "/around?ref="+page+"p1", nil))
}

func TestEverything_RealDB(t *testing.T) {
	mux := open(t)
	var all graph.Whole
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything", &all))
	assert.Equal(t, 4, all.Pages)
	assert.Equal(t, 1, all.Alone)
	assert.Equal(t, 2, all.Deleted)
	assert.Contains(t, nodes(all.Nodes), "mcp:asset:a2")
	assert.False(t, all.Cut)

	all = graph.Whole{}
	require.Equal(t, http.StatusOK, ask(t, mux, "ben", "/everything", &all))
	assert.Equal(t, 3, all.Pages)
	assert.Equal(t, 1, all.Alone)
	all = graph.Whole{}
	require.Equal(t, http.StatusOK, ask(t, mux, "ben", "/everything?tag=secret", &all))
	assert.Empty(t, all.Nodes)
	assert.Zero(t, all.Pages)
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything?tag=sales", &all))
	assert.Equal(t, 1, all.Pages)
	assert.Len(t, all.Nodes, 5)
}

func TestWayAndReach_RealDB(t *testing.T) {
	mux := open(t)
	var w graph.Way
	path := func(from, to string) string {
		return "/way?from=" + url.QueryEscape(from) + "&to=" + url.QueryEscape(to)
	}
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", path(page+"p2", "mcp:prompt:"+why), &w))
	require.True(t, w.Found)
	refs := []string{}
	for _, n := range w.Nodes {
		refs = append(refs, n.Ref)
	}
	assert.Equal(t, []string{page + "p2", page + "p1", orders, "mcp:script:" + nightly, "mcp:prompt:" + why}, refs)
	assert.Equal(t, graph.Edge{From: page + "p1", To: page + "p2", How: []string{"text"}}, w.Edges[0], "a link keeps its direction")
	assert.Equal(t, "hand", w.Edges[1].How[0])

	w = graph.Way{}
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", path(page+"p4", page+"p1"), &w))
	assert.False(t, w.Found || w.Cut)
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ben", path(page+"p3", page+"p1"), nil))
	assert.Equal(t, http.StatusBadRequest, ask(t, mux, "ann", path(page+"p1", page+"p1"), nil))

	var n graph.Reach
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/reach?ref="+url.QueryEscape(orders), &n))
	assert.Equal(t, graph.Reach{Before: 7, After: 0}, n, "p1, p3, the automation, both assets, the table made from it and the prompt")
	require.Equal(t, http.StatusOK, ask(t, mux, "ben", "/reach?ref="+url.QueryEscape(orders), &n))
	assert.Equal(t, 4, n.Before)
}
