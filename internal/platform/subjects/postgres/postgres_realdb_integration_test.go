//go:build integration

package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_RecordKeepsTheSubjectMostRecentlySeen runs the store's two
// statements against a migrated database: the upsert follows a person to a
// new subject, and an address never seen is unknown rather than an error.
func TestRealDB_RecordKeepsTheSubjectMostRecentlySeen(t *testing.T) {
	db := testdb.New(t)
	store := New(db)
	ctx := context.Background()

	got, err := store.Lookup(ctx, "nobody@example.com")
	require.NoError(t, err)
	require.Equal(t, "", got)

	require.NoError(t, store.Record(ctx, "jane@example.com", "sub-1", true))
	got, err = store.Lookup(ctx, "jane@example.com")
	require.NoError(t, err)
	require.Equal(t, "sub-1", got)

	require.NoError(t, store.Record(ctx, "jane@example.com", "sub-2", true))
	got, err = store.Lookup(ctx, "jane@example.com")
	require.NoError(t, err)
	require.Equal(t, "sub-2", got, "the most recent subject wins")

	// A key's pair never displaces a person's, and a person's always wins
	// back: this is the statement's conflict clause, which sqlmock matches as
	// a string and cannot evaluate (#1759).
	require.NoError(t, store.Record(ctx, "jane@example.com", "apikey:ci", false))
	got, err = store.LookupPerson(ctx, "jane@example.com")
	require.NoError(t, err)
	require.Equal(t, "sub-2", got, "a key overwrote the subject a person authenticates as")

	require.NoError(t, store.Record(ctx, "keyed@example.com", "apikey:ci", false))
	got, err = store.LookupPerson(ctx, "keyed@example.com")
	require.NoError(t, err)
	require.Equal(t, "", got, "a pair only a key wrote must not answer for the person")
	got, err = store.Lookup(ctx, "keyed@example.com")
	require.NoError(t, err)
	require.Equal(t, "apikey:ci", got, "the run path still reads it")

	require.NoError(t, store.Record(ctx, "keyed@example.com", "sub-keyed", true))
	got, err = store.LookupPerson(ctx, "keyed@example.com")
	require.NoError(t, err)
	require.Equal(t, "sub-keyed", got, "a person's own sign-in repairs the row")

	var nilStore *Store
	require.NoError(t, nilStore.Record(ctx, "a@example.com", "s", true))
	got, err = nilStore.Lookup(ctx, "a@example.com")
	require.NoError(t, err)
	require.Equal(t, "", got)
}

// An address that is no longer the subject's is given up, and the keys issued
// from a sign-in with it, not verified then, go to the person's own address.
func TestRealDB_WithdrawAndRegain(t *testing.T) {
	db := testdb.New(t)
	store := New(db)
	ctx := context.Background()
	const own = "own@unverified.local"
	require.NoError(t, store.Record(ctx, "jane@example.com", "sub-1", true))
	require.NoError(t, store.Record(ctx, own, "sub-1", true))
	_, err := db.ExecContext(ctx, `INSERT INTO api_keys (name, key_hash, user_email, address_verified, user_subject) VALUES
		('verified', 'h1', 'jane@example.com', true, 'sub-1'), ('not-verified', 'h2', 'jane@example.com', false, 'sub-1'),
		('of-another', 'h3', 'jane@example.com', false, 'sub-2'), ('not-known', 'h4', 'jane@example.com', false, '')`)
	require.NoError(t, err)
	read := func(query string) (out string) {
		require.NoError(t, db.QueryRowContext(ctx, query).Scan(&out))
		return out
	}
	moved := func() string {
		return read(`SELECT COALESCE(string_agg(name, ' ' ORDER BY name), '') FROM api_keys WHERE user_email = 'own@unverified.local'`)
	}
	said := func() string {
		return read(`SELECT stated || ' ' || doubted FROM identity_subjects WHERE address = 'own@unverified.local'`)
	}
	any, err := store.Withdraw(ctx, "jane@example.com", "sub-1", own)
	require.NoError(t, err)
	require.True(t, any)
	require.Equal(t, "not-verified verified", moved(), "only the keys made for this user id")
	require.Equal(t, "jane@example.com true", said())
	got, err := store.Lookup(ctx, "jane@example.com")
	require.NoError(t, err)
	require.Empty(t, got)
	any, err = store.Withdraw(ctx, "jane@example.com", "sub-1", own)
	require.NoError(t, err)
	require.False(t, any, "nothing moves a second time")

	any, err = store.Regain(ctx, "jane@example.com", "sub-1")
	require.NoError(t, err)
	require.True(t, any)
	require.Empty(t, moved())
	require.Equal(t, "jane@example.com false", said())
	any, err = store.Regain(ctx, "jane@example.com", "sub-1")
	require.NoError(t, err)
	require.False(t, any)

	var none *Store
	_, err = none.Withdraw(ctx, "a@example.com", "s", "o")
	require.NoError(t, err)
	_, err = none.Regain(ctx, "a@example.com", "s")
	require.NoError(t, err)
}
