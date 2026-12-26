package portal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	portalpkg "github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// purges records what was deleted for good.
type purges struct {
	gone []string
	err  error
}

func (p *purges) PurgeAsset(_ context.Context, id string) error { return p.did("asset:" + id) }

func (p *purges) PurgeCollection(_ context.Context, id string) error {
	return p.did("collection:" + id)
}

func (p *purges) did(what string) error {
	if p.err != nil {
		return p.err
	}
	p.gone = append(p.gone, what)
	return nil
}

// TestDeleteSaysWhereItIs: a plain delete names the day Trash lets go and how
// to delete for good; a permanent one says it is gone.
func TestDeleteSaysWhereItIs(t *testing.T) {
	tk, assets, colls := libraryToolkit(&fakeLibrary{})
	p := &purges{}
	tk.SetPurger(p)
	for _, id := range []string{"a1", "a2", "a3", "a4"} {
		assets.assets[id] = portalpkg.Asset{ID: id, OwnerID: "u1", Name: id}
	}
	assets.assets["other"] = portalpkg.Asset{ID: "other", OwnerID: "u2"}
	colls.collections["c1"] = portalpkg.Collection{ID: "c1", OwnerID: "u1"}
	colls.collections["c2"] = portalpkg.Collection{ID: "c2", OwnerID: "u1"}
	call := func(in manageAssetInput) (map[string]any, bool) {
		t.Helper()
		res, _, err := tk.handleManageAsset(libCtx(false), nil, in)
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &out))
		return out, res.IsError
	}
	day := time.Now().UTC().Add(30 * 24 * time.Hour).Format("2 January 2006")

	out, failed := call(manageAssetInput{Action: actionDelete, AssetID: "a1"})
	require.False(t, failed)
	assert.Contains(t, out["message"], "In Trash until "+day)
	assert.Contains(t, out["message"], "permanent=true and asset_id a1")
	assert.NotEmpty(t, out["purge_at"])
	assert.Empty(t, p.gone)

	out, failed = call(manageAssetInput{Action: actionDelete, AssetID: "a1", Permanent: true})
	require.False(t, failed, "one already in Trash")
	assert.Contains(t, out["message"], "Deleted for good")
	assert.NotContains(t, out, "purge_at")
	_, failed = call(manageAssetInput{Action: actionDelete, AssetID: "a2", Permanent: true})
	require.False(t, failed, "one that was not")
	assert.NotNil(t, assets.assets["a2"].DeletedAt, "it goes by Trash, so a failed removal can be tried again")
	assert.Equal(t, []string{"asset:a1", "asset:a2"}, p.gone)

	out, failed = call(manageAssetInput{Action: actionDeleteCollection, CollectionID: "c1"})
	require.False(t, failed)
	assert.Contains(t, out["message"], "permanent=true and collection_id c1")
	for _, id := range []string{"c1", "c2"} {
		_, failed = call(manageAssetInput{Action: actionDeleteCollection, CollectionID: id, Permanent: true})
		require.False(t, failed)
	}
	assert.Equal(t, []string{"collection:c1", "collection:c2"}, p.gone[2:])

	_, failed = call(manageAssetInput{Action: actionDelete, AssetID: "a3"})
	require.False(t, failed)
	out, _ = call(manageAssetInput{Action: actionDelete, AssetIDs: []string{"a3", "a4", "other", "none"}, Permanent: true})
	assert.Equal(t, []any{"a3", "a4"}, out["applied"])
	assert.Len(t, out["skipped"], 2)
	assert.Contains(t, out["message"], "Deleted for good")
}

// TestPermanentDeleteIsTheOwners: nobody deletes another person's asset or
// collection for good, and one in their Trash reads as not there.
func TestPermanentDeleteIsTheOwners(t *testing.T) {
	tk, assets, colls := libraryToolkit(&fakeLibrary{})
	p := &purges{}
	now := time.Now()
	assets.assets["live"] = portalpkg.Asset{ID: "live", OwnerID: "u2"}
	assets.assets["gone"] = portalpkg.Asset{ID: "gone", OwnerID: "u2", DeletedAt: &now}
	assets.assets["mine"] = portalpkg.Asset{ID: "mine", OwnerID: "u1"}
	colls.collections["gone"] = portalpkg.Collection{ID: "gone", OwnerID: "u2", DeletedAt: &now}
	colls.collections["mine"] = portalpkg.Collection{ID: "mine", OwnerID: "u1"}
	refused := func(why string, admin bool, in manageAssetInput) {
		t.Helper()
		in.Permanent = true
		res, _, err := tk.handleManageAsset(libCtx(admin), nil, in)
		require.NoError(t, err)
		require.True(t, res.IsError)
		assert.Contains(t, resultText(t, res), why)
	}
	refused("only on its retention schedule", false, manageAssetInput{Action: actionDelete, AssetID: "mine"})
	refused("only on its retention schedule", false, manageAssetInput{Action: actionDeleteCollection, CollectionID: "mine"})
	refused("only on its retention schedule", true, manageAssetInput{Action: actionDelete, AssetID: "gone"})
	assert.Nil(t, assets.assets["mine"].DeletedAt, "nothing was deleted")
	tk.SetPurger(p)
	refused("only delete your own", false, manageAssetInput{Action: actionDelete, AssetID: "live"})
	refused("not in your trash", false, manageAssetInput{Action: actionDelete, AssetID: "gone"})
	refused("not in your trash", false, manageAssetInput{Action: actionDeleteCollection, CollectionID: "gone"})
	assert.Empty(t, p.gone)
	p.err = errors.New("its stored files could not all be removed; try again")
	refused("is in Trash and not yet deleted for good", true, manageAssetInput{Action: actionDelete, AssetID: "gone"})
}

