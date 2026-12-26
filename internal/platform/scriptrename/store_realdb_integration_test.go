//go:build integration

package scriptrename

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

var author = script.Author{Email: "sam@example.com", Roles: []string{"analyst"}}

func create(t *testing.T, s *PostgresStore, name, owner, source string) *script.Script {
	t.Helper()
	sc := &script.Script{Name: name, Source: source, OwnerEmail: owner, Enabled: true}
	require.NoError(t, s.Create(context.Background(), sc, script.Author{Email: owner, Roles: author.Roles}))
	return sc
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func ownerOf(t *testing.T, db *sql.DB, table, id string) string {
	t.Helper()
	var owner string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT owner_id FROM `+table+` WHERE id = $1`, id).Scan(&owner))
	return owner
}

// TestRealDB_RenameMovesOnlyTheFilesTheScriptCreated is #2875's rename on a
// real database: the script keeps its id; the files it created and still owns
// under its old principal move to its new one, by their output key or the
// producer relation; a file another script of the same name created, and a
// person's file, stay where they are; the count before matches what moved.
func TestRealDB_RenameMovesOnlyTheFilesTheScriptCreated(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db)
	ctx := context.Background()
	main := "def main():\n    print(1)\n"
	sc := create(t, s, "sync-dev", "sam@example.com", main)
	twin := create(t, s, "sync-dev", "lee@example.com", main)

	asset := `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, idempotency_key)
	          VALUES ($1, $2, 'sam@example.com', $1, 'text/csv', 'b', $1, NULLIF($3, ''))`
	exec(t, db, asset, "a-keyed", "script:sync-dev", script.OutputIdentityKey(sc.ID, "report"))
	exec(t, db, asset, "a-produced", "script:sync-dev", "")
	exec(t, db, asset, "a-twins", "script:sync-dev", "")
	exec(t, db, asset, "a-person", "sam@example.com", "")
	producer := `INSERT INTO content_producers (target_kind, target_id, producer_kind, producer_id, created) VALUES ($1, $2, 'script', $3, true)`
	exec(t, db, producer, "asset", "a-produced", sc.ID)
	exec(t, db, producer, "asset", "a-twins", twin.ID)
	exec(t, db, `INSERT INTO portal_collections (id, owner_id, name) VALUES ('c-1', 'script:sync-dev', 'weekly')`)
	exec(t, db, producer, "collection", "c-1", sc.ID)

	n, err := s.Outputs(ctx, sc.ID, sc.Principal())
	require.NoError(t, err)
	assert.Equal(t, 3, n, "two files and a collection it created")

	held, err := s.NameHeld(ctx, "sync-dev", sc.ID)
	require.NoError(t, err)
	assert.True(t, held, "another owner's script holds the name")
	held, err = s.NameHeld(ctx, "sync", sc.ID)
	require.NoError(t, err)
	assert.False(t, held)

	require.NoError(t, s.Rename(ctx, sc, "sync"))
	got, err := s.GetByID(ctx, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, "sync", got.Name, "the same id under its new name")
	assert.Equal(t, "script:sync", ownerOf(t, db, "portal_assets", "a-keyed"))
	assert.Equal(t, "script:sync", ownerOf(t, db, "portal_assets", "a-produced"))
	assert.Equal(t, "script:sync-dev", ownerOf(t, db, "portal_assets", "a-twins"), "the other script's file stays")
	assert.Equal(t, "sam@example.com", ownerOf(t, db, "portal_assets", "a-person"))
	assert.Equal(t, "script:sync", ownerOf(t, db, "portal_collections", "c-1"))

	var refused *RefusedError
	require.ErrorAs(t, s.Rename(ctx, sc, "other"), &refused, "the record no longer has the old name")
}

// TestRealDB_WithSave: a name taken by the time an automation is saved leaves
// all of the save undone; a free one is saved with it, and the files move.
func TestRealDB_WithSave(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db)
	ctx := t.Context()
	main := "def main():\n    print(1)\n"
	sc := create(t, s, "sync-dev", "sam@example.com", main)
	create(t, s, "sync", "sam@example.com", main)
	exec(t, db, `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, idempotency_key)
	          VALUES ('a-1', $1, 'sam@example.com', 'a-1', 'text/csv', 'b', 'a-1', $2)`, sc.Principal(), script.OutputIdentityKey(sc.ID, "report"))
	save := func(to string) (*script.Script, error) {
		after := *sc
		after.DisplayName = "Sync of orders"
		return &after, script.ApplyEdit(s.WithSave(ctx, to), s, script.Edit{Before: sc, After: &after, Author: script.Author{Email: "sam@example.com", Roles: []string{}}})
	}

	_, err := save("sync")
	require.ErrorIs(t, err, script.ErrVersionConflict)
	got, err := s.GetByID(ctx, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, sc.DisplayName, got.DisplayName)
	assert.Equal(t, sc.Version, got.Version)
	assert.Equal(t, "sync-dev", got.Name)

	saved, err := save("sync-orders")
	require.NoError(t, err)
	assert.Equal(t, "sync-orders", saved.Name)
	got, err = s.GetByID(ctx, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, "Sync of orders", got.DisplayName)
	assert.Equal(t, "sync-orders", got.Name)
	assert.Equal(t, "script:sync-orders", ownerOf(t, db, "portal_assets", "a-1"))
}

// TestRealDB_LoadersAreTheVersionsThatCanRun: a library's loaders are the
// versions that can still run (#2875): a script's latest saved version, and the
// version a released application pins, named with the application.
func TestRealDB_LoadersAreTheVersionsThatCanRun(t *testing.T) {
	db := testdb.New(t)
	s := NewStore(db)
	ctx := context.Background()
	lib := create(t, s, "fmt_h", "sam@example.com", "def fmt(x):\n    return str(x)\n")
	exec(t, db, `UPDATE scripts SET library = true WHERE id = $1`, lib.ID)
	user := create(t, s, "report", "lee@example.com", "load(\"lib:fmt_h@1\", \"fmt\")\n\ndef main():\n    print(fmt(1))\n")
	create(t, s, "unrelated", "lee@example.com", "load(\"lib:fmtXh@1\", \"fmt\")\n\ndef main():\n    print(1)\n")

	got, err := s.Loaders(ctx, "fmt_h", lib.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, Loader{ScriptID: user.ID, Script: "report", Owner: "lee@example.com", Version: 1, Why: WhyLatest}, got[0])

	exec(t, db, `INSERT INTO applications (id, name, owner_email, created_by, current_release) VALUES ('app_1', 'orders', 'lee@example.com', 'lee@example.com', 1)`)
	exec(t, db, `INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app_1', 'script', $1, 'lee@example.com')`, user.ID)
	exec(t, db, `UPDATE scripts SET released_version = 1 WHERE id = $1`, user.ID)
	app, err := s.ReleasedIn(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "orders", app)
	got, err = s.Loaders(ctx, "fmt_h", lib.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{WhyLatest, WhyRelease}, []string{got[0].Why, got[1].Why})

	running, err := s.Running(ctx, user.ID)
	require.NoError(t, err)
	assert.False(t, running)
}
