//go:build integration

package ftsquery_test

import (
	"database/sql"
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/platform/datasetindex"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	promptpostgres "github.com/txn2/mcp-data-platform/pkg/prompt/postgres"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	// near is a vector close in meaning to asked, as the ones of texts about
	// the same subject are.
	near = `(ARRAY[0.7, sqrt(1 - 0.49)]::real[] || array_fill(0::real, ARRAY[766]))::vector`
	// embedded is how many near items there are, waiting how many have no vector
	// yet; every one holds the words asked for in its description, and none in
	// its name.
	embedded, waiting = 30, 1000
	firstPage         = 20
	wanted            = "Heron counts in the north"
)

// asked is the vector of the query.
func asked() []float32 { v := make([]float32, 768); v[0] = 1; return v }

// TestANewItemIsFoundByItsName_RealDB: in every search that ranks with an
// embedding, an item saved a moment ago is the first result for the words of
// its name, among similar items and a thousand that wait as it does (#3616).
func TestANewItemIsFoundByItsName_RealDB(t *testing.T) {
	const text = "This one tells of heron counts."
	for kind, tc := range map[string]struct {
		insert []string // each takes $1 the name, $2 the text, $3 whether it has a vector
		names  func(t *testing.T, db *sql.DB) []string
	}{
		"files": {
			insert: []string{`INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, embedding)
				SELECT gen_random_uuid(), 'global', 'x', md5($1), $1, $2, 'text/csv', 1, md5($1), 'mcp://global/x/' || md5($1), 'ann', '', CASE WHEN $3 THEN ` + near + ` END`},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := resource.NewPostgresStore(db).(resource.Searcher).Search(t.Context(), resource.SearchQuery{
					Scopes: []resource.ScopeFilter{{Scope: resource.ScopeGlobal}}, QueryText: "heron counts", Embedding: asked(), Limit: firstPage,
				})
				require.NoError(t, err)
				return namesOf(found, func(s resource.ScoredResource) string { return s.Resource.DisplayName })
			},
		},
		"prompts": {
			insert: []string{`INSERT INTO prompts (name, display_name, description, content, scope, enabled, status, owner_email, embedding)
				SELECT md5($1), $1, $2, 'Do it.', 'global', TRUE, 'approved', 'ann@example.com', CASE WHEN $3 THEN ` + near + ` END`},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := promptpostgres.New(db).Search(t.Context(), prompt.SearchQuery{QueryText: "heron counts", Embedding: asked(), Limit: firstPage, OwnerEmail: "ann@example.com"})
				require.NoError(t, err)
				return namesOf(found, func(s prompt.ScoredPrompt) string { return s.Prompt.DisplayName })
			},
		},
		"scripts": {
			insert: []string{
				`INSERT INTO scripts (name, display_name, description, owner_email, enabled, status) SELECT md5($1), $1, $2, CASE WHEN $3 THEN 'ann@example.com' ELSE 'ben@example.com' END, TRUE, 'active'`,
				`INSERT INTO script_embedding_chunks (script_id, chunk_index, text_hash, embedding, dim) SELECT id, 0, '', ` + near + `, 768 FROM scripts WHERE display_name = $1 AND description = $2 AND $3`,
			},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := scriptstore.New(db).Search(t.Context(), script.SearchQuery{QueryText: "heron counts", Embedding: asked(), Limit: firstPage})
				require.NoError(t, err)
				return namesOf(found, func(s script.ScoredScript) string { return s.Script.DisplayName })
			},
		},
		"datasets": {
			insert: []string{`INSERT INTO catalog_datasets (urn, name, description, embedding) SELECT 'urn:' || md5($1), $1, $2, CASE WHEN $3 THEN ` + near + ` END`},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := datasetindex.NewStore(db).SearchCatalogIndex(t.Context(), knowledge.CatalogIndexQuery{QueryText: "heron counts", Embedding: asked(), Limit: firstPage})
				require.NoError(t, err)
				return namesOf(found, func(h knowledge.CatalogIndexHit) string { return h.Name })
			},
		},
		"assets": {
			insert: []string{`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, tags, size_bytes, provenance, embedding)
				SELECT md5($1), 'ann', 'ann@example.com', $1, $2, 'text/csv', 'b', 'k', '["heron","counts"]', 1, '{}', CASE WHEN $3 THEN ` + near + ` END`},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := portalstore.NewPostgresAssetStore(db, nil).(portaldomain.AssetSearcher).SearchAssets(t.Context(), portaldomain.AssetSearchQuery{
					QueryText: "heron counts", Embedding: asked(), Owner: portaldomain.AssetOwner{UserID: "ann"}, Limit: firstPage,
				})
				require.NoError(t, err)
				return namesOf(found, func(s portaldomain.ScoredAsset) string { return s.Asset.Name })
			},
		},
		"pages": {
			insert: []string{
				`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags) SELECT md5($1), md5($1), $1, $2, $2, CASE WHEN $3 THEN '[]' ELSE '["w"]' END::jsonb`,
				`INSERT INTO portal_knowledge_page_embedding_chunks (page_id, chunk_index, text_hash, embedding, dim) SELECT id, 0, '', ` + near + `, 768 FROM portal_knowledge_pages WHERE title = $1 AND summary = $2 AND $3`,
			},
			names: func(t *testing.T, db *sql.DB) []string {
				found, err := knowledgepage.NewPostgresStoreSearcher(db).Search(t.Context(), knowledgepage.SearchQuery{QueryText: "heron counts", Embedding: asked(), Limit: firstPage})
				require.NoError(t, err)
				return namesOf(found, func(s knowledgepage.ScoredPage) string { return s.Page.Title })
			},
		},
	} {
		t.Run(kind, func(t *testing.T) {
			db := testdb.New(t)
			add := func(name string, vector bool) {
				for _, stmt := range tc.insert {
					_, err := db.ExecContext(t.Context(), typed(stmt), name, text, vector)
					require.NoError(t, err, stmt)
				}
			}
			for i := range embedded {
				add(fmt.Sprintf("Similar %d", i), true)
			}
			for i := range waiting {
				add(fmt.Sprintf("Another %d", i), false)
			}
			add(wanted, false)
			names := tc.names(t, db)
			require.Len(t, names, firstPage)
			assert.Equal(t, wanted, names[0])
		})
	}
}

