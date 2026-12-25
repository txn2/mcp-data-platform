//go:build integration

package oauthclient

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/oauth"
	oauthpostgres "github.com/txn2/mcp-data-platform/pkg/oauth/postgres"
)

// The clients an administrator registers are the ones the OAuth server reads,
// and revoking one takes it from the server with everything it was given.
func TestOAuthClients_RealDB(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	server := oauthpostgres.New(db)
	s := New(db, []string{"claude-desktop"})
	require.NoError(t, server.CreateClient(ctx, &oauth.Client{ID: "claude-desktop", ClientID: "claude-desktop", ClientSecret: "x", Name: "claude-desktop", Active: true, CreatedAt: time.Now()}))

	made, err := s.Register(ctx, Input{Name: "Gemini", RedirectURIs: []string{"http://127.0.0.1:3000/cb"}}, "jane@example.com")
	require.NoError(t, err)
	c, err := server.GetClient(ctx, made.ClientID)
	require.NoError(t, err)
	assert.True(t, c.ExactRedirectURIs)
	assert.True(t, c.RequirePKCE)
	assert.False(t, c.ValidRedirectURI("http://127.0.0.1:3001/cb"))
	assert.NotEqual(t, made.ClientSecret, c.ClientSecret)

	next := Input{Name: "Gemini web", RedirectURIs: []string{"https://app.example.com/cb"}}
	was, now, err := s.Update(basedon.With(ctx, made.Version), made.ClientID, next)
	require.NoError(t, err)
	assert.Equal(t, made.Client, *was)
	assert.Equal(t, "Gemini web", now.Name)
	var stale *basedon.StaleError
	_, _, err = s.Update(basedon.With(ctx, made.Version), made.ClientID, next)
	require.ErrorAs(t, err, &stale)
	before := c.ClientSecret
	_, err = s.NewSecret(ctx, made.ClientID)
	require.NoError(t, err)
	c, err = server.GetClient(ctx, made.ClientID)
	require.NoError(t, err)
	assert.Equal(t, []string{"https://app.example.com/cb"}, c.RedirectURIs)
	assert.NotEqual(t, before, c.ClientSecret)

	exp := time.Now().Add(time.Hour)
	require.NoError(t, server.SaveRefreshToken(ctx, &oauth.RefreshToken{ID: "r1", Token: "t1", ClientID: made.ClientID, UserID: "kim", ExpiresAt: exp, CreatedAt: time.Now()}))
	require.NoError(t, server.SaveAuthorizationCode(ctx, &oauth.AuthorizationCode{ID: "c1", Code: "c1", ClientID: made.ClientID, UserID: "kim", ExpiresAt: exp, CreatedAt: time.Now()}))

	require.NoError(t, server.SaveRefreshToken(ctx, &oauth.RefreshToken{ID: "r2", Token: "t2", ClientID: made.ClientID, UserID: "sub-1", UserClaims: map[string]any{"email": "Ann@Example.com"}, ExpiresAt: exp, CreatedAt: time.Now()}))
	require.NoError(t, server.SaveRefreshToken(ctx, &oauth.RefreshToken{ID: "r3", Token: "t3", ClientID: made.ClientID, UserID: "old", ExpiresAt: time.Now().Add(-time.Hour), CreatedAt: time.Now().Add(-48 * time.Hour)}))
	_, err = db.ExecContext(ctx, `UPDATE oauth_clients SET last_used_at = NOW() - INTERVAL '3 days'`)
	require.NoError(t, err)
	uses, err := s.Uses(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"ann@example.com", "kim"}, uses[made.ClientID].People, "an ended sign-in does not count")
	assert.WithinDuration(t, time.Now(), *uses[made.ClientID].LastUsedAt, time.Minute, "a renewed sign-in is a use")
	assert.Empty(t, uses["claude-desktop"].People)
	require.NoError(t, server.SaveRefreshToken(ctx, &oauth.RefreshToken{ID: "r4", Token: "t4", ClientID: "claude-desktop", UserID: "kim", ExpiresAt: exp, CreatedAt: time.Now().Add(-time.Hour)}))
	uses, err = s.Uses(ctx)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), *uses["claude-desktop"].LastUsedAt, time.Minute, "each use is kept, not only the first")

	_, err = s.Revoke(ctx, made.ClientID, "jane@example.com")
	require.NoError(t, err)
	_, _, err = s.Update(ctx, made.ClientID, next)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = server.GetClient(ctx, made.ClientID)
	require.ErrorIs(t, err, oauth.ErrNotFound)
	_, err = server.GetRefreshToken(ctx, "t1")
	require.Error(t, err)
	_, err = server.GetAuthorizationCode(ctx, "c1")
	require.Error(t, err)

	_, err = s.Revoke(ctx, made.ClientID, "jane@example.com")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = s.NewSecret(ctx, made.ClientID)
	require.ErrorIs(t, err, ErrNotFound, "a new secret does not bring a revoked client back")

	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, SourceConfiguration, list[0].Source)
	assert.Equal(t, "jane@example.com", list[1].RevokedBy)
	assert.NotNil(t, list[1].RevokedAt)
}
