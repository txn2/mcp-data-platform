//go:build integration

package people

// Real-Postgres tests for #2894 (migration 000284): adding an alias moves what
// is addressed to it, refuses only an address signed in with or another
// person's, and every later write to the alias is stored under the person.

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	aliasPerson = "user.lastname@example.com"
	aliasAddr   = "user@example.com"
)

func aliasFixture(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO users (email, last_seen_at) VALUES ('user.lastname@example.com', NOW())`,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site-a', 'site-a', 'o@example.com', 'o@example.com'), ('site-b', 'site-b', 'o@example.com', 'o@example.com')`,
		`INSERT INTO portal_views (id, name) VALUES ('view-a', 'Open work')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	return db, NewStore(db)
}

func folderShare(t *testing.T, db *sql.DB, id, to string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `INSERT INTO portal_shares
		(id, folder_path, token, created_by, shared_with_email, shared_with_persona, permission, origin, access_mode)
		VALUES ($1, '/team', $1, 'o@example.com', $2, '', 'editor', 'explicit', 'restricted')`, id, to)
	require.NoError(t, err)
}

func countRows(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(context.Background(), q, args...).Scan(&n))
	return n
}

func TestAlias_TakesWhatWasSentToIt_RealDB(t *testing.T) {
	db, store := aliasFixture(t)
	ctx := context.Background()
	folderShare(t, db, "share-1", "User@Example.com")
	folderShare(t, db, "share-2", aliasAddr)
	folderShare(t, db, "share-revoked", aliasAddr)
	_, err := db.ExecContext(ctx, `UPDATE portal_shares SET revoked = TRUE WHERE id = 'share-revoked'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO portal_view_shares (id, view_id, shared_with_email) VALUES ('vs-1', 'view-a', $1)`, aliasAddr)
	require.NoError(t, err)
	for _, q := range []string{
		// site-a: the person already views dev; the alias was given prod.
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site-a', 'user.lastname@example.com', 'view', '{dev}', 'o@example.com')`,
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site-a', 'user@example.com', 'view', '{prod}', 'o@example.com')`,
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site-b', 'user@example.com', 'manage', '{}', 'o@example.com')`,
		// An administrator added the address to Users; it never signed in.
		`INSERT INTO users (email, source, added_by) VALUES ('user@example.com', 'admin', 'a@example.com')`,
		`INSERT INTO user_personas (email, persona, assigned_by) VALUES ('user@example.com', 'sales', 'a@example.com')`,
		`INSERT INTO user_aliases (alias, email, added_by) VALUES ('u@example.com', 'user@example.com', 'a@example.com')`,
	} {
		_, err = db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}

	checked, err := store.CheckAlias(ctx, aliasAddr, aliasPerson)
	require.NoError(t, err)
	want := AliasMoves{Shares: 2, ViewShares: 1, SiteGrants: 2, Addresses: 1, DirectoryEntry: true}
	assert.Equal(t, want, checked.Moves)
	assert.Equal(t, 2, countRows(t, db, `SELECT COUNT(*) FROM portal_shares WHERE lower(shared_with_email) = $1 AND NOT revoked`, aliasAddr),
		"a check moves nothing")
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM user_aliases WHERE alias = $1`, aliasAddr))

	added, err := store.AddAlias(ctx, aliasAddr, aliasPerson, "a@example.com")
	require.NoError(t, err)
	assert.Equal(t, want, added.Moves, "the add moves what the check reported")

	assert.Equal(t, 2, countRows(t, db, `SELECT COUNT(*) FROM portal_shares WHERE shared_with_email = $1`, aliasPerson))
	assert.Equal(t, 1, countRows(t, db, `SELECT COUNT(*) FROM portal_shares WHERE shared_with_email = $1 AND revoked`, aliasAddr),
		"a revoked share keeps the address it was sent to")
	assert.Equal(t, 1, countRows(t, db, `SELECT COUNT(*) FROM portal_view_shares WHERE shared_with_email = $1`, aliasPerson))
	var level string
	var envs []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT level, array_to_string(environments, ',') FROM site_grants WHERE site_id = 'site-a' AND email = $1`, aliasPerson).Scan(&level, &envs))
	assert.Equal(t, "view", level)
	assert.Equal(t, "dev,prod", string(envs), "a grant the person held is merged with the alias's")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT level FROM site_grants WHERE site_id = 'site-b' AND email = $1`, aliasPerson).Scan(&level))
	assert.Equal(t, "manage", level)
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM site_grants WHERE email = $1`, aliasAddr))
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM users WHERE email = $1`, aliasAddr), "the directory entry is gone")
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM user_personas WHERE email = $1`, aliasAddr), "its personas are not carried over")
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM user_personas WHERE email = $1`, aliasPerson))
	assert.Equal(t, 1, countRows(t, db, `SELECT COUNT(*) FROM user_aliases WHERE alias = 'u@example.com' AND email = $1`, aliasPerson),
		"the addresses the entry held follow the person")

	// Everything written to the alias from now on is stored under the person.
	folderShare(t, db, "share-later", "USER@example.com")
	assert.Equal(t, 3, countRows(t, db, `SELECT COUNT(*) FROM portal_shares WHERE shared_with_email = $1`, aliasPerson))
	_, err = db.ExecContext(ctx, `INSERT INTO portal_view_shares (id, view_id, shared_with_email) VALUES ('vs-2', 'view-a', 'u@example.com')`)
	require.NoError(t, err)
	assert.Equal(t, 2, countRows(t, db, `SELECT COUNT(*) FROM portal_view_shares WHERE shared_with_email = $1`, aliasPerson))
	_, err = db.ExecContext(ctx, `INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site-b', 'user@example.com', 'view', '{}', 'o@example.com')
		ON CONFLICT (site_id, email, persona) DO UPDATE SET level = EXCLUDED.level`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT level FROM site_grants WHERE site_id = 'site-b' AND email = $1`, aliasPerson).Scan(&level))
	assert.Equal(t, "view", level, "a grant to the alias lands on the person's row")
}

