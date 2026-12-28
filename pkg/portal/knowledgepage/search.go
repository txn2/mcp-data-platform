package knowledgepage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pgvector/pgvector-go"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/sqlrank"
)

// SearchQuery describes a relevance ranking request over canonical
// knowledge pages. Unlike asset search, there is NO owner scope: knowledge pages
// are org-shared, so every non-deleted page is rankable for every caller. A nil
// Embedding selects lexical-only ranking (graceful degradation when no embedding
// provider is configured); a non-nil Embedding selects hybrid ranking.
type SearchQuery struct {
	Embedding []float32 // query vector; nil selects lexical-only ranking
	QueryText string    // raw query text for the lexical arm
	Limit     int       // max results; clamped into [1, MaxHonoredLimit]
}

// EffectiveLimit clamps the requested limit into the search bounds.
func (q SearchQuery) EffectiveLimit() int { return clampSearchLimit(q.Limit) }

// ScoredPage pairs a page with its relevance score in [0,1].
type ScoredPage struct {
	Page  Page    `json:"page"`
	Score float64 `json:"score"`
	// MeaningOnly is true for one found by its meaning alone, whose text does
	// not hold the query's words.
	MeaningOnly bool `json:"-"`
}

// Searcher ranks knowledge pages by relevance to a query. It is a
// capability separate from Store so the feature degrades to absent
// (rather than forcing every store to carry a ranking query) on a deployment
// without pgvector.
type Searcher interface {
	Search(ctx context.Context, q SearchQuery) ([]ScoredPage, error)
}

// pagesTable holds the pages.
const pagesTable = "portal_knowledge_pages"

// ftsExpr is the full-text vector the lexical arm matches and ranks against:
// the stored column portal_knowledge_page_fts(title, body, tags) is computed
// into when a page is written (migration 000220), so ranking reads it rather
// than parsing each matching page's body again (#2292).
const ftsExpr = `search_fts`

// ftsQueryLexical binds the lexical-only query text at $1 (no
// vector parameter on that path) and matches any of its words (#2838).
var ftsQueryLexical = ftsquery.AnyWord("$1")

// headlineWords is what a page says it is about, each word counted as often as
// it is written: the lexical fallback ranks by how often and how close words
// are, so it weighs a match here over one in the body of a long page that
// repeats many words in passing (#2954). headlineFTS holds a name twice, as
// written and split, and says only which words are there.
const headlineWords = `setweight(to_tsvector('english', title || ' ' || coalesce(summary, '') || ' ' || coalesce(tags::text, '')), 'A')`

// lexRankNormalization divides a lexical rank by 1 + log(document length), so
// a short dense match outranks a long single mention (#587), and maps it into
// (0,1).
const lexRankNormalization = 1 | 32

// headlineFTS is what a page says it is about: the stored full text of its
// title, summary and tags (migration 000322). A long page repeats many words in
// passing, so every ranking weighs a match here over one in the body (#2954,
// #3188): "make a website" finds the page of that name first.
const headlineFTS = `headline_fts`

// chunkTable holds one vector per embeddable chunk of a page (#1242). A page's
// content is embedded as a SET of chunks, each within the provider's input
// budget, so no part of a large page is trimmed away before it is embedded.
const chunkTable = "portal_knowledge_page_embedding_chunks"

// bestChunkScore is the page-level semantic score: the similarity of the page's
// best-matching chunk (bestChunk), 0 for a page with none. It is for a ranking that starts
// from a page rather than from the chunks nearest the query. Correlated per page
// and bounded by that page's chunk count, so it costs a few rows a page rather
// than a scan.
const bestChunkScore = "COALESCE(" + bestChunk + ", 0)"

// bestChunk is bestChunkScore with NULL for a page with no chunks.
const bestChunk = "(SELECT MAX(1 - (c.embedding <=> $1)) FROM " + chunkTable +
	" c WHERE c.page_id = " + pagesTable + ".id)"

// chunkFanout multiplies the requested page limit to size the vector arm's chunk
// scan. The ANN scan ranks CHUNKS, and several chunks of one page can occupy the
// top of that ordering, so scanning exactly `limit` chunks could return fewer
// than `limit` distinct pages. Over-scanning by this factor keeps the arm a plain
// index-backed `ORDER BY ... LIMIT` (a per-page DISTINCT ON would forfeit the
// hnsw index) while leaving room for a page's chunks to collapse into one hit.
const chunkFanout = 4

