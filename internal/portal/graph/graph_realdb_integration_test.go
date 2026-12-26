//go:build integration

package graph_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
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
// nothing; a3, deleted by ann, is on p2; the collection has a1 twice.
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
	exec(`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1','ann','ann@example.com','For managers')`)
	exec(`INSERT INTO portal_collection_sections (id, collection_id) VALUES ('s1','c1'), ('s2','c1')`)
	exec(`INSERT INTO portal_collection_items (id, section_id, asset_id) VALUES ('i1','s1','a1'), ('i2','s2','a1')`)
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

func TestNetwork_RealDB(t *testing.T) {
	mux := open(t)
	var d graph.Network
	require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything", &d))
	assert.False(t, d.Cut)
	at := nodes(d.Nodes)
	script := "mcp:script:" + nightly
	refs := []string{page + "p1", page + "p2", page + "p3", page + "p4", sale, orders, daily, old, never, "mcp:asset:a1", "mcp:asset:a2", "mcp:asset:a3", script, "mcp:prompt:" + why, "mcp:collection:c1"}
	assert.ElementsMatch(t, refs, slices.Collect(maps.Keys(at)))
	assert.Equal(t, []string{page + "p1", page + "p2", page + "p3", page + "p4"}, sorted(d.Nodes[:4]), "the pages come first")
	assert.Equal(t, "Returns", at[page+"p1"].Name)
	assert.Equal(t, "sales.old", at[old].Name, "a table is named with its schema")
	assert.Equal(t, "deleted", at[old].State)
	assert.Equal(t, "unknown", at[never].State)
	assert.Equal(t, graph.Node{Ref: "mcp:asset:a3", Kind: "asset", Name: "Asset a3", State: "deleted"}, at["mcp:asset:a3"])
	edge := func(from, to string, how ...string) graph.Edge { return graph.Edge{From: from, To: to, How: how} }
	assert.ElementsMatch(t, []graph.Edge{
		edge(page+"p1", page+"p2", "text"),
		edge(page+"p1", sale, "hand", "text"),
		edge(page+"p1", orders, "hand"),
		edge(page+"p2", old, "insight"),
		edge(page+"p2", never, "text"),
		edge(page+"p2", "mcp:asset:a3", "text"),
		edge(page+"p3", page+"p1", "text"),
		edge(script, orders, "reads"),
		edge(script, "mcp:asset:a1", "makes"),
		edge(script, "mcp:asset:a2", "makes"),
		edge("mcp:asset:a1", orders, "reads"),
		edge("mcp:asset:a2", orders, "reads"),
		edge(daily, orders, "made_from"),
		edge("mcp:prompt:"+why, script, "uses"),
		edge("mcp:collection:c1", "mcp:asset:a1", "contains"),
	}, d.Edges, "a name without its schema could be any table, and is no link")
}

func sorted(in []graph.Node) []string {
	return slices.Sorted(maps.Keys(nodes(in)))
}

func TestNetworkForAnotherMember_RealDB(t *testing.T) {
	mux := open(t)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/knowledge-pages/graph/everything", http.NoBody)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "ben"})))
	require.Equal(t, http.StatusOK, w.Code)
	for _, hidden := range []string{"Plan", page + "p3", "mcp:asset:", "Asset a", "secret"} {
		assert.NotContains(t, w.Body.String(), hidden, "what he cannot open is nowhere in the answer")
	}
	var d graph.Network
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &d))
	at := nodes(d.Nodes)
	assert.Equal(t, 1, at[page+"p1"].Hidden, "a page of a project he is not in is counted and not named")
	assert.Equal(t, 2, at[orders].Hidden)
	assert.Zero(t, at[page+"p2"].Hidden, "a deleted asset of someone else is nothing to ask access for")
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ben", "/everything?ref="+page+"p3", nil))
	assert.Equal(t, http.StatusNotFound, ask(t, mux, "ben", "/everything?ref="+page+"none", nil))
	assert.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything?ref="+page+"p3", nil))
}

// A tag that is on a table and that nobody defined is there; one that is on
// nothing any more was deleted. Nothing is linked with either, so each is only
// in the network when it is asked for.
func TestAnItemWithoutLinks_RealDB(t *testing.T) {
	mux := open(t)
	for ref, state := range map[string]string{"mcp:tag:daily": "", "mcp:tag:unused": "deleted"} {
		var d graph.Network
		require.Equal(t, http.StatusOK, ask(t, mux, "ann", "/everything?ref="+ref, &d))
		assert.Equal(t, ref, d.Nodes[0].Ref)
		assert.Equal(t, state, d.Nodes[0].State, ref)
		assert.Len(t, d.Nodes, 16)
	}
}
