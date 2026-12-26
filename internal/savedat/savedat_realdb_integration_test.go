//go:build integration

package savedat_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const fileID = "11111111-1111-1111-1111-111111111111"

// TestTheSecondOfTwoEditsIsRefused_RealDB: ann and ben open the same thing, ben
// saves first, and ann's save says so instead of replacing his.
func TestTheSecondOfTwoEditsIsRefused_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	assets, colls := portal.NewPostgresAssetStore(db, nil), portal.NewPostgresCollectionStore(db, nil)
	files, saved := resource.NewPostgresStore(db), views.New(db)
	require.NoError(t, assets.Insert(ctx, portal.Asset{ID: "x", OwnerID: "ann", OwnerEmail: "ann@example.com", Name: "X", ContentType: "text/csv", S3Bucket: "b", S3Key: "k", Tags: []string{}, CurrentVersion: 1}))
	require.NoError(t, colls.Insert(ctx, portal.Collection{ID: "x", OwnerID: "ann", OwnerEmail: "ann@example.com", Name: "X"}))
	require.NoError(t, files.Insert(ctx, resource.Resource{ID: fileID, Scope: resource.ScopeGlobal, Filename: "x.csv", DisplayName: "X", Description: "d", MIMEType: "text/csv", S3Key: "k", URI: "mcp://global/x.csv", UploaderSub: "ann", UploaderEmail: "ann@example.com"}))
	v := &views.View{OwnerID: "ann", OwnerEmail: "ann@example.com", Name: "X"}
	require.NoError(t, saved.Create(ctx, v))

	name := "Y"
	for table, one := range map[string]struct {
		id    string
		write func(ctx context.Context) error
	}{
		savedat.Assets:      {"x", func(ctx context.Context) error { return assets.Update(ctx, "x", portal.AssetUpdate{Name: &name}) }},
		savedat.Collections: {"x", func(ctx context.Context) error { return colls.Update(ctx, "x", name, "") }},
		savedat.Files:       {fileID, func(ctx context.Context) error { return files.Update(ctx, fileID, resource.Update{DisplayName: &name}) }},
		savedat.Views: {v.ID, func(ctx context.Context) error {
			edit := *v
			edit.Name = name
			return saved.Update(ctx, &edit)
		}},
	} {
		opened := read(t, db, table, one.id)
		based := func(who string) context.Context {
			return basedon.With(savedat.ActingAs(ctx, who), opened.In(time.FixedZone("x", 3600)).Format(time.RFC3339Nano))
		}
		require.NoError(t, one.write(based("ben@example.com")), table)
		err := one.write(based("ann@example.com"))
		var stale *basedon.StaleError
		require.ErrorAs(t, err, &stale, table)
		assert.Equal(t, "ben@example.com", stale.By, table)
		assert.True(t, stale.At.After(opened), table)
		require.NoError(t, one.write(savedat.ActingAs(ctx, "ann@example.com")), "%s: a write that names no base replaces, as before", table)
		require.Error(t, one.write(basedon.With(ctx, "nonsense")), table)
	}

	// New content is compared with the version it was written over.
	versions := portal.NewPostgresVersionStore(db, nil, nil, nil)
	write := func(base, by string) error {
		_, err := versions.CreateVersion(basedon.With(savedat.ActingAs(ctx, by), base), portaldomain.AssetVersion{ID: base + by, AssetID: "x", S3Key: "k" + by, S3Bucket: "b", ContentType: "text/csv", CreatedBy: by})
		return err
	}
	require.NoError(t, write("1", "ben@example.com"))
	var stale *basedon.StaleError
	require.ErrorAs(t, write("1", "ann@example.com"), &stale)
	assert.Equal(t, "ben@example.com", stale.By)
	require.NoError(t, write("2", "ann@example.com"))
	require.ErrorAs(t, write(read(t, db, savedat.Assets, "x").Add(-time.Second).Format(time.RFC3339Nano), "ben@example.com"), &stale)
	assert.Equal(t, "ann@example.com", stale.By)

	// So is a new version of a file.
	revise, _ := files.(resource.VersionStore)
	at := read(t, db, savedat.Files, fileID).Format(time.RFC3339Nano)
	rev := resource.Revision{ResourceID: fileID, MIMEType: "text/csv", S3Key: "k2"}
	_, err := revise.AddRevision(basedon.With(savedat.ActingAs(ctx, "ben@example.com"), at), rev)
	require.NoError(t, err)
	_, err = revise.AddRevision(basedon.With(ctx, at), rev)
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, "ben@example.com", stale.By)
}

func read(t *testing.T, db *sql.DB, table, id string) (at time.Time) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT updated_at FROM `+table+` WHERE id = $1`, id).Scan(&at))
	return at
}
