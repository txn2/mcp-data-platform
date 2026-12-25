//go:build integration

package applisting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestPostgres_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	a := application.Application{ID: "app_counts", Name: "counts", OwnerEmail: "jane@example.com", CreatedBy: "jane@example.com"}
	require.NoError(t, appstore.New(db).Create(ctx, &a))
	s := Postgres{DB: db}

	none, err := s.Load(ctx, []string{a.ID})
	require.NoError(t, err)
	assert.Empty(t, none)

	at := time.Now().UTC().Truncate(time.Millisecond)
	e := Entry{
		Counts: Counts{Known: true, Problems: 2, Migrations: []PendingMigrations{{Environment: "prod", Pending: 9}}},
		ReadAt: at, Took: 1500 * time.Millisecond,
	}
	require.NoError(t, s.Save(ctx, a.ID, e))
	older := e
	older.ReadAt, older.Counts.Problems = at.Add(-time.Minute), 7
	require.NoError(t, s.Save(ctx, a.ID, older))

	got, err := s.Load(ctx, []string{a.ID, "app_other"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, e.Counts, got[a.ID].Counts, "an earlier read replaces no later one")
	assert.True(t, at.Equal(got[a.ID].ReadAt))
	assert.Equal(t, e.Took, got[a.ID].Took)

	require.NoError(t, s.Save(ctx, "app_deleted", e), "an application deleted while it was read")
	_, err = db.ExecContext(ctx, `DELETE FROM applications WHERE id = $1`, a.ID)
	require.NoError(t, err)
	got, err = s.Load(ctx, []string{a.ID, "app_deleted"})
	require.NoError(t, err)
	assert.Empty(t, got)
}