// nearestChunks is the ANN half of a vector read: columns of the chunks nearest
// the query vector ($1), the owning page's id among them. It is a plain
// `ORDER BY <=> LIMIT` over the chunk table so the hnsw index serves it. Soft-deleted pages are filtered by
// the enclosing query rather than joined in here, which keeps this a pure index
// scan; the chunkFanout over-scan absorbs the few slots a recently deleted page's
// chunks can occupy.
func nearestChunks(columns string, limit int) string {
	// #nosec G201 -- the columns and table are constants and the limit is a sanitized int.
	return fmt.Sprintf("SELECT %s FROM %s ORDER BY embedding <=> $1 LIMIT %d",
		columns, chunkTable, limit*chunkFanout)
}

// Search ranks non-deleted knowledge pages by relevance. A non-nil
// q.Embedding selects hybrid (semantic + lexical) ranking; a nil embedding
// selects the lexical-only fallback. Body content is indexed, so a query matches
// page CONTENT, not just the title.
func (s *postgresStore) Search(ctx context.Context, q SearchQuery) ([]ScoredPage, error) {
	if len(q.Embedding) > 0 {
		return s.searchPagesHybrid(ctx, q)
	}
	return s.searchPagesLexical(ctx, q)
}

// searchPagesHybrid scores two sets of pages by one blend of similarity and
// words: the pages owning the chunks nearest the query, read from the hnsw
// index, and the pages whose words answer it best, read from the full-text
// indexes. Each index serves its own half, which a single ORDER BY on the blend
// would forfeit. A page is scored by its best-matching chunk, so results stay
// page-granular while a match anywhere in a large page counts (#1242), and by
// the words of the query it holds (sqlrank.Words, #3188). A page the index scan
// found takes its similarity from that scan; only one found by its words alone
// has its chunks read for it. One that has no chunks yet and whose title holds
// every word is ranked by ftsquery.Waiting (#3616).
func (s *postgresStore) searchPagesHybrid(ctx context.Context, q SearchQuery) ([]ScoredPage, error) {
	limit := q.EffectiveLimit()
	args := []any{pgvector.NewVector(q.Embedding), q.QueryText}
	scope, scopeArgs := vendorPredicate(ctx, len(args)+1)
	live := "deleted_at IS NULL AND " + OrdinaryPages + scope
	words := sqlrank.Words{Param: "$2", FTS: ftsExpr, Headline: headlineFTS}
	waiting := ftsquery.Waiting{Param: "$2", Name: "title"}

	// #nosec G201 -- column list, tables and FTS columns are constants; the
	// predicate uses only parameterized placeholders ($1 vector, $2 text); limit
	// is a sanitized int. No user input is concatenated into the SQL.
	//
	// worded is one read of the pages for both questions asked of their words:
	// whether the text holds every one, and whether the headline holds any. A
	// page whose text does has a dense, how close together they are.
	//
	// OFFSET 0 keeps each found page a read by its key. Joined plainly, a few
	// dozen of them are estimated dear enough to read every page instead.
	found := fmt.Sprintf("(SELECT * FROM %[1]s WHERE id = found.page_id AND %[2]s OFFSET 0) %[1]s", pagesTable, live)
	query := fmt.Sprintf(
		"WITH worded AS MATERIALIZED (SELECT id, title, CASE WHEN %[1]s THEN ts_rank_cd(%[2]s, %[3]s) END AS dense, CASE WHEN %[4]s THEN %[5]s END AS %[5]s "+
			"FROM %[6]s WHERE (%[1]s OR %[4]s) AND %[7]s), %[8]s, "+
			"matched AS (SELECT id, lexical, COALESCE(dense, 0) AS dense, CASE WHEN lexical = 1 AND %[17]s THEN %[18]s END AS named FROM (SELECT id, title, dense, "+
			"GREATEST(CASE WHEN %[5]s IS NOT NULL THEN %[9]s END, CASE WHEN dense IS NOT NULL THEN %[10]s END) AS lexical FROM worded OFFSET 0) p WHERE %[11]s) "+
			"SELECT %[12]s, %[13]s AS score, lexical IS NOT NULL AS worded "+
			"FROM (SELECT COALESCE(v.page_id, w.id) AS page_id, near, lexical, named FROM "+
			"(SELECT page_id, 1 - MIN(distance) AS near FROM (%[14]s) c GROUP BY page_id) v "+
			"FULL JOIN (SELECT id, lexical, named, ROW_NUMBER() OVER (ORDER BY lexical DESC, named DESC NULLS LAST, dense DESC, id) AS place FROM matched) w "+
			"ON w.id = v.page_id WHERE near IS NOT NULL OR place <= %[15]d) found "+
			"CROSS JOIN LATERAL %[16]s ORDER BY score DESC, id LIMIT %[15]d",
		words.Whole(), ftsExpr, ftsquery.AllWords("$2"), words.About(), headlineFTS, pagesTable, live,
		words.Asked("worded WHERE "+headlineFTS+" IS NOT NULL"), words.Part(), words.InText(), words.Counts("lexical"),
		pageColumns, sqlrank.Blend("(COALESCE(near, "+bestChunk+", named, 0) + 1) / 2", "COALESCE(lexical, 0)"),
		nearestChunks("page_id, embedding <=> $1 AS distance", limit), limit, found, waiting.Named(), waiting.Cosine())
	return s.scored(ctx, "hybrid", query, append(args, scopeArgs...))
}

