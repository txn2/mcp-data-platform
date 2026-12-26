//go:build integration

package gqluse

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestWhatUsesAnOperation_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	const script = "11111111-1111-4111-8111-111111111111"
	for _, stmt := range []string{
		`INSERT INTO scripts (id, name, display_name, source_code) VALUES ('` + script + `', 'notes', 'Notes of a day',
			'platform.graphql("crm", "query { notes(customer: 1) { text } }")')`,
		`INSERT INTO scripts (name, source_code) VALUES ('other', 'platform.graphql("shop", "query { notes(customer: 1) { text } }")')`,
		`INSERT INTO script_endpoints (script_id, name, methods, path, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit) VALUES ('` + script + `', 'daily', '{GET}', '/', 'authenticated', 10, 1, 1, 0, 0)`,
		"INSERT INTO prompts (name, content, scope, owner_email) VALUES ('ask', 'Call `notes` on crm.', 'global', 'sam@example.com')",
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	ops := []gqlschema.Operation{{ID: "query:notes", Path: []string{"notes"}}, {ID: "query:deals", Path: []string{"deals"}}}
	got, err := Reader{DB: db}.Of(ctx, "crm", ops)
	require.NoError(t, err)
	require.Len(t, got, 1)
	names := []string{}
	for _, c := range got["query:notes"] {
		names = append(names, c.Kind+" "+c.Name)
	}
	assert.Equal(t, []string{"endpoint daily", "prompt ask", "script Notes of a day"}, names)
	none, err := Reader{}.Of(ctx, "crm", ops)
	require.NoError(t, err)
	assert.Empty(t, none)
}
