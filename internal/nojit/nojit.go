// Package nojit runs reads of the platform's own database without JIT
// compilation.
//
// PostgreSQL compiles a statement whose estimated cost is over jit_above_cost,
// 100,000 as it comes, which a read that adds up a table of a few hundred
// thousand rows passes. Compiling one of the platform's reads takes longer than
// running it: 6.5 of the 7 seconds of a search of the caller's own sessions
// (#3722), and a second and a half of every page of the call catalog (#2231). A
// read that adds up rows of audit_logs or call_records goes through this
// package.
package nojit

import (
	"context"
	"database/sql"
	"fmt"
)

// Off is what a transaction without JIT compilation runs with.
const Off = "SET LOCAL jit = off"

// Read runs fn in a read-only transaction with JIT off. The error of fn is
// returned as it is.
func Read(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	return Under(ctx, db, Off, fn)
}

// Under is Read with the settings given, Off and more SET LOCAL statements after
// it. They are a constant of the caller.
func Under(ctx context.Context, db *sql.DB, settings string, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("opening the read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, settings); err != nil {
		return fmt.Errorf("opening the read: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("closing the read: %w", err)
	}
	return nil
}

// Row runs a query of one row as Read does and scans it into dest.
func Row(ctx context.Context, db *sql.DB, dest []any, query string, args ...any) error {
	return Read(ctx, db, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, query, args...).Scan(dest...); err != nil {
			return fmt.Errorf("reading the row: %w", err)
		}
		return nil
	})
}

// Rows runs one query as Read does and calls each for every row.
func Rows(ctx context.Context, db *sql.DB, each func(*sql.Rows) error, query string, args ...any) error {
	return Read(ctx, db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("asking: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := each(rows); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("reading the rows: %w", err)
		}
		return nil
	})
}
