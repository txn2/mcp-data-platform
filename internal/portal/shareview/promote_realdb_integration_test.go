//go:build integration

package shareview

// Real-Postgres test for the public-link auto-promote path: a signed-in viewer
// opening a public link gets a derived viewer share, the derivation is
// idempotent, an existing editor is never downgraded, and the owner gets no
// derived share at all.

import (
	"context"
	"database/sql"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const realdbPromoteOwner = "550e8400-e29b-41d4-a716-446655440000"

func seedPromoteAsset(t *testing.T, db *sql.DB, id, owner string) {
	t.Helper()
	store := portalstore.NewPostgresAssetStore(db, nil)
	require.NoError(t, store.Insert(context.Background(), portaldomain.Asset{
		ID: id, OwnerID: owner, OwnerEmail: "owner@example.com", Name: id,
		ContentType: "text/markdown", S3Bucket: "b", S3Key: "k", Tags: []string{}, CurrentVersion: 1,
	}))
}

func TestRealDB_AutoPromoteCreatesAndDoesNotDowngrade(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	seedPromoteAsset(t, db, "asset_promo", realdbPromoteOwner)
	shareStore := portalstore.NewPostgresShareStore(db)
	pages := New(Deps{Shares: shareStore, Admits: func([]string) bool { return true }})
	link := promoLink(t, shareStore, "share_link", nil)
	asset := object{portaldomain.TargetTypeAsset, "asset_promo", realdbPromoteOwner, link}

	viewer := &access.User{UserID: "viewer1", Email: "viewer1@example.com"}

	// First public-link login → derived viewer share with origin=public_link_login.
	assert.True(t, pages.opensInPortal(ctx, asset, viewer))
	got, err := shareStore.GetActiveShareForTarget(ctx, portaldomain.TargetTypeAsset, "asset_promo", viewer.UserID, viewer.Email)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, portaldomain.PermissionViewer, got.Permission)
	assert.Equal(t, portaldomain.OriginPublicLinkLogin, got.Origin)

	// Idempotent: a second visit does not add a duplicate, and still reports the
	// asset as one this viewer opens in their own portal (#1473).
	assert.True(t, pages.opensInPortal(ctx, asset, viewer))
	shares, err := shareStore.ListByAsset(ctx, "asset_promo")
	require.NoError(t, err)
	assert.Len(t, shares, 2, "the link and the viewer's own")

	// An existing editor must not be downgraded.
	editor := &access.User{UserID: "editor1", Email: "editor1@example.com"}
	require.NoError(t, shareStore.Insert(ctx, &portaldomain.Share{
		ID: "share_editor", AssetID: "asset_promo", Token: "tok_editor", CreatedBy: "owner@example.com",
		SharedWithUserID: editor.UserID, SharedWithEmail: editor.Email, Permission: portaldomain.PermissionEditor,
	}))
	assert.True(t, pages.opensInPortal(ctx, asset, editor))
	editorShare, err := shareStore.GetActiveShareForTarget(ctx, portaldomain.TargetTypeAsset, "asset_promo", editor.UserID, editor.Email)
	require.NoError(t, err)
	require.NotNil(t, editorShare)
	assert.Equal(t, portaldomain.PermissionEditor, editorShare.Permission)

	// The owner gets no derived share.
	owner := &access.User{UserID: realdbPromoteOwner, Email: "owner@example.com"}
	assert.True(t, pages.opensInPortal(ctx, asset, owner))
	ownerShare, err := shareStore.GetActiveShareForTarget(ctx, portaldomain.TargetTypeAsset, "asset_promo", owner.UserID, owner.Email)
	require.NoError(t, err)
	assert.Nil(t, ownerShare)
}

// promoLink makes a link to asset_promo that ends at ends, nil for never.
func promoLink(t *testing.T, store portaldomain.ShareStore, id string, ends *time.Time) *portaldomain.Share {
	t.Helper()
	link := &portaldomain.Share{ID: id, AssetID: "asset_promo", Token: "tok_" + id, CreatedBy: "owner@example.com", ExpiresAt: ends}
	require.NoError(t, store.Insert(context.Background(), link))
	return link
}

