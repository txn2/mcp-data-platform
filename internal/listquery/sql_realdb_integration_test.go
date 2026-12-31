//go:build integration

package listquery

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func sqlList(owner string) SQL {
	reach := sq.Sqlizer(sq.Expr("TRUE"))
	if owner != "" {
		reach = sq.Eq{"t.owner": owner}
	}
	return SQL{
		From: "listed t", Reach: reach,
		Search: func(q string) sq.Sqlizer { return Contains(q, "t.name", "t.note") },
		Filters: map[string]Filter{
			"owner": {Column: "t.owner"},
			"tag":   {Column: "t.tags", Array: true},
			"size": {Fixed: []string{"large", "small"}, Match: func(values []string) (sq.Sqlizer, error) {
				or := sq.Or{}
				for _, v := range values {
					switch v {
					case "large":
						or = append(or, sq.Gt{"t.size": 4})
					case "small":
						or = append(or, sq.LtOrEq{"t.size": 4})
					default:
						return nil, &RefusedError{Msg: "size is large or small"}
					}
				}
				return or, nil
			}},
		},
		Sorts: map[string]string{"size": "t.size"}, Default: "t.name", Tie: "t.id",
	}
}

func read(t *testing.T, db *sql.DB, l SQL, req Request) ([]string, Counts) {
	t.Helper()
	q, err := l.Rows(req, "t.name")
	require.NoError(t, err)
	rows, err := q.RunWith(db).QueryContext(context.Background())
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	got := []string{}
	for rows.Next() {
		var n string
		require.NoError(t, rows.Scan(&n))
		got = append(got, n)
	}
	require.NoError(t, rows.Err())
	counts, err := l.Count(context.Background(), db, req)
	require.NoError(t, err)
	return got, counts
}

