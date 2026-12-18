package scriptsession

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// TestRunAs is the application whose run role a script's statements log in
// as (#2539): asked once per connection with the script the session runs,
// named by a draft or by the run's producer.
func TestRunAs(t *testing.T) {
	asked := 0
	apps := Applications{RunAs: func(_ context.Context, scriptID, connection string) (string, error) {
		asked++
		if scriptID == "s1" && connection == "orders" {
			return "app_1", nil
		}
		return "", nil
	}}
	draft := &appdbCaller{ctx: WithScript(context.Background(), "s1"), db: &AppDB{Applications: apps}}
	assert.Equal(t, "app_1", ranAs(t, draft, "orders"))
	assert.Equal(t, "app_1", ranAs(t, draft, "orders"))
	assert.Equal(t, 1, asked, "asked once per connection")
	assert.Empty(t, ranAs(t, draft, "ledger"))
	assert.Equal(t, "app_1", postgres.IdentityOf(draft.identity(context.Background(), "orders")).Application)

	run := &appdbCaller{ctx: producedby.With(context.Background(), producedby.Producer{Kind: producedby.KindScript, ID: "s1"}), db: &AppDB{Applications: apps}}
	assert.Equal(t, "app_1", ranAs(t, run, "orders"), "a run names its script by its producer")
	session := &appdbCaller{ctx: producedby.With(context.Background(), producedby.Producer{Kind: producedby.KindSession, ID: "x"}), db: &AppDB{Applications: apps}}
	assert.Empty(t, ranAs(t, session, "orders"))
	none := &appdbCaller{ctx: WithScript(context.Background(), ""), db: &AppDB{}}
	assert.Empty(t, ranAs(t, none, "orders"), "no script, or nothing installed, runs as no application")
}

// TestRunAs_RecordedByTheCaller: an endpoint request records its script's
// application from the stamp it read, and no statement asks again.
func TestRunAs_RecordedByTheCaller(t *testing.T) {
	asked := 0
	apps := Applications{RunAs: func(context.Context, string, string) (string, error) { asked++; return "app_asked", nil }}
	ctx := producedby.With(context.Background(), producedby.Producer{Kind: producedby.KindScript, ID: "s1"})

	held := &appdbCaller{ctx: WithRunAs(ctx, "app_1", "orders"), db: &AppDB{Applications: apps}}
	assert.Equal(t, "app_1", ranAs(t, held, "orders"))
	assert.Empty(t, ranAs(t, held, "ledger"), "the application's schema is on another connection")

	inNone := &appdbCaller{ctx: WithRunAs(ctx, "", ""), db: &AppDB{Applications: apps}}
	assert.Empty(t, ranAs(t, inNone, "orders"), "a script in no application runs as no application")
	assert.Zero(t, asked, "a recorded application is never asked for")

	// The application a run's secrets are filled for (#3116) is the one recorded.
	assert.Equal(t, "app_1", RunAsApplication(WithRunAs(ctx, "app_1", "orders")))
	assert.Empty(t, RunAsApplication(ctx), "a run nothing recorded belongs to no application")
}

// TestReword names the application holding a schema a statement was refused
// on, when it is not the script's own (#2539), and leaves every other
// refusal as the database wrote it.
func TestReword(t *testing.T) {
	apps := Applications{
		RunAs: func(context.Context, string, string) (string, error) { return "app_mine", nil },
		Holder: func(_ context.Context, _, schema string) (string, string) {
			switch schema {
			case "billing":
				return "app_billing", "billing"
			case "mine":
				return "app_mine", "mine"
			}
			return "", ""
		},
	}
	c := &appdbCaller{ctx: WithScript(context.Background(), "s1"), db: &AppDB{Applications: apps}}
	denied := func(schema string) error {
		return NewRefusal("statement failed: 42501", map[string]any{
			"code": postgres.CodeStatementFailed, "message": "statement failed: 42501",
			"postgres": map[string]any{"sqlstate": "42501", "message": "permission denied for schema " + schema},
		})
	}
	err := c.reword("orders", denied("billing"))
	refusal, ok := errors.AsType[*RefusalError](err)
	require.True(t, ok)
	assert.Equal(t, CodeSchemaOfAnotherApplication, refusal.Code)
	assert.Contains(t, refusal.Text, `belongs to application "billing"`)
	assert.Contains(t, refusal.Text, "its endpoints and its exports")
	assert.Equal(t, "billing", refusal.Envelope["application"])
	assert.NotNil(t, refusal.Envelope["postgres"], "what the server said is kept for the script")

	for name, in := range map[string]error{
		"the script's own schema":     denied("mine"),
		"a schema no application has": denied("loose"),
		"another refusal":             NewRefusal("x", map[string]any{"postgres": map[string]any{"sqlstate": "23505", "message": "duplicate"}}),
		"not a refusal":               errors.New("down"),
	} {
		assert.Same(t, in, c.reword("orders", in), name)
	}
	assert.Equal(t, denied("billing").Error(), c.reword("", denied("billing")).Error(), "no connection, no lookup")
}

// TestConnectionOf reads the connection a call names, or its transaction's.
func TestConnectionOf(t *testing.T) {
	c := &appdbCaller{txs: map[string]AppDBTx{"tx1": fakeConnTx{"ledger"}}}
	assert.Equal(t, "orders", c.connectionOf(map[string]any{argConnection: "orders"}))
	assert.Equal(t, "ledger", c.connectionOf(map[string]any{argTransaction: "tx1"}))
	assert.Empty(t, c.connectionOf(map[string]any{argTransaction: "gone"}))
}

