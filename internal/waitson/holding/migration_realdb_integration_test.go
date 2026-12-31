//go:build integration

package holding

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/database/migrate"
)

// holdersVersion is the migration that keeps whose a request is (#3710).
const holdersVersion = 438

// TestMigrationRealDB brings requests that waited before the migration, and
// goes back and up again: the requests stay, waiting on whom the rules say.
func TestMigrationRealDB(t *testing.T) {
	db := testdb.New(t)
	back := func() {
		t.Helper()
		for {
			at, dirty, err := migrate.Version(db)
			require.NoError(t, err)
			require.False(t, dirty)
			if at < holdersVersion {
				return
			}
			require.NoError(t, migrate.Steps(db, -1))
		}
	}
	count := func(from string) (n int) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+from).Scan(&n))
		return n
	}
	back()
	exec(t, db, `INSERT INTO approval_requests (id, subject_kind, purpose, requester_email, source_sha256, version, call_tool, call_connection, calls_asked)
		VALUES ('apr_1', 'call', 'call_allowance', 'sam@example.com', 'x', 0, 'api_invoke_endpoint', 'mail', 1)`)
	exec(t, db, `INSERT INTO access_requests (id, target_type, target_id, requester_id, requester_email, owner_email, message, wanted, expires_at)
		VALUES ('ar_1', 'portal', '', 'u-sam', 'sam@example.com', '', '', 'viewer', NOW() + INTERVAL '30 days')`)

	require.NoError(t, migrate.Run(db))
	s := NewStore(db)
	for kind, id := range kinds {
		states, err := s.States(ctx, kind, []string{id})
		require.NoError(t, err)
		assert.Empty(t, states[id].Holder, "nobody has taken a request that waited before")
		ok, err := s.Change(ctx, kind, id, 0, Change{What: ChangeTaken, Holder: "ann@example.com", By: "ann@example.com"})
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = s.Remind(ctx, kind, id, "ann@example.com", "bea@example.com")
		require.NoError(t, err)
		require.True(t, ok)
	}
	// The release before deletes a request without knowing of its changes.
	exec(t, db, `DELETE FROM access_requests WHERE id = 'ar_1'`)
	assert.Equal(t, 1, count("waiting_holder_changes"))
	assert.Equal(t, 1, count("waiting_reminders"))

	back()
	assert.Equal(t, 1, count("approval_requests"), "the request itself stays")
	require.NoError(t, migrate.Run(db))
	assert.Zero(t, count("waiting_holder_changes"))
	assert.Zero(t, count("waiting_reminders"))
}
