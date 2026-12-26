//go:build integration

package library

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRecentsRealDB holds what Home reads (#3305): a collection says how many
// assets are in it, each once and without deleted ones, and an item the reader
// can no longer open is not listed.
func TestRecentsRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('a1', 'ann', 'ann@example.com', 'Weekly sales', 'text/csv', 'b', 'k'), ('a2', 'ann', 'ann@example.com', 'Returns', 'text/csv', 'b', 'k'),
			('gone', 'ann', 'ann@example.com', 'Old', 'text/csv', 'b', 'k'), ('theirs', 'ben', 'ben@example.com', 'Payroll', 'text/csv', 'b', 'k')`,
		`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'gone'`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', 'ann', 'ann@example.com', 'Monday meeting'), ('c2', 'ann', 'ann@example.com', 'Empty')`,
		`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s1', 'c1', 'One', 0), ('s2', 'c1', 'Two', 1)`,
		`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1', 's1', 'a1', 0), ('i2', 's1', 'a2', 1), ('i3', 's2', 'a1', 0), ('i4', 's2', 'gone', 1)`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	s := New(db, nil)
	for id, kind := range map[string]Kind{"a1": KindAsset, "gone": KindAsset, "theirs": KindAsset, "c1": KindCollection, "c2": KindCollection} {
		require.NoError(t, s.RecordOpen(ctx, "ann", kind, id))
	}
	items, err := s.Recents(ctx, "ann", portaldomain.NewReach("ann", "ann@example.com", "", portaldomain.ScopeAll), 8)
	require.NoError(t, err)
	got := map[string]int{}
	for _, it := range items {
		got[it.ID] = -1
		if it.Assets != nil {
			got[it.ID] = *it.Assets
		}
	}
	assert.Equal(t, map[string]int{"a1": -1, "c1": 2, "c2": 0}, got)
}

// An administrator opens every asset (#3626), so one they opened stays in their
// own list, and a deleted one does not.
func TestRecentsOfAnAdministratorRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
			('theirs', 'ben', 'ben@example.com', 'Payroll', 'text/csv', 'b', 'k'), ('gone', 'ben', 'ben@example.com', 'Old', 'text/csv', 'b', 'k')`,
		`UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'gone'`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', 'ben', 'ben@example.com', 'Monday meeting')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	s := New(db, nil)
	for id, kind := range map[string]Kind{"theirs": KindAsset, "gone": KindAsset, "c1": KindCollection} {
		require.NoError(t, s.Star(ctx, "ada", kind, id))
	}
	for admin, want := range map[bool][]string{true: {"theirs", "c1"}, false: {}} {
		reach := portaldomain.NewReach("ada", "ada@example.com", "", portaldomain.ScopeAll)
		reach.Admin = admin
		items, err := s.Favorites(ctx, "ada", reach, 8)
		require.NoError(t, err)
		got := []string{}
		for _, it := range items {
			got = append(got, it.ID)
		}
		assert.ElementsMatch(t, want, got, "administrator: %v", admin)
	}
}
