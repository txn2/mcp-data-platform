//go:build integration

package callsent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestWhatACallSent_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	record := func(event, params string, kept bool) string {
		_, err := db.ExecContext(ctx, `INSERT INTO audit_logs (id, timestamp, user_id, tool_name, parameters, success, created_date) VALUES ($1, NOW(), 'sam', 'api_invoke_endpoint', $2, TRUE, CURRENT_DATE)`, event, params)
		require.NoError(t, err)
		var id string
		require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO call_records (event_id, kind, tool_name, arguments_not_kept) VALUES ($1, 'api', 'api_invoke_endpoint', $2) RETURNING id::text`, event, !kept).Scan(&id))
		return id
	}
	const template = "/orders/{order_id}"
	sent := record("e1", `{"path_params":{"order_id":"10482"},"headers":{"Authorization":"[REDACTED]"},"body":{"note":"call back"}}`, true)
	unkept := record("e2", `{"path_params":{"order_id":"1"}}`, false)
	bare := record("e3", `{"path":"/orders/77"}`, true)
	r := Reader{DB: db}
	want := &Values{Path: map[string]string{"order_id": "10482"}, Query: map[string]any{}, Headers: map[string]any{}, Body: map[string]any{"note": "call back"}}
	got, err := r.Of(ctx, sent, template)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	for _, id := range []string{unkept, "not an id", "11111111-1111-1111-1111-111111111111"} {
		got, err = r.Of(ctx, id, template)
		require.NoError(t, err)
		assert.Nil(t, got, id)
	}

	path, raw, err := r.Keep(ctx, sent, "", "")
	require.NoError(t, err)
	assert.Empty(t, path)
	assert.NotContains(t, string(raw), "REDACTED")
	want.Query, want.Headers = nil, nil
	assert.Equal(t, want, Kept(raw, sent, template))
	path, raw, err = r.Keep(ctx, bare, "/orders/77", template)
	require.NoError(t, err)
	assert.Equal(t, "/orders/77", path)
	assert.Equal(t, map[string]string{"order_id": "77"}, Kept(raw, bare, template).Path)
	secret := record("e4", `{"path":"/reset/not-for-print"}`, true)
	path, raw, err = r.Keep(ctx, secret, "/reset/not-for-print", "/reset/{token}")
	require.NoError(t, err)
	assert.Empty(t, path)
	assert.NotContains(t, string(raw), "not-for-print")
	path, raw, err = r.Keep(ctx, unkept, "/orders/1", template)
	require.NoError(t, err)
	assert.Empty(t, path)
	assert.NotContains(t, string(raw), "path_params", "what is not kept is not published")
}
