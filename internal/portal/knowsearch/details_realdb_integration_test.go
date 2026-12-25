//go:build integration

package knowsearch

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestFill_RealDB(t *testing.T) {
	db := testdb.New(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	exec(`INSERT INTO projects (id, name, created_by) VALUES ('j1','Stores','x')`)
	exec(`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags, project_id, updated_by) VALUES
		('p1','p1','Returns','','First this.' || chr(10) || 'A return needs a label.','[]','j1','lena@example.com')`)
	exec(`INSERT INTO catalog_entities (kind, reference, connection_name, path, name) VALUES
		('dataset','mcp:dataset:x','warehouse','hive.sales.orders','orders'), ('glossary_node','mcp:glossary_node:s','','','Sales')`)
	exec(`INSERT INTO catalog_entities (kind, reference, name, parent_id) SELECT 'glossary_term','mcp:glossary_term:r','Return', id FROM catalog_entities WHERE name = 'Sales'`)
	const prompt = "22222222-2222-4222-8222-222222222222"
	exec(`INSERT INTO prompts (id, name, display_name, content, owner_email) VALUES ($1,'why','Why did returns go up?','Why?','sam@example.com')`, prompt)
	exec(`INSERT INTO memory_records (id, content, created_by, sink_class) VALUES ('m1','Returns double.','ann@example.com','knowledge')`)

	exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email) VALUES
		('f1','global',NULL,'stores/hours','h.csv','Hours','','text/csv',1,'f1','mcp://f1','sub-ann','ann@example.com'),
		('f2','user','sub-ann','private/plans','p.csv','Plans','','text/csv',1,'f2','mcp://f2','sub-ann','ann@example.com')`)

	items := []Result{
		{Kind: KindPage, ID: "p1", Name: "Returns"},
		{Kind: KindTable, ID: "mcp:dataset:x", Name: "orders One row for each order", Place: "warehouse, hive.sales"},
		{Kind: KindTerm, ID: "mcp:glossary_term:r", Name: "Return"},
		{Kind: KindPrompt, ID: "why", Reference: "mcp:prompt:" + prompt, Name: "why"},
		{Kind: KindInsight, ID: "m1", Name: "Returns double."},
		{Kind: KindAsset, ID: "gone", Name: "Still named"},
		{Kind: KindConnection, ID: "warehouse", Name: "warehouse"},
		{Kind: KindFile, ID: "f1"},
		{Kind: KindFile, ID: "f2"},
	}
	onlyGlobal := func(scope, id string) bool { return scope == "global" && id == "" }
	require.NoError(t, (&Details{DB: db}).fill(context.Background(), items, "return label", onlyGlobal))
	assert.Equal(t, "Stores", items[0].Place)
	assert.Equal(t, "… First this. A return needs a label. …", items[0].Text)
	assert.Equal(t, "lena@example.com", items[0].By)
	assert.Equal(t, "One row for each order", items[1].Text)
	assert.Equal(t, "orders", items[1].Name)
	assert.Equal(t, "warehouse, hive.sales", items[1].Place)
	assert.Equal(t, "Sales", items[2].Place)
	assert.Equal(t, prompt, items[3].ID)
	assert.Equal(t, "Why did returns go up?", items[3].Name)
	assert.Equal(t, "ann@example.com", items[4].By)
	assert.NotNil(t, items[4].ChangedAt)
	assert.Equal(t, "Still named", items[5].Name)
	assert.Nil(t, items[6].ChangedAt)
	assert.Equal(t, "stores/hours", items[7].Place)
	assert.Equal(t, "Plans", items[8].Name)
	assert.Empty(t, items[8].Place, "the folder of a file is told to those who open its library")
	assert.Empty(t, items[8].Text)
}

func TestTheWordsToMark_RealDB(t *testing.T) {
	d := &Details{DB: testdb.New(t)}
	items := func() []Result {
		return []Result{
			{Name: "Returned goods", Text: "A return needs a label. RETURN it to the store."},
			{Name: "sales.orders_daily", Text: "One row for each order"},
			{Name: "Refunds", Text: "Money that goes back"},
			{Name: "Ünsal's list", Text: strings.Repeat("é", mostMarked)},
		}
	}
	for asked, want := range map[string][][]string{
		"returns for the store": {{"Returned", "return", "store"}, {}, {}, {}},
		"ORDERS":                {{}, {"order", "orders"}, {}, {}},
		"dail":                  {{}, {"daily", "dail"}, {}, {}},
		"the":                   {nil, nil, nil, nil},
		"' & | :* \\":           {nil, nil, nil, nil},
	} {
		got := items()
		require.NoError(t, d.markWords(t.Context(), got, asked), asked)
		for i := range got {
			assert.Equal(t, want[i], got[i].Words, "%q in %q", asked, got[i].Name)
		}
	}
}
