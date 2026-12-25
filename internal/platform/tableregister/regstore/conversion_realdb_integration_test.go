//go:build integration

package regstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_AConversionIsWaitedOnByToken (#3147): a registration written
// waiting on its conversion reads back in that state with no columns; a
// report counts only for the conversion the record waits on, a later claim
// takes its place, a failure is kept with its reason, and completing the
// record clears the conversion and keeps the rows it wrote.
func TestRealDB_AConversionIsWaitedOnByToken(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := NewPostgresStore(db)

	reg := tableregister.Registration{
		ID: "reg_conv", SourceKind: tableregister.KindResource, SourceID: "res_1",
		Connection: "scratch", Catalog: "scratch", Schema: "uploads", Table: "big_file",
		Location: "s3://b/d/_tables/reg_conv/", RegisteredBy: "alice@example.com", Follow: true,
		Format: tableregister.FormatParquet, ConvertedKey: "d/_tables/reg_conv/data.parquet",
		Conversion: tableregister.Conversion{State: tableregister.StateConverting, TotalBytes: 900, Token: "t1"},
	}
	require.NoError(t, s.Insert(ctx, reg))
	got, err := s.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.Equal(t, tableregister.StateConverting, got.State)
	assert.EqualValues(t, 900, got.TotalBytes)
	assert.False(t, got.At.IsZero(), "a conversion written is one that has reported")
	assert.False(t, got.Created(), "no table yet")

	ok, err := s.ReportConversion(ctx, reg.ID, tableregister.Conversion{
		State: tableregister.StateConverting, ReadBytes: 300, TotalBytes: 900, Token: "t1",
	})
	require.NoError(t, err)
	assert.True(t, ok)
	got, err = s.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 300, got.ReadBytes)

	require.NoError(t, s.ClaimConversion(ctx, reg.ID, tableregister.Claim{
		Token: "t2", Total: 1000, FollowChoice: tableregister.FollowChoice{Revision: got.Revision},
	}))
	ok, err = s.ReportConversion(ctx, reg.ID, tableregister.Conversion{State: tableregister.StateConverting, Token: "t1"})
	require.NoError(t, err)
	assert.False(t, ok, "the conversion a later one took the place of is not waited on")

	ok, err = s.ReportConversion(ctx, reg.ID, tableregister.Conversion{
		State: tableregister.StateFailed, Error: "line 4: not a number", Token: "t2",
	})
	require.NoError(t, err)
	assert.True(t, ok)
	got, err = s.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.Equal(t, tableregister.StateFailed, got.State)
	assert.Equal(t, "line 4: not a number", got.Error)
	ok, err = s.ReportConversion(ctx, reg.ID, tableregister.Conversion{State: tableregister.StateConverting, Token: "t2"})
	require.NoError(t, err)
	assert.False(t, ok, "a failed conversion reports no more")

	done := *got
	done.Columns = []tableregister.Column{{Name: "id", Type: "BIGINT"}, {Name: "count", Type: "BIGINT", StoredAs: "UINT32"}}
	done.Rows = 4_000_000
	stale := done
	stale.Token = "t1"
	require.ErrorIs(t, s.Relocate(ctx, reg.ID, stale), tableregister.ErrNotFound,
		"a conversion a later one took the place of does not write the record")
	require.NoError(t, s.Relocate(ctx, reg.ID, done))
	got, err = s.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.Equal(t, tableregister.Conversion{}, got.Conversion)
	assert.EqualValues(t, 4_000_000, got.Rows)
	assert.Equal(t, done.Columns, got.Columns, "what the file stores a widened column as is kept with it (#3173)")
	assert.True(t, got.Created())
}
