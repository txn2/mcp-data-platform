//go:build integration

package secretstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestAppSecretsRealDB runs an application's secrets through a migrated
// database (#3116): one kept for a person and the application's own, the
// person's filled only in a run for that person, another person's run
// falling back to the application's own, the value sealed at rest and never
// reachable through an administrator's read.
func TestAppSecretsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := NewStore(db, prefixEncryptor{})

	lee := AppWrite{
		Application: "app-1", AppName: "support", Secret: "ticket-key", Person: "lee@example.com",
		Value: "zd-lee-123456", Connections: []string{"zendesk-api"}, Actor: "lee@example.com",
	}
	got, err := s.PutApp(ctx, lee)
	require.NoError(t, err)
	assert.Equal(t, "app/support/ticket-key", got.Name)
	assert.Equal(t, "lee@example.com", got.SetBy)

	own := lee
	own.Secret, own.Person, own.Value, own.Actor = "shared-key", "", "zd-app-654321", "owner@example.com"
	_, err = s.PutApp(ctx, own)
	require.NoError(t, err)

	var stored string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM gateway_secrets WHERE application = 'app-1' AND app_secret = 'ticket-key'`).Scan(&stored))
	assert.Equal(t, "enc:zd-lee-123456", stored, "sealed at rest")

	asLee := s.WithAppRuns(fixedRuns{run: AppRun{ID: "app-1", Name: "support", Person: "lee@example.com", Connections: []string{"zendesk-api"}}, ok: true})
	v, err := asLee.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.NoError(t, err)
	assert.Equal(t, "zd-lee-123456", v)

	asPat := NewStore(db, prefixEncryptor{}).WithAppRuns(fixedRuns{run: AppRun{ID: "app-1", Name: "support", Person: "pat@example.com", Connections: []string{"zendesk-api"}}, ok: true})
	_, err = asPat.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "is not stored for this run", "another person's run never reaches lee's")
	v, err = asPat.Lookup(ctx, "zendesk-api", "")("app/support/shared-key")
	require.NoError(t, err)
	assert.Equal(t, "zd-app-654321", v, "the application's own is filled for anyone")

	_, err = s.PutApp(ctx, AppWrite{
		Application: "app-1", AppName: "support", Secret: "shared-key", Person: "pat@example.com",
		Value: "zd-pat-000000", Connections: []string{"zendesk-api"}, Actor: "pat@example.com",
	})
	require.ErrorIs(t, err, ErrInvalid, "a name kept as the application's own is never kept for a person too")

	admin, err := s.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, admin, "Admin > Secrets never lists an application's secret")
	_, err = s.Get(ctx, appKey("app-1", "shared-key", ""))
	require.ErrorIs(t, err, ErrNotFound)
	all, err := s.Values(ctx)
	require.NoError(t, err)
	assert.Contains(t, all, "zd-app-654321", "a feedback post holding an application's secret is refused too (#2820)")

	list, err := s.ListApp(ctx, "app-1", "support")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "shared-key", list[0].Secret)
	assert.Equal(t, "lee@example.com", list[1].Person)

	require.NoError(t, s.DeleteApp(ctx, "app-1", "ticket-key", "lee@example.com"))
	_, err = asLee.Lookup(ctx, "zendesk-api", "")("app/support/ticket-key")
	require.ErrorContains(t, err, "is not stored for this run")
}
