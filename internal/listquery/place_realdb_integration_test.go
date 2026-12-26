//go:build integration

package listquery

import (
	"database/sql"
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// As the list in memory answers, for a list
// ordered by the person each item belongs to.
func TestSQLPlaceIsInTheWholeList_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO users (email, first_name, last_name, source) VALUES ('zed@example.com', 'Ann', 'Lee', 'test'), ('ann@example.com', 'Zoe', 'Park', 'test')`,
		`INSERT INTO user_aliases (alias, email, added_by) VALUES ('old@example.com', 'ann@example.com', 'test')`,
		`CREATE TABLE owned (id int PRIMARY KEY, owner text, name text)`,
		`INSERT INTO owned VALUES (1, 'ann@example.com', 'x'), (2, 'Zed@example.com', 'x'), (3, 'mia@example.com', 'x'), (4, 'old@example.com', 'y')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	list := SQL{
		From: "owned t", Reach: sq.Expr("TRUE"), Default: "t.id", Tie: "t.id", Interpreted: true,
		Search: func(q string) sq.Sqlizer { return Contains(q, "t.name") },
		Sorts:  map[string]string{"owner": ByName("t.owner")},
	}
	req := Request{Sort: "owner", Page: 7, PerPage: 1}
	place := func(req Request, id string) Place {
		got, err := list.Place(t.Context(), db, req, "t.id", id)
		require.NoError(t, err)
		return got
	}
	// Ann Lee, mia@example.com, Zoe Park, and Zoe Park by her other address.
	assert.Equal(t, Place{Next: "3", Position: 1, Total: 4}, place(req, "2"), "whatever page is shown")
	assert.Equal(t, Place{Previous: "3", Next: "4", Position: 3, Total: 4}, place(req, "1"))
	assert.Equal(t, Place{Total: 4}, place(req, "9"))
	req.Query = "x"
	assert.Equal(t, Place{Previous: "3", Position: 3, Total: 3}, place(req, "1"), "the search leaves the other out")

	var shown []string
	q, err := list.Rows(Request{Sort: "owner", Page: 1, PerPage: 10}, NameOf("t.owner"))
	require.NoError(t, err)
	require.NoError(t, list.Read(t.Context(), db, q, func(rows *sql.Rows) error {
		var name string
		err := rows.Scan(&name)
		shown = append(shown, name)
		return err
	}))
	assert.Equal(t, []string{"Ann Lee", "mia@example.com", "Zoe Park", "Zoe Park"}, shown)

	_, err = list.Place(t.Context(), db, Request{Filters: map[string][]string{"shoe": {"9"}}}, "t.id", "1")
	assert.Error(t, err)
}
