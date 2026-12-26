//go:build integration

package envfacts

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	dana = "dana@example.com"
	sam  = "sam@example.com"
)

func exec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), statement, args...)
	require.NoError(t, err)
}

func seed(t *testing.T) *sql.DB {
	t.Helper()
	db := testdb.New(t)
	for _, name := range []string{"shop", "billing"} {
		exec(t, db, `INSERT INTO applications (id, name, connection, schema_name, owner_email, created_by) VALUES ('app_'||$1, $1, 'orders', $1, $2, $2)`, name, dana)
	}
	for i, e := range []string{"dev", "prod"} {
		exec(t, db, `INSERT INTO application_environments (application_id, name, position, release, schema_name) VALUES ('app_shop', $1, $2, 0, $3)`,
			e, i, map[string]string{"dev": "shop_dev", "prod": ""}[e])
	}
	exec(t, db, `INSERT INTO application_releases (application_id, number, action, note, created_by, by_agent, created_at, changes) VALUES
		('app_shop', 1, 'release', 'First', $1, FALSE, NOW() - INTERVAL '3 days', '{}'),
		('app_shop', 2, 'release', 'Delivery notes', $2, TRUE, NOW() - INTERVAL '2 days', '{"decided_by":"dana@example.com allowed it"}'),
		('app_shop', 3, 'rollback', '', $1, FALSE, NOW() - INTERVAL '1 day', '{"applied":[4]}'),
		('app_billing', 1, 'release', 'Hidden elsewhere', $2, FALSE, NOW(), '{}')`, dana, sam)
	exec(t, db, `UPDATE application_environments SET release = CASE name WHEN 'dev' THEN 2 ELSE 1 END WHERE application_id = 'app_shop'`)
	exec(t, db, `INSERT INTO application_moves (application_id, environment, action, from_release, to_release, actor) VALUES ('app_shop', 'prod', 'promote', 0, 1, $1)`, sam)
	return db
}

func TestEnvironments_RealDB(t *testing.T) {
	db, ctx := seed(t), context.Background()
	exec(t, db, `INSERT INTO appdb_migrations (connection, schema_name, version, name, up_sql, checksum) VALUES ('orders', 'shop', 4, 'add notes', 'SELECT 1', 'x')`)
	event := func(schema, what string) {
		exec(t, db, `INSERT INTO appdb_migration_events (connection, schema_name, version, event, actor, detail) VALUES ('orders', $1, 4, $2, $3, 'x')`,
			schema, what, dana+" (application shop)")
	}
	event("shop_dev", "failed")
	event("shop", "failed")
	event("shop", "applied")
	got, err := Environments(ctx, db, "app_shop")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "dev", got[0].Name)
	require.NotNil(t, got[0].Moved)
	assert.Equal(t, "release", got[0].Moved.Action)
	assert.True(t, got[0].Moved.ByAgent)
	require.NotNil(t, got[0].Failed)
	assert.Equal(t, FailedMigration{Version: 4, Name: "add notes", By: dana, At: got[0].Failed.At}, *got[0].Failed)
	assert.Equal(t, "promote", got[1].Moved.Action)
	assert.Equal(t, sam, got[1].Moved.By)
	assert.Nil(t, got[1].Failed, "a migration applied since")
	assert.Nil(t, got[1].Waiting)

	exec(t, db, `INSERT INTO approval_requests (id, subject_kind, purpose, application_id, target, source_sha256, requester_email, version, call_rendering) VALUES
		('apr_1', 'application_environment', 'application_release', 'app_shop', 'prod', 'x', $1, 0, 'Promote?')`, dana)
	got, err = Environments(ctx, db, "app_shop")
	require.NoError(t, err)
	require.NotNil(t, got[1].Waiting)
	assert.Equal(t, "Promote?", got[1].Waiting.Question)
	got[1].ToldTo(false)
	assert.Nil(t, got[1].Waiting)
	got[0].ToldTo(false)
	assert.Empty(t, got[0].Failed.Name)

	exec(t, db, `UPDATE application_environments SET release = 0`)
	got, err = Environments(ctx, db, "app_shop")
	require.NoError(t, err)
	assert.Nil(t, got[0].Moved, "an environment that runs no release")

	event("billing", "applied")
	event("billing", "failed")
	failing, err := Failing(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, map[string][]Failure{
		"app_shop":    {{Environment: "dev", Version: 4}},
		"app_billing": {{Version: 4}}, // it has no environments
	}, failing)
	event("shop_dev", "reverted")
	event("billing", "applied")
	failing, err = Failing(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, failing, "something ran there since")
}
