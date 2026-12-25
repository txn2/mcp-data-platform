//go:build integration

package appidentity

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// The environments list counts who is signed in now, of this application only.
func TestSessionCounts_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO applications (id, name, owner_email, created_by)
		VALUES ('app_1', 'partner', 'o@example.com', 'o@example.com'), ('app_2', 'other', 'o@example.com', 'o@example.com')`)
	require.NoError(t, err)
	s := NewPostgresStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	for hash, in := range map[string]Session{
		"a":       {ApplicationID: "app_1", Environment: "dev", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		"b":       {ApplicationID: "app_1", Environment: "dev", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		"c":       {ApplicationID: "app_1", Environment: "prod", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		"ended":   {ApplicationID: "app_1", Environment: "prod", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		"idle":    {ApplicationID: "app_1", Environment: "dev", CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)},
		"expired": {ApplicationID: "app_1", Environment: "dev", CreatedAt: now, ExpiresAt: now.Add(-time.Minute)},
		"other":   {ApplicationID: "app_2", Environment: "dev", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
	} {
		in.ID, in.Issuer, in.Subject, in.IdleSeconds = "as_"+hash, "https://a", hash, 600
		require.NoError(t, s.createSession(ctx, hash, &in))
	}
	done, err := s.EndSession(ctx, "app_1", "prod", "as_ended", now)
	require.NoError(t, err)
	require.True(t, done)

	got, err := s.SessionCounts(ctx, "app_1", now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"dev": 2, "prod": 1}, got)
	got, err = s.SessionCounts(ctx, "app_none", now)
	require.NoError(t, err)
	assert.Empty(t, got)
}

// A change that began from another provider than the one there now is refused
// and changes nothing, a removal likewise.
func TestChangingAProvider_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'partner', 'o@example.com', 'o@example.com')`)
	require.NoError(t, err)
	s := NewPostgresStore(db)
	p := Provider{ApplicationID: "app_1", Environment: "dev", Issuer: "https://a", ClientID: "first", ClientSecret: "s", UpdatedBy: "o@example.com"}
	p.Normalize()
	require.NoError(t, s.PutProvider(basedon.With(ctx, VersionOf(nil)), &p))
	seen := p.Version

	second := p
	second.ClientID = "second"
	require.NoError(t, s.PutProvider(basedon.With(ctx, seen), &second))
	late := p
	late.ClientID = "late"
	var changed *basedon.StaleError
	require.ErrorAs(t, s.PutProvider(basedon.With(ctx, seen), &late), &changed)
	require.ErrorAs(t, s.DeleteProvider(basedon.With(ctx, seen), "app_1", "dev"), &changed)
	now, err := s.Provider(ctx, "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, "second", now.ClientID)
	assert.Equal(t, second.Version, now.Version, "the version told is the one read next")

	require.NoError(t, s.DeleteProvider(basedon.With(ctx, second.Version), "app_1", "dev"))
	_, err = s.Provider(ctx, "app_1", "dev")
	assert.ErrorIs(t, err, ErrNotFound)
}
