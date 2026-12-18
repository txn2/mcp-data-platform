package scriptsession

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// fakeAppDB is a runner serving one connection, "shop".
type fakeAppDB struct {
	// ids are the identities each call carried (#2403).
	ids       []postgres.Identity
	got       []postgres.Statement
	execs     int
	result    *postgres.Result
	err       error
	batches   [][]postgres.Statement
	batchConn string
	begun     []postgres.TxOptions
	beginErr  error
	txs       []*fakeTx
	// cursors are the cursors opened, and copied the copy_in calls.
	cursors []*fakeCursor
	copied  []postgres.CopyIn
	// streamed is what a copy_in from a resource read from its source.
	streamed []byte
	// maintained are the maintenance statements run, applyPersonas the
	// connection's schema_apply_personas, maintainErr what a maintenance
	// statement fails with.
	maintained    []string
	applyPersonas []string
	maintainErr   error
	// tables are the tables each schema holds, looked what was looked up.
	tables map[string][]string
	looked []string
}

func (f *fakeAppDB) MaintainableTables(_ context.Context, _, schema, table string) ([]string, error) {
	f.looked = append(f.looked, schema+"/"+table)
	out := []string{}
	for _, t := range f.tables[schema] {
		if table == "" || t == table {
			out = append(out, t)
		}
	}
	return out, f.maintainErr
}

func (f *fakeAppDB) RunMaintenance(_ context.Context, _, stmt string, _, _ time.Duration) error {
	f.maintained = append(f.maintained, stmt)
	return f.maintainErr
}

func (f *fakeAppDB) ApplyPersonas(string) []string { return f.applyPersonas }

// fakeCursor serves pages of one row each until it has served rows.
type fakeCursor struct {
	rows   int
	served int
	closed bool
	err    error
}

func (k *fakeCursor) Next(context.Context) (*postgres.Result, bool, error) {
	if k.err != nil {
		return nil, true, k.err
	}
	k.served++
	return &postgres.Result{Connection: "shop", Columns: []postgres.Column{{Name: "n", Type: "integer"}}, Rows: [][]any{{int64(k.served)}}},
		k.served >= k.rows, nil
}

func (k *fakeCursor) Close() { k.closed = true }

func (f *fakeAppDB) OpenCursor(ctx context.Context, s postgres.Statement, _ int) (AppDBCursor, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.got = append(f.got, s)
	if f.err != nil {
		return nil, f.err
	}
	k := &fakeCursor{rows: 2}
	f.cursors = append(f.cursors, k)
	return k, nil
}

func (f *fakeAppDB) CopyIn(ctx context.Context, in postgres.CopyIn) (int64, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.copied = append(f.copied, in)
	if in.Source != nil {
		f.streamed, _ = io.ReadAll(in.Source)
	}
	return int64(len(in.Rows)), f.err
}

func (f *fakeAppDB) CopyOut(_ context.Context, s postgres.Statement, _ string, w io.Writer, _ int64) (*postgres.CopyOutResult, error) {
	f.got = append(f.got, s)
	if f.err != nil {
		return nil, f.err
	}
	n, _ := io.WriteString(w, "n\n1\n2\n")
	return &postgres.CopyOutResult{Rows: 2, Bytes: int64(n)}, nil
}

func (*fakeAppDB) ServesConnection(_ context.Context, name string) bool { return name == "shop" }

func (f *fakeAppDB) Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.got = append(f.got, s)
	return f.result, f.err
}

func (f *fakeAppDB) Execute(ctx context.Context, s postgres.Statement) (*postgres.Result, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.execs++
	f.got = append(f.got, s)
	return f.result, f.err
}

func (f *fakeAppDB) Batch(ctx context.Context, connection string, stmts []postgres.Statement) ([]*postgres.Result, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.batches = append(f.batches, stmts)
	f.batchConn = connection
	if f.err != nil {
		return nil, f.err
	}
	out := make([]*postgres.Result, len(stmts))
	for i := range stmts {
		out[i] = &postgres.Result{Connection: connection, Command: "INSERT", RowsAffected: 1, Rows: [][]any{}}
	}
	return out, nil
}

func (f *fakeAppDB) Begin(ctx context.Context, o postgres.TxOptions) (AppDBTx, error) {
	f.ids = append(f.ids, postgres.IdentityOf(ctx))
	f.begun = append(f.begun, o)
	if f.beginErr != nil {
		return nil, f.beginErr
	}
	tx := &fakeTx{conn: o.Connection, db: f}
	f.txs = append(f.txs, tx)
	return tx, nil
}

