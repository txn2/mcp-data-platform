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
// it returned. Rows come back as (id, score, total).
//
// A ranking without an embedding keeps the rows holding any of the words, best
// covered first (#2838).
func BuildRanked(r Ranking) (query string, args []any) {
	limit, offset := portaldomain.RankedPage(r.Limit, r.Offset)
	text := fmt.Sprintf("$%d", len(r.Args)+1)
	args = append(append([]any{}, r.Args...), r.QueryText)

	prefer, preferred := "", ""
	if r.Prefer != "" {
		prefer, preferred = "c."+r.Prefer+" DESC, ", ", "+r.Prefer
	}
	candidates, with, from := r.Candidates, "", "c"
	var score, keep string
	if len(r.Embedding) > 0 {
		args = append(args, pgvector.NewVector(r.Embedding))
		words := Words{Param: text, FTS: r.FTS, Headline: r.Headline}
		// Every candidate is read once and what is kept of it is small: its
		// distance and whether its text holds every word, in place of the
		// columns they come from, and its headline only where that holds a word.
		candidates = fmt.Sprintf("SELECT id, name%[1]s, CASE WHEN embedding IS NULL THEN 0.5 ELSE (2 - (embedding <=> $%[2]d)) / 2 END AS semantic, "+
			"%[3]s AS whole, CASE WHEN %[4]s THEN %[5]s END AS %[5]s FROM (%[6]s) r",
			preferred, len(args), words.Whole(), words.About(), r.Headline, r.Candidates)
		with = ", " + words.Asked("c WHERE "+r.Headline+" IS NOT NULL")
		from = fmt.Sprintf("(SELECT id, name%s, semantic, GREATEST(CASE WHEN %s IS NOT NULL THEN %s END, CASE WHEN whole THEN %s ELSE 0 END) AS lexical FROM c OFFSET 0) c",
			preferred, r.Headline, words.Part(), words.InText())
		counts := words.Counts("c.lexical")
		score = Blend("c.semantic", "CASE WHEN "+counts+" THEN c.lexical ELSE 0 END")
		keep = fmt.Sprintf("%s OR %g * c.semantic >= %g", counts, opranking.SemanticWeight, opranking.ScoreFloor)
	} else {
		tsq := ftsquery.AnyWord(text)
		score = fmt.Sprintf("ts_rank_cd(c.%s, %s, %d)", r.FTS, tsq, lexRankNormalization)
		keep = fmt.Sprintf("c.%s @@ %s", r.FTS, tsq)
	}
	// #nosec G201 -- the candidate statement is builder-rendered with bound
	// placeholders, FTS, Headline and Prefer are column names the store chooses,
	// the weights and floors are constants, and limit and offset are clamped
	// ints. No caller text reaches the statement.
	query = fmt.Sprintf(
		"WITH c AS MATERIALIZED (%s)%s "+
			"SELECT c.id, %s AS score, COUNT(*) OVER () AS total FROM %s WHERE %s "+
			"ORDER BY score DESC, %sc.name, c.id LIMIT %d OFFSET %d",
		candidates, with, score, from, keep, prefer, limit, offset)
	return query, args
}

// Ranked is one ranked page: ids in rank order, each one's score, and how
// many results there are in all.
type Ranked struct {
	IDs    []string
	Scores map[string]float64
	Total  int
}

// Rank runs a ranked statement.
func Rank(ctx context.Context, db *sql.DB, r Ranking) (Ranked, error) {
	query, args := BuildRanked(r)
	out := Ranked{Scores: map[string]float64{}}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("ranking: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query
	for rows.Next() {
		var (
			id    string
			score float64
		)
		if err := rows.Scan(&id, &score, &out.Total); err != nil {
			return out, fmt.Errorf("scanning ranked row: %w", err)
		}
		out.IDs = append(out.IDs, id)
		out.Scores[id] = score
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("iterating ranked rows: %w", err)
	}
	return out, nil
}
