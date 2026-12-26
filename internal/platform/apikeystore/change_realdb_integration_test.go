//go:build integration

package apikeystore

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

func run(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	_, err := db.Exec(query, args...)
	require.NoError(t, err)
}

func only(t *testing.T, s *PostgresStore, name string) Record {
	t.Helper()
	all, err := s.Records(t.Context())
	require.NoError(t, err)
	for _, r := range all {
		if r.Name == name {
			return r
		}
	}
	require.Failf(t, "no such key", "%s among %d", name, len(all))
	return Record{}
}

func TestRealDB_RecordsAreReadWithoutTheirSecret(t *testing.T) {
	db := testdb.New(t)
	s := NewPostgres(db)
	none, err := s.Records(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Record{}, none)

	run(t, db, `INSERT INTO identity_subjects (address, subject, from_person) VALUES ('dana@example.com', 's-dana', TRUE)`)
	ends := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, s.Create(t.Context(), Definition{
		Name: "shop", KeyHash: "h1", KeyDigest: "d1", Email: "ops@example.com", Description: "Orders",
		Roles: []string{"dp_analyst"}, ExpiresAt: &ends, CreatedBy: "admin@example.com", Attributes: map[string]string{"tenant": "acme"},
	}))
	require.NoError(t, s.Create(t.Context(), Definition{Name: "hers", KeyHash: "h2", UserEmail: "dana@example.com", UserSubject: "s-dana", UnverifiedAddress: true}))
	require.NoError(t, s.Create(t.Context(), Definition{Name: "another", KeyHash: "h3", UserEmail: "dana@example.com", UserSubject: "s-x", UnverifiedAddress: true}))

	all, err := s.Records(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, []string{"another", "hers", "shop"}, []string{all[0].Name, all[1].Name, all[2].Name})
	for _, r := range all {
		assert.Empty(t, r.KeyHash+r.KeyDigest, "%s: the record has no secret", r.Name)
		assert.NotEmpty(t, r.ID)
	}
	assert.True(t, all[0].Unconfirmed, "made by somebody else than who has the address")
	assert.False(t, all[1].Unconfirmed, "made by who has the address")
	shop := all[2]
	assert.Equal(t, "ops@example.com", shop.Email)
	assert.Equal(t, []string{"dp_analyst"}, shop.Roles)
	assert.Equal(t, map[string]string{"tenant": "acme"}, shop.Attributes)
	assert.True(t, ends.Equal(*shop.ExpiresAt))
	assert.False(t, shop.Unconfirmed, "a program's key has no address to confirm")
	assert.Nil(t, shop.LastUsedAt)
	assert.Nil(t, shop.UpdatedAt)
}

func TestRealDB_AChangeLeavesTheRestAsItWas(t *testing.T) {
	s := NewPostgres(testdb.New(t))
	ends := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, s.Create(t.Context(), Definition{
		Name: "shop", KeyHash: "h1", KeyDigest: "d1", Email: "ops@example.com", Description: "Orders",
		Roles: []string{"dp_analyst"}, ExpiresAt: &ends, CreatedBy: "admin@example.com",
	}))

	text := "Orders and returns"
	before, after, err := s.Change(t.Context(), "shop", Change{Description: &text, Actor: "sam@example.com"})
	require.NoError(t, err)
	assert.Equal(t, "Orders", before.Description)
	assert.Equal(t, text, after.Description)
	assert.Equal(t, "ops@example.com", after.Email)
	assert.Equal(t, []string{"dp_analyst"}, after.Roles)
	assert.True(t, ends.Equal(*after.ExpiresAt), "a change of the text does not touch the end")
	assert.Equal(t, "admin@example.com", after.CreatedBy)
	assert.Equal(t, "sam@example.com", after.UpdatedBy)
	assert.NotEqual(t, before.Version(), after.Version())
	assert.Equal(t, after, only(t, s, "shop"), "what is answered is what is stored")
	held, err := s.HoldsKey(t.Context(), "shop", "h1")
	require.NoError(t, err)
	assert.True(t, held, "the key still signs in")

	mail, roles := "new@example.com", []string{}
	_, after, err = s.Change(t.Context(), "shop", Change{Email: &mail, Roles: &roles, Ends: true, Actor: "sam@example.com"})
	require.NoError(t, err)
	assert.Equal(t, mail, after.Email)
	assert.Empty(t, after.Roles)
	assert.Nil(t, after.ExpiresAt, "it never ends now")

	_, _, err = s.Change(t.Context(), "missing", Change{Description: &text})
	require.ErrorIs(t, err, ErrNotFound)
}

// Two administrators have the page open: the second is told who was first, and
// changes nothing.
func TestRealDB_AChangeOfAnOlderVersionIsRefused(t *testing.T) {
	s := NewPostgres(testdb.New(t))
	require.NoError(t, s.Create(t.Context(), Definition{Name: "shop", KeyHash: "h1", CreatedBy: "admin@example.com"}))
	seen := basedon.With(t.Context(), only(t, s, "shop").Version())

	first, second := "first", "second"
	_, _, err := s.Change(seen, "shop", Change{Description: &first, Actor: "sam@example.com"})
	require.NoError(t, err)
	_, _, err = s.Change(basedon.With(t.Context(), "1"), "shop", Change{Description: &second, Actor: "kim@example.com"})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, "sam@example.com", stale.By)
	assert.Equal(t, "first", only(t, s, "shop").Description)
}