// fakeTx is a transaction of fakeAppDB that records what it was asked.
type fakeTx struct {
	conn       string
	db         *fakeAppDB
	stmts      []postgres.Statement
	committed  bool
	rolledBack bool
	commitErr  error
	savepoints []string
}

func (x *fakeTx) Connection() string { return x.conn }

func (x *fakeTx) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	x.stmts = append(x.stmts, s)
	return x.db.result, x.db.err
}

func (x *fakeTx) Execute(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	x.stmts = append(x.stmts, s)
	return x.db.result, x.db.err
}

func (x *fakeTx) Batch(ctx context.Context, stmts []postgres.Statement) ([]*postgres.Result, error) {
	x.stmts = append(x.stmts, stmts...)
	return x.db.Batch(ctx, x.conn, stmts)
}

func (x *fakeTx) Commit(context.Context) error {
	x.committed = true
	return x.commitErr
}

func (x *fakeTx) Rollback() { x.rolledBack = true }

func (x *fakeTx) OpenCursor(ctx context.Context, s postgres.Statement, n int) (AppDBCursor, error) {
	x.stmts = append(x.stmts, s)
	return x.db.OpenCursor(ctx, s, n)
}

func (x *fakeTx) CopyIn(ctx context.Context, in postgres.CopyIn) (int64, error) {
	return x.db.CopyIn(ctx, in)
}

func (x *fakeTx) Savepoint(context.Context) (string, error) {
	x.savepoints = append(x.savepoints, "open")
	return "mcp_sp_1", x.db.err
}

func (x *fakeTx) Release(_ context.Context, name string) error {
	x.savepoints = append(x.savepoints, "release "+name)
	return x.db.err
}

func (x *fakeTx) RollbackTo(_ context.Context, name string) error {
	x.savepoints = append(x.savepoints, "rollback_to "+name)
	return x.db.err
}

// install puts db in place for one test and removes it after.
func install(t *testing.T, db AppDBRunner, authorize func(context.Context, string) error) {
	t.Helper()
	var auth func(context.Context, string) (string, error)
	if authorize != nil {
		auth = func(ctx context.Context, c string) (string, error) { return "", authorize(ctx, c) }
	}
	InstallAppDB(AppDB{Runner: func() AppDBRunner { return db }, Authorize: auth})
	t.Cleanup(func() { installed.Store(nil) })
}

func TestIsAppDB(t *testing.T) {
	installed.Store(nil)
	assert.False(t, IsAppDB("shop"), "nothing installed")
	install(t, &fakeAppDB{}, nil)
	assert.True(t, IsAppDB("shop"))
	assert.False(t, IsAppDB("warehouse"))
	assert.False(t, IsAppDB(""))
	InstallAppDB(AppDB{Runner: func() AppDBRunner { return nil }})
	assert.False(t, IsAppDB("shop"), "a deployment with no runner")
}

func TestAppDBCaller_QueryReturnsTheQueryToolShape(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{
		Connection: "shop", Command: "SELECT", Limit: 10, Truncated: true,
		Columns: []postgres.Column{{Name: "id", Type: "integer"}, {Name: "total", Type: "numeric"}},
		Rows:    [][]any{{int64(1), "12.50"}},
	}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	out, err := c.call(context.Background(), AppDBQuery, map[string]any{
		"connection": "shop", "sql": "SELECT id, total FROM orders WHERE id = $1", "params": []any{int64(1)},
		"limit": 10, "timeout_seconds": int64(3),
	})
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{"id": int64(1), "total": "12.50"}}, out["rows"])
	assert.Equal(t, []any{map[string]any{"name": "id", "type": "integer"}, map[string]any{"name": "total", "type": "numeric"}}, out["columns"])
	assert.Equal(t, map[string]any{"truncated": true, "limit": 10}, out["stats"])
	assert.Equal(t, 1, out["row_count"])
	require.Len(t, db.got, 1)
	assert.Equal(t, postgres.Statement{
		Connection: "shop", SQL: "SELECT id, total FROM orders WHERE id = $1", Params: []any{int64(1)}, Limit: 10, TimeoutSeconds: 3,
	}, db.got[0])
	assert.Zero(t, db.execs)

	_, err = c.call(context.Background(), AppDBExecute, map[string]any{"connection": "shop", "sql": "DELETE FROM carts", "limit": 2.0})
	require.NoError(t, err)
	assert.Equal(t, 1, db.execs)
	assert.Equal(t, 2, db.got[1].Limit)
}

