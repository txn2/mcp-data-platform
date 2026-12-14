//go:build integration

package appidentity

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestCaptureAccountsRealDB runs a confirmed account through the migrated
// tables (#3006): one per person and environment, opening only with a live
// session of the same issuer and subject, and gone with its application.
func TestCaptureAccountsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'partner', 'o@example.com', 'o@example.com')`)
	require.NoError(t, err)
	s := &Service{Store: NewPostgresStore(db)}
	now := time.Now().UTC().Truncate(time.Second)
	account := &CaptureAccount{UserID: "u", ApplicationID: "app_1", Environment: "dev", Issuer: "https://a", Subject: "one", Email: "e@example.com", ConfirmedAt: now}
	session := func(hash, issuer, subject, env string, seen time.Time) {
		require.NoError(t, s.Store.createSession(ctx, hash, &Session{
			ID: "as_" + hash, ApplicationID: "app_1", Environment: env, Issuer: issuer, Subject: subject, Email: "e@example.com",
			CreatedAt: seen, ExpiresAt: now.Add(time.Hour), IdleSeconds: 600,
		}))
	}

	_, err = s.CapturePerson(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, ErrNotConfirmed)
	require.NoError(t, s.Store.confirmCaptureAccount(ctx, account))
	session("other-subject", "https://a", "two", "dev", now)
	session("other-issuer", "https://b", "one", "dev", now)
	session("other-env", "https://a", "one", "prod", now)
	session("idle", "https://a", "one", "dev", now.Add(-time.Hour))
	_, err = s.CapturePerson(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, ErrNoSession, "an email in common, another environment and an idle session open nothing")

	session("live", "https://a", "one", "dev", now)
	p, err := s.CapturePerson(ctx, "u", "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, []string{"https://a", "one"}, []string{p.Issuer, p.Subject})
	_, err = s.Store.EndSession(ctx, "app_1", "dev", "as_live", now)
	require.NoError(t, err)
	_, err = s.CapturePerson(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, ErrNoSession)

	account.Subject = "two"
	require.NoError(t, s.Store.confirmCaptureAccount(ctx, account), "confirming another account replaces the first")
	p, err = s.CapturePerson(ctx, "u", "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, "two", p.Subject)
	gone, err := s.RemoveCaptureAccount(ctx, "u", "app_1", "dev")
	require.NoError(t, err)
	assert.True(t, gone)

	require.NoError(t, s.Store.confirmCaptureAccount(ctx, account))
	_, err = db.ExecContext(ctx, `DELETE FROM applications WHERE id = 'app_1'`)
	require.NoError(t, err)
	_, err = s.CaptureAccount(ctx, "u", "app_1", "dev")
	require.ErrorIs(t, err, ErrNotConfirmed)
}
