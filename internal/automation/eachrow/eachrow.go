// Package eachrow runs a statement and gives each of its rows to a function,
// for the lists of the automations, which read many small ones.
package eachrow

import (
	"context"
	"database/sql"
	"fmt"
)

// Query is a statement with its values, and What it reads, for an error.
type Query struct {
	What, SQL string
	Args      []any
}

// Do gives fn each row of q, and says what was read when that fails.
func Do(ctx context.Context, db *sql.DB, q Query, fn func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, q.SQL, q.Args...)
	if err != nil {
		return fmt.Errorf("reading %s: %w", q.What, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return fmt.Errorf("reading %s: %w", q.What, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading %s: %w", q.What, err)
	}
	return nil
}