// scored runs a ranking whose rows are a page's columns, its score and whether
// the query's words count in its text, best first. kind names the ranking in an error.
func (s *postgresStore) scored(ctx context.Context, kind, query string, args []any) ([]ScoredPage, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search knowledge pages (%s): %w", kind, err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var out []ScoredPage
	for rows.Next() {
		var (
			page      Page
			tagsJSON  []byte
			deletedAt sql.NullTime
			score     float64
			worded    bool
		)
		if err := rows.Scan(append(scanDest(&page, &tagsJSON, &deletedAt), &score, &worded)...); err != nil {
			return nil, fmt.Errorf("scanning a ranked knowledge page (%s): %w", kind, err)
		}
		if err := finishScannedPage(&page, tagsJSON, deletedAt); err != nil {
			return nil, err
		}
		out = append(out, ScoredPage{Page: page, Score: score, MeaningOnly: !worded})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading ranked knowledge pages (%s): %w", kind, err)
	}
	return out, nil
}

// SemanticSearch ranks non-deleted pages purely by embedding cosine similarity,
// with NO lexical arm and NO score fusion, returning the raw cosine in [0,1] as the
// score (#705). A page scores as its best-matching chunk, so a page whose tail
// matches ranks on that tail (#1242).
//
// The dedup gate uses this rather than Search so its threshold is a
// true cosine similarity: Search returns a blend of similarity and words, on which
// a near-duplicate paraphrase with no shared keywords caps below the threshold
// while two distinct pages sharing common words can exceed it.
// A nil/empty embedding returns no results (the gate then proceeds unguarded).
func (s *postgresStore) SemanticSearch(ctx context.Context, embedding []float32, limit int) ([]ScoredPage, error) {
	if len(embedding) == 0 {
		return nil, nil
	}
	effective := clampSearchLimit(limit)
	scope, scopeArgs := vendorPredicate(ctx, 2)
	// #nosec G201 -- column list and chunk table are constants; the vector is a
	// parameterized placeholder ($1) and the vendor scope binds only $2; limit is
	// a sanitized int. No user input is concatenated.
	query := fmt.Sprintf(
		"SELECT %s, %s AS cos, FALSE AS worded "+
			"FROM portal_knowledge_pages WHERE deleted_at IS NULL AND "+OrdinaryPages+"%s AND id IN (%s) "+
			"ORDER BY cos DESC LIMIT %d",
		pageColumns, bestChunkScore, scope, nearestChunks("page_id", effective), effective)

	return s.scored(ctx, "semantic", query, append([]any{pgvector.NewVector(embedding)}, scopeArgs...))
}

// searchPagesLexical ranks non-deleted pages by full-text relevance only (the
// no-embedding-provider fallback), ordered by a length-normalized ts_rank_cd
// score (lexRankNormalization) so single-match pages do not collapse to a flat
// 0.1, three parts of it what the page's title, summary and tags match.
func (s *postgresStore) searchPagesLexical(ctx context.Context, q SearchQuery) ([]ScoredPage, error) {
	scope, scopeArgs := vendorPredicate(ctx, 2)
	// #nosec G201 -- column list and FTS expressions are constants; the query
	// text is a parameterized placeholder ($1) and the vendor scope binds only
	// $2; limit and the normalization bitmask are sanitized ints.
	query := fmt.Sprintf(
		"SELECT %[1]s, 0.25 * ts_rank_cd(%[2]s, %[4]s, %[5]d) + 0.75 * ts_rank_cd(%[3]s, %[4]s, %[5]d) AS lex_rank, TRUE AS worded "+
			"FROM %[6]s WHERE deleted_at IS NULL AND "+OrdinaryPages+"%[7]s AND %[2]s @@ %[4]s ORDER BY lex_rank DESC LIMIT %[8]d",
		pageColumns, ftsExpr, headlineWords, ftsQueryLexical, lexRankNormalization, pagesTable, scope, q.EffectiveLimit())
	return s.scored(ctx, "lexical", query, append([]any{q.QueryText}, scopeArgs...))
}
