package pgmigration

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer runs one statement.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// OwnPath is the search path of the platform's own statements in a migration's
// transaction, where nothing but PostgreSQL's own is found. They name things of
// PostgreSQL's catalog, and PostgreSQL looks for a function or an operator that
// fits its arguments exactly in every schema of the search path before it
// converts them, so with the migration's schema on the path a function of the
// migration's answers for the platform. The migration alone runs with its
// schema's.
const OwnPath = "pg_catalog, pg_temp"

// SetPath sets the search path until the transaction ends, or for the session.
func SetPath(ctx context.Context, q Execer, path string, local bool) error {
	if _, err := q.Exec(ctx, "SELECT pg_catalog.set_config('search_path', $1, $2)", path, local); err != nil {
		return fmt.Errorf("setting the search path: %w", err)
	}
	return nil
}

// PlainStrings has PostgreSQL read a backslash in a text as itself, as the
// reading of a confined migration did, on a server set to read it otherwise.
func PlainStrings(ctx context.Context, q Execer, local bool) error {
	if _, err := q.Exec(ctx, "SELECT pg_catalog.set_config('standard_conforming_strings', 'on', $1)", local); err != nil {
		return fmt.Errorf("setting how texts are read: %w", err)
	}
	return nil
}

// OwnStatement runs one of the platform's statements in a migration's
// transaction, and leaves the schema's path as it was: a trigger that waits
// for the end of the transaction runs with it.
func OwnStatement(ctx context.Context, tx pgx.Tx, schema string, statement func() error) error {
	if err := SetPath(ctx, tx, OwnPath, true); err != nil {
		return err
	}
	if err := statement(); err != nil {
		return err
	}
	return SetPath(ctx, tx, SearchPath(schema), true)
}

// SearchPath is the search path a migration runs under: its schema, then
// pg_temp last (#2719). A function a migration pins with SET search_path FROM
// CURRENT, the form an application's migrations are told to use because they
// may not name their schema, then keeps pg_temp last, and an environment's
// clone rewrites the schema entry.
func SearchPath(schema string) string { return schema + ", pg_temp" }

// Script runs SQL that may hold several statements in tx, over the simple
// protocol. A transaction that runs scripts itself (a test's) is asked to.
func Script(ctx context.Context, tx pgx.Tx, sql string) error {
	if s, ok := tx.(interface {
		Script(ctx context.Context, sql string) error
	}); ok {
		return s.Script(ctx, sql)
	}
	return RunScript(ctx, tx.Conn().PgConn(), sql)
}

// scriptEach is Script with each statement a command of its own.
func scriptEach(ctx context.Context, tx pgx.Tx, sql string) error {
	if s, ok := tx.(interface {
		Each(ctx context.Context, sql string) error
	}); ok {
		return s.Each(ctx, sql)
	}
	return RunEach(ctx, tx.Conn().PgConn(), sql)
}
