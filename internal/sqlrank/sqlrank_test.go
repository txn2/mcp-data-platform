package sqlrank

import (
	"context"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
)

// The query text and vector are numbered after the candidates' own
// arguments, and the lexical mode binds no vector.
func TestBuildRankedNumbering(t *testing.T) {
	r := Ranking{Candidates: "SELECT id, name, embedding, fts FROM t WHERE owner_id = $1", Args: []any{"u1"}, FTS: "fts", Headline: "headline", QueryText: "q", Embedding: []float32{0.1}, Limit: 5, Offset: 995}
	hybrid, args := BuildRanked(r)
	assert.Contains(t, hybrid, "fts @@ plainto_tsquery('english', $2) AS whole", "a hybrid ranking keeps every-word matches")
	assert.Contains(t, hybrid, "WHERE c.lexical >= 0.25 OR", "and what else the words find (#3188)")
	assert.NotContains(t, hybrid, "r.*", "a candidate's vector and full text are read and not kept")
	assert.Contains(t, hybrid, "embedding <=> $3")
	assert.Equal(t, 1, strings.Count(hybrid, "<=>"), "a candidate's distance is read once")
	assert.Contains(t, hybrid, "0.6 * c.semantic >= 0.46", "one word asks for more than several do (#3717)")
	assert.Contains(t, hybrid, "LIMIT 5 OFFSET 995")
	assert.Len(t, args, 3)

	r.Embedding, r.Offset = nil, 5000
	lexical, args := BuildRanked(r)
	assert.Contains(t, lexical, "ts_rank_cd(c.fts, replace(plainto_tsquery('english', $2)::text, ' & ', ' | ')::tsquery, 33)",
		"a ranking by words alone matches any word (#2838)")
	assert.NotContains(t, lexical, "headline", "a question in plain words ranks by the whole text")
	assert.Contains(t, lexical, "WHERE c.fts @@ replace(")
	assert.NotContains(t, lexical, "asked", "the words are weighed apart only beside a similarity")
	assert.Contains(t, lexical, "LIMIT 5 OFFSET 995", "paging stops at the ranked depth")
	assert.Equal(t, []any{"u1", "q"}, args)
}

func TestRank(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectQuery("WITH c AS MATERIALIZED").
		WillReturnRows(sqlmock.NewRows([]string{"id", "score", "worded", "total"}).AddRow("a", 0.9, true, 4).AddRow("b", 0.5, false, 4))
	got, err := Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got.IDs)
	assert.Equal(t, 4, got.Total)
	assert.InDelta(t, 0.5, got.Scores["b"], 1e-9)
	assert.Equal(t, map[string]bool{"a": false, "b": true}, got.MeaningOnly)

	mock.ExpectQuery("WITH c AS MATERIALIZED").WillReturnError(assert.AnError)
	_, err = Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.Error(t, err)

	mock.ExpectQuery("WITH c AS MATERIALIZED").WillReturnRows(sqlmock.NewRows([]string{"id", "score", "worded", "total"}).AddRow("a", "x", true, 1))
	_, err = Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.Error(t, err, "a row that does not scan fails the ranking")
	require.NoError(t, mock.ExpectationsWereMet())
}

// The two halves of the hybrid score add up to one, so a record that is the
// query's own words and meaning scores 1.
func TestBlend(t *testing.T) {
	assert.Equal(t, "0.6 * (sim) + 0.4 * (lex)", Blend("sim", "lex"))
}

// TestBuildRanked_TypedSearchMatchesWordStarts holds #3251: a search typed in
// the portal binds the words read as prefixes after the query text, keeps
// rows holding every word whole or as a start, and credits a start below a
// whole word.
func TestBuildRanked_TypedSearchMatchesWordStarts(t *testing.T) {
	base := Ranking{Candidates: "SELECT id, name, embedding, fts, headline FROM t WHERE owner_id = $1", Args: []any{"u1"}, FTS: "fts", Headline: "headline", QueryText: `revenue "quart"`, Limit: 5, Prefix: true}

	starts := ftsquery.PrefixQuery("$3")

	lexical, args := BuildRanked(base)
	assert.Equal(t, []any{"u1", `revenue "quart"`, "revenue:* & quart:*"}, args)
	assert.Contains(t, lexical, "WHERE c.fts @@ "+starts, "every word, whole or a start")
	assert.Contains(t, lexical, "THEN 0.5 + ts_rank_cd(c.fts, plainto_tsquery('english', $2), 33) / 2 ELSE ts_rank_cd(c.fts, "+starts+", 33) / 2", "whole words above starts")
	assert.NotContains(t, lexical, `"quart"`, "no caller text in the statement")

	hybrid := base
	hybrid.Embedding = []float32{0.1}
	sql, args := BuildRanked(hybrid)
	assert.Len(t, args, 4)
	assert.Contains(t, sql, "embedding <=> $4")
	assert.Contains(t, sql, "fts @@ "+starts+" AS prefixed, headline @@ "+starts+" AS prefixed_head")
	assert.Contains(t, sql, "CASE WHEN prefixed_head THEN 0.3 WHEN prefixed THEN 0.25 END) AS lexical")
	assert.Contains(t, sql, "WHERE c.prefixed OR 0.")
	assert.Less(t, prefixHeadline, 1.0/headlineWeight, "a start in the title ranks below the whole words in the text")

	none := base
	none.QueryText = `" : * &`
	sql, args = BuildRanked(none)
	assert.Len(t, args, 2, "text with no word binds no prefix query")
	assert.NotContains(t, sql, "string_to_array(")

	agent := base
	agent.Prefix = false
	sql, _ = BuildRanked(agent)
	assert.NotContains(t, sql, "string_to_array(", "an agent's search is unchanged")
}
