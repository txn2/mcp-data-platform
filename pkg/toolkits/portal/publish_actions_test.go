package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetpublish"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// publishedFixture is a three-version asset whose version 1 is published.
func publishedFixture(t *testing.T) *patchFixture {
	t.Helper()
	f := newPatchFixture(t, patchReport, "text/markdown")
	for _, edit := range []textpatch.Edit{
		{Find: "Revenue grew 12%", Replace: "Revenue grew 13%"},
		{Find: "Revenue grew 13%", Replace: "Revenue grew 14%"},
	} {
		_, result := f.call(t, manageAssetInput{Action: actionPatch, Edits: []textpatch.Edit{edit}})
		require.False(t, result.IsError, errorText(t, result))
	}
	a := f.assets.assets[f.assetID]
	require.Equal(t, 3, a.CurrentVersion)
	a.PublishedVersion = 1
	f.assets.assets[f.assetID] = a
	return f
}

func asViewer(f *patchFixture) {
	f.tk.shareStore = &grantingShareStore{}
	f.ctx = middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "viewer", UserEmail: "viewer@example.com", PersonaName: "readers",
	})
}

// TestPublished_AReaderReadsThePublishedVersion holds #2510 for the content
// actions: a reader reads version 1, the owner reads version 3.
func TestPublished_AReaderReadsThePublishedVersion(t *testing.T) {
	f := publishedFixture(t)
	got, result := f.call(t, manageAssetInput{Action: actionGetContent})
	require.False(t, result.IsError, errorText(t, result))
	assert.Contains(t, got["content"], "Revenue grew 14%", "the owner reads the newest")

	got, result = f.call(t, manageAssetInput{Action: actionGet})
	require.False(t, result.IsError, errorText(t, result))
	assert.Equal(t, true, got["newer_than_published"])
	assert.InDelta(t, 1, got["published_version"], 0)

	asViewer(f)
	got, result = f.call(t, manageAssetInput{Action: actionGetContent})
	require.False(t, result.IsError, errorText(t, result))
	assert.Contains(t, got["content"], "Revenue grew 12%", "a reader reads the published version")
	got, result = f.call(t, manageAssetInput{Action: actionGet})
	require.False(t, result.IsError, errorText(t, result))
	assert.Nil(t, got["newer_than_published"], "a reader is not told about unpublished work")
}

// A reader with history lists and compares versions up to the published one.
func TestPublished_AReadersHistoryStopsAtThePublishedVersion(t *testing.T) {
	f := publishedFixture(t)
	asViewer(f)
	_, result := f.call(t, manageAssetInput{Action: actionListVersions})
	assert.True(t, result.IsError, "no history setting, no history")

	f.tk.historyAllowed = func(string) bool { return true }
	got, result := f.call(t, manageAssetInput{Action: actionListVersions})
	require.False(t, result.IsError, errorText(t, result))
	versions, ok := got["versions"].([]any)
	require.True(t, ok)
	require.Len(t, versions, 1)
	assert.InDelta(t, 1, got[fieldTotal], 0)

	_, result = f.call(t, manageAssetInput{Action: actionDiff, FromVersion: 1, ToVersion: 3})
	require.True(t, result.IsError)
	assert.Contains(t, errorText(t, result), "versions after 1 are not published")
	_, result = f.call(t, manageAssetInput{Action: actionDiff})
	require.True(t, result.IsError, "the default compares the published version with the one before it")
	assert.Contains(t, errorText(t, result), "no earlier version")
}

// pinPublisher applies publishes to the in-memory assets.
type pinPublisher struct {
	assets *inMemoryAssetStore
	err    error
}

func (p *pinPublisher) Publish(_ context.Context, a *portaldomain.Asset, version int, _ string) (int, error) {
	if p.err != nil {
		return 0, p.err
	}
	row := p.assets.assets[a.ID]
	if version == 0 {
		version = row.CurrentVersion
	}
	row.PublishedVersion = version
	row.Status = &portaldomain.AssetStatus{Value: portaldomain.StatusPublished}
	p.assets.assets[a.ID] = row
	return version, nil
}

func (p *pinPublisher) Unpublish(_ context.Context, a *portaldomain.Asset, _ string) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	row := p.assets.assets[a.ID]
	row.PublishedVersion = 0
	p.assets.assets[a.ID] = row
	return true, nil
}