func TestSQLAnswersAsMemoryDoes_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE listed (id serial PRIMARY KEY, name text, note text, owner text, tags text[] NOT NULL DEFAULT '{}', size int);
		INSERT INTO listed (name, note, owner, tags, size) VALUES
		('Weekly sales', 'finance', 'dana', '{finance,weekly}', 3), ('Returns by region', NULL, 'sam', '{finance,finance}', 9),
		('Store list', NULL, 'dana', '{}', 1), ('100% cotton', NULL, NULL, '{stock}', 5)`)
	require.NoError(t, err)

	got, counts := read(t, db, sqlList(""), Request{Filters: map[string][]string{"tag": {"finance"}}, Page: 1, PerPage: 50})
	assert.Equal(t, []string{"Returns by region", "Weekly sales"}, got)
	assert.Equal(t, 2, counts.Total)
	assert.Equal(t, 4, counts.All)
	assert.Equal(t, []Value{{Value: "finance", Count: 2}, {Value: "stock", Count: 1}, {Value: "weekly", Count: 1}}, counts.Filters["tag"])
	assert.Equal(t, []Value{{Value: "large", Count: 1}, {Value: "small", Count: 1}}, counts.Filters["size"])

	got, _ = read(t, db, sqlList(""), Request{Query: "FINANCE sales", Page: 1, PerPage: 50})
	assert.Equal(t, []string{"Weekly sales"}, got)
	got, _ = read(t, db, sqlList(""), Request{Query: "%", Page: 1, PerPage: 50})
	assert.Equal(t, []string{"100% cotton"}, got, "a percent sign is a letter")
	got, counts = read(t, db, sqlList(""), Request{Filters: map[string][]string{"owner": {""}}, Page: 1, PerPage: 50})
	assert.Equal(t, []string{"100% cotton"}, got, "the empty value is what is not filled in")
	assert.Contains(t, counts.Filters["owner"], Value{Value: "", Count: 1})
	got, _ = read(t, db, sqlList(""), Request{Sort: "size", Desc: true, Page: 2, PerPage: 3})
	assert.Equal(t, []string{"Store list"}, got)
}

// A list in the database finds an owner and orders the matches as one in memory
// does (#3734), with the owner's name in a column of its own and read from the
// directory of people.
func TestSQLFindsOwnersAndRanksAsMemoryDoes_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `CREATE TABLE listed (name text, note text, owner text, person text);
		INSERT INTO users (email, first_name, last_name, source) VALUES ('priya@example.com', 'Priya', 'Patel', 'admin'), ('lee@example.com', 'Lee', 'Chen', 'admin')`)
	require.NoError(t, err)
	for _, s := range sites {
		_, err := db.ExecContext(ctx, `INSERT INTO listed VALUES ($1, $2, $3, NULLIF($4, ''))`, s.name, s.note, s.owner, s.person)
		require.NoError(t, err)
	}
	for from, name := range map[string]string{"a column": "t.person", "the directory": "", "the address without one": "COALESCE(t.person, t.owner)"} {
		list := SQL{
			From: "listed t", Reach: sq.Expr("TRUE"), Named: []string{"t.name"},
			Search: func(q string) sq.Sqlizer {
				return Owned(q, []Owner{{Address: "t.owner", Name: name}}, "t.name", "t.note")
			},
			Sorts:   map[string]string{"owner": "t.owner"},
			Default: "t.name COLLATE \"C\"",
		}
		for typed, want := range ownerSearches {
			got, counts := read(t, db, list, Request{Query: typed, Page: 1, PerPage: 50})
			assert.Equal(t, want, got, "%q, with the name from %s", typed, from)
			assert.Equal(t, len(want), counts.Total, "%q, with the name from %s", typed, from)
		}
		got, _ := read(t, db, list, Request{Query: "example", Sort: "owner", Page: 1, PerPage: 50})
		assert.Equal(t, []string{"Zephyr examples", "Example", "Harbor", "The example shop"}, got, "a chosen order stands")

		// Another order that has something to say about some words only stands
		// after the name's.
		list.Best = func(text string) sq.Sqlizer {
			if text != "example" {
				return nil
			}
			return sq.Expr("t.note = ''")
		}
		got, _ = read(t, db, list, Request{Query: "example", Page: 1, PerPage: 50})
		assert.Equal(t, []string{"Example", "The example shop", "Zephyr examples", "Harbor"}, got)
		got, _ = read(t, db, list, Request{Query: "priya", Page: 1, PerPage: 50})
		assert.Equal(t, []string{"Example", "Harbor"}, got)

		list.Group = "t.owner"
		got, _ = read(t, db, list, Request{Query: "example", Page: 1, PerPage: 50})
		assert.Equal(t, groupedExamples, got, "the best match is first within its group")
	}
}

// Every number is taken from what the caller may see.
func TestSQLCountsOnlyWhatTheCallerSees_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE listed (id serial PRIMARY KEY, name text, note text, owner text, tags text[] NOT NULL DEFAULT '{}', size int);
		INSERT INTO listed (name, owner, tags, size) VALUES ('Mine', 'dana', '{open}', 3), ('Hidden', 'sam', '{secret}', 9)`)
	require.NoError(t, err)
	got, counts := read(t, db, sqlList("dana"), Request{Filters: map[string][]string{"owner": {"sam"}}, Page: 1, PerPage: 50})
	assert.Empty(t, got)
	assert.Zero(t, counts.Total)
	assert.Equal(t, 1, counts.All)
	assert.Equal(t, []Value{{Value: "dana", Count: 1}, {Value: "sam", Count: 0}}, counts.Filters["owner"])
	assert.NotContains(t, counts.Filters["tag"], Value{Value: "secret", Count: 1})

	_, err = sqlList("").Count(context.Background(), db, Request{Filters: map[string][]string{"size": {"huge"}}})
	var refusal *RefusedError
	assert.True(t, errors.As(err, &refusal))
}

