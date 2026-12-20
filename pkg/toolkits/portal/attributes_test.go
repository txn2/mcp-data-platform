package portal

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// attributeAsset is manage_asset called with args as they arrive.
func attributeAsset(t *testing.T, tk *Toolkit, args string) (string, bool) {
	t.Helper()
	var in manageAssetInput
	require.NoError(t, json.Unmarshal([]byte(args), &in))
	res, _, err := tk.handleManageAsset(refCtx(""), nil, in)
	require.NoError(t, err)
	return errTextOrBody(res), res.IsError
}

// TestManageAsset_Attributes: update and update_collection set attributes
// alone and beside other fields, as an object and as a string of JSON, get and
// get_collection return them, several assets take them in one call, and a
// refused one changes nothing (#3157).
func TestManageAsset_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindAsset, linkfilter.KindCollection)
	assets, collections := newInMemoryAssetStore(), newInMemoryCollectionStore()
	tk := New(Config{Name: "test", AssetStore: assets, CollectionStore: collections, S3Bucket: "b"})
	for _, id := range []string{"a1", "a2"} {
		require.NoError(t, assets.Insert(refCtx(""), portal.Asset{ID: id, Name: "Logo", OwnerID: "user1", OwnerEmail: refAuthor, ContentType: "text/html"}))
	}
	require.NoError(t, collections.Insert(refCtx(""), portal.Collection{ID: "c1", Name: "Logos", OwnerID: "user1", OwnerEmail: refAuthor}))

	for _, item := range []struct{ name, get, update, id string }{
		{"asset", "get", "update", `"asset_id": "a1"`},
		{"collection", "get_collection", "update_collection", `"collection_id": "c1"`},
	} {
		t.Run(item.name, func(t *testing.T) {
			do := func(action, args string) (string, bool) {
				t.Helper()
				if args != "" {
					args = ", " + args
				}
				return attributeAsset(t, tk, `{"action": "`+action+`", `+item.id+args+`}`)
			}
			text, isErr := do(item.get, "")
			require.False(t, isErr, text)
			assert.Regexp(t, `"attributes":\s*\[\]`, text)
			text, isErr = do(item.update, `"add_group": "client-deliverable", "attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}`)
			require.False(t, isErr, text)
			assert.Contains(t, text, "ACME-2041")
			text, isErr = do(item.update, `"description": "For a client", "attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"`)
			require.False(t, isErr, text)
			assert.Contains(t, text, "ACME-2042")
			text, isErr = do(item.update, `"description": "Never", "add_group": "project-details"`)
			assert.True(t, isErr)
			assert.Contains(t, text, "applies to projects")
			refused := map[string]string{"asset": `"max_versions": -5`, "collection": `"name": "` + strings.Repeat("x", 400) + `"`}[item.name]
			_, isErr = do(item.update, refused+`, "attributes": {"client-deliverable": {"billing-code": "ACME-2043"}}`)
			assert.True(t, isErr)
			text, _ = do(item.get, "")
			assert.NotContains(t, text, "ACME-2043")
			assert.Contains(t, text, "For a client")
			assert.NotContains(t, text, "Never")
		})
	}

	text, isErr := attributeAsset(t, tk, `{"action": "update", "asset_ids": ["a1", "a2"], "attributes": {"client-deliverable": {"billing-code": "ACME-2044"}}, "add_group": "client-deliverable"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "already has Client deliverable", "the asset that has the group says so")
	text, _ = attributeAsset(t, tk, `{"action": "get", "asset_id": "a2"}`)
	assert.Contains(t, text, "ACME-2044")
	text, isErr = attributeAsset(t, tk, `{"action": "update", "asset_id": "a1", "attributes": null}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "no fields to update")
}

