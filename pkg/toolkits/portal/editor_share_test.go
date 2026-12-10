package portal

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// permissionShareStore grants one address a direct share of one permission,
// which is the state of an asset shared with that person; every other caller
// holds none (the real store answers (nil, nil) for no active share).
type permissionShareStore struct {
	portal.ShareStore
	email string
	perm  portal.SharePermission
}

func (s permissionShareStore) GetActiveShareForTarget(_ context.Context, _, targetID, _, email string) (*portal.Share, error) {
	if strings.EqualFold(email, s.email) {
		return &portal.Share{AssetID: targetID, Permission: s.perm}, nil
	}
	return nil, nil //nolint:nilnil // models the real store: no active share is not an error
}

func (permissionShareStore) GetUserAssetPermissionViaCollection(context.Context, string, string, string) (portal.SharePermission, error) {
	return "", nil
}

const sharedWith = "ed@example.com"

// sharedFixture is the patch fixture with the asset shared to sharedWith at
// perm, called as sharedWith.
func sharedFixture(t *testing.T, perm portal.SharePermission, roles ...string) *patchFixture {
	t.Helper()
	f := newPatchFixture(t, patchReport, "text/markdown")
	f.tk.shareStore = permissionShareStore{email: sharedWith, perm: perm}
	f.ctx = middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "ed", UserEmail: sharedWith, Roles: roles,
	})
	return f
}

// TestManageAsset_AnEditorSharePatchesAndUpdates holds #2975: a person with
// an editor share patches and updates the asset as they can in the portal.
func TestManageAsset_AnEditorSharePatchesAndUpdates(t *testing.T) {
	f := sharedFixture(t, portal.PermissionEditor)
	_, result := f.call(t, manageAssetInput{
		Action: actionPatch,
		Edits:  []textpatch.Edit{{Find: "See the table above.", Replace: "See Table 1."}},
	})
	require.False(t, result.IsError, errorText(t, result))
	assert.Contains(t, f.storedBody(t), "See Table 1.")

	_, result = f.call(t, manageAssetInput{Action: actionUpdate, Content: "# Rewritten\n"})
	require.False(t, result.IsError, errorText(t, result))
	assert.Equal(t, "# Rewritten\n", f.storedBody(t))
}

// TestManageAsset_AViewerShareIsRefused: a viewer share writes nothing, and
// the refusal names the editor share as what is missing.
func TestManageAsset_AViewerShareIsRefused(t *testing.T) {
	f := sharedFixture(t, portal.PermissionViewer)
	for _, in := range []manageAssetInput{
		{Action: actionPatch, Edits: []textpatch.Edit{{Find: "See the table above.", Replace: "x"}}},
		{Action: actionUpdate, Content: "# Rewritten\n"},
	} {
		_, result := f.call(t, in)
		require.True(t, result.IsError, in.Action)
		assert.Contains(t, errorText(t, result), "editor share", in.Action)
	}
	assert.Equal(t, patchReport, f.storedBody(t))
}

// TestManageAsset_AnExternalPersonsEditorShareIsAViewers: the portal holds a
// person of an external persona to viewer whatever a share grants (#2092).
func TestManageAsset_AnExternalPersonsEditorShareIsAViewers(t *testing.T) {
	f := sharedFixture(t, portal.PermissionEditor, "client")
	f.tk.externalRoles = func(roles []string) bool { return len(roles) > 0 && roles[0] == "client" }
	_, result := f.call(t, manageAssetInput{Action: actionUpdate, Content: "# Rewritten\n"})
	require.True(t, result.IsError)
	assert.Equal(t, patchReport, f.storedBody(t))
}

// TestManageAsset_AnEditorCannotDoWhatOnlyTheOwnerDoes: retention, status and
// delete stay the owner's and an administrator's, as in the portal.
func TestManageAsset_AnEditorCannotDoWhatOnlyTheOwnerDoes(t *testing.T) {
	f := sharedFixture(t, portal.PermissionEditor)
	two := 2
	for _, in := range []manageAssetInput{
		{Action: actionUpdate, MaxVersions: httpjson.OptionalInt{Present: true, Value: &two}},
		{Action: actionUpdate, Status: "published"},
		{Action: actionDelete},
	} {
		_, result := f.call(t, in)
		require.True(t, result.IsError, in.Action)
	}
	asset, err := f.assets.Get(context.Background(), f.assetID)
	require.NoError(t, err)
	assert.Nil(t, asset.DeletedAt, "an editor's delete is refused")
}