// TestDeleteAFileForGood: a file goes by Trash and out of it, one already in
// Trash is named by its reference, and force still stands between a file and
// what uses it.
func TestDeleteAFileForGood(t *testing.T) {
	tk, w, holds := lifecycleToolkit(t)
	w.located = w.existingOrDefault()
	plain := decodeDelete(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, Path: "datasets", Filename: "weather.csv"}))
	assert.False(t, plain.Permanent)
	assert.Contains(t, plain.Message, "permanent=true and reference mcp:resource:res1")
	assert.Empty(t, w.purged)

	gone := decodeDelete(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, Path: "datasets", Filename: "weather.csv", Permanent: new(true)}))
	assert.True(t, gone.Permanent)
	assert.Contains(t, gone.Message, "Deleted for good")
	assert.Equal(t, []string{"res1"}, w.purged)

	holds.holds = ResourceHolds{Assets: 1}
	held := decodeDelete(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, Path: "datasets", Filename: "weather.csv", Permanent: new(true)}))
	assert.False(t, held.Deleted)
	assert.Len(t, w.purged, 1)
	holds.holds = ResourceHolds{}

	w.purgeErr = errors.New("bucket unreachable")
	res := callResource(t, tk, manageResourceInput{Action: resourceActionDelete, Path: "datasets", Filename: "weather.csv", Permanent: new(true)})
	require.True(t, res.IsError)
	assert.Contains(t, errText(t, res), "in Trash and not yet deleted for good")
	w.purgeErr = nil

	w.getErr = resource.ErrNoSuchResource
	w.inTrash = map[string]*resource.Resource{"old": {ID: "old", URI: "mcp://global/old.csv", Filename: "old.csv"}}
	old := manageResourceInput{Action: resourceActionDelete, Reference: "mcp:resource:old"}
	require.True(t, callResource(t, tk, old).IsError, "a plain delete finds nothing to delete in Trash")
	old.Permanent = new(true)
	assert.True(t, decodeDelete(t, callResource(t, tk, old)).Deleted)
	unknown := old
	unknown.Reference = "mcp:resource:none"
	require.True(t, callResource(t, tk, unknown).IsError)
	w.purgeErr = errors.New("bucket unreachable")
	assert.Contains(t, errText(t, callResource(t, tk, old)), "bucket unreachable")
}

// TestDeleteFilesForGood: a list takes files and files in Trash.
func TestDeleteFilesForGood(t *testing.T) {
	tk, w, _ := batchToolkit(t)
	w.inTrash = map[string]*resource.Resource{"old": {ID: "old", URI: "mcp://global/old.csv", Filename: "old.csv"}}
	var live string
	for id := range w.files {
		if !w.readOnly[id] && !w.hidden[id] {
			live = id
			break
		}
	}
	out := callResource(t, tk, manageResourceInput{
		Action: resourceActionDelete, References: []string{"mcp:resource:" + live, "mcp:resource:old", "mcp:resource:none"}, Permanent: new(true), Force: true,
	})
	require.False(t, out.IsError)
	assert.Equal(t, []string{live, "old"}, w.purged)
	assert.Contains(t, resultText(t, out), "Deleted for good")
	w.purgeErr = errors.New("bucket unreachable")
	out = callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: []string{"mcp:resource:old"}, Permanent: new(true)})
	assert.Contains(t, resultText(t, out), "bucket unreachable")
}

// TestDeleteAFile_AScriptsDeleteIsForGood: a script that says nothing removes
// the content at once, one file or a list, and one that says permanent=false
// leaves the file in Trash.
func TestDeleteAFile_AScriptsDeleteIsForGood(t *testing.T) {
	script := mcpcontext.WithSource(refCtx(""), mcpcontext.SourceScript)
	del := func(tk *Toolkit, in manageResourceInput) *mcp.CallToolResult {
		t.Helper()
		in.Action = resourceActionDelete
		res, _, err := tk.handleManageResource(script, nil, in)
		require.NoError(t, err)
		require.False(t, res.IsError, resultText(t, res))
		return res
	}
	tk, w, _ := lifecycleToolkit(t)
	w.located = w.existingOrDefault()
	kept := decodeDelete(t, del(tk, manageResourceInput{Path: "datasets", Filename: "weather.csv", Permanent: new(false)}))
	assert.False(t, kept.Permanent)
	assert.Empty(t, w.purged)
	gone := decodeDelete(t, del(tk, manageResourceInput{Path: "datasets", Filename: "weather.csv"}))
	assert.True(t, gone.Permanent)
	assert.Equal(t, []string{"res1"}, w.purged)

	tk, list, _ := batchToolkit(t)
	list.inTrash = map[string]*resource.Resource{"old": {ID: "old", URI: "mcp://global/old.csv", Filename: "old.csv"}}
	del(tk, manageResourceInput{References: []string{"mcp:resource:old"}})
	assert.Equal(t, []string{"old"}, list.purged)
}
