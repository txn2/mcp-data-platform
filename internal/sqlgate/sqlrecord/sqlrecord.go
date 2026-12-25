//go:build integration

// Package sqlrecord records the statements that code runs, for a package whose
// SQL is put together where it is run (#1512). The code runs as it ships, on a
// database that keeps the text of each statement and answers no rows.
package sqlrecord

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Into adds the statements run runs to out, as name1, name2 and so on. A run
// that fails for another reason than the missing rows, or that runs nothing,
// is added as its error, which the gate refuses.
func Into(out map[string]string, name string, run func(ctx context.Context, db *sql.DB) error) {
	rec := &recorder{}
	db := sql.OpenDB(rec)
	defer func() { _ = db.Close() }()
	err := run(context.Background(), db)
	for i, stmt := range rec.ran {
		out[fmt.Sprintf("%s%d", name, i+1)] = stmt
	}
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		out[name] = "cannot be built: " + err.Error()
	case len(rec.ran) == 0:
		out[name] = "ran no statement"
	}
}

// recorder is the driver, and its only connection.
type recorder struct {
	mu  sync.Mutex
	ran []string
}

func (r *recorder) keep(stmt string) {
	if strings.HasPrefix(stmt, "SET ") {
		return // a setting of the transaction, which PostgreSQL does not prepare
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ran = append(r.ran, stmt)
}

func (r *recorder) Connect(context.Context) (driver.Conn, error) { return conn{r}, nil }
func (r *recorder) Driver() driver.Driver                        { return drv{r} }

type drv struct{ rec *recorder }

func (d drv) Open(string) (driver.Conn, error) { return conn(d), nil }

type conn struct{ rec *recorder }

func (conn) Close() error                { return nil }
func (c conn) Begin() (driver.Tx, error) { return c, nil }

// BeginTx takes the options of every transaction: a list is read in a
// read-only one.
func (c conn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) { return c, nil }

func (conn) Commit() error   { return nil }
func (conn) Rollback() error { return nil }

// CheckNamedValue takes every argument: only the text is kept.
func (conn) CheckNamedValue(*driver.NamedValue) error { return nil }

func (c conn) Prepare(query string) (driver.Stmt, error) { return stmt{c, query}, nil }

func (c conn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.rec.keep(query)
	return none{}, nil
}

func (c conn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.rec.keep(query)
	return driver.RowsAffected(0), nil
}

type stmt struct {
	conn  conn
	query string
}

func (stmt) Close() error  { return nil }
func (stmt) NumInput() int { return -1 }

func (s stmt) Exec([]driver.Value) (driver.Result, error) {
	s.conn.rec.keep(s.query)
	return driver.RowsAffected(0), nil
}

func (s stmt) Query([]driver.Value) (driver.Rows, error) {
	s.conn.rec.keep(s.query)
	return none{}, nil
}

type none struct{}

func (none) Columns() []string         { return nil }
func (none) Close() error              { return nil }
func (none) Next([]driver.Value) error { return io.EOF }
