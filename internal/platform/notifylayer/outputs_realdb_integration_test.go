//go:build integration

package notifylayer

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A script's outputs are the assets it wrote (#3065): not those of another
// script, of another person's script of the same name, of a person, or of an
// export that borrowed its key, and not a deleted one.
func TestRealDB_ScriptOutputsAreItsOwn(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	mine, theirs := addScript(ctx, t, db, "stock", "a@example.com"), addScript(ctx, t, db, "stock", "b@example.com")
	other := addScript(ctx, t, db, "sales", "a@example.com")

	asset := func(id, owner, key, producer, change string) {
		t.Helper()
		_, err := db.ExecContext(ctx, `INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, idempotency_key, updated_at)
			VALUES ($1, $2, $1, 'text/html', 'b', $1, $3, NOW() + $4::interval)`, id, owner, key, change)
		require.NoError(t, err)
		if producer != "" {
			_, err = db.ExecContext(ctx, `INSERT INTO content_producers (target_kind, target_id, producer_kind, producer_id, created)
				VALUES ('asset', $1, 'script', $2, true)`, id, producer)
			require.NoError(t, err)
		}
	}
	asset("weekly", "script:stock", "script:"+mine+":weekly", mine, "1 hour")
	asset("daily", "script:stock", "script:"+mine+":daily", mine, "2 hours")
	asset("unrecorded", "script:stock", "script:"+mine+":unrecorded", "", "0")
	asset("their-weekly", "script:stock", "script:"+theirs+":weekly", theirs, "0")
	asset("sales-weekly", "script:sales", "script:"+other+":weekly", other, "0")
	asset("borrowed", "script:stock", "script:"+mine+":borrowed", theirs, "0")
	asset("borrowed-by-sales", "script:sales", "script:"+mine+":borrowed2", other, "0")
	asset("a-person", "a@example.com", "script:"+mine+":person", "", "0")
	asset("deleted", "script:stock", "script:"+mine+":gone", mine, "0")
	_, err := db.ExecContext(ctx, `UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'deleted'`)
	require.NoError(t, err)

	store := NewScriptOutputs(db)
	got, err := store.Outputs(ctx, mine, "weekly")
	require.NoError(t, err)
	assert.Equal(t, []ScriptOutput{
		{Name: "weekly", AssetID: "weekly"}, {Name: "daily", AssetID: "daily"}, {Name: "unrecorded", AssetID: "unrecorded"},
	}, got, "the one named first, then the latest written")
	for _, name := range []string{"borrowed", "borrowed2", "person", "gone"} {
		got, err := store.Outputs(ctx, mine, name)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, "daily", got[0].Name, "%s is not the script's", name)
	}
	got, err = store.Outputs(ctx, theirs, "weekly")
	require.NoError(t, err)
	assert.Equal(t, []ScriptOutput{{Name: "weekly", AssetID: "their-weekly"}}, got)
}

func addScript(ctx context.Context, t *testing.T, db *sql.DB, name, owner string) (id string) {
	t.Helper()
	require.NoError(t, db.QueryRowContext(ctx,
		`INSERT INTO scripts (name, owner_email, source_code) VALUES ($1, $2, 'def main(): pass') RETURNING id::text`, name, owner).Scan(&id))
	return id
}