func TestAppDBCaller_AuthorizesEachConnectionOnce(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{}}
	calls := 0
	var seen context.Context
	type key struct{}
	install(t, db, func(ctx context.Context, conn string) error {
		calls++
		seen = ctx
		if conn != "shop" {
			return errors.New("not allowed")
		}
		return nil
	})
	sessionCtx := context.WithValue(context.Background(), key{}, "run identity")
	c := newAppDBCaller(sessionCtx)
	for range 3 {
		_, err := c.call(context.Background(), AppDBQuery, map[string]any{"connection": "shop", "sql": "SELECT 1"})
		require.NoError(t, err)
	}
	assert.Equal(t, 1, calls, "checked on first use only")
	assert.Equal(t, "run identity", seen.Value(key{}), "the session's identity is what is authorized, not the call's context")

	_, err := c.call(context.Background(), AppDBQuery, map[string]any{"connection": "other", "sql": "SELECT 1"})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Error(), "not allowed")
	assert.Equal(t, "connection_not_allowed", refusal.Envelope["code"])
}

func TestAppDBCaller_FailureKeepsDetailInTheEnvelopeOnly(t *testing.T) {
	const secret = "secret@example.com"
	db := &fakeAppDB{err: &postgres.FailedError{
		Code: postgres.CodeStatementFailed, Summary: "appdb: statement failed with SQLSTATE 23505 (unique_violation)",
		Statement: &postgres.StatementError{
			SQLState: "23505", Message: `duplicate key value violates unique constraint "c_email"`,
			Detail: "Key (email)=(" + secret + ") already exists.", Constraint: "c_email",
		},
	}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBExecute, map[string]any{"connection": "shop", "sql": "INSERT ..."})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.NotContains(t, refusal.Error(), secret)
	assert.Contains(t, refusal.Error(), "23505")
	// The server's message stands beside the SQLSTATE (#3124).
	assert.Contains(t, refusal.Error(), `violates unique constraint "c_email"`)
	assert.Equal(t, refusal.Error(), refusal.Envelope["message"])
	pg, ok := refusal.Envelope["postgres"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, pg["detail"], secret)
	assert.Equal(t, "c_email", pg["constraint"])
	assert.Equal(t, postgres.CodeStatementFailed, refusal.Envelope["code"])
}

func TestAppDBCaller_Refusals(t *testing.T) {
	db := &fakeAppDB{err: &postgres.RefusedError{Code: postgres.CodeReadOnly}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())

	_, err := c.call(context.Background(), AppDBExecute, map[string]any{"connection": "shop", "sql": "x"})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, postgres.CodeReadOnly, refusal.Envelope["code"])

	_, err = c.call(context.Background(), AppDBQuery, map[string]any{"sql": "SELECT 1"})
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Error(), "names its connection")

	db.err = errors.New("boom")
	_, err = c.call(context.Background(), AppDBQuery, map[string]any{"connection": "shop", "sql": "SELECT 1"})
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, postgres.CodeUnavailable, refusal.Envelope["code"])

	var none *appdbCaller
	_, err = none.call(context.Background(), AppDBQuery, map[string]any{"connection": "shop"})
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Error(), "no application database")
}

func TestNewAppDBCaller_NothingInstalled(t *testing.T) {
	installed.Store(nil)
	assert.Nil(t, newAppDBCaller(context.Background()))
}

func TestIntArg(t *testing.T) {
	assert.Equal(t, 3, intArg(3))
	assert.Equal(t, 3, intArg(int64(3)))
	assert.Equal(t, 3, intArg(3.0))
	assert.Equal(t, 0, intArg("3"))
}