// TestManageResource_Attributes: update sets the attributes of a file and of a
// folder, alone and beside the rest, get and a folder's list return them, the
// list is narrowed by them, and a refused one changes nothing (#3157).
func TestManageResource_Attributes(t *testing.T) {
	attributetest.OnTools(t, linkfilter.KindResource, linkfilter.KindResourceFolder)
	tk, w := resourceToolkit(t)
	do := func(args string) (string, bool) {
		t.Helper()
		var in manageResourceInput
		require.NoError(t, json.Unmarshal([]byte(args), &in))
		res := callResource(t, tk, in)
		return errTextOrBody(res), res.IsError
	}
	const file = `{"action": "update", "reference": "mcp:resource:res1", `
	text, isErr := do(file + `"add_group": "client-deliverable", "attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2041")
	assert.False(t, w.updated.Fields(), "nothing else is written")
	text, isErr = do(file + `"description": "For a client", "attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"}`)
	require.False(t, isErr, text)
	assert.Equal(t, "For a client", *w.updated.Description)
	text, isErr = do(`{"action": "get", "reference": "mcp:resource:res1"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2042")

	text, isErr = do(file + `"description": "Never", "add_group": "project-details"}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "applies to projects")
	assert.Equal(t, "For a client", *w.updated.Description)
	w.updateErr = errors.New("the type does not match")
	_, isErr = do(file + `"content_type": "image/png", "attributes": {"client-deliverable": {"billing-code": "ACME-2043"}}}`)
	assert.True(t, isErr)
	w.getErr = errors.New("there is no managed resource")
	text, isErr = do(file + `"add_group": "client-deliverable"}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "no managed resource")
	w.updateErr, w.getErr = nil, nil
	text, _ = do(`{"action": "get", "reference": "mcp:resource:res1"}`)
	assert.NotContains(t, text, "ACME-2043")

	const folder = `{"action": "update", "path": "clients/acme", `
	text, isErr = do(folder + `"add_group": "client-deliverable", "attributes": {"client-deliverable": {"billing-code": "ACME-2041"}}}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "ACME-2041")
	assert.Equal(t, toolkit.ResourceAddress{Path: "clients/acme"}, w.describedAddr, "the folder is checked")
	assert.Empty(t, w.described)
	text, isErr = do(folder + `"description": "Deliveries", "attributes": "{\"client-deliverable\": {\"billing-code\": \"ACME-2042\"}}"}`)
	require.False(t, isErr, text)
	assert.Equal(t, "Deliveries", w.described)
	text, isErr = do(folder + `"description": "Never", "add_group": "project-details"}`)
	assert.True(t, isErr)
	assert.Contains(t, text, "applies to projects")
	assert.Equal(t, "Deliveries", w.described)
	text, _ = do(`{"action": "list", "scope": "user", "path": "clients/acme"}`)
	assert.Contains(t, text, "ACME-2042")
	text, _ = do(`{"action": "list", "path": "clients/acme"}`)
	assert.NotContains(t, text, "attributes", "a path in no one library names no one folder")
	w.describeErr = errors.New("there is no folder")
	_, isErr = do(folder + `"attributes": {"client-deliverable": {"billing-code": "ACME-2043"}}}`)
	assert.True(t, isErr)
	w.describeErr = nil
	text, _ = do(`{"action": "list", "scope": "user", "path": "clients/acme"}`)
	assert.NotContains(t, text, "ACME-2043")

	assert.Nil(t, w.listQuery.IDs, "no filter narrows nothing")
	by := `{"action": "list", "attributes": {"client-deliverable.billing-code": "ACME-2042"}}`
	text, isErr = do(by)
	assert.True(t, isErr)
	assert.Contains(t, text, "no attributes to filter by")
	t.Cleanup(func() { linkfilter.InstallAttributes(nil) })
	found := []string{"res1"}
	linkfilter.InstallAttributes(func(context.Context, string, json.RawMessage) ([]string, error) { return found, nil })
	_, isErr = do(by)
	assert.False(t, isErr)
	assert.Equal(t, found, w.listQuery.IDs)
	found = nil
	_, isErr = do(by)
	assert.False(t, isErr)
	assert.Equal(t, []string{}, w.listQuery.IDs, "what nothing matches lists nothing")
}