// The viewer's own share has the end of the link it came from, follows it when
// that is moved, and ends when somebody ends the link. A share they were given
// by name does not.
func TestRealDB_ViewerShareEndsWithItsLink(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	seedPromoteAsset(t, db, "asset_promo", realdbPromoteOwner)
	store := portalstore.NewPostgresShareStore(db)
	pages := New(Deps{Shares: store, Admits: func(roles []string) bool { return len(roles) > 0 }})
	of := func(u *access.User) *portaldomain.Share {
		got, err := store.GetActiveShareForTarget(ctx, portaldomain.TargetTypeAsset, "asset_promo", u.UserID, u.Email)
		require.NoError(t, err)
		return got
	}
	tomorrow := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	link := promoLink(t, store, "share_link", &tomorrow)
	asset := object{portaldomain.TargetTypeAsset, "asset_promo", realdbPromoteOwner, link}

	stranger := &access.User{UserID: "new", Email: "new@example.com"}
	assert.False(t, pages.opensInPortal(ctx, asset, stranger))
	assert.Nil(t, of(stranger), "an account the portal does not admit gets no share")

	viewer := &access.User{UserID: "viewer1", Email: "viewer1@example.com", Roles: []string{"analyst"}}
	require.True(t, pages.opensInPortal(ctx, asset, viewer))
	require.NotNil(t, of(viewer))
	require.NotNil(t, of(viewer).ExpiresAt)
	assert.True(t, of(viewer).ExpiresAt.Equal(tomorrow))

	later := tomorrow.Add(24 * time.Hour)
	require.NoError(t, store.UpdateLink(ctx, link.ID, portaldomain.LinkUpdate{AccessMode: link.AccessMode, ExpiresAt: &later}))
	assert.True(t, of(viewer).ExpiresAt.Equal(later), "a link that is open longer is open longer for them")

	named := &access.User{UserID: "named", Email: "named@example.com", Roles: []string{"analyst"}}
	require.NoError(t, store.Insert(ctx, &portaldomain.Share{
		ID: "share_named", AssetID: "asset_promo", Token: "tok_named", CreatedBy: "owner@example.com", SharedWithEmail: named.Email,
	}))
	require.True(t, pages.opensInPortal(ctx, asset, named))

	// Somebody who came by the link and is given a share by name afterwards
	// keeps that one, and so does somebody whose permission is chosen.
	for i, perm := range []portaldomain.SharePermission{portaldomain.PermissionViewer, portaldomain.PermissionEditor} {
		came := &access.User{UserID: "came" + strconv.Itoa(i), Email: "came" + strconv.Itoa(i) + "@example.com", Roles: []string{"analyst"}}
		require.True(t, pages.opensInPortal(ctx, asset, came))
		if i == 0 {
			share, err := portaldomain.BuildShare(portaldomain.ShareTarget{AssetID: "asset_promo"}, "owner@example.com", portaldomain.ShareSpec{RecipientEmail: came.Email})
			require.NoError(t, err)
			out, err := assetshare.Grant(ctx, store, &share, true)
			require.NoError(t, err)
			assert.Equal(t, assetshare.Created, out.Outcome)
		} else {
			require.NoError(t, assetshare.SetPermission(ctx, store, of(came), perm))
		}
		defer func() {
			require.NotNil(t, of(came))
			assert.Equal(t, perm, of(came).Permission)
			assert.Nil(t, of(came).ExpiresAt)
		}()
	}

	require.NoError(t, store.Revoke(ctx, link.ID))
	assert.Nil(t, of(viewer))
	assert.NotNil(t, of(named))

	// A visit that was under way when the link ended leaves nothing open.
	late := &access.User{UserID: "late", Email: "late@example.com", Roles: []string{"analyst"}}
	pages.opensInPortal(ctx, asset, late)
	assert.Nil(t, of(late))
}