func TestAppDBCaller_TransactionCommits(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop", Command: "INSERT", RowsAffected: 1}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())

	out, err := c.call(context.Background(), AppDBBegin, map[string]any{
		"connection": "shop", "isolation": "serializable", "read_only": false, "attempt": 2,
	})
	require.NoError(t, err)
	assert.Equal(t, "tx1", out["transaction"], "ids are numbered per session, so a replay matches")
	require.Len(t, db.begun, 1)
	assert.Equal(t, postgres.TxOptions{Connection: "shop", Isolation: "serializable", Attempt: 2}, db.begun[0])

	_, err = c.call(context.Background(), AppDBTxExecute, map[string]any{
		"transaction": "tx1", "sql": "INSERT INTO orders VALUES ($1)", "params": []any{int64(1)},
	})
	require.NoError(t, err)
	_, err = c.call(context.Background(), AppDBTxQuery, map[string]any{"transaction": "tx1", "sql": "SELECT 1"})
	require.NoError(t, err)
	res, err := c.call(context.Background(), AppDBTxBatch, map[string]any{"transaction": "tx1", "statements": []any{
		map[string]any{"sql": "INSERT INTO items VALUES ($1)", "params": []any{"a"}},
		map[string]any{"sql": "INSERT INTO items VALUES ('b')"},
	}})
	require.NoError(t, err)
	assert.Len(t, res["results"], 2)

	tx := db.txs[0]
	require.Len(t, tx.stmts, 4)
	assert.Equal(t, "shop", tx.stmts[0].Connection, "a statement in a transaction runs on its connection")
	assert.Equal(t, []any{int64(1)}, tx.stmts[0].Params)

	out, err = c.call(context.Background(), AppDBCommit, map[string]any{"transaction": "tx1"})
	require.NoError(t, err)
	assert.Equal(t, true, out["committed"])
	assert.True(t, tx.committed)

	_, err = c.call(context.Background(), AppDBTxQuery, map[string]any{"transaction": "tx1", "sql": "SELECT 1"})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, postgres.CodeTransactionEnded, refusal.Code)
}

func TestAppDBCaller_StatementOutsideAnOpenTransactionIsRefused(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop"}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	for _, name := range []string{AppDBQuery, AppDBExecute} {
		_, err := c.call(context.Background(), name, map[string]any{"connection": "shop", "sql": "SELECT 1"})
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "tx.query", name)
	}
	_, err = c.call(context.Background(), AppDBBatch, map[string]any{"connection": "shop", "statements": []any{map[string]any{"sql": "SELECT 1"}}})
	require.Error(t, err)
	_, err = c.call(context.Background(), AppDBRollback, map[string]any{"transaction": "tx1"})
	require.NoError(t, err)
	assert.True(t, db.txs[0].rolledBack)
	_, err = c.call(context.Background(), AppDBQuery, map[string]any{"connection": "shop", "sql": "SELECT 1"})
	require.NoError(t, err, "the statement runs once the transaction ended")
}

func TestAppDBCaller_CloseRollsBackOpenTransactions(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	for _, conn := range []string{"shop", "ledger"} {
		_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": conn})
		require.NoError(t, err)
	}
	_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.ErrorContains(t, err, "a transaction is open", "a second transaction on one connection")
	c.close()
	for _, tx := range db.txs {
		assert.True(t, tx.rolledBack)
	}
	var nilCaller *appdbCaller
	nilCaller.close()
}

func TestAppDBCaller_BeginIsAuthorizedAndRefusals(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, func(_ context.Context, connection string) error {
		if connection == "shop" {
			return errors.New("not for you")
		}
		return nil
	})
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.ErrorContains(t, err, "not for you")
	assert.Empty(t, db.begun)

	_, err = c.call(context.Background(), AppDBBegin, map[string]any{})
	require.ErrorContains(t, err, "names its connection")
	_, err = c.call(context.Background(), AppDBCommit, map[string]any{"transaction": "tx9"})
	require.ErrorContains(t, err, `no transaction "tx9"`)

	db.beginErr = &postgres.RefusedError{Code: postgres.CodeReadOnly}
	install(t, db, nil)
	c = newAppDBCaller(context.Background())
	_, err = c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, postgres.CodeReadOnly, refusal.Code)
}

func TestAppDBCaller_Batch(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	out, err := c.call(context.Background(), AppDBBatch, map[string]any{"connection": "shop", "statements": []any{
		map[string]any{"sql": "INSERT INTO t VALUES ($1)", "params": []any{"x"}},
	}})
	require.NoError(t, err)
	assert.Equal(t, "shop", db.batchConn)
	results, _ := out["results"].([]any)
	require.Len(t, results, 1)
	first, _ := results[0].(map[string]any)
	assert.Equal(t, "INSERT", first["command"])

	for name, args := range map[string]map[string]any{
		"no connection": {"statements": []any{map[string]any{"sql": "SELECT 1"}}},
		"no statements": {"connection": "shop"},
		"not an object": {"connection": "shop", "statements": []any{"SELECT 1"}},
	} {
		_, err := c.call(context.Background(), AppDBBatch, args)
		require.Error(t, err, name)
	}
	db.err = &postgres.FailedError{Code: postgres.CodeStatementFailed, Summary: "statement 2 of the batch: failed"}
	_, err = c.call(context.Background(), AppDBBatch, map[string]any{"connection": "shop", "statements": []any{map[string]any{"sql": "SELECT 1"}}})
	require.ErrorContains(t, err, "statement 2 of the batch")
}

