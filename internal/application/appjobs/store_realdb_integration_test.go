//go:build integration

package appjobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

func TestPostgres_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	s := Postgres{DB: db, Sealer: fieldcrypt.NewRestFieldEncryptor(enc)}
	start := func(id string) {
		require.NoError(t, s.Start(ctx, &Job{ID: id, Kind: "release", Application: "shop", StartedBy: "dana@example.com", StartedAt: time.Now()}))
	}
	start("old")
	_, err = db.ExecContext(ctx, `UPDATE application_jobs SET seen_at = NOW() - INTERVAL '2 minutes'`)
	require.NoError(t, err)
	old, err := s.Get(ctx, "old")
	require.NoError(t, err)
	assert.Equal(t, StatusStopped, old.Status, "its replica went away")
	_, err = db.ExecContext(ctx, `UPDATE application_jobs SET seen_at = NOW() - INTERVAL '2 days'`)
	require.NoError(t, err)

	start("new")
	_, err = s.Get(ctx, "old")
	require.ErrorIs(t, err, application.ErrNotFound, "dropped after a day")
	require.NoError(t, s.Step(ctx, "new", application.Step{Name: application.StepMigrations, Done: 1, Of: 2}))
	last, found, err := s.Latest(ctx, "shop")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, []any{StatusRunning, "migrations", 1, 2}, []any{last.Status, last.Step, last.Done, last.Of})
	_, err = db.ExecContext(ctx, `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'mail', 'dana@example.com', 'dana@example.com')`)
	require.NoError(t, err)
	require.NoError(t, s.Start(ctx, &Job{ID: "by-id", Kind: "release", Application: "app_1", StartedBy: "dana@example.com", StartedAt: time.Now()}))
	for _, ref := range []string{"mail", "app_1"} {
		last, found, err = s.Latest(ctx, ref)
		require.NoError(t, err)
		require.True(t, found, ref)
		assert.Equal(t, []string{"by-id", "mail"}, []string{last.ID, last.Application})
	}
	_, found, err = s.Latest(ctx, "none")
	require.NoError(t, err)
	assert.False(t, found)

	end := Ended{Status: StatusFailed, Detail: "migration 4 failed", Answer: Answer{Status: 422, Body: json.RawMessage(`{"failure":"colors exists"}`)}}
	require.NoError(t, s.Finish(ctx, "new", end))
	got, err := s.Get(ctx, "new")
	require.NoError(t, err)
	assert.Equal(t, end.Answer, *got.Answer)
	assert.NotNil(t, got.FinishedAt)
	var row string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT row_to_json(j)::text FROM application_jobs j WHERE id = 'new'`).Scan(&row))
	assert.NotContains(t, row, "colors", "what the database said is encrypted")

	plain := Postgres{DB: db}
	start("bare")
	require.NoError(t, plain.Finish(ctx, "bare", end))
	got, err = plain.Get(ctx, "bare")
	require.NoError(t, err)
	assert.Nil(t, got.Answer, "without a key the answer is not kept")
	assert.Equal(t, "migration 4 failed", got.Detail)
}
