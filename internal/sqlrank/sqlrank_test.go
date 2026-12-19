package sqlrank

import (
	"context"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	assert.Contains(t, hybrid, ">= 0.45")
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
		WillReturnRows(sqlmock.NewRows([]string{"id", "score", "total"}).AddRow("a", 0.9, 4).AddRow("b", 0.5, 4))
	got, err := Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got.IDs)
	assert.Equal(t, 4, got.Total)
	assert.InDelta(t, 0.5, got.Scores["b"], 1e-9)

	mock.ExpectQuery("WITH c AS MATERIALIZED").WillReturnError(assert.AnError)
	_, err = Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.Error(t, err)

	mock.ExpectQuery("WITH c AS MATERIALIZED").WillReturnRows(sqlmock.NewRows([]string{"id", "score", "total"}).AddRow("a", "x", 1))
	_, err = Rank(context.Background(), db, Ranking{Candidates: "SELECT 1", FTS: "fts", QueryText: "q"})
	require.Error(t, err, "a row that does not scan fails the ranking")
	require.NoError(t, mock.ExpectationsWereMet())
}

// By words alone a page's headline weighs three times its text, over the sum
// of the two weights (#2954).
func TestByWords(t *testing.T) {
	assert.Equal(t, "(ts_rank_cd(p.fts, q, 33) + 3 * ts_rank_cd('{0.1, 0.2, 1, 1}', p.headline, q, 33)) / 4", ByWords("p.fts", "p.headline", "q"))
}