func TestAppDBCaller_CommitFailureIsReported(t *testing.T) {
	db := &fakeAppDB{}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	db.txs[0].commitErr = &postgres.FailedError{
		Code: postgres.CodeStatementFailed, Summary: "serialization failure",
		Statement: &postgres.StatementError{SQLState: "40001"},
	}
	_, err = c.call(context.Background(), AppDBCommit, map[string]any{"transaction": "tx1"})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	pg, _ := refusal.Envelope["postgres"].(map[string]any)
	assert.Equal(t, "40001", pg["sqlstate"])

	_, err = c.call(context.Background(), AppDBTxExecute, map[string]any{"transaction": "tx1", "sql": "x"})
	require.Error(t, err, "a committed or failed transaction is gone from the session")
}

func TestIsAppDBCall(t *testing.T) {
	for _, name := range []string{AppDBQuery, AppDBExecute, AppDBBatch, AppDBBegin, AppDBTxQuery, AppDBTxExecute, AppDBTxBatch, AppDBCommit, AppDBRollback} {
		assert.True(t, IsAppDBCall(name), name)
	}
	assert.False(t, IsAppDBCall("trino_query"))
}

// Every call carries who it runs for (#2403): the persona the connection was
// allowed as, and the endpoint caller's claims, or the author's outside an
// endpoint, never the script principal.
func TestAppDBCaller_Identity(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop", Rows: [][]any{}}}
	InstallAppDB(AppDB{Runner: func() AppDBRunner { return db }, Authorize: func(context.Context, string) (string, error) {
		return "clerk", nil
	}})
	t.Cleanup(func() { installed.Store(nil) })
	run := middleware.WithPreAuthenticatedUser(context.Background(), &middleware.UserInfo{
		UserID: "script:orders", Email: "owner@example.com", OnBehalfOf: "author@example.com", OnBehalfOfSub: "sub-author",
	})
	stmt := map[string]any{"connection": "shop", "sql": "SELECT 1"}
	batch := map[string]any{"connection": "shop", "statements": []any{map[string]any{"sql": "SELECT 1"}}}

	c := newAppDBCaller(run)
	_, err := c.call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	_, err = c.call(context.Background(), AppDBExecute, stmt)
	require.NoError(t, err)
	_, err = c.call(context.Background(), AppDBBatch, batch)
	require.NoError(t, err)
	_, err = c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	author := postgres.Identity{Persona: "clerk", UserID: "sub-author", Email: "author@example.com", Source: postgres.SourceScript}
	assert.Equal(t, []postgres.Identity{author, author, author, author}, db.ids)

	db.ids = nil
	signedIn := newAppDBCaller(WithEndpoint(run, EndpointCaller{UserID: "sub-caller", Email: "caller@example.com"}))
	_, err = signedIn.call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	public := newAppDBCaller(WithEndpoint(run, EndpointCaller{}))
	_, err = public.call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	assert.Equal(t, []postgres.Identity{
		{Persona: "clerk", UserID: "sub-caller", Email: "caller@example.com", Source: postgres.SourceEndpoint},
		{Persona: "clerk", Source: postgres.SourceEndpoint},
	}, db.ids, "an endpoint's statements claim its caller, and a public endpoint's claim nobody")

	db.ids = nil
	_, err = newAppDBCaller(WithEnvironment(run, "dev")).call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	require.Len(t, db.ids, 1)
	assert.Equal(t, "dev", db.ids[0].Environment, "a run's statements carry the environment it runs in (#2709)")

	db.ids = nil
	draft := middleware.WithPreAuthenticatedUser(context.Background(), &middleware.UserInfo{UserID: "sub-drafter", Email: "drafter@example.com"})
	_, err = newAppDBCaller(draft).call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	assert.Equal(t, []postgres.Identity{{Persona: "clerk", UserID: "sub-drafter", Email: "drafter@example.com", Source: postgres.SourceScript}},
		db.ids, "a draft acts as the person running it")

	db.ids = nil
	_, err = newAppDBCaller(context.Background()).call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	assert.Equal(t, []postgres.Identity{{Persona: "clerk"}}, db.ids, "a session with no identity claims nothing")

	db.ids = nil
	pc := middleware.NewPlatformContext("r")
	pc.UserID, pc.UserEmail = "sub-saver", "saver@example.com"
	_, err = newAppDBCaller(middleware.WithPlatformContext(context.Background(), pc)).call(context.Background(), AppDBQuery, stmt)
	require.NoError(t, err)
	assert.Equal(t, []postgres.Identity{{Persona: "clerk", UserID: "sub-saver", Email: "saver@example.com", Source: postgres.SourceScript}},
		db.ids, "a test acts for the person whose session runs it")
}

