//go:build integration

package knowledgepage

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// rankedPages is a corpus whose pages are all equally near every query, so a
// search of it orders them by the words they hold alone.
func rankedPages(t *testing.T, pages ...Page) (*sql.DB, StoreSearcher) {
	t.Helper()
	db := testdb.New(t)
	store := NewPostgresStoreSearcher(db)
	for _, p := range pages {
		p.Slug, p.CreatedBy, p.CreatedEmail = p.ID, "a@example.com", "a@example.com"
		if p.Tags == nil {
			p.Tags = []string{}
		}
		require.NoError(t, store.Insert(t.Context(), p))
		_, err := db.Exec(`INSERT INTO portal_knowledge_page_embedding_chunks (page_id, chunk_index, embedding, model, text_hash, dim)
			VALUES ($1, 0, $2, 'm', ''::bytea, 768)`, p.ID, pgvector.NewVector(sameVector()))
		require.NoError(t, err)
	}
	return db, store
}

func sameVector() []float32 {
	v := make([]float32, 768)
	v[0] = 1
	return v
}

// wordScores is each page's score for a query less what similarity gave all of
// them, on the scale of one headline holding every word, and the order.
func wordScores(t *testing.T, s Searcher, query string) (scores map[string]float64, order []string) {
	t.Helper()
	found, err := s.Search(context.Background(), SearchQuery{QueryText: query, Embedding: sameVector(), Limit: 20})
	require.NoError(t, err, query)
	scores = map[string]float64{}
	for _, f := range found {
		scores[f.Page.ID] = (f.Score - 0.6) / 0.4
		order = append(order, f.Page.ID)
	}
	return scores, order
}

// What a page says it is about weighs three times its text, and a title keeps
// the credit for the query's words it holds when the others are missing, more
// for a word few titles hold (#3188).
func TestSearch_RealDB_TheHeadlineCountsOverTheBody(t *testing.T) {
	_, store := rankedPages(
		t,
		Page{ID: "named", Title: "Quillmark: overview", Body: "It stores signatures."},
		Page{ID: "full", Title: "Quillmark extension", Body: "For the browser."},
		Page{ID: "summary", Title: "Signing", Summary: "The quillmark extension, step by step."},
		Page{ID: "tagged", Title: "Contracts", Tags: []string{"quillmark", "extension"}},
		Page{ID: "mention", Title: "Release notes", Body: "The extension of the calendar. Quillmark opens faster."},
		Page{ID: "half", Title: "Calendar", Body: "The extension."},
		Page{ID: "guide-1", Title: "Reports guide"},
		Page{ID: "guide-2", Title: "Exports guide"},
		Page{ID: "guide-3", Title: "Imports guide"},
	)

	scores, order := wordScores(t, store, "quillmark extension")
	for _, id := range []string{"full", "summary", "tagged"} {
		assert.InDelta(t, 1, scores[id], 1e-6, "%s holds every word where it says what it is about", id)
	}
	assert.InDelta(t, 1.0/3, scores["mention"], 1e-6, "a third for holding every word in its text")
	assert.Greater(t, scores["named"], scores["mention"], "named for a rare word of the query")
	assert.Less(t, scores["named"], 1.0)
	assert.InDelta(t, 0, scores["half"], 1e-6, "one word in passing is no credit")
	assert.ElementsMatch(t, []string{"full", "summary", "tagged"}, order[:3])
	assert.Equal(t, []string{"named", "mention"}, order[3:5])

	scores, order = wordScores(t, store, "quillmark")
	assert.InDelta(t, 1, scores["named"], 1e-6)
	assert.InDelta(t, 1.0/3, scores["mention"], 1e-6)
	assert.NotContains(t, order[:4], "mention")

	// "guide" is in three titles and "imports" in one; zzz is in none.
	scores, _ = wordScores(t, store, "imports zzz")
	rare := scores["guide-3"]
	scores, _ = wordScores(t, store, "guide zzz")
	assert.Greater(t, rare, scores["guide-3"], "the rarer word earns more")
	assert.Positive(t, scores["guide-3"])
	scores, _ = wordScores(t, store, "guide zza zzb zzc zzd")
	assert.InDelta(t, 0, scores["guide-3"], 1e-6, "a title holding little of the query is there by chance")

	lexical, err := store.Search(t.Context(), SearchQuery{QueryText: "quillmark", Limit: 20})
	require.NoError(t, err)
	require.NotEmpty(t, lexical)
	assert.Equal(t, "mention", lexical[len(lexical)-1].Page.ID, "ranked by words alone the mention is last")
}

// Each result says whether the query's words count in the page, or it was found
// by its meaning alone (#3589).
func TestSearch_RealDB_SaysWhichWereFoundByMeaningAlone(t *testing.T) {
	_, store := rankedPages(
		t,
		Page{ID: "named", Title: "Quillmark extension"},
		Page{ID: "mention", Title: "Release notes", Body: "The extension of the calendar. Quillmark opens faster."},
		Page{ID: "part", Title: "Quillmark: overview"},
		Page{ID: "passing", Title: "Calendar", Body: "The extension."},
		Page{ID: "none", Title: "Payroll"},
	)
	want := map[string]bool{"named": false, "mention": false, "part": false, "passing": true, "none": true}
	found, err := store.Search(t.Context(), SearchQuery{QueryText: "quillmark extension", Embedding: sameVector(), Limit: 20})
	require.NoError(t, err)
	got := map[string]bool{}
	for _, f := range found {
		got[f.Page.ID] = f.MeaningOnly
	}
	assert.Equal(t, want, got)

	found, err = store.Search(t.Context(), SearchQuery{QueryText: "quillmark extension", Limit: 20})
	require.NoError(t, err)
	require.Len(t, found, 4)
	for _, f := range found {
		assert.False(t, f.MeaningOnly, "ranked by words alone, %s was found by a word", f.Page.ID)
	}
}

