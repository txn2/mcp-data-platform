//go:build integration

package regstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_AChangeOfATableIsRecordedWithWhoMadeIt (#3432): the columns asked
// for are kept while the table waits on its first conversion, a table made
// again is read as it was asked for, and each change counts and names its
// maker.
func TestRealDB_AChangeOfATableIsRecordedWithWhoMadeIt(t *testing.T) {
	ctx := context.Background()
	s := NewPostgresStore(testdb.New(t))
	asked := []tableregister.Column{{Name: "opened", Type: "DATE"}}
	require.NoError(t, s.Insert(ctx, tableregister.Registration{
		ID: "reg_1", SourceKind: tableregister.KindResource, SourceID: "res_1",
		Connection: "scratch", Catalog: "scratch", Schema: "uploads", Table: "stores",
		RegisteredBy: "alice@example.com", ColumnsGiven: true, Asked: asked, AllVarchar: true,
		Conversion: tableregister.Conversion{State: tableregister.StateConverting, Token: "t1"},
	}))
	got, err := s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Equal(t, asked, got.Asked)
	assert.Equal(t, 1, got.Revision)
	assert.Empty(t, got.ChangedBy)
	assert.True(t, got.ChangedAt.IsZero())

	made := *got
	made.Location, made.Columns, made.Headerless, made.AllVarchar = "s3://b/d/", asked, true, false
	made.ChangedBy = "sam@example.com"
	require.NoError(t, s.Relocate(ctx, "reg_1", made))
	got, err = s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Empty(t, got.Asked)
	assert.True(t, got.Headerless)
	assert.False(t, got.AllVarchar)
	assert.Equal(t, 2, got.Revision)
	assert.Equal(t, "sam@example.com", got.ChangedBy)
	assert.False(t, got.ChangedAt.IsZero())

	require.NoError(t, s.SetFollow(ctx, "reg_1", tableregister.FollowChoice{Follow: true, Repair: true, By: "alice@example.com", Revision: 2}))
	got, err = s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.True(t, got.Follow)
	assert.True(t, got.Repair)
	assert.Equal(t, 3, got.Revision)
	assert.Equal(t, "alice@example.com", got.ChangedBy)
	assert.ErrorIs(t, s.SetFollow(ctx, "gone", tableregister.FollowChoice{}), tableregister.ErrNotFound)
}

// TestRealDB_AChangeIsWrittenOverTheRevisionItBeganFrom: of two changes that
// began from one revision the second is refused with who was first, whatever
// it changes, and the choice of a change is recorded with the rest of it.
func TestRealDB_AChangeIsWrittenOverTheRevisionItBeganFrom(t *testing.T) {
	ctx := context.Background()
	s := NewPostgresStore(testdb.New(t))
	require.NoError(t, s.Insert(ctx, tableregister.Registration{
		ID: "reg_1", SourceKind: tableregister.KindResource, SourceID: "res_1", Connection: "scratch", Catalog: "scratch",
		Schema: "uploads", Table: "stores", Location: "s3://b/d/", RegisteredBy: "alice@example.com",
		Columns: []tableregister.Column{{Name: "store", Type: "VARCHAR"}},
	}))
	first, err := s.Get(ctx, "reg_1")
	require.NoError(t, err)
	mine := *first
	mine.Columns, mine.Follow, mine.ChangedBy = []tableregister.Column{{Name: "shop", Type: "VARCHAR"}}, true, "sam@example.com"
	require.NoError(t, s.Relocate(ctx, "reg_1", mine))

	theirs := *first
	theirs.Columns = []tableregister.Column{{Name: "place", Type: "VARCHAR"}}
	old := tableregister.FollowChoice{By: "alice@example.com", Revision: first.Revision}
	for name, write := range map[string]func() error{
		"columns": func() error { return s.Relocate(ctx, "reg_1", theirs) },
		"choice":  func() error { return s.SetFollow(ctx, "reg_1", old) },
		"conversion": func() error {
			return s.ClaimConversion(ctx, "reg_1", tableregister.Claim{Token: "t", FollowChoice: old})
		},
		"removal": func() error { return s.DeleteAt(ctx, "reg_1", first.Revision) },
	} {
		var stale *basedon.StaleError
		require.ErrorAs(t, write(), &stale, name)
		assert.Equal(t, "sam@example.com", stale.By, name)
		assert.Equal(t, "1", stale.Asked, name)
		assert.Equal(t, "2", stale.Current, name)
		assert.False(t, stale.At.IsZero(), name)
	}
	now, err := s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Equal(t, mine.Columns, now.Columns)
	assert.True(t, now.Follow)
	assert.Empty(t, now.Token)

	// A person's conversion records their choice with it, and the platform's
	// own leaves the choice and the revision.
	require.NoError(t, s.ClaimConversion(ctx, "reg_1", tableregister.Claim{
		Token: "t1", Total: 9, FollowChoice: tableregister.FollowChoice{Repair: true, By: "alice@example.com", Revision: 2},
	}))
	require.NoError(t, s.ClaimConversion(ctx, "reg_1", tableregister.Claim{
		Token: "t2", Total: 9, FollowChoice: tableregister.FollowChoice{Revision: 3},
	}))
	now, err = s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Equal(t, 3, now.Revision)
	assert.Equal(t, "alice@example.com", now.ChangedBy)
	assert.False(t, now.Follow)
	assert.True(t, now.Repair)

	// A conversion that ends leaves a choice made while it ran.
	require.NoError(t, s.SetFollow(ctx, "reg_1", tableregister.FollowChoice{Follow: true, By: "alice@example.com", Revision: 3}))
	done := *now
	done.Token = "t2"
	require.NoError(t, s.Relocate(ctx, "reg_1", done))
	now, err = s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.True(t, now.Follow)
	assert.False(t, now.Repair)

	require.NoError(t, s.DeleteAt(ctx, "reg_1", now.Revision))
	require.ErrorIs(t, s.DeleteAt(ctx, "reg_1", now.Revision), tableregister.ErrNotFound)

	// Registered again under its id, the table goes on counting.
	again := *now
	again.Revision, again.ChangedBy, again.Token = now.Revision+1, "sam@example.com", ""
	require.NoError(t, s.Insert(ctx, again))
	got, err := s.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Equal(t, now.Revision+1, got.Revision)
	assert.Equal(t, "sam@example.com", got.ChangedBy)
	assert.False(t, got.ChangedAt.IsZero())
}