func TestAppDBCaller_Savepoints(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop"}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)

	out, err := c.call(context.Background(), AppDBSavepoint, map[string]any{"transaction": "tx1"})
	require.NoError(t, err)
	assert.Equal(t, "mcp_sp_1", out["savepoint"])
	out, err = c.call(context.Background(), AppDBRelease, map[string]any{"transaction": "tx1", "savepoint": "mcp_sp_1"})
	require.NoError(t, err)
	assert.Equal(t, true, out["released"])
	out, err = c.call(context.Background(), AppDBRollbackTo, map[string]any{"transaction": "tx1", "savepoint": "mcp_sp_1"})
	require.NoError(t, err)
	assert.Equal(t, false, out["released"])
	assert.Equal(t, []string{"open", "release mcp_sp_1", "rollback_to mcp_sp_1"}, db.txs[0].savepoints)
	assert.False(t, db.txs[0].committed || db.txs[0].rolledBack, "a savepoint leaves the transaction open")

	db.err = &postgres.FailedError{Code: postgres.CodeStatementFailed, Summary: "statement failed"}
	_, err = c.call(context.Background(), AppDBSavepoint, map[string]any{"transaction": "tx1"})
	require.Error(t, err)
	_, err = c.call(context.Background(), AppDBRelease, map[string]any{"transaction": "tx1", "savepoint": "mcp_sp_1"})
	require.Error(t, err)
	assert.True(t, IsAppDBCall(AppDBSavepoint) && IsAppDBCall(AppDBRelease) && IsAppDBCall(AppDBRollbackTo))
}