func TestAFilterByTime_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE timed (name text, at timestamptz);
		INSERT INTO timed VALUES ('late on the first in New York', '2026-12-02 03:00+00'), ('now', NOW()), ('never', NULL)`)
	require.NoError(t, err)
	list := SQL{From: "timed t", Reach: sq.Expr("TRUE"), Filters: map[string]Filter{"when": {Time: "t.at"}}, Default: "name"}
	assert.Equal(t, []string{"when"}, list.Fields().Times)
	york, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	req := Request{Filters: map[string][]string{"when": {"2026-12-01..2026-12-01"}}, Page: 1, PerPage: 50, Zone: york}
	got, counts := read(t, db, list, req)
	assert.Equal(t, []string{"late on the first in New York"}, got)
	assert.Contains(t, counts.Filters["when"], Value{Value: LastHour, Count: 1})
	req.Zone = time.UTC
	got, _ = read(t, db, list, req)
	assert.Empty(t, got)
	req.Filters["when"] = []string{"2026-12-02T03:00:00Z..2026-12-02T04:00:00Z"}
	got, counts = read(t, db, list, req)
	assert.Equal(t, []string{"late on the first in New York"}, got)
	assert.Equal(t, 1, counts.Total)
	req.Filters["when"] = []string{"2026-12-02T02:00:00Z..2026-12-02T03:00:00Z"}
	got, _ = read(t, db, list, req)
	assert.Empty(t, got, "the end is not included")
}

func TestSQLStopsCountingAtItsBound_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE listed (id serial PRIMARY KEY, name text, note text, owner text, tags text[] NOT NULL DEFAULT '{}', size int);
		INSERT INTO listed (name, owner, tags, size) VALUES ('a', 'dana', '{x}', 9), ('b', 'sam', '{x,y}', 1), ('c', 'dana', '{y}', 9)`)
	require.NoError(t, err)
	l := sqlList("")
	l.Bound = 2
	l.Filters["owner"] = Filter{Column: "t.owner", Pick: func(values []string) sq.Sqlizer { return sq.Eq{"t.owner": values} }}
	got, counts := read(t, db, l, Request{Page: 1, PerPage: 50})
	assert.Len(t, got, 3, "the rows go on")
	assert.Equal(t, 2, counts.Total)
	assert.True(t, counts.Capped)
	assert.Equal(t, []Value{{Value: "dana", Count: 1}, {Value: "sam", Count: 1}}, counts.Filters["owner"])
	assert.Equal(t, []Value{{Value: "x", Count: 2}}, counts.Filters["tag"][:1])
	assert.Equal(t, []Value{{Value: "large", Count: 1}, {Value: "small", Count: 1}}, counts.Filters["size"])

	got, counts = read(t, db, l, Request{Filters: map[string][]string{"owner": {"dana"}}, Page: 1, PerPage: 50})
	assert.Equal(t, []string{"a", "c"}, got)
	assert.Equal(t, 2, counts.Total)
	assert.False(t, counts.Capped)
}

// A value that is worked out from a column, and one that is counted by itself,
// have the numbers any other filter has, and choosing them narrows the list.
func TestSQLWorksOutTheValuesOfAFilter_RealDB(t *testing.T) {
	db := testdb.New(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE listed (id serial PRIMARY KEY, name text, note text, owner text, tags text[] NOT NULL DEFAULT '{}', size int);
		INSERT INTO listed (name, owner, tags, size) VALUES ('a', 'dana@shop', '{x}', 9), ('b', 'sam@shop', '{x,y}', 1), ('c', 'dana@till', '{y}', 9), ('d', NULL, '{}', 1)`)
	require.NoError(t, err)
	l := sqlList("")
	l.Filters["who"] = Filter{Column: "t.owner", Of: func(column string) string { return "split_part(" + column + ", '@', 1)" }}
	tags := l.Filters["tag"]
	tags.Apart = true
	l.Filters["tag"] = tags
	for name, req := range map[string]Request{"all": {}, "found": {Query: "a"}} {
		req.Page, req.PerPage = 1, 50
		_, counts := read(t, db, l, req)
		if name == "all" {
			assert.Equal(t, []Value{{Value: "dana", Count: 2}, {Value: "", Count: 1}, {Value: "sam", Count: 1}}, counts.Filters["who"])
			assert.Equal(t, []Value{{Value: "x", Count: 2}, {Value: "y", Count: 2}}, counts.Filters["tag"])
			assert.Equal(t, 4, counts.Total)
			continue
		}
		assert.Equal(t, []Value{{Value: "dana", Count: 1}}, counts.Filters["who"])
		assert.Equal(t, []Value{{Value: "x", Count: 1}}, counts.Filters["tag"])
	}
	got, counts := read(t, db, l, Request{Filters: map[string][]string{"who": {"dana"}, "tag": {"y"}}, Page: 1, PerPage: 50})
	assert.Equal(t, []string{"c"}, got)
	assert.Equal(t, []Value{{Value: "dana", Count: 1}, {Value: "sam", Count: 1}}, counts.Filters["who"], "without its own choice")
	assert.Equal(t, []Value{{Value: "x", Count: 1}, {Value: "y", Count: 1}}, counts.Filters["tag"])
	assert.Equal(t, []Value{{Value: "large", Count: 1}, {Value: "small", Count: 0}}, counts.Filters["size"], "in their own order")
}
