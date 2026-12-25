//go:build integration

package connhealth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// What could not be written is written with the next.
func TestAStateWaitsForTheDatabase_RealDB(t *testing.T) {
	db := testdb.New(t)
	rename := func(from, to string) {
		_, err := db.ExecContext(t.Context(), "ALTER TABLE "+from+" RENAME TO "+to)
		require.NoError(t, err)
	}
	k := NewKeeper(Store{DB: db})
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	require.NoError(t, k.flush(t.Context()), "nothing was found yet")
	k.Note("api", "billing", connstate.Observation{State: connstate.Healthy, At: at})
	k.Note("api", "crm", connstate.Observation{State: connstate.Healthy, At: at})
	rename("connection_states", "away")
	require.Error(t, k.flush(t.Context()))
	k.Note("api", "billing", connstate.Observation{State: connstate.AuthFailed, Reason: "http_401", At: at.Add(time.Minute)})
	require.Error(t, k.flush(t.Context()))
	rename("away", "connection_states")
	k.Start(t.Context())
	k.Stop()

	read := func(name string) (state string, found, answered time.Time) {
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT state, found_at, answered_at FROM connection_states WHERE kind = 'api' AND name = $1`, name).Scan(&state, &found, &answered))
		return state, found, answered
	}
	state, found, answered := read("billing")
	assert.Equal(t, connstate.AuthFailed, state)
	assert.WithinDuration(t, at.Add(time.Minute), found, 0)
	assert.WithinDuration(t, at, answered, 0)
	state, _, answered = read("crm")
	assert.Equal(t, connstate.Healthy, state)
	assert.WithinDuration(t, at, answered, 0)
}