func TestAppDBCaller_CursorsReadInPagesAndCloseWithTheRun(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop"}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	ctx := context.Background()

	out, err := c.call(ctx, AppDBCursorOpen, map[string]any{"connection": "shop", "sql": "SELECT n FROM t", "page_rows": 1})
	require.NoError(t, err)
	assert.Equal(t, "cursor1", out["cursor"])
	page, err := c.call(ctx, AppDBCursorFetch, map[string]any{"cursor": "cursor1", "page": 1})
	require.NoError(t, err)
	assert.Equal(t, false, page["done"])
	assert.Equal(t, []any{map[string]any{"n": int64(1)}}, page["rows"])
	page, err = c.call(ctx, AppDBCursorFetch, map[string]any{"cursor": "cursor1", "page": 2})
	require.NoError(t, err)
	assert.Equal(t, true, page["done"])
	_, err = c.call(ctx, AppDBCursorClose, map[string]any{"cursor": "cursor1"})
	require.NoError(t, err)
	assert.True(t, db.cursors[0].closed)
	_, err = c.call(ctx, AppDBCursorFetch, map[string]any{"cursor": "cursor1", "page": 3})
	require.Error(t, err, "a closed cursor is gone")

	// In a transaction, and left open: the run's end closes it.
	_, err = c.call(ctx, AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	_, err = c.call(ctx, AppDBCursorOpen, map[string]any{"transaction": "tx1", "sql": "SELECT n FROM t"})
	require.NoError(t, err)
	assert.Equal(t, "shop", db.txs[0].stmts[0].Connection)
	c.close()
	assert.True(t, db.cursors[1].closed)
	assert.True(t, db.txs[0].rolledBack)

	_, err = c.call(ctx, AppDBCursorOpen, map[string]any{"transaction": "tx9", "sql": "SELECT 1"})
	require.Error(t, err)
	_, err = c.call(ctx, AppDBCursorOpen, map[string]any{"sql": "SELECT 1"})
	require.Error(t, err, "a cursor names its connection")
	db.err = &postgres.FailedError{Code: postgres.CodeStatementFailed, Summary: "no"}
	_, err = c.call(ctx, AppDBCursorOpen, map[string]any{"connection": "shop", "sql": "SELECT 1"})
	require.Error(t, err)
}

func TestAppDBCaller_CopyInAndOut(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop"}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	ctx := context.Background()
	args := map[string]any{
		"connection": "shop", "table": "items", "columns": []any{"sku", "qty"},
		"rows": []any{[]any{"a", int64(1)}, []any{"b", int64(2)}},
	}
	out, err := c.call(ctx, AppDBCopyIn, args)
	require.NoError(t, err)
	assert.Equal(t, int64(2), out["rows_written"])
	require.Len(t, db.copied, 1)
	assert.Equal(t, postgres.CopyIn{
		Connection: "shop", Table: "items", Columns: []string{"sku", "qty"},
		Rows: [][]any{{"a", int64(1)}, {"b", int64(2)}},
	}, db.copied[0])

	_, err = c.call(ctx, AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	_, err = c.call(ctx, AppDBCopyIn, map[string]any{"transaction": "tx1", "table": "items", "columns": []any{"sku"}, "rows": []any{[]any{"c"}}})
	require.NoError(t, err)
	assert.Equal(t, "shop", db.copied[1].Connection)
	_, err = c.call(ctx, AppDBCopyIn, map[string]any{"connection": "shop", "table": "items"})
	require.Error(t, err, "a statement outside the open transaction is refused")
	_, err = c.call(ctx, AppDBCopyIn, map[string]any{"transaction": "tx9"})
	require.Error(t, err)
	_, err = c.call(ctx, AppDBRollback, map[string]any{"transaction": "tx1"})
	require.NoError(t, err)

	got, err := c.call(ctx, AppDBCopyOut, map[string]any{"connection": "shop", "sql": "SELECT n FROM t", "format": "csv", "max_bytes": 100})
	require.NoError(t, err)
	assert.Equal(t, []byte("n\n1\n2\n"), got["data"])
	assert.Equal(t, int64(2), got["rows"])
	_, err = c.call(ctx, AppDBCopyOut, map[string]any{"sql": "SELECT 1"})
	require.Error(t, err)
	db.err = &postgres.FailedError{Code: postgres.CodeStatementFailed, Summary: "no"}
	_, err = c.call(ctx, AppDBCopyIn, args)
	require.Error(t, err)
	_, err = c.call(ctx, AppDBCopyOut, map[string]any{"connection": "shop", "sql": "SELECT 1"})
	require.Error(t, err)
}

func TestRecordedArgsAndOutKeepNoCopiedValues(t *testing.T) {
	args := map[string]any{
		"connection": "shop", "table": "items", "columns": []any{"sku"},
		"rows": []any{[]any{"canary-row-value"}, []any{"b"}},
	}
	kept := RecordedArgs(AppDBCopyIn, args)
	assert.Equal(t, map[string]any{"connection": "shop", "table": "items", "columns": []any{"sku"}, "row_count": 2}, kept)
	assert.Equal(t, kept, RecordedArgs(AppDBCopyIn, kept), "a second pass changes nothing")
	assert.Contains(t, args, "rows", "the call's own arguments are left alone")
	other := map[string]any{"sql": "SELECT 1"}
	assert.Equal(t, other, RecordedArgs(AppDBQuery, other))

	out := map[string]any{"rows": int64(2), "data": []byte("secret")}
	assert.Equal(t, map[string]any{"rows": int64(2)}, RecordedOut(AppDBCopyOut, out))
	assert.Contains(t, out, "data")
	assert.Nil(t, RecordedOut(AppDBCopyOut, nil))
	assert.Equal(t, out, RecordedOut(AppDBQuery, out))
}

// installAs installs db with every connection allowed as persona and the
// administrator persona "admin".
func installAs(t *testing.T, db *fakeAppDB, persona string) {
	t.Helper()
	InstallAppDB(AppDB{
		Runner:       func() AppDBRunner { return db },
		Authorize:    func(context.Context, string) (string, error) { return persona, nil },
		AdminPersona: "admin",
	})
	t.Cleanup(func() { installed.Store(nil) })
}

// platform.maintain (#2410) runs for the administrator and for a persona the
// connection's schema_apply_personas names, and is refused, naming the grant,
// for any other persona; an index change is refused naming manage_schema.
func TestAppDBCaller_MaintainNeedsTheGrant(t *testing.T) {
	for persona, allowed := range map[string]bool{"admin": true, "builder": true, "analyst": false, "": false} {
		t.Run("persona "+persona, func(t *testing.T) {
			db := &fakeAppDB{applyPersonas: []string{"builder"}}
			installAs(t, db, persona)
			out, err := newAppDBCaller(context.Background()).call(context.Background(), AppDBMaintain,
				map[string]any{"connection": "shop", "command": "analyze", "table": "orders"})
			if !allowed {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "schema_apply_personas")
				assert.Empty(t, db.maintained)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{`ANALYZE "orders"`}, db.maintained)
			assert.Equal(t, `ANALYZE "orders"`, out["statement"])
		})
	}

	db := &fakeAppDB{}
	installAs(t, db, "admin")
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBMaintain, map[string]any{"connection": "shop", "command": "create_index", "table": "orders"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "manage_schema")
	assert.Empty(t, db.maintained)

	db.maintainErr = &postgres.FailedError{Code: postgres.CodeStatementFailed, Summary: "lock timeout"}
	_, err = c.call(context.Background(), AppDBMaintain, map[string]any{"connection": "shop", "command": "vacuum"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lock timeout")
	assert.True(t, IsAppDBCall(AppDBMaintain))
}

// A recording keeps a statement that sets a role's password with the literal
// replaced, and a replay of the call matches it by the same key (#2475).
func TestRecordedArgsRedactAPasswordLiteral(t *testing.T) {
	const canary = "recording-canary-2475"
	args := map[string]any{
		"connection": "shop",
		"sql":        "ALTER ROLE app PASSWORD '" + canary + "'",
		"nested":     map[string]any{"up": []any{"CREATE ROLE r PASSWORD '" + canary + "'", "SELECT 1"}},
	}
	kept := RecordedArgs(AppDBExecute, args)
	assert.Equal(t, "ALTER ROLE app PASSWORD '[REDACTED]'", kept["sql"])
	assert.Equal(t, map[string]any{"up": []any{"CREATE ROLE r PASSWORD '[REDACTED]'", "SELECT 1"}}, kept["nested"])
	assert.Contains(t, args["sql"], canary, "the call's own arguments are left alone")
	assert.Equal(t, kept, RecordedArgs(AppDBExecute, kept), "a second pass changes nothing")
	plain := map[string]any{"sql": "SELECT 'password'"}
	assert.Equal(t, plain, RecordedArgs(AppDBExecute, plain))
}

// A session that persists nothing rolls back what it commits: a statement that
// writes can be read with tx.query, which the write barrier admits (#2949).
func TestAppDBCaller_ASessionThatPersistsNothingRollsItsCommitsBack(t *testing.T) {
	db := &fakeAppDB{result: &postgres.Result{Connection: "shop", RowsAffected: 1}}
	install(t, db, nil)
	ctx := WithNoWrites(context.Background())
	c := newAppDBCaller(ctx)
	_, err := c.call(ctx, AppDBBegin, map[string]any{"connection": "shop"})
	require.NoError(t, err)
	_, err = c.call(ctx, AppDBTxQuery, map[string]any{"transaction": "tx1", "sql": "INSERT INTO orders VALUES (1) RETURNING id"})
	require.NoError(t, err)
	out, err := c.call(ctx, AppDBCommit, map[string]any{"transaction": "tx1"})
	require.NoError(t, err)
	assert.Equal(t, true, out["committed"], "the script reads on as it would")
	assert.True(t, db.txs[0].rolledBack)
	assert.False(t, db.txs[0].committed)
	assert.False(t, NoWrites(context.Background()))
}

// TestAppDBCaller_FailureWithoutMessageIsTheSummary is a failure the server
// gave no message for: the script reads the summary alone (#3124).
func TestAppDBCaller_FailureWithoutMessageIsTheSummary(t *testing.T) {
	db := &fakeAppDB{err: &postgres.FailedError{
		Code: postgres.CodeStatementFailed, Summary: "appdb: statement failed with SQLSTATE 22023",
		Statement: &postgres.StatementError{SQLState: "22023"},
	}}
	install(t, db, nil)
	c := newAppDBCaller(context.Background())
	_, err := c.call(context.Background(), AppDBExecute, map[string]any{"connection": "shop", "sql": "INSERT ..."})
	var refusal *RefusalError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "appdb: statement failed with SQLSTATE 22023", refusal.Error())
}
