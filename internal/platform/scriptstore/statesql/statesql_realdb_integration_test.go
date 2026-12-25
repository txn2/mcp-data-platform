//go:build integration

package statesql

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A change by hand keeps what it replaced, names who made it, and is refused
// when it began from an older revision (#3420).
func TestSetByHand_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), t.Context()
	var id string
	require.NoError(t, db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ('sync', 'jane@example.com') RETURNING id::text`).Scan(&id))

	_, found, err := Replaced(ctx, db, id)
	require.NoError(t, err)
	assert.False(t, found, "nothing was changed by hand")

	first, err := Set(basedon.With(ctx, "0"), db, id, map[string]any{"day": "1"}, "jane@example.com")
	require.NoError(t, err)
	assert.Equal(t, int64(1), first.Revision)
	_, found, err = Replaced(ctx, db, id)
	require.NoError(t, err)
	assert.False(t, found, "there was nothing before the first one")

	tx, err := db.Begin()
	require.NoError(t, err)
	rev, err := WriteRun(ctx, tx, RunWrite{ScriptID: id, RunID: "dpx_1", Read: 1, Value: map[string]any{"day": "2"}})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	assert.Equal(t, int64(2), rev)

	var stale *basedon.StaleError
	_, err = Set(basedon.With(ctx, "1"), db, id, map[string]any{"day": "9"}, "jane@example.com")
	require.ErrorAs(t, err, &stale, "a run saved in between")

	_, err = Set(basedon.With(ctx, "2"), db, id, map[string]any{}, "sam@example.com")
	require.NoError(t, err)
	was, found, err := Replaced(ctx, db, id)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, map[string]any{"day": "2"}, was.Value)
	assert.Equal(t, int64(2), was.Revision)
	assert.Equal(t, "sam@example.com", was.UpdatedBy)

	tx, err = db.Begin()
	require.NoError(t, err)
	_, err = WriteRun(ctx, tx, RunWrite{ScriptID: id, RunID: "dpx_2", Read: 3, Value: map[string]any{"day": "3"}})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	was, found, err = Replaced(ctx, db, id)
	require.NoError(t, err)
	assert.True(t, found && was.Value["day"] == "2", "a run leaves it, so it can still be put back")

	now, err := Set(ctx, db, id, was.Value, "sam@example.com")
	require.NoError(t, err)
	assert.Equal(t, "2", now.Value["day"])
}
