//go:build integration

package callrecord_test

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestInsert_RealDB_ACallIsCatalogedWhateverItsText: a statement too long for
// the index reuse is matched on, and one with a character PostgreSQL does not
// store, are cataloged as they were run, and a run of the same statement again
// is credited (#3721).
func TestInsert_RealDB_ACallIsCatalogedWhateverItsText(t *testing.T) {
	db := testdb.New(t)
	store := callrecord.NewPostgresStore(db, callrecord.Config{})
	random := make([]byte, 8000)
	_, err := rand.Read(random)
	require.NoError(t, err)
	for name, tt := range map[string]struct{ statement, kept string }{
		"a long statement": {"SELECT '" + hex.EncodeToString(random) + "'", "SELECT '" + hex.EncodeToString(random) + "'"},
		"a NUL":            {"SELECT 'a\x00b'", "SELECT 'a\uFFFDb'"},
	} {
		t.Run(name, func(t *testing.T) {
			at := time.Now().UTC()
			first := callrecord.Record{
				EventID: name, Kind: callrecord.KindSQL, ToolName: "trino_query", Connection: "warehouse", Statement: tt.statement,
				UserID: "ann", SessionID: "one " + name, Success: true, CreatedAt: at.Add(-time.Hour),
			}
			require.NoError(t, store.Insert(t.Context(), first))
			var id, kept string
			require.NoError(t, db.QueryRowContext(t.Context(), `SELECT id, statement FROM call_records WHERE event_id = $1`, name).Scan(&id, &kept))
			assert.Equal(t, tt.kept, kept)

			require.NoError(t, store.RecordFetch(t.Context(), id, callrecord.Fetcher{SessionID: "two", UserID: "ben"}))
			again := first
			again.EventID, again.SessionID, again.UserID, again.CreatedAt = name+" again", "two", "ben", at.Add(time.Hour)
			require.NoError(t, store.Insert(t.Context(), again))
			credited, err := store.CreditReuse(t.Context(), again)
			require.NoError(t, err)
			assert.Equal(t, 1, credited)
		})
	}
}