// typed names the types of the three parameters, which a SELECT does not say.
func typed(stmt string) string {
	return "WITH p AS (SELECT $1::text, $2::text, $3::boolean) " + stmt
}

func namesOf[T any](found []T, name func(T) string) []string {
	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, name(f))
	}
	return out
}

// TestWaiting_RealDB: which names hold the words, as the stored text does, and
// how close a match each is.
func TestWaiting_RealDB(t *testing.T) {
	db := testdb.New(t)
	w := ftsquery.Waiting{Param: "$2", Name: "$1::text"}
	for _, tc := range []struct {
		name, query string
		named       bool
		similarity  float64
	}{
		{"Heron counts", "heron counts", true, 1},
		{"Heron counts", "the HERONS count", true, 1},
		{"heron-counts.csv", "heron counts", true, 0.85 + 0.15*2/3},
		{"Heron counts in the wild north", "heron counts", true, 0.925},
		{"Heron", "heron counts", false, 0},
		{"Heron counts", "of the", false, 0},
		{"", "heron", false, 0},
	} {
		var (
			named      bool
			similarity float64
		)
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT "+w.Named()+", "+w.Similarity(), tc.name, tc.query).Scan(&named, &similarity))
		assert.Equal(t, tc.named, named, "%q for %q", tc.name, tc.query)
		if named {
			assert.InDelta(t, tc.similarity, similarity, 1e-6, "%q for %q", tc.name, tc.query)
		}
		var cosine float64
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT "+w.Cosine(), tc.name, tc.query).Scan(&cosine))
		assert.LessOrEqual(t, math.Abs(cosine), 1.0)
	}
}