func TestAlias_Refusals_RealDB(t *testing.T) {
	db, store := aliasFixture(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO users (email, last_seen_at) VALUES ('kim@example.com', NOW())`,
		`INSERT INTO users (email, source, added_by) VALUES ('lee@example.com', 'admin', 'a@example.com')`,
		`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('lee@example.com', 'sub-lee', TRUE)`,
		`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('keyed@example.com', 'apikey:svc', FALSE)`,
		`INSERT INTO user_aliases (alias, email, added_by) VALUES ('kim.k@example.com', 'kim@example.com', 'a@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	folderShare(t, db, "share-kim", "kim@example.com")

	c, err := store.AddAlias(ctx, "kim@example.com", aliasPerson, "")
	require.NoError(t, err)
	assert.True(t, c.SignedIn, "an address someone signed in with is a person of its own")
	require.NotNil(t, c.LastSeenAt)
	c, err = store.AddAlias(ctx, "lee@example.com", aliasPerson, "")
	require.NoError(t, err)
	assert.True(t, c.SignedIn, "a sign-in recorded as the person's subject counts")
	c, err = store.AddAlias(ctx, "kim.k@example.com", aliasPerson, "")
	require.NoError(t, err)
	assert.Equal(t, "kim@example.com", c.HeldBy, "another person's alias is theirs")
	assert.Equal(t, 1, countRows(t, db, `SELECT COUNT(*) FROM portal_shares WHERE shared_with_email = 'kim@example.com'`), "a refused add moves nothing")
	assert.Equal(t, 0, countRows(t, db, `SELECT COUNT(*) FROM user_aliases WHERE email = $1`, aliasPerson))

	c, err = store.AddAlias(ctx, "keyed@example.com", aliasPerson, "")
	require.NoError(t, err)
	assert.False(t, c.Refused(), "a key's use is not a sign-in")
}
