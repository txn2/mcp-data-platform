// Package eachrow runs a statement and gives each of its rows to a function,
// for the lists of the automations. The numbers of their runs and requests add
// up large tables, so every statement runs without JIT.
package eachrow

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/nojit"
)

// Query is a statement with its values, and What it reads, for an error.
type Query struct {
	What, SQL string
	Args      []any
}

// Do gives fn each row of q, and says what was read when that fails.
func Do(ctx context.Context, db *sql.DB, q Query, fn func(*sql.Rows) error) error {
	if err := nojit.Rows(ctx, db, fn, q.SQL, q.Args...); err != nil {
		return fmt.Errorf("reading %s: %w", q.What, err)
	}
	return nil
}
