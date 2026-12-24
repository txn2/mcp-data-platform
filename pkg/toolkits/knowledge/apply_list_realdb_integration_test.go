//go:build integration

package knowledge

// Real-Postgres test of a list of targets (#3573): the catalog store, the page
// store, the changeset store and the insights, each owning its transactions,
// write in one. What the in-memory stores cannot show is here: a refusal or an
// unconfirmed list leaves nothing behind, and a rollback restores all or none.

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// realList is the toolkit as the platform assembles it, over one database.
type realList struct {
	*listWorld
	db   *sql.DB
	real *catalogstore.Store
	term string
}

func newRealList(t *testing.T) *realList {
	t.Helper()
	db := testdb.New(t)
	ctx := ctxWithUser("u@example.com", "s", "admin")
	insights := NewMemoryInsightAdapter(memory.NewPostgresStore(db))
	pages := knowledgepage.NewPostgresStoreSearcher(db)
	r := &realList{listWorld: &listWorld{}, db: db, real: catalogstore.New(db)}
	tk, err := New("test", insights)
	require.NoError(t, err)
	tk.SetApplyConfig(ApplyConfig{Enabled: true, RequireConfirmation: true}, NewPostgresChangesetStore(sharedtx.Over(db)), r.real)
	tk.SetPageWriter(pages)
	tk.SetTransactions(func(ctx context.Context, fn func(ctx context.Context) error) error { return sharedtx.Run(ctx, db, fn) })
	r.tk = tk

	_, err = r.real.PutDataset(ctx, catalog.DatasetInput{
		Ref: testDataset, Type: catalog.DatasetTable, Columns: []catalog.ColumnInput{{Name: "amount", DataType: "double"}},
	})
	require.NoError(t, err)
	term, err := r.real.PutDefinition(ctx, catalog.DefinitionInput{Kind: catalog.KindGlossaryTerm, Name: "Net amount"})
	require.NoError(t, err)
	r.term = term.Reference
	require.NoError(t, pages.Insert(ctx, knowledgepage.Page{ID: "kp-refunds", Slug: "refunds", Title: "Refunds", Body: "Counted when asked for."}))
	require.NoError(t, insights.Insert(ctx, Insight{
		ID: "i1", CapturedBy: "u@example.com", InsightText: "Refunds are counted when paid.", SinkClass: memory.SinkBusinessKnowledge, Status: StatusPending,
	}))
	return r
}

func (r *realList) list(base string) string {
	return listOf(columnTarget,
		`{"entity_urn":"`+r.term+`","changes":[{"change_type":"update_description","target":"","detail":"Net of refunds paid"}]}`,
		returnsTarget, strings.Replace(refundsTarget, `"base_version":3`, `"base_version":`+base, 1))
}

// confirmed sends a list, then sends it again with the confirmation answered.
func (r *realList) confirmed(t *testing.T, raw string) (map[string]any, string) {
	t.Helper()
	before := r.state(t)
	out, refused := r.apply(t, raw)
	if refused != "" {
		return nil, refused
	}
	assert.Equal(t, before, r.state(t), "a list awaiting confirmation left something behind")
	word, _ := json.Marshal(out["confirmation"])
	return r.apply(t, strings.Replace(raw, `{`, `{"confirm":true,"confirmation":`+string(word)+`,`, 1))
}

// state is everything a list writes, as text.
func (r *realList) state(t *testing.T) string {
	t.Helper()
	var out string
	require.NoError(t, r.db.QueryRow(`SELECT json_build_array(
		(SELECT json_agg(a ORDER BY a::text) FROM (SELECT entity_id, aspect, value FROM catalog_aspects) a),
		(SELECT json_agg(p ORDER BY p.slug) FROM (SELECT slug, title, body, tags FROM portal_knowledge_pages WHERE deleted_at IS NULL AND NOT builtin) p),
		(SELECT count(*) FROM knowledge_changesets WHERE NOT rolled_back),
		(SELECT json_agg(m.metadata->>'insight_status') FROM memory_records m))::text`).Scan(&out))
	return out
}