// With a new secret the old one stops, and the key counts as made and not used
// since. It stays the same key: what was opened to it stays open.
func TestRealDB_ANewSecretEndsTheOldOne(t *testing.T) {
	db := testdb.New(t)
	s := NewPostgres(db)
	require.NoError(t, s.Create(t.Context(), Definition{Name: "shop", KeyHash: "h1", KeyDigest: "d1", CreatedBy: "admin@example.com"}))
	run(t, db, `UPDATE api_keys SET created_at = '2025-01-01', use_known_since = '2025-01-01', last_used_at = '2025-02-01'`)

	before, after, err := s.Change(t.Context(), "shop", Change{KeyHash: "h2", KeyDigest: "d2", Actor: "sam@example.com"})
	require.NoError(t, err)
	assert.Equal(t, before.ID, after.ID)
	assert.NotNil(t, before.LastUsedAt)
	assert.Nil(t, after.LastUsedAt)
	assert.Equal(t, "sam@example.com", after.CreatedBy)
	assert.True(t, after.CreatedAt.After(before.CreatedAt))
	for hash, want := range map[string]bool{"h1": false, "h2": true} {
		held, err := s.HoldsKey(t.Context(), "shop", hash)
		require.NoError(t, err)
		assert.Equal(t, want, held, hash)
	}
	keys, err := s.HashedKeys(t.Context())
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "d2", keys[0].KeyDigest)
}

func TestRealDB_AConfirmedKeyIsNoLongerPointedOut(t *testing.T) {
	db := testdb.New(t)
	s := NewPostgres(db)
	run(t, db, `INSERT INTO identity_subjects (address, subject, from_person) VALUES ('dana@example.com', 's-dana', TRUE)`)
	require.NoError(t, s.Create(t.Context(), Definition{Name: "hers", KeyHash: "h1", UserEmail: "dana@example.com", UnverifiedAddress: true}))
	run(t, db, `UPDATE api_keys SET was_contact = TRUE`)

	before, after, err := s.Change(t.Context(), "hers", Change{Subject: "s-dana", Actor: "admin@example.com"})
	require.NoError(t, err)
	assert.True(t, before.Unconfirmed)
	assert.False(t, after.Unconfirmed)
	assert.True(t, after.WasContact, "that was not looked at")

	_, after, err = s.Change(t.Context(), "hers", Change{Seen: true, Actor: "admin@example.com"})
	require.NoError(t, err)
	assert.False(t, after.WasContact)
	assert.Equal(t, "s-dana", after.UserSubject, "and the key stays confirmed")
}

func TestRealDB_UsesAreDatedByWhereTheKeyIsSet(t *testing.T) {
	s := NewPostgres(testdb.New(t))
	require.NoError(t, s.Create(t.Context(), Definition{Name: "shop", KeyHash: "h1"}))
	require.NoError(t, s.Create(t.Context(), Definition{Name: "idle", KeyHash: "h2"}))

	s.RecordKeyUse(t.Context(), "shop", false)
	var file map[string]time.Time
	require.Eventually(t, func() bool {
		var err error
		file, err = s.FileKeyUses(t.Context())
		return err == nil && len(file) == 1
	}, 10*time.Second, 10*time.Millisecond)
	assert.Contains(t, file, "shop")
	assert.Nil(t, only(t, s, "shop").LastUsedAt, "the use of the file's key is not one of the stored key")

	s.RecordKeyUse(t.Context(), "shop", true)
	require.Eventually(t, func() bool { return only(t, s, "shop").LastUsedAt != nil }, 10*time.Second, 10*time.Millisecond)
	assert.Nil(t, only(t, s, "idle").LastUsedAt)
}

func TestRealDB_OnlyAKeysOwnCallsOfTheWeekCount(t *testing.T) {
	db := testdb.New(t)
	s := NewPostgres(db)
	require.NoError(t, s.Create(t.Context(), Definition{Name: "shop", KeyHash: "h1"}))
	run(t, db, `UPDATE api_keys SET created_at = NOW() - INTERVAL '2 days'`)
	run(t, db, `INSERT INTO audit_logs (id, timestamp, user_id, tool_name, success, api_key) VALUES
		('a1', NOW(), 'k', 'x', true, 'shop'), ('a2', NOW() - INTERVAL '1 day', 'k', 'x', true, 'shop'),
		('a3', NOW() - INTERVAL '3 days', 'k', 'x', true, 'shop'),
		('b1', NOW() - INTERVAL '6 days', 'k', 'x', true, 'of-the-file'), ('b2', NOW() - INTERVAL '8 days', 'k', 'x', true, 'of-the-file'),
		('c1', NOW(), 'k', 'x', true, '')`)
	got, err := s.CallsThisWeek(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"shop": 2, "of-the-file": 1}, got, "not the calls of a key that had the name before, nor those without a key")
}

// The calls of a week are counted in a moment among many more (#3613).
func TestRealDB_TheCallsOfTheWeekAreCountedFast(t *testing.T) {
	db := testdb.New(t)
	run(t, db, "ALTER TABLE audit_logs DISABLE TRIGGER audit_sessions_keep")
	run(t, db, `INSERT INTO audit_logs (id, timestamp, user_id, tool_name, success, api_key)
		SELECT 'm' || i, NOW() - i * INTERVAL '3 seconds', 'k', 'x', true, CASE WHEN i % 3 = 0 THEN 'key-' || i % 23 ELSE '' END FROM generate_series(1, 300000) i`)
	require.NoError(t, auditpg.New(db, auditpg.Config{}).EnsureConnectionIndex(t.Context()))
	run(t, db, "VACUUM (ANALYZE, PARALLEL 0) audit_logs")
	testdb.Within(t, 500*time.Millisecond, "the calls of a week", func() error {
		got, err := NewPostgres(db).CallsThisWeek(t.Context())
		if err == nil && len(got) != 23 {
			err = fmt.Errorf("the calls of %d keys", len(got))
		}
		return err
	})
}
