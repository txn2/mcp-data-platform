package postgres

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// A connection reports the limits its statements run under and whether each
// was set on it or is the default (#3165).
func TestListConnections_StatementLimits(t *testing.T) {
	tk := NewMulti(MultiConfig{})
	t.Cleanup(func() { _ = tk.Close() })
	base := func(extra map[string]any) map[string]any {
		cfg := map[string]any{"host": "db.invalid", "database": "orders", "user": "app", "password": "pw", "sslmode": "disable"}
		maps.Copy(cfg, extra)
		return cfg
	}
	require.NoError(t, tk.AddConnection("defaults", base(nil)))
	require.NoError(t, tk.AddConnection("set", base(map[string]any{"statement_timeout": "2m", "max_rows": 50})))
	require.NoError(t, tk.AddConnection("set_to_default", base(map[string]any{"statement_timeout": "30s"})))
	got := map[string]toolkit.StatementLimits{}
	for _, c := range tk.ListConnections() {
		require.NotNil(t, c.Statement, c.Name)
		got[c.Name] = *c.Statement
	}
	assert.Equal(t, map[string]toolkit.StatementLimits{
		"defaults":       {TimeoutSeconds: 30, TimeoutSource: "default", MaxRows: 1000, MaxRowsSource: "default"},
		"set":            {TimeoutSeconds: 120, TimeoutSource: "connection", MaxRows: 50, MaxRowsSource: "connection"},
		"set_to_default": {TimeoutSeconds: 30, TimeoutSource: "connection", MaxRows: 1000, MaxRowsSource: "default"},
	}, got)
}

func TestCappedBy(t *testing.T) {
	cfg := Config{StatementTimeout: 30 * time.Second}
	for seconds, want := range map[int]int{0: 0, -1: 0, 5: 0, 30: 0, 31: 30, 600: 30} {
		assert.Equal(t, want, cappedBy(cfg, seconds), seconds)
	}
	assert.Equal(t, 2, cappedBy(Config{StatementTimeout: 1500 * time.Millisecond}, 600), "a part of a second is not lost")
}

// The failure of a statement its ceiling stopped names the ceiling and the
// setting, and no other failure does.
func TestBounded(t *testing.T) {
	canceled := func(message string) error { return &pgconn.PgError{Code: "57014", Message: message} }
	const timedOut = "canceling statement due to statement timeout"
	cases := []struct {
		name    string
		timeout time.Duration
		seconds int
		err     error
		capped  int
		stopped string
	}{
		{
			"asked for more", 30 * time.Second, 600, canceled(timedOut), 30,
			"Stopped at 30 seconds, the longest a statement may run on shop. The script asked for 600 seconds. " +
				"An administrator can raise Statement timeout (statement_timeout) on the connection, up to 10 minutes.",
		},
		{
			"asked for nothing", time.Minute, 0, canceled(timedOut), 60,
			"Stopped at 1 minute, the longest a statement may run on shop. " +
				"An administrator can raise Statement timeout (statement_timeout) on the connection, up to 10 minutes.",
		},
		{
			"nothing raises it", 10 * time.Minute, 0, canceled(timedOut), 600,
			"Stopped at 10 minutes, the longest a statement may run on shop. No connection allows longer, so the statement must do less.",
		},
		{"its own shorter limit", 30 * time.Second, 1, canceled(timedOut), 0, "Stopped at the timeout_seconds of 1 it asked for."},
		{"a person canceled it", 30 * time.Second, 0, canceled("canceling statement due to user request"), 0, ""},
		{"another failure of a capped call", 30 * time.Second, 600, &pgconn.PgError{Code: "23505"}, 30, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &conn{cfg: Config{ConnectionName: "shop", StatementTimeout: tc.timeout, User: "app", Host: "db.internal"}}
			err := c.bounded(context.Background(), tc.err, tc.seconds)
			var failed *FailedError
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, tc.capped, failed.TimeoutCappedBy)
			assert.Equal(t, tc.stopped, failed.Stopped)
			if tc.stopped == "" {
				assert.Equal(t, failed.Summary, err.Error())
			} else {
				assert.Equal(t, failed.Summary+". "+tc.stopped, err.Error())
			}
			assert.NotContains(t, err.Error(), "db.internal")
		})
	}
	c := &conn{cfg: Config{ConnectionName: "shop", StatementTimeout: time.Second}}
	var refused *RefusedError
	require.ErrorAs(t, c.bounded(context.Background(), refuse(errors.New("no")), 9), &refused, "a refusal ran nothing and is left as it is")
}

// Maintenance reads the tables of one schema by catalog (#3164), from a READ
// ONLY transaction.
func TestMaintainableTables(t *testing.T) {
	tx := &fakeTx{statements: map[string]fakeStatement{maintainableSQL: {
		fields: []pgconn.FieldDescription{{Name: "relname"}}, rows: [][]any{{"items"}, {"orders"}}, tag: "SELECT 2",
	}}}
	tk := liveToolkit(&fakeSession{}, baseConfig())
	tk.connections["shop"].begin = func(_ context.Context, o pgx.TxOptions) (pgx.Tx, error) { tx.opts = o; return tx, nil }
	got, err := tk.MaintainableTables(context.Background(), "shop", "shop_dev", "")
	require.NoError(t, err)
	assert.Equal(t, []string{"items", "orders"}, got)
	assert.Equal(t, pgx.ReadOnly, tx.opts.AccessMode)
	require.Len(t, tx.queries, 1)
	assert.Equal(t, []any{"shop_dev", ""}, tx.queries[0].args, "the schema and the table are bound")

	_, err = tk.MaintainableTables(context.Background(), "nope", "shop_dev", "")
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	tx.statements[maintainableSQL] = fakeStatement{execErr: errors.New("reset")}
	_, err = tk.MaintainableTables(context.Background(), "shop", "shop_dev", "")
	var failed *FailedError
	require.ErrorAs(t, err, &failed)
}
