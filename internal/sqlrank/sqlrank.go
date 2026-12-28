// Package sqlrank ranks a candidate set of rows in one PostgreSQL statement
// (#2500): every row whose words answer the query, and every row whose blended
// semantic score reaches opranking.ScoreFloor, paged with a count of all
// results. How a record is credited for the words it holds (#3188) is Words,
// which the knowledge pages' search ranks with too.
//
// The candidates are a statement the caller builds, which is how a caller's
// own filter (an owner, a producer, a person's reach) decides what can be
// ranked: a row is ranked exactly when that statement would return it. They
// are materialized and scored by exact distance, because an HNSW scan filters
// after its nearest-neighbor step and a narrow candidate set would keep few or
// none of the rows it returned.
package sqlrank

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pgvector/pgvector-go"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/opranking"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Ranking is what a ranked statement scores a candidate set by.
type Ranking struct {
	// Candidates is a statement selecting id, name, embedding and the stored
	// full-text columns named FTS (all of a record's text) and Headline (what
	// it says it is about), and its arguments ($-numbered).
	Candidates string
	Args       []any
	FTS        string
	Headline   string
	QueryText  string
	Embedding  []float32 // nil ranks lexically
	Limit      int
	Offset     int
	// Prefer names a boolean candidate column ordered after the score, true
	// first, so it breaks ties between equally relevant rows (#2503). Empty
	// orders by name and id alone.
	Prefer string
	// Prefix is a search a person types in the portal (#3251): every word is
	// matched as a whole word or the start of one, so the results stay while
	// the last word is being typed. An agent's search, a sentence, leaves it
	// false.
	Prefix bool
}

// lexRankNormalization divides the lexical rank by 1 + log(document length)
// and maps it into (0,1), so a short dense match outranks a long single
// mention (#587).
const lexRankNormalization = 1 | 32

// BuildRanked renders a ranked statement over the candidates. A candidate is a
// result when the query's words find it (Words), and so is one whose blended
// semantic score reaches opranking.ScoreFloor: where the embedding model stops
// telling related text from unrelated. The candidates are materialized and
// scored by exact distance, because an HNSW scan filters after its
// nearest-neighbor step and a narrow reach would keep few or none of the rows
// it returned. Rows come back as (id, score, worded, total), worded being
// whether the row's words count (Words.Counts). A candidate without an
// embedding is ranked by ftsquery.Waiting when its name holds every word, and by
// its words alone otherwise.
//
// A ranking without an embedding keeps the rows holding any of the words, best
// covered first (#2838). A Prefix ranking (#3251) keeps the rows holding every
// word as a whole word or the start of one, and ranks a row holding the whole
// words above one that only starts with them.
func BuildRanked(r Ranking) (query string, args []any) {
	limit, offset := portaldomain.RankedPage(r.Limit, r.Offset)
	text := fmt.Sprintf("$%d", len(r.Args)+1)
	args = append(append([]any{}, r.Args...), r.QueryText)
	prefix := ""
	if words := ftsquery.Prefixes(r.QueryText); r.Prefix && words != "" {
		args = append(args, words)
		prefix = ftsquery.PrefixQuery(fmt.Sprintf("$%d", len(args)))
	}

	prefer, preferred := "", ""
	if r.Prefer != "" {
		prefer, preferred = "c."+r.Prefer+" DESC, ", ", "+r.Prefer
	}
	var p parts
	if len(r.Embedding) > 0 {
		args = append(args, pgvector.NewVector(r.Embedding))
		p = hybridParts(r, text, prefix, preferred, len(args))
	} else {
		p = lexicalParts(r, text, prefix)
	}
	// #nosec G201 -- the candidate statement is builder-rendered with bound
	// placeholders, FTS, Headline and Prefer are column names the store chooses,
	// the weights and floors are constants, and limit and offset are clamped
	// ints. No caller text reaches the statement.
	query = fmt.Sprintf(
		"WITH c AS MATERIALIZED (%s)%s "+
			"SELECT c.id, %s AS score, %s AS worded, COUNT(*) OVER () AS total FROM %s WHERE %s "+
			"ORDER BY score DESC, %sc.name, c.id LIMIT %d OFFSET %d",
		p.candidates, p.with, p.score, p.worded, p.from, p.keep, prefer, limit, offset)
	return query, args
}

// parts are the pieces of a ranked statement one mode renders.
type parts struct {
	candidates, with, from, score, worded, keep string
}

const (
	// prefixHeadline and prefixText are what a Prefix ranking credits a row
	// whose headline, or only whose text, holds every word as the start of a
	// word (#3251): below a headline (1) or a text (a third) holding the
	// whole words, so the results a whole-word search finds keep their order
	// above the ones a prefix adds, and at least namedFloor, so they count.
	prefixHeadline = 0.3
	prefixText     = namedFloor
)