// A page the caller may not read is not returned, and its title does not make a
// word less rare for the pages they may (#3188).
func TestSearch_RealDB_AHiddenPageIsNotCounted(t *testing.T) {
	db, store := rankedPages(
		t,
		Page{ID: "open", Title: "Quillmark: overview"},
		Page{ID: "deleted", Title: "Quillmark archive"},
		Page{ID: "hidden-1", Title: "Quillmark extension"},
		Page{ID: "hidden-2", Title: "Quillmark extension guide"},
	)
	_, err := db.Exec(`UPDATE portal_knowledge_pages SET vendor_catalog = 'acme', builtin = TRUE WHERE id LIKE 'hidden-%'`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'deleted'`)
	require.NoError(t, err)

	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{All: true} })
	t.Cleanup(func() { SetVendorScope(nil) })
	all, _ := wordScores(t, store, "quillmark extension")
	require.Len(t, all, 3)

	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{Catalogs: []string{}} })
	scores, order := wordScores(t, store, "quillmark extension")
	assert.Equal(t, []string{"open"}, order)
	// The one title read holds one of the two words: 1/sqrt(2) of 1/sqrt(2) + 1.
	assert.InDelta(t, 0.41421, scores["open"], 1e-4, "counted over the pages they may read alone")
	assert.NotEqual(t, all["open"], scores["open"])
}

// A query's text is words and nothing else, however it is written.
func TestSearch_RealDB_HostileTextIsWords(t *testing.T) {
	_, store := rankedPages(t, Page{ID: "named", Title: "Quillmark: overview"})
	for _, query := range []string{
		`quillmark'`, `quillmark':*`, `!quillmark & (`, `quillmark \`, `quillmark\' | 'x`, `'quillmark'); DROP TABLE x; --`,
		`$1 quillmark %s`, "", "the of and", strings.Repeat("quillmark word ", 4000), `http://example.com/a'b\c?q=1&r='`,
	} {
		_, order := wordScores(t, store, query)
		assert.Equal(t, []string{"named"}, order, query)
		_, err := store.Search(t.Context(), SearchQuery{QueryText: query, Limit: 5})
		assert.NoError(t, err, query)
	}
	var many strings.Builder
	for _, a := range "bcdfghjklm" {
		for _, b := range "bcdfghjklm" {
			many.WriteString(" q" + string(a) + string(b) + "x")
		}
	}
	scores, _ := wordScores(t, store, "quillmark"+many.String())
	assert.InDelta(t, 0, scores["named"], 1e-6, "a hundred words, of which the first thirty-two are weighed")
}

// More pages hold the words than a page of results shows: the ones that answer
// best are among them.
func TestSearch_RealDB_ManyMatchesKeepTheBest(t *testing.T) {
	pages := []Page{{ID: "zz-named", Title: "Invoice"}}
	for i := range 130 {
		pages = append(pages, Page{ID: "a" + strings.Repeat("b", i+1), Title: "Note", Body: strings.Repeat("Other text. ", i) + "One invoice."})
	}
	db, store := rankedPages(t, pages...)
	far := make([]float32, 768)
	far[0], far[1] = 0.6, 0.8
	_, err := db.Exec(`UPDATE portal_knowledge_page_embedding_chunks SET embedding = $1 WHERE page_id = 'zz-named'`, pgvector.NewVector(far))
	require.NoError(t, err)
	found, err := store.Search(t.Context(), SearchQuery{QueryText: "invoice", Embedding: sameVector(), Limit: 5})
	require.NoError(t, err)
	require.Len(t, found, 5)
	assert.Equal(t, "zz-named", found[0].Page.ID, "not among the nearest, and found by its words")
	assert.InDelta(t, 0.6*0.8+0.4, found[0].Score, 1e-6, "with its own similarity read")
}

// With no embedding provider a word counts as often as it is written: a page
// titled with one word of the query, beside a file-like name that would be
// split and counted again, ranks below the page about both words (#3085).
func TestSearch_RealDB_WordsAloneCountAsWritten(t *testing.T) {
	_, store := rankedPages(
		t,
		Page{
			ID: "checklist", Title: "Before a site goes public", Body: "Structured data is JSON-LD.",
			Summary: "Before a site goes public, the launch checklist: favicon, touch icon, web manifest and theme color; titles, descriptions, " +
				"Open Graph and card tags, canonical, sitemap.xml, robots.txt and structured data (JSON-LD); accessibility checked with a capture; " +
				"cookie consent and a privacy page; forms tested; one canonical host, a 404 page and headers.",
			Tags: []string{"sites", "launch", "seo", "accessibility", "privacy"},
		},
		Page{
			ID: "note", Title: "Data Source Note 0001", Body: "Generated so the list has enough volume.",
			Summary: "Generated demo knowledge page #1 - seeded so the knowledge list exercises pagination.", Tags: []string{"demo", "sources"},
		},
	)
	found, err := store.Search(t.Context(), SearchQuery{QueryText: "structured data", Limit: 20})
	require.NoError(t, err)
	require.Len(t, found, 2)
	assert.Equal(t, "checklist", found[0].Page.ID)
}
