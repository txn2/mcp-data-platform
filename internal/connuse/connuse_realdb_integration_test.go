//go:build integration

package connuse

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestEverythingThatUsesAConnection_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	const script = "11111111-1111-4111-8111-111111111111"
	for _, stmt := range []string{
		`INSERT INTO scripts (id, name, display_name, source_code) VALUES ('` + script + `', 'weekly', 'Weekly sales',
			'rows = platform.query("SELECT id FROM lake.shop.orders", connection="warehouse")')`,
		`INSERT INTO scripts (name, source_code) VALUES ('other', 'title = "warehouse"')`,
		`INSERT INTO script_endpoints (script_id, name, methods, path, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit) VALUES ('` + script + `', 'sales', '{GET}', '/', 'authenticated', 10, 1, 1, 0, 0)`,
		`INSERT INTO call_handlers (script_id, kind, connection, operations) VALUES ('` + script + `', 'watch', 'warehouse', '{query}')`,
		`INSERT INTO prompts (name, content, scope, owner_email) VALUES
			('shared', 'Read the warehouse connection.', 'global', 'sam@example.com'),
			('own', 'Read the warehouse connection.', 'personal', 'dana@example.com'),
			('of-sam', 'Read the warehouse connection.', 'personal', 'sam@example.com')`,
		`INSERT INTO gateway_enrichment_rules (id, connection_name, tool_name, name, when_predicate, enrich_action, merge_strategy)
			VALUES ('r1', 'crm', 'crm__get', 'Add the region', '{}', '{"source":"trino","operation":"query","parameters":{"connection":"warehouse"}}', '{}')`,
		`INSERT INTO webhook_sources (name, auth, config, connection_name) VALUES ('orders', '{}', '{}', 'warehouse')`,
		`INSERT INTO webhook_sources (name, auth, config, connection_name) VALUES ('rows', '{}', '{"postgres":{"connection":"shopdb"}}', 'lake')`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	got, err := Finder{DB: db}.Of(ctx, Connection{Kind: "trino", Name: "warehouse"}, "Dana@example.com")
	require.NoError(t, err)
	names := []string{}
	for _, u := range got.Data {
		names = append(names, u.Kind+" "+u.Name)
	}
	assert.Equal(t, []string{
		"automation Weekly sales", "endpoint sales", "handler Weekly sales", "webhook_source orders", "enrichment_rule Add the region", "prompt own", "prompt shared",
	}, names)
	assert.True(t, got.Data[0].Reads)
	assert.False(t, got.Data[0].Writes)
	assert.Equal(t, "/portal/automations/"+script, got.Data[0].Href)
	assert.Equal(t, 1, got.Hidden, "another person's own prompt is a number")
	assert.Equal(t, 8, got.Total)

	got, err = Finder{DB: db}.Of(ctx, Connection{Kind: "appdb", Name: "shopdb"}, "dana@example.com")
	require.NoError(t, err)
	require.Len(t, got.Data, 1)
	assert.Equal(t, "/portal/admin/webhooks/rows", got.Data[0].Href)
}
