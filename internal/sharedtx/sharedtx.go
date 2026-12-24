// Package sharedtx lets several PostgreSQL stores write in one transaction.
//
// A store built over a DB runs its statements on the database, as it would
// over a *sql.DB. Inside Run, the statements of every such store over the same
// database run in the transaction Run opened, so a change that writes a
// knowledge page, a catalog entry and an insight lands whole or not at all
// (#3573). A store needs nothing else: a transaction it begins there is a
// savepoint of the shared one, so its own refusal undoes its own writes.
package sharedtx

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
)

// ctxKey is the context key the shared transaction travels under.
type ctxKey struct{}

// shared is one open transaction and what waits for its commit.
type shared struct {
	db *sql.DB
	tx *sql.Tx

	mu    sync.Mutex
	done  bool
	after []func()
}

// from is the open transaction ctx carries for db, or nil. One that has ended
// is none: work left for after the commit runs on the database.
func from(ctx context.Context, db *sql.DB) *shared {
	s, _ := ctx.Value(ctxKey{}).(*shared)
	if s == nil || s.db != db {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return nil
	}
	return s
}

// finish marks the transaction ended and returns what waited for it.
func (s *shared) finish() []func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	after := s.after
	s.after = nil
	return after
}

// Run runs fn in one transaction on db, committed when fn returns nil and
// rolled back otherwise. Every store over a DB of db writes in it when it is
// given fn's context. Inside another Run on db, fn's writes are a part of that
// one that can be undone alone.
func Run(ctx context.Context, db *sql.DB, fn func(ctx context.Context) error) error {
	if from(ctx, db) != nil {
		return runPart(ctx, Over(db), fn)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	s := &shared{db: db, tx: tx}
	defer func() {
		s.finish()
		_ = tx.Rollback() // a no-op after the commit
	}()
	if err := fn(context.WithValue(ctx, ctxKey{}, s)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	for _, f := range s.finish() {
		f()
	}
	return nil
}

// runPart runs fn in a savepoint of the transaction ctx carries.
func runPart(ctx context.Context, db DB, fn func(ctx context.Context) error) error {
	part, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(ctx); err != nil {
		if undo := part.Rollback(); undo != nil {
			return fmt.Errorf("undoing the write that failed with %w: %w", err, undo)
		}
		return err
	}
	return part.Commit()
}

// DB is a database a store runs its statements on, or the shared transaction
// the context carries for it.
type DB struct{ db *sql.DB }

// Over returns db as a store of this package's kind uses it.
func Over(db *sql.DB) DB { return DB{db: db} }

// runner is what a *sql.DB and a *sql.Tx both run statements through.
type runner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// on is where a statement under ctx runs.
func (d DB) on(ctx context.Context) runner {
	if s := from(ctx, d.db); s != nil {
		return s.tx
	}
	return d.db
}

// ExecContext runs a statement that returns no rows.
func (d DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	out, err := d.on(ctx).ExecContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("running a statement: %w", err)
	}
	return out, nil
}

// QueryContext runs a statement that returns rows. They are closed before the
// next statement: a transaction has one connection.
func (d DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	out, err := d.on(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("running a statement: %w", err)
	}
	return out, nil
}

// QueryRowContext runs a statement that returns at most one row.
func (d DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return d.on(ctx).QueryRowContext(ctx, query, args...)
}

// Tx is a transaction a store began: its own, or a savepoint of the shared one.
type Tx struct {
	*sql.Tx
	// in is the shared transaction this is a savepoint of, nil for its own.
	in *shared
	// ctx is the one it began under: Commit and Rollback take none.
	ctx context.Context
	// waiting is how much waited for the commit when this began: what its own
	// writes added is dropped with them.
	waiting int
	ended   bool
}

// The savepoint statements. The name is reused at every depth: PostgreSQL
// resolves it to the latest one, which is the one a store began.
const (
	savepoint    = "SAVEPOINT store_write"
	releasePoint = "RELEASE SAVEPOINT store_write"
	rollbackTo   = "ROLLBACK TO SAVEPOINT store_write"
)

// BeginTx begins a store's transaction.
func (d DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	s := from(ctx, d.db)
	if s == nil {
		tx, err := d.db.BeginTx(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("beginning a store's transaction: %w", err)
		}
		return &Tx{Tx: tx, ctx: ctx}, nil
	}
	if _, err := s.tx.ExecContext(ctx, savepoint); err != nil {
		return nil, fmt.Errorf("setting a savepoint: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return &Tx{Tx: s.tx, in: s, ctx: ctx, waiting: len(s.after)}, nil
}

// Commit ends the store's transaction, keeping its writes. A savepoint's are
// permanent once the shared transaction commits.
func (t *Tx) Commit() error {
	if t.in == nil {
		if err := t.Tx.Commit(); err != nil {
			return fmt.Errorf("committing a store's transaction: %w", err)
		}
		return nil
	}
	if t.ended {
		return sql.ErrTxDone
	}
	t.ended = true
	if _, err := t.ExecContext(t.ctx, releasePoint); err != nil {
		return fmt.Errorf("releasing a savepoint: %w", err)
	}
	return nil
}

// Rollback ends the store's transaction, undoing its writes.
func (t *Tx) Rollback() error {
	if t.in == nil {
		if err := t.Tx.Rollback(); err != nil {
			return fmt.Errorf("rolling back a store's transaction: %w", err)
		}
		return nil
	}
	if t.ended {
		return sql.ErrTxDone
	}
	t.ended = true
	t.in.mu.Lock()
	t.in.after = t.in.after[:min(t.waiting, len(t.in.after))]
	t.in.mu.Unlock()
	for _, q := range []string{rollbackTo, releasePoint} {
		if _, err := t.ExecContext(t.ctx, q); err != nil {
			return fmt.Errorf("rolling back to a savepoint: %w", err)
		}
	}
	return nil
}

// AfterCommit runs fn once the writes made on d under ctx are permanent: now,
// or when the shared transaction commits. One that is rolled back never runs
// it. It is for what reads the row as others see it, such as an index job.
func (d DB) AfterCommit(ctx context.Context, fn func()) {
	s := from(ctx, d.db)
	if s == nil {
		fn()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.after = append(s.after, fn)
}
