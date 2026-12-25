//go:build integration

package apiknowledge

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestSettingsAndUpdates_RealDB (#3459): a change of the settings that began
// from an older state is refused with who changed them since, and an update
// that was decided says who did it.
func TestSettingsAndUpdates_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	s := &Store{DB: db}
	for _, id := range []string{"shop", "crm"} {
		_, err := db.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, version, display_name) VALUES ($1, $1, '1', $1)`, id)
		require.NoError(t, err)
	}
	url := "https://kb.example/shop.zip?key=k"
	require.NoError(t, s.Put(ctx, "shop", Settings{URL: &url, Hold: true, Interval: 86400}, "ana@example.com"))
	first, err := s.Get(ctx, "shop")
	require.NoError(t, err)
	assert.NotNil(t, first.NextCheckAt)

	require.NoError(t, s.Put(basedon.With(ctx, first.Revision()), "shop", Settings{Interval: 0}, "ben@example.com"))
	second, err := s.Get(ctx, "shop")
	require.NoError(t, err)
	assert.Nil(t, second.NextCheckAt, "one that is never looked at has no next look")
	assert.NotEqual(t, first.Revision(), second.Revision())
	assert.Equal(t, url, second.URL)
	require.NoError(t, s.Record(ctx, "shop", Outcome{Result: ResultUnchanged}))
	require.NoError(t, s.Put(ctx, "shop", Settings{Interval: 3600}, "ben@example.com"))
	second, err = s.Get(ctx, "shop")
	require.NoError(t, err)
	assert.WithinDuration(t, second.LastCheckedAt.Add(time.Hour), *second.NextCheckAt, time.Second, "the next look is an hour after the last, not at the time planned before")
	var stale *basedon.StaleError
	require.ErrorAs(t, s.Put(basedon.With(ctx, first.Revision()), "shop", Settings{Hold: true}, "ana@example.com"), &stale)
	assert.Equal(t, "ben@example.com", stale.By)
	_, err = s.Delete(basedon.With(ctx, first.Revision()), "shop")
	require.ErrorAs(t, err, &stale)

	id, err := s.AddChange(ctx, Change{
		Catalog: "shop", Status: ChangePending, Trigger: TriggerManual,
		Report: Report{Pages: []ItemChange{{Name: "limits", Title: "Limits", Change: Changed}}},
	}, &Archive{}, "")
	require.NoError(t, err)
	require.NoError(t, s.Decide(ctx, "shop", id, Verdict{Status: ChangeDiscarded, By: "ben@example.com"}, nil))
	one, err := s.Update(ctx, "shop", id)
	require.NoError(t, err)
	assert.Equal(t, ChangeDiscarded, one.Status)
	assert.Equal(t, "ben@example.com", one.DecidedBy)
	assert.NotNil(t, one.DecidedAt)
	assert.Equal(t, "Limits", one.Report.Pages[0].Title)
	_, err = s.Update(ctx, "crm", id)
	require.ErrorIs(t, err, ErrNotFound, "an update belongs to its catalog")

	removed, err := s.Delete(ctx, "shop")
	require.NoError(t, err)
	assert.True(t, removed)
}

// Two administrators decide on one update at once (#3584): the second waits
// until the first has applied it, and is told who decided. An update that came
// since is not decided in the place of the one that was read.
func TestTheFirstDecisionOnAnUpdateStands_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := &Store{DB: db}
	_, err := db.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, version, display_name) VALUES ('shop', 'shop', '1', 'shop')`)
	require.NoError(t, err)
	url := "https://kb.example/shop.zip"
	require.NoError(t, s.Put(ctx, "shop", Settings{URL: &url, Hold: true}, "ana@example.com"))
	held := func() string {
		id, err := s.AddChange(ctx, Change{Catalog: "shop", Status: ChangePending, Trigger: TriggerManual}, &Archive{}, "")
		require.NoError(t, err)
		return id
	}
	first := held()

	second := make(chan error, 1)
	applied := 0
	require.NoError(t, s.Decide(ctx, "shop", first, Verdict{Status: ChangeApplied, By: "ana@example.com"}, func(*Change) error {
		applied++
		go func() {
			second <- s.Decide(ctx, "shop", first, Verdict{Status: ChangeApplied, By: "ben@example.com"}, func(*Change) error { applied++; return nil })
		}()
		require.Eventually(t, func() bool {
			var waits bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waits)
			return err == nil && waits
		}, 10*time.Second, 5*time.Millisecond, "the second waits for the first")
		return nil
	}))
	var stale *basedon.StaleError
	require.ErrorAs(t, <-second, &stale)
	assert.Equal(t, 1, applied)
	assert.Equal(t, "ana@example.com", stale.By)
	assert.Equal(t, []string{first, ""}, []string{stale.Asked, stale.Current})

	next := held()
	require.ErrorAs(t, s.Decide(ctx, "shop", first, Verdict{Status: ChangeApplied, By: "ben@example.com"}, func(*Change) error { applied++; return nil }), &stale)
	assert.Equal(t, []string{first, next}, []string{stale.Asked, stale.Current})
	assert.Equal(t, 1, applied)
	require.ErrorIs(t, s.Decide(ctx, "shop", "kc_none", Verdict{Status: ChangeApplied}, nil), ErrNotFound)
	require.NoError(t, s.Decide(ctx, "shop", "", Verdict{Status: ChangeDiscarded, By: "ben@example.com"}, nil), "one that is not named is the one that waits")
	require.ErrorIs(t, s.Decide(ctx, "shop", "", Verdict{Status: ChangeDiscarded}, nil), ErrNotFound)
}