func TestApplyList_RealDB_WritesAllOrNothing(t *testing.T) {
	r := newRealList(t)
	before := r.state(t)

	_, refused := r.confirmed(t, r.list("7"))
	assert.Contains(t, refused, "targets[3] (refunds)")
	assert.Contains(t, refused, "current version 1")
	assert.Equal(t, before, r.state(t))

	// Refused at the write, after three targets were written: another writer
	// took the page between the check and the write.
	run := r.tk.transactions
	calls := 0
	r.tk.SetTransactions(func(ctx context.Context, fn func(ctx context.Context) error) error {
		if calls++; calls == 1 {
			_, err := r.db.Exec(`UPDATE portal_knowledge_pages SET current_version = 2 WHERE id = 'kp-refunds'`)
			require.NoError(t, err)
		}
		return run(ctx, fn)
	})
	_, refused = r.apply(t, r.list("1"))
	assert.Contains(t, refused, "targets[3] (kp:refunds)")
	assert.NotContains(t, refused, "targets[2]")
	assert.Equal(t, before, r.state(t))
	r.tk.SetTransactions(run)
	_, err := r.db.Exec(`UPDATE portal_knowledge_pages SET current_version = 1 WHERE id = 'kp-refunds'`)
	require.NoError(t, err)

	out, refused := r.confirmed(t, r.list("1"))
	require.Empty(t, refused)
	id, _ := out["changeset_id"].(string)
	require.NotEmpty(t, id)
	assert.Len(t, out["targets"], 4)
	for _, urn := range []string{testEntityURN, r.term, "kp:returns", "kp:refunds"} {
		listed, no := r.apply(t, `{"action":"list_changesets","entity_urn":"`+urn+`"}`)
		require.Empty(t, no)
		assert.EqualValues(t, 1, listed["total"], urn)
	}
	var cites int
	require.NoError(t, r.db.QueryRow(`SELECT count(*) FROM knowledge_page_entity_refs WHERE page_id = 'kp-refunds' AND ref_page_id IS NOT NULL`).Scan(&cites))
	assert.Equal(t, 1, cites, "the page cites the one the same call created")
	got, err := r.tk.store.Get(t.Context(), "i1")
	require.NoError(t, err)
	assert.Equal(t, StatusApplied, got.Status)

	written := r.state(t)
	_, err = r.db.Exec(`UPDATE portal_knowledge_pages SET current_version = current_version + 1 WHERE id = 'kp-refunds'`)
	require.NoError(t, err)
	_, refused = r.apply(t, `{"action":"rollback","confirm":true,"changeset_id":"`+id+`"}`)
	assert.Contains(t, refused, "kp:refunds: ")
	assert.NotContains(t, refused, "kp:returns")
	assert.Equal(t, written, r.state(t), "a refused rollback restores nothing")

	_, err = r.db.Exec(`UPDATE portal_knowledge_pages SET current_version = current_version - 1 WHERE id = 'kp-refunds'`)
	require.NoError(t, err)
	_, refused = r.apply(t, `{"action":"rollback","confirm":true,"changeset_id":"`+id+`"}`)
	require.Empty(t, refused)
	var body string
	require.NoError(t, r.db.QueryRow(`SELECT body FROM portal_knowledge_pages WHERE id = 'kp-refunds'`).Scan(&body))
	assert.Equal(t, "Counted when asked for.", body)
	got, err = r.tk.store.Get(t.Context(), "i1")
	require.NoError(t, err)
	assert.Equal(t, StatusPending, got.Status)
	d, err := r.real.GetDefinition(t.Context(), mustRef(t, r.term))
	require.NoError(t, err)
	assert.Empty(t, d.Aspects.Description)
}

func mustRef(t *testing.T, s string) catalog.Ref {
	t.Helper()
	ref, err := catalog.ParseRef(s)
	require.NoError(t, err)
	return ref
}
