//go:build integration

package scriptstore

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestSaveFromAnOlderVersion_RealDB is two people saving the same automation
// (#3406, #3419): the one who saw the older version is told who was first.
func TestSaveFromAnOlderVersion_RealDB(t *testing.T) {
	s := New(testdb.New(t))
	ctx := t.Context()
	sc := &script.Script{Name: "stock", OwnerEmail: "jane@example.com", Source: "def main():\n    return 1\n", Enabled: true, Status: script.StatusActive}
	require.NoError(t, s.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	seen := basedon.With(ctx, "1")

	first := *sc
	first.Source = "def main():\n    return 2\n"
	require.NoError(t, s.UpdateWithVersion(seen, &first, script.Author{Email: "sam@example.com"}))

	second := *sc
	second.Description = "mine"
	err := s.UpdateWithVersion(basedon.With(ctx, "1"), &second, script.Author{Email: "jane@example.com"})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, "sam@example.com", stale.By)
	assert.False(t, stale.At.IsZero())
	now, err := s.GetByID(ctx, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, now.Version)
	assert.Empty(t, now.Description)
	assert.Contains(t, now.Source, "return 2")
}

// A link somebody shortened is an automation that is not there, not a failure
// of the platform.
func TestGetByID_AnIDNothingCanHave_RealDB(t *testing.T) {
	sc, err := New(testdb.New(t)).GetByID(t.Context(), "3f0c6c1e")
	require.NoError(t, err)
	assert.Nil(t, sc)
}

// A schedule says when a person changed it, not when it last ran (#3400).
func TestScheduleChangedAt_RealDB(t *testing.T) {
	db := testdb.New(t)
	s, ctx := New(db), t.Context()
	sc := &script.Script{Name: "stock", OwnerEmail: "jane@example.com", Source: "def main():\n    return 1\n", Enabled: true, Status: script.StatusActive}
	require.NoError(t, s.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	var id string
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO script_schedules (script_id, cron_spec, timezone, params, next_run_at) VALUES ($1, '0 7 * * *', 'UTC', '{}', NOW()) RETURNING id`, sc.ID).Scan(&id))
	aged := func() (old bool) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT changed_at < NOW() - INTERVAL '1 hour' FROM script_schedules WHERE id = $1`, id).Scan(&old))
		return old
	}
	assert.False(t, aged(), "a new one changed now")
	_, err := db.ExecContext(ctx, `UPDATE script_schedules SET changed_at = NOW() - INTERVAL '1 day' WHERE id = $1`, id)
	require.NoError(t, err)
	var next time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT next_run_at FROM script_schedules WHERE id = $1`, id).Scan(&next))
	moved, err := s.AdvanceSchedule(ctx, script.ScheduleAdvance{ID: id, From: next, Next: next.AddDate(0, 0, 1), Fired: next})
	require.NoError(t, err)
	assert.True(t, moved)
	assert.True(t, aged(), "a run is no change")
	_, err = db.ExecContext(ctx, `UPDATE script_schedules SET enabled = FALSE WHERE id = $1`, id)
	require.NoError(t, err)
	assert.False(t, aged())
}
