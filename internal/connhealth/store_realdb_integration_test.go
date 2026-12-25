//go:build integration

package connhealth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestWhatCallsAndTestsFindIsKept_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	store := Store{DB: db}
	now := time.Now().UTC().Truncate(time.Microsecond)
	id := ID{"api", "maps"}
	_, err := db.ExecContext(ctx, `INSERT INTO connection_instances (kind, name, config) VALUES ('api', 'maps', '{}')`)
	require.NoError(t, err)

	keeper := NewKeeper(store)
	keeper.Note("api", "maps", connstate.Observation{State: connstate.Healthy, Reason: "http_2xx", At: now.Add(-time.Hour)})
	keeper.Note("api", "maps", connstate.Observation{State: connstate.Unreachable, Reason: "timeout", At: now.Add(-time.Minute)})
	keeper.Note("trino", "maps", connstate.Observation{State: connstate.Unreachable, Reason: "timeout", At: now})
	keeper.Start(ctx)
	keeper.Stop()
	all, err := store.All(ctx)
	require.NoError(t, err)
	assert.Equal(t, connstate.Unreachable, all[id].State)
	assert.WithinDuration(t, now.Add(-time.Hour), all[id].AnsweredAt, time.Millisecond, "the answer before the failure is still known")
	assert.True(t, all[ID{"trino", "maps"}].AnsweredAt.IsZero(), "never answered")

	require.NoError(t, store.SaveTest(ctx, id, Test{At: now, Refused: true, Error: "HTTP 401", By: "dana@example.com"}))
	require.NoError(t, store.SaveTest(ctx, id, Test{At: now.Add(-time.Second), OK: true}), "an older test that finishes later")
	require.NoError(t, store.save(ctx, map[ID]seen{id: {last: connstate.Observation{State: connstate.Healthy, At: now.Add(-30 * time.Second)}}}))
	all, err = store.All(ctx)
	require.NoError(t, err)
	assert.Equal(t, connstate.AuthFailed, all[id].State, "the newest finding stands")
	require.NotNil(t, all[id].Test)
	assert.Equal(t, "HTTP 401", all[id].Test.Error)
	assert.True(t, all[id].Test.Refused)

	_, err = db.ExecContext(ctx, `DELETE FROM connection_instances WHERE name = 'maps'`)
	require.NoError(t, err)
	all, err = store.All(ctx)
	require.NoError(t, err)
	assert.NotContains(t, all, id, "a connection made later under the name does not begin with this")
}

func TestSignInsAreReadWithoutATokensValue_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	now := time.Now().UTC()
	for _, stmt := range []string{
		`INSERT INTO connection_oauth_tokens (connection_kind, connection_name, access_token, refresh_token, authenticated_by, authenticated_at, updated_at, refresh_expires_at)
			VALUES ('mcp', 'chat', 'sealed-a', 'sealed-r', 'dana@example.com', NOW() - INTERVAL '2 days', NOW(), NOW() + INTERVAL '2 days')`,
		`INSERT INTO connection_auth_events (connection_kind, connection_name, event_type, actor, idp_host, detail, occurred_at) VALUES
			('api', 'shop', 'refresh_failed_revoked', 'system', 'login.example.com', '{"idp_error_code":"invalid_grant"}', NOW() - INTERVAL '2 minutes'),
			('api', 'shop', 'token_deleted_revoked', 'system', 'login.example.com', '{"reason":"invalid_grant"}', NOW() - INTERVAL '1 minutes'),
			('api', 'shop', 'connect_started', 'dana@example.com', 'login.example.com', '{}', NOW())`,
		`INSERT INTO graphql_connection_schemas (connection, schema_hash, sdl_gzip, read_error) VALUES ('orders', 'h', '', 'refused')`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	store := Store{DB: db}
	conns := []SignsIn{{ID: ID{"mcp", "chat"}}, {ID: ID{"api", "shop"}}}
	told, err := store.EndingSignIns(ctx, conns, now)
	require.NoError(t, err)
	assert.Empty(t, told, "an end that may move with the next renewal")
	_, err = db.ExecContext(ctx, `UPDATE connection_states SET sign_in_ends_since = NOW() - INTERVAL '2 days'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE connection_oauth_tokens SET authenticated_at = NOW() - INTERVAL '30 days'`)
	require.NoError(t, err)
	told, err = store.EndingSignIns(ctx, conns, now)
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.Equal(t, "dana@example.com", told[ID{"mcp", "chat"}].By)
	told, err = store.EndingSignIns(ctx, conns, now)
	require.NoError(t, err)
	assert.Empty(t, told, "people are told of an end once")
	got, err := store.SignIns(ctx, []SignsIn{{ID: ID{"mcp", "chat"}}, {ID: ID{"api", "shop"}}, {ID: ID{"api", "new"}}}, now)
	require.NoError(t, err)
	assert.Equal(t, SignInOK, got[ID{"mcp", "chat"}].State)
	assert.True(t, got[ID{"mcp", "chat"}].EndsSoon)
	assert.Equal(t, "dana@example.com", got[ID{"mcp", "chat"}].By)
	shop := got[ID{"api", "shop"}]
	assert.Equal(t, SignInEnded, shop.State, "a sign-in somebody only began changes nothing")
	assert.Equal(t, "invalid_grant", shop.Reason)
	assert.Equal(t, "login.example.com", shop.Service)
	assert.Equal(t, SignInNever, got[ID{"api", "new"}].State)

	schemas, err := store.Schemas(ctx)
	require.NoError(t, err)
	assert.Equal(t, Schema{Held: true, Error: "refused"}, schemas["orders"])
}
