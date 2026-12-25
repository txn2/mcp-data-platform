//go:build integration

package testdb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ErrStopped is what a statement that Stops fails answers.
var ErrStopped = errors.New("the database stopped")

// Stops fails chosen statements of a real database. A commit is the statement
// "COMMIT" and the start of a transaction "BEGIN".
type Stops struct {
	driver.Connector

	mu                 sync.Mutex
	ran                []string
	stop               func(n int, stmt string) bool
	stopped, committed bool
}

// Stopping opens the database of dsn, as NewWithDSN answers it, once more, for
// what is to be stopped.
func Stopping(t *testing.T, dsn string) (*sql.DB, *Stops) {
	t.Helper()
	conn, err := pq.NewConnector(dsn)
	require.NoError(t, err)
	s := &Stops{Connector: conn}
	db := sql.OpenDB(s)
	t.Cleanup(func() { _ = db.Close() })
	return db, s
}

// EachStatement runs change again and again, on a database that fails at its
// first statement, then at its second and so on, until it is done. Each time
// change has to answer an error, and state has to be as it was. A change that
// goes on after its commit is done with it, and may answer an error then.
func (s *Stops) EachStatement(t *testing.T, state func() string, change func() error) {
	t.Helper()
	defer s.begin(nil)
	for n := 1; ; n++ {
		was := state()
		s.begin(func(at int, _ string) bool { return at == n })
		err := change()
		ran, stopped, committed := s.end()
		if !stopped {
			require.NoError(t, err, "it can be done once the database runs again")
			require.Greater(t, n, 1, "it runs on the database that stops")
			return
		}
		require.Error(t, err, "statement %d: %s", n, ran[len(ran)-1])
		if committed {
			return
		}
		require.Equal(t, was, state(), "statement %d: %s", n, ran[len(ran)-1])
	}
}

// EachRead runs read once, and then once for each statement it ran, with that
// one failing: read has to say so every time.
func (s *Stops) EachRead(t *testing.T, name string, read func() error) {
	t.Helper()
	defer s.begin(nil)
	s.begin(nil)
	require.NoError(t, read(), name)
	all, _, _ := s.end()
	require.NotEmpty(t, all, name)
	slices.Sort(all)
	for _, stmt := range slices.Compact(all) {
		s.begin(func(_ int, now string) bool { return now == stmt })
		assert.ErrorIs(t, read(), ErrStopped, "%s: %s", name, stmt)
	}
}

func (s *Stops) begin(stop func(n int, stmt string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran, s.stop, s.stopped, s.committed = nil, stop, false, false
}

func (s *Stops) end() (ran []string, stopped, committed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ran), s.stopped, s.committed
}

func (s *Stops) run(stmt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = append(s.ran, stmt)
	if s.stop != nil && s.stop(len(s.ran), stmt) {
		s.stopped = true
		return ErrStopped
	}
	s.committed = s.committed || stmt == "COMMIT"
	return nil
}

// Connect is driver.Connector's.
func (s *Stops) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := s.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return stopsConn{c, s}, nil
}

type stopsConn struct {
	driver.Conn
	on *Stops
}

func (c stopsConn) QueryContext(ctx context.Context, stmt string, args []driver.NamedValue) (driver.Rows, error) {
	if err := c.on.run(stmt); err != nil {
		return nil, err
	}
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, stmt, args)
}

func (c stopsConn) ExecContext(ctx context.Context, stmt string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.on.run(stmt); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, stmt, args)
}

func (c stopsConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := c.on.run("BEGIN"); err != nil {
		return nil, err
	}
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	return stopsTx{tx, c.on}, err
}

type stopsTx struct {
	driver.Tx
	on *Stops
}

func (t stopsTx) Commit() error {
	if err := t.on.run("COMMIT"); err != nil {
		return errors.Join(err, t.Rollback())
	}
	return t.Tx.Commit()
}
