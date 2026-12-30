//go:build integration

package envfacts

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// TestLagOf_RealDB (#3707): seed's shop has releases 1 and 2 and a rollback, 3.
func TestLagOf_RealDB(t *testing.T) {
	db, ctx := seed(t), context.Background()
	exec(t, db, `UPDATE application_releases SET migration_version = number + 1, restored = CASE number WHEN 3 THEN 1 ELSE 0 END WHERE application_id = 'app_shop'`)
	exec(t, db, `INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'web', $1, $1)`, dana)
	for v := 1; v <= 4; v++ {
		exec(t, db, `INSERT INTO appdb_migrations (connection, schema_name, version, name, up_sql, checksum) VALUES ('orders', 'shop', $1, 'm', 'SELECT 1', 'x')`, v)
	}
	event := func(schema string, version int, what string) {
		exec(t, db, `INSERT INTO appdb_migration_events (connection, schema_name, version, event) VALUES ('orders', $1, $2, $3)`, schema, version, what)
	}
	for v := 1; v <= 3; v++ {
		event("shop_dev", v, "applied")
	}
	read := func(from, to int) application.EnvLag {
		t.Helper()
		got, err := LagOf(ctx, db, application.EnvPlaces{ApplicationID: "app_shop", SiteID: "s1", From: "dev", To: "prod", FromRelease: from, ToRelease: to})
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, application.EnvLag{From: 2, Missing: []int{1, 2, 3}}, read(2, 0), "never released there, and the site neither; migration 4 is in no release yet")

	event("shop", 1, "applied")
	event("shop", 2, "applied")
	event("shop", 2, "reverted")
	exec(t, db, `INSERT INTO site_deployments (site_id, environment, action, to_release, actor, created_at) VALUES ('s1', 'prod', 'promote', 1, $1, NOW() - INTERVAL '47 hours')`, dana)
	assert.Equal(t, application.EnvLag{From: 2, To: 1, Then: 2, Missing: []int{2, 3}}, read(2, 1), "one taken back is not applied")
	assert.Equal(t, 1, read(2, 3).To, "a rollback runs the release it restored")

	exec(t, db, `UPDATE applications SET schema_adopted_version = 3 WHERE id = 'app_shop'`)
	assert.Empty(t, read(2, 1).Missing, "what the schema had when the application took it on is there")
	exec(t, db, `UPDATE applications SET schema_name = '', connection = '' WHERE id = 'app_shop'`)
	assert.Empty(t, read(2, 1).Missing, "no schema, no migrations")
	_, err := LagOf(ctx, db, application.EnvPlaces{})
	require.NoError(t, err)
}