func TestPublishActions(t *testing.T) {
	f := publishedFixture(t)
	_, result := f.call(t, manageAssetInput{Action: actionPublishVersion})
	require.True(t, result.IsError, "without a publisher the action is unknown")

	f.tk.SetPublisher(nil)
	f.tk.SetPublisher(&pinPublisher{assets: f.assets})

	got, result := f.call(t, manageAssetInput{Action: actionPublishVersion, Version: 2})
	require.False(t, result.IsError, errorText(t, result))
	assert.InDelta(t, 2, got["published_version"], 0)
	assert.Equal(t, true, got["newer_than_published"])
	assert.Equal(t, portaldomain.StatusPublished, got["status"])

	got, result = f.call(t, manageAssetInput{Action: actionPublishVersion})
	require.False(t, result.IsError, errorText(t, result))
	assert.InDelta(t, 3, got["published_version"], 0, "no version publishes the newest")
	assert.Equal(t, false, got["newer_than_published"])

	got, result = f.call(t, manageAssetInput{Action: actionUnpublish})
	require.False(t, result.IsError, errorText(t, result))
	assert.InDelta(t, 0, got["published_version"], 0)

	_, result = f.call(t, manageAssetInput{Action: actionPublishVersion, Version: -1})
	assert.True(t, result.IsError)
	_, result = f.call(t, manageAssetInput{Action: actionUnpublish, AssetID: "missing"})
	assert.True(t, result.IsError)

	asViewer(f)
	for _, action := range []string{actionPublishVersion, actionUnpublish} {
		_, result = f.call(t, manageAssetInput{Action: action})
		require.True(t, result.IsError, action)
		assert.Contains(t, errorText(t, result), errPublishPermission, action)
	}
}

func TestPublishActions_Refusals(t *testing.T) {
	f := publishedFixture(t)
	pub := &pinPublisher{assets: f.assets}
	f.tk.SetPublisher(pub)
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"invalid":  {assetpublish.ErrInvalid, "list_versions"},
		"released": {assetpublish.ErrReleased, "released application"},
		"gone":     {assetpublish.ErrNotFound, "asset not found"},
		"other":    {errors.New("boom"), "failed to publish the asset"},
	} {
		t.Run(name, func(t *testing.T) {
			pub.err = tc.err
			for _, action := range []string{actionPublishVersion, actionUnpublish} {
				_, result := f.call(t, manageAssetInput{Action: action})
				require.True(t, result.IsError)
				assert.Contains(t, errorText(t, result), tc.want)
			}
		})
	}
	pub.err = nil
	_, result := f.call(t, manageAssetInput{Action: actionPublishVersion, AssetID: " "})
	assert.True(t, result.IsError)
}

// readBackFails loses the asset after the publish.
type readBackFails struct {
	*inMemoryAssetStore
	reads int
}

func (r *readBackFails) Get(ctx context.Context, id string) (*portal.Asset, error) {
	r.reads++
	if r.reads > 1 {
		return nil, errors.New("gone")
	}
	return r.inMemoryAssetStore.Get(ctx, id)
}

func TestPublishActions_AReadBackFailureSaysTheChangeWasSaved(t *testing.T) {
	f := publishedFixture(t)
	f.tk.SetPublisher(&pinPublisher{assets: f.assets})
	f.tk.assetStore = &readBackFails{inMemoryAssetStore: f.assets}
	_, result := f.call(t, manageAssetInput{Action: actionPublishVersion})
	require.True(t, result.IsError)
	assert.Contains(t, errorText(t, result), "the change was saved")
}

// TestPublished_AReadersRecordIsThePublishedVersion: a reader's get,
// provenance and listing rows describe the published version, not the newer
// ones; the owner's describe the newest (#2510).
func TestPublished_AReadersRecordIsThePublishedVersion(t *testing.T) {
	f := publishedFixture(t)
	a := f.assets.assets[f.assetID]
	a.Provenance = portal.Provenance{Captures: []portal.ProvenanceCapture{{Version: 1}, {Version: 2}, {Version: 3}}}
	f.assets.assets[f.assetID] = a
	owned := []portaldomain.Asset{f.assets.assets[f.assetID]}
	f.tk.showPublished(f.ctx, owned)
	assert.Equal(t, 3, owned[0].CurrentVersion, "the owner's row is the newest")

	asViewer(f)
	got, result := f.call(t, manageAssetInput{Action: actionGet})
	require.False(t, result.IsError, errorText(t, result))
	assert.InDelta(t, 1, got["current_version"], 0)
	prov, ok := got["provenance"].(map[string]any)
	require.True(t, ok)
	assert.Len(t, prov["captures"], 1)

	got, result = f.call(t, manageAssetInput{Action: actionProvenance})
	require.False(t, result.IsError, errorText(t, result))
	assert.Len(t, got["captures"], 1)

	rows := []portaldomain.Asset{f.assets.assets[f.assetID]}
	f.tk.showPublished(f.ctx, rows)
	assert.Equal(t, 1, rows[0].CurrentVersion, "a reader's row is the published version")
}