type fakeConnTx struct{ conn string }

func (f fakeConnTx) Connection() string { return f.conn }
func (fakeConnTx) Query(context.Context, postgres.Statement) (*postgres.Result, error) {
	return nil, errUnused
}

func (fakeConnTx) Execute(context.Context, postgres.Statement) (*postgres.Result, error) {
	return nil, errUnused
}

func (fakeConnTx) Batch(context.Context, []postgres.Statement) ([]*postgres.Result, error) {
	return nil, nil
}
func (fakeConnTx) Commit(context.Context) error              { return nil }
func (fakeConnTx) Rollback()                                 {}
func (fakeConnTx) Savepoint(context.Context) (string, error) { return "", nil }
func (fakeConnTx) Release(context.Context, string) error     { return nil }
func (fakeConnTx) RollbackTo(context.Context, string) error  { return nil }
func (fakeConnTx) OpenCursor(context.Context, postgres.Statement, int) (AppDBCursor, error) {
	return nil, errUnused
}

// errUnused answers a call these tests never make.
var errUnused = errors.New("not used here")

func (fakeConnTx) CopyIn(context.Context, postgres.CopyIn) (int64, error) { return 0, nil }

// ranAs is the application c's statements on connection log in as.
func ranAs(t *testing.T, c *appdbCaller, connection string) string {
	t.Helper()
	app, err := c.runAs(connection)
	require.NoError(t, err)
	return app
}

// TestMaintain_ActsOnTheEnvironmentsSchema is #3164: an application's script
// maintains the tables of the schema its environment runs in, qualified by
// the platform, and a name outside it runs nothing.
func TestMaintain_ActsOnTheEnvironmentsSchema(t *testing.T) {
	db := &fakeAppDB{tables: map[string][]string{"shop_dev": {"items", "orders"}, "shop": {"orders", "payments"}}}
	apps := Applications{
		RunAs: func(context.Context, string, string) (string, error) { return "app_1", nil },
		Schema: func(_ context.Context, app, env, connection string) (string, error) {
			assert.Equal(t, "app_1", app)
			if connection != "shop" {
				return "", nil
			}
			return map[string]string{"dev": "shop_dev", "": "shop"}[env], nil
		},
	}
	maintain := func(env, connection, command, table string) (map[string]any, error) {
		ctx := WithEnvironment(WithScript(context.Background(), "s1"), env)
		c := newAppDBCallerOn(ctx, &AppDB{
			Runner: func() AppDBRunner { return db }, AdminPersona: "admin", Applications: apps,
			Authorize: func(context.Context, string) (string, error) { return "admin", nil },
		})
		return c.call(ctx, AppDBMaintain, map[string]any{"connection": connection, "command": command, "table": table})
	}
	for _, tc := range []struct{ env, command, table, want string }{
		{"dev", "analyze", "orders", `ANALYZE "shop_dev"."orders"`},
		{"", "analyze", "orders", `ANALYZE "shop"."orders"`},
		{"dev", "vacuum", "shop_dev.orders", `VACUUM (ANALYZE) "shop_dev"."orders"`},
		{"dev", "reindex", "items", `REINDEX TABLE CONCURRENTLY "shop_dev"."items"`},
		{"dev", "vacuum_full", "items", `VACUUM (FULL, ANALYZE) "shop_dev"."items"`},
		{"dev", "analyze", "", `ANALYZE "shop_dev"."items", "shop_dev"."orders"`},
	} {
		out, err := maintain(tc.env, "shop", tc.command, tc.table)
		require.NoError(t, err, tc)
		assert.Equal(t, tc.want, out["statement"])
	}
	ran := len(db.maintained)
	for _, tc := range []struct{ table, want string }{
		{"payments", `no table "payments" in schema "shop_dev"`},
		{"shop.orders", `no table "shop.orders" in schema "shop_dev"`},
		{`"shop"."orders"`, "is not a table or schema.table"},
		{`orders", "shop"."orders`, "is not a table or schema.table"},
	} {
		_, err := maintain("dev", "shop", "analyze", tc.table)
		require.ErrorContains(t, err, tc.want, tc.table)
	}
	_, err := maintain("qa", "shop", "analyze", "orders")
	require.ErrorContains(t, err, "holds no schema on connection")
	assert.Len(t, db.maintained, ran, "a refused name runs nothing")
}

// A lookup that fails runs no maintenance: the statement would be the
// connection login's, resolved through its search path.
func TestMaintain_AnUnknownSchemaRunsNothing(t *testing.T) {
	down := errors.New("the platform database is down")
	runAs := func(context.Context, string, string) (string, error) { return "app_1", nil }
	for name, apps := range map[string]Applications{
		"application": {RunAs: func(context.Context, string, string) (string, error) { return "", down }},
		"schema":      {RunAs: runAs, Schema: func(context.Context, string, string, string) (string, error) { return "", down }},
		"no lookup":   {RunAs: runAs},
	} {
		t.Run(name, func(t *testing.T) {
			db := &fakeAppDB{}
			ctx := WithScript(context.Background(), "s1")
			c := newAppDBCallerOn(ctx, &AppDB{
				Runner: func() AppDBRunner { return db }, AdminPersona: "admin", Applications: apps,
				Authorize: func(context.Context, string) (string, error) { return "admin", nil },
			})
			_, err := c.call(ctx, AppDBMaintain, map[string]any{"connection": "shop", "command": "analyze"})
			require.ErrorContains(t, err, "could not be read")
			assert.NotContains(t, err.Error(), "down")
			assert.Empty(t, db.maintained)
		})
	}
}
