//go:build integration

package closeddays_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/worklog/closeddays"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

// inTx commits what do did.
func inTx(t *testing.T, db *sql.DB, do func(ctx context.Context, tx *sql.Tx) error) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, do(t.Context(), tx))
	require.NoError(t, tx.Commit())
}

// TestTheLatestDayOfAProjectAndThoseAboveCountsRealDB (#3737).
func TestTheLatestDayOfAProjectAndThoseAboveCountsRealDB(t *testing.T) {
	w := logtest.New(t)
	log := w.Time().ID
	set := func(in, day, by string) {
		inTx(t, w.DB, func(ctx context.Context, tx *sql.Tx) error {
			return closeddays.Set(ctx, tx, in, log, closeddays.Close{UpTo: day, By: by})
		})
	}
	read := func() closeddays.Closes {
		of, err := closeddays.Of(t.Context(), w.DB, []string{logtest.Website, logtest.Shop, logtest.Harbor})
		require.NoError(t, err)
		return of
	}
	assert.Empty(t, read())

	set(logtest.Website, "2027-01-15", logtest.Dana.Email)
	set(logtest.Shop, "2027-01-10", logtest.Olu.Email)
	of := read()
	assert.NotContains(t, of, logtest.Harbor)
	assert.False(t, of[logtest.Website][log].Above)
	below := of[logtest.Shop][log]
	assert.Equal(t, []any{"2027-01-15", logtest.Dana.Email, true}, []any{below.UpTo, below.By, below.Above}, "the project above closed more")
	assert.NotNil(t, of.Covers(logtest.Shop, log, "2027-01-15"))
	assert.Nil(t, of.Covers(logtest.Shop, log, "2027-01-16"))
	assert.Nil(t, of.Covers(logtest.Shop, "another", "2027-01-01"))
	assert.Nil(t, of.Covers(logtest.Harbor, log, "2027-01-01"))

	set(logtest.Shop, "2027-01-18", logtest.Olu.Email)
	below = read()[logtest.Shop][log]
	assert.Equal(t, []any{"2027-01-18", logtest.Olu.Email, false}, []any{below.UpTo, below.By, below.Above}, "its own close is the later one")

	for _, want := range []string{"2027-01-18", ""} {
		inTx(t, w.DB, func(ctx context.Context, tx *sql.Tx) error {
			was, err := closeddays.Clear(ctx, tx, logtest.Shop, log)
			assert.Equal(t, want, was)
			return err
		})
	}
	assert.Equal(t, "2027-01-15", read()[logtest.Shop][log].UpTo, "what the project above closed stays")
}

// TestACloseWaitsForTheEntriesBeingSavedRealDB (#3737): entries are saved beside
// each other, and a close of their logbook starts when the last of them ended.
func TestACloseWaitsForTheEntriesBeingSavedRealDB(t *testing.T) {
	w := logtest.New(t)
	saving := make([]*sql.Tx, 2)
	for i := range saving {
		tx, err := w.DB.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		require.NoError(t, closeddays.Hold(t.Context(), tx, "log_b", "log_a", "log_b"))
		saving[i] = tx
	}
	inTx(t, w.DB, func(ctx context.Context, tx *sql.Tx) error { return closeddays.HoldToChange(ctx, tx, "log_c") })

	closed := make(chan error, 1)
	go func() {
		tx, err := w.DB.BeginTx(context.Background(), nil)
		if err == nil {
			err = closeddays.HoldToChange(context.Background(), tx, "log_a")
			_ = tx.Rollback()
		}
		closed <- err
	}()
	waits := func() bool {
		var n int
		err := w.DB.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n)
		return err == nil && n == 1
	}
	require.Eventually(t, waits, 30*time.Second, 10*time.Millisecond)
	require.NoError(t, saving[0].Commit())
	assert.True(t, waits(), "one entry is still being saved")
	require.NoError(t, saving[1].Commit())
	require.NoError(t, <-closed)
}

// TestClosedDaysThatCannotBeReadAreAnErrorRealDB (#3737): never open days.
func TestClosedDaysThatCannotBeReadAreAnErrorRealDB(t *testing.T) {
	w := logtest.New(t)
	tx, err := w.DB.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	ctx := t.Context()
	_, err = closeddays.Of(ctx, tx, []string{logtest.Website})
	require.ErrorIs(t, err, sql.ErrTxDone)
	require.ErrorIs(t, closeddays.Hold(ctx, tx, "log_a"), sql.ErrTxDone)
	require.ErrorIs(t, closeddays.HoldToChange(ctx, tx, "log_a"), sql.ErrTxDone)
	require.ErrorIs(t, closeddays.Set(ctx, tx, logtest.Website, "log_a", closeddays.Close{UpTo: "2027-01-15", By: logtest.Dana.Email}), sql.ErrTxDone)
	_, err = closeddays.Clear(ctx, tx, logtest.Website, "log_a")
	require.ErrorIs(t, err, sql.ErrTxDone)
}
