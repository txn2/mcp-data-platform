//go:build integration

package appmove

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// endSessions ends every session of the database that holds an advisory lock,
// as a restart of the server does.
func endSessions(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND pid <> pg_backend_pid()
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`)
	require.NoError(t, err)
	require.NoError(t, rows.Close())
}

// One replica holds an application, the other is refused at once, and the
// steps of the first one's move are part of it.
func TestHold_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := On(advisorylock.New(db)), On(advisorylock.New(db))

	held, release, err := a.Hold(ctx, "app_1")
	require.NoError(t, err)
	assert.True(t, holds(held, "app_1"))
	require.NoError(t, StillHeld(held))
	_, _, err = b.Hold(ctx, "app_1")
	require.ErrorIs(t, err, application.ErrMoving)
	_, _, err = a.Hold(ctx, "app_1")
	require.ErrorIs(t, err, application.ErrMoving, "another request of the same replica")
	_, other, err := b.Hold(ctx, "app_2")
	require.NoError(t, err)
	other()

	_, step, err := a.Hold(held, "app_1")
	require.NoError(t, err)
	step()
	_, _, err = b.Hold(ctx, "app_1")
	require.ErrorIs(t, err, application.ErrMoving, "the end of a step does not end the move")
	release()
	_, release, err = b.Hold(ctx, "app_1")
	require.NoError(t, err)
	release()
	require.ErrorIs(t, StillHeld(held), application.ErrMoveLost, "work that goes on after its move ended")
}

// A move whose session ended is told so, and takes nothing for another step.
func TestHold_LosesItsSession_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := On(advisorylock.New(db)), On(advisorylock.New(db))
	held, release, err := a.Hold(ctx, "app_1")
	require.NoError(t, err)
	endSessions(t, db)
	require.ErrorIs(t, StillHeld(held), application.ErrMoveLost)
	_, _, err = a.Hold(held, "app_1")
	require.ErrorIs(t, err, application.ErrMoveLost)
	_, theirs, err := b.Hold(ctx, "app_1")
	require.NoError(t, err)
	release() // not theirs
	_, _, err = a.Hold(ctx, "app_1")
	require.ErrorIs(t, err, application.ErrMoving)
	theirs()
}

// A schema is held through the application that has it.
func TestGoverning_RealDB(t *testing.T) {
	ctx := context.Background()
	l := On(advisorylock.New(testdb.New(t)))
	hold := l.Governing(func(_ context.Context, _, schema string) (string, error) {
		switch schema {
		case "shop":
			return "app_1", nil
		case "broken":
			return "", errors.New("down")
		}
		return "", nil
	})
	held, release, err := hold(ctx, "orders", "shop")
	require.NoError(t, err)
	assert.True(t, holds(held, "app_1"))
	_, _, err = l.Hold(ctx, "app_1")
	require.ErrorIs(t, err, application.ErrMoving)
	release()
	held, release, err = hold(ctx, "orders", "nobodys")
	require.NoError(t, err)
	assert.Equal(t, ctx, held)
	release()
	_, _, err = hold(ctx, "orders", "broken")
	require.ErrorContains(t, err, "reading which application holds schema broken: down")
}
