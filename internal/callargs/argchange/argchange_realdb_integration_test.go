//go:build integration

package argchange

// The real-schema proof for the changes of keep_call_arguments (#3183): the
// table migration 000321 makes, written by a save and read back for the
// connection's page, oldest first and each connection its own.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestRealDB_ChangesReadBackOldestFirst(t *testing.T) {
	l := &Log{DB: testdb.New(t)}
	off, on := map[string]any{"keep_call_arguments": false}, map[string]any{}
	l.Saved(t.Context(), "translate", "pat@example.com", on, off)
	l.Saved(t.Context(), "translate", "pat@example.com", off, off)
	l.Saved(t.Context(), "letters", "lee@example.com", on, off)
	l.Saved(t.Context(), "translate", "lee@example.com", off, on)

	got, err := l.States(t.Context(), map[string]map[string]any{"translate": on, "letters": off, "orders": on})
	require.NoError(t, err)
	require.Len(t, got["translate"].Changes, 2, "a save that changes nothing records nothing")
	assert.Equal(t, []bool{false, true}, []bool{got["translate"].Changes[0].Kept, got["translate"].Changes[1].Kept})
	assert.Equal(t, "lee@example.com", got["translate"].Changes[1].By)
	assert.False(t, got["translate"].Changes[0].At.IsZero())
	assert.True(t, got["translate"].Kept)
	assert.False(t, got["letters"].Kept)
	assert.Len(t, got["letters"].Changes, 1)
	assert.Empty(t, got["orders"].Changes)
	assert.NotNil(t, got["orders"].Changes)
}

// A connection whose secrets no longer open still says whether it keeps what
// callers send: the setting is read by itself.
func TestRealDB_StoredReadsTheSettingAlone(t *testing.T) {
	db := testdb.New(t)
	l := &Log{DB: db}
	for name, config := range map[string]string{
		"off":   `{"base_url": "https://api.example.com", "credential": "sealed", "keep_call_arguments": false}`,
		"on":    `{"keep_call_arguments": true}`,
		"unset": `{"base_url": "https://api.example.com"}`,
	} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO connection_instances (kind, name, config) VALUES ('api', $1, $2)`, name, config)
		require.NoError(t, err)
	}
	for name, want := range map[string]map[string]any{
		"off": {"keep_call_arguments": false}, "on": {"keep_call_arguments": true}, "unset": {},
	} {
		got, err := l.Stored(t.Context(), name)
		require.NoError(t, err)
		assert.Equal(t, want, got, name)
	}
	_, err := l.Stored(t.Context(), "no such connection")
	assert.Error(t, err)
}
