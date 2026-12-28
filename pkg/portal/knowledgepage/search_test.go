package knowledgepage

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
)

func TestSearch_Lexical(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}

	cols := append([]string{
		"id", "slug", "title", "summary", "body", "tags",
		"created_by", "created_email", "updated_by", "current_version", "builtin", "vendor_catalog", "vendor",
		"created_at", "updated_at", "deleted_at", "project_id", "parent_page_id",
	}, "lex_rank", "worded")
	mock.ExpectQuery("FROM portal_knowledge_pages").
		WithArgs("revenue").
		WillReturnRows(sqlmock.NewRows(cols).
			AddRow("kp1", "", "Revenue model", "", "how revenue works", []byte(`[]`),
				"", "", "", 1, false, "", "", time.Now(), time.Now(), nil, "", "", 0.42, true))

	out, err := store.Search(context.Background(), SearchQuery{QueryText: "revenue", Limit: 10})
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, "kp1", out[0].Page.ID)
	assert.InDelta(t, 0.42, out[0].Score, 0.0001)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSearch_Hybrid(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}

	cols := append([]string{
		"id", "slug", "title", "summary", "body", "tags",
		"created_by", "created_email", "updated_by", "current_version", "builtin", "vendor_catalog", "vendor",
		"created_at", "updated_at", "deleted_at", "project_id", "parent_page_id",
	}, "score", "worded")
	// The nearest chunks are read from the chunk table, so a match in the tail of
	// a large page counts (#1242), and the query's words from the pages' own
	// full-text columns (#3188). The statement's score is the answer's.
	mock.ExpectQuery("WITH worded .*search_fts.*headline_fts.*portal_knowledge_page_embedding_chunks").
		WithArgs(sqlmock.AnyArg(), "revenue").
		WillReturnRows(sqlmock.NewRows(cols).
			AddRow("kp1", "", "Revenue model", "", "body", []byte(`[]`),
				"", "", "", 1, false, "", "", time.Now(), time.Now(), nil, "", "", 0.93, true).
			AddRow("kp2", "", "Income", "", "body", []byte(`[]`),
				"", "", "", 1, false, "", "", time.Now(), time.Now(), nil, "", "", 0.55, false))

	out, err := store.Search(context.Background(), SearchQuery{
		QueryText: "revenue", Embedding: []float32{0.1, 0.2, 0.3}, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, "kp1", out[0].Page.ID)
	assert.InDelta(t, 0.93, out[0].Score, 1e-9)
	assert.False(t, out[0].MeaningOnly, "its text holds the word")
	assert.True(t, out[1].MeaningOnly, "it was found by its meaning alone")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSemanticSearch(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}

	cols := append([]string{
		"id", "slug", "title", "summary", "body", "tags",
		"created_by", "created_email", "updated_by", "current_version", "builtin", "vendor_catalog", "vendor",
		"created_at", "updated_at", "deleted_at", "project_id", "parent_page_id",
	}, "cos", "worded")
	// Pure cosine arm: no FTS, no UNION; the raw cosine of the page's best
	// chunk is the score.
	mock.ExpectQuery("portal_knowledge_page_embedding_chunks").
		WillReturnRows(sqlmock.NewRows(cols).
			AddRow("kp1", "return-policy", "Return Policy", "", "body", []byte(`[]`),
				"", "", "", 1, false, "", "", time.Now(), time.Now(), nil, "", "", 0.91, false))

	out, err := store.SemanticSearch(context.Background(), []float32{0.1, 0.2, 0.3}, 5)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, "kp1", out[0].Page.ID)
	assert.InDelta(t, 0.91, out[0].Score, 0.0001)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSemanticSearch_NilEmbeddingIsNoOp(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}
	// No query expectation registered: a nil embedding must not hit the database.
	out, err := store.SemanticSearch(context.Background(), nil, 5)
	require.NoError(t, err)
	assert.Nil(t, out)
}

func TestSemanticSearch_Error(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}
	mock.ExpectQuery("portal_knowledge_page_embedding_chunks").WillReturnError(errBoom)
	_, err = store.SemanticSearch(context.Background(), []float32{0.1}, 5)
	require.Error(t, err)
}

func TestSearch_Errors(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	store := &postgresStore{db: sharedtx.Over(db)}

	mock.ExpectQuery("FROM portal_knowledge_pages").WillReturnError(errBoom)
	_, err = store.Search(context.Background(), SearchQuery{QueryText: "x"})
	assert.Error(t, err)

	mock.ExpectQuery("WITH about").WillReturnError(errBoom)
	_, err = store.Search(context.Background(), SearchQuery{QueryText: "x", Embedding: []float32{0.1}})
	assert.Error(t, err)
}

func TestSearchQuery_EffectiveLimit(t *testing.T) {
	assert.Equal(t, DefaultSearchLimit, SearchQuery{}.EffectiveLimit())
	assert.Equal(t, 5, SearchQuery{Limit: 5}.EffectiveLimit())
}