// hybridParts ranks by similarity blended with the words a row holds; vec is
// the embedding's placeholder number and prefix the Prefix query, or "".
func hybridParts(r Ranking, text, prefix, preferred string, vec int) parts {
	words := Words{Param: text, FTS: r.FTS, Headline: r.Headline}
	waiting := ftsquery.Waiting{Param: text, Name: "name"}
	prefixed, prefixedCols, prefixedOf := "", "", ""
	if prefix != "" {
		prefixedCols = fmt.Sprintf(", %s @@ %s AS prefixed, %s @@ %s AS prefixed_head", r.FTS, prefix, r.Headline, prefix)
		prefixedOf = fmt.Sprintf(", CASE WHEN prefixed_head THEN %g WHEN prefixed THEN %g END", prefixHeadline, prefixText)
		prefixed = ", prefixed"
	}
	// Every candidate is read once and what is kept of it is small: its
	// distance and whether its text holds every word, in place of the
	// columns they come from, and its headline only where that holds a word.
	p := parts{
		candidates: fmt.Sprintf("SELECT id, name%[1]s, CASE WHEN embedding IS NOT NULL THEN (2 - (embedding <=> $%[2]d)) / 2 WHEN %[8]s AND %[9]s THEN %[10]s ELSE 0.5 END AS semantic, "+
			"%[3]s AS whole%[7]s, CASE WHEN %[4]s THEN %[5]s END AS %[5]s FROM (%[6]s) r",
			preferred, vec, words.Whole(), words.About(), r.Headline, r.Candidates, prefixedCols,
			r.Headline+" @@ "+ftsquery.AllWords(text), waiting.Named(), waiting.Similarity()),
		with: ", " + words.Asked("c WHERE "+r.Headline+" IS NOT NULL"),
		from: fmt.Sprintf("(SELECT id, name%s%s, semantic, GREATEST(CASE WHEN %s IS NOT NULL THEN %s END, CASE WHEN whole THEN %s ELSE 0 END%s) AS lexical FROM c OFFSET 0) c",
			preferred, prefixed, r.Headline, words.Part(), words.InText(), prefixedOf),
	}
	counts := words.Counts("c.lexical")
	if prefix != "" {
		// Typed in the portal, every word narrows: a row holding only some
		// of them is listed for its meaning alone.
		counts = "c.prefixed"
	}
	p.worded = counts
	p.score = Blend("c.semantic", "CASE WHEN "+counts+" THEN c.lexical ELSE 0 END")
	p.keep = fmt.Sprintf("%s OR %g * c.semantic >= %g", counts, opranking.SemanticWeight, opranking.ScoreFloor)
	return p
}

// lexicalParts ranks by words alone: any word, best covered first, or for a
// Prefix ranking every word, whole words above prefixes.
func lexicalParts(r Ranking, text, prefix string) parts {
	p := parts{candidates: r.Candidates, from: "c", worded: "TRUE"}
	if prefix == "" {
		tsq := ftsquery.AnyWord(text)
		p.score = fmt.Sprintf("ts_rank_cd(c.%s, %s, %d)", r.FTS, tsq, lexRankNormalization)
		p.keep = fmt.Sprintf("c.%s @@ %s", r.FTS, tsq)
		return p
	}
	whole := ftsquery.AllWords(text)
	// Both ranks are in (0,1), so a row holding the whole words scores in
	// [0.5,1) and one holding only their starts in (0,0.5).
	p.score = fmt.Sprintf("CASE WHEN c.%[1]s @@ %[2]s THEN 0.5 + ts_rank_cd(c.%[1]s, %[2]s, %[4]d) / 2 ELSE ts_rank_cd(c.%[1]s, %[3]s, %[4]d) / 2 END",
		r.FTS, whole, prefix, lexRankNormalization)
	p.keep = fmt.Sprintf("c.%s @@ %s", r.FTS, prefix)
	return p
}

// Ranked is one ranked page: ids in rank order, each one's score, which were
// found by their meaning alone, their text without the query's words, and how
// many results there are in all.
type Ranked struct {
	IDs         []string
	Scores      map[string]float64
	MeaningOnly map[string]bool
	Total       int
}

// Rank runs a ranked statement.
func Rank(ctx context.Context, db *sql.DB, r Ranking) (Ranked, error) {
	query, args := BuildRanked(r)
	out := Ranked{Scores: map[string]float64{}, MeaningOnly: map[string]bool{}}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("ranking: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query
	for rows.Next() {
		var (
			id     string
			score  float64
			worded bool
		)
		if err := rows.Scan(&id, &score, &worded, &out.Total); err != nil {
			return out, fmt.Errorf("scanning ranked row: %w", err)
		}
		out.IDs = append(out.IDs, id)
		out.Scores[id], out.MeaningOnly[id] = score, !worded
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("iterating ranked rows: %w", err)
	}
	return out, nil
}
