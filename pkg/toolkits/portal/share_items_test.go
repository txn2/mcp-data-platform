package portal

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const (
	sharedCollectionID = "coll_1"
	lee                = "lee@example.com"
	sam                = "sam@example.com"
)

// itemsToolkit owns three assets and a collection, over the portal's own
// routes; one more asset is somebody else's.
func itemsToolkit(t *testing.T, shares *recordingShareStore) *Toolkit {
	t.Helper()
	assets := newInMemoryAssetStore()
	for _, id := range []string{"a1", "a2", "a3"} {
		require.NoError(t, assets.Insert(context.Background(), portal.Asset{ID: id, OwnerID: ownerID, OwnerEmail: ownerEmail, Name: id}))
	}
	require.NoError(t, assets.Insert(context.Background(), portal.Asset{ID: "hidden", OwnerID: "u-other", OwnerEmail: "other@example.com"}))
	colls := newInMemoryCollectionStore()
	colls.collections[sharedCollectionID] = portal.Collection{ID: sharedCollectionID, OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "Quarterly packs"}
	tk := New(Config{
		Name: "test", S3Bucket: "b", BaseURL: "https://platform.example.com",
		AssetStore: assets, ShareStore: shares, CollectionStore: colls,
		Directory: &stubDirectory{people: []user.User{
			{Email: "john.smith@example.com", FirstName: "John", LastName: "Smith"},
			{Email: "john.baker@example.com", FirstName: "John", LastName: "Baker"},
			{Email: lee, FirstName: "Lee", LastName: "Park"},
		}},
	})
	tk.SetSelfHandler(portalWith(portal.Deps{AssetStore: assets, ShareStore: shares, CollectionStore: colls}))
	tk.SetFeedbackNotifications(&recordingShareNotifier{})
	return tk
}

// manageItem runs a call and reads its answer, or the refusal.
func manageItem(ctx context.Context, t *testing.T, tk *Toolkit, in manageAssetInput) (out map[string]any, text string) {
	t.Helper()
	res := callManage(ctx, t, tk, in)
	text = resultText(t, res)
	if res.IsError {
		return nil, text
	}
	return decodeResult(t, res), text
}

// list reads a list of objects out of an answer.
func list(t *testing.T, out map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := out[key].([]any)
	require.True(t, ok, "%s is %v", key, out[key])
	rows := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		row, ok := r.(map[string]any)
		require.True(t, ok)
		rows = append(rows, row)
	}
	return rows
}

// A collection is shared with several people in one call, listed, changed in
// place and taken back by person, all through the portal's routes (#3187).
func TestShareCollectionWithSeveral(t *testing.T) {
	shares := &recordingShareStore{}
	tk := itemsToolkit(t, shares)
	ctx := ownerCallerCtx()

	out, text := manageItem(ctx, t, tk, manageAssetInput{Action: actionShare, CollectionID: sharedCollectionID, Recipients: []string{"Lee Park", sam, "John", ""}})
	require.NotNil(t, out, text)
	assert.Equal(t, sharedCollectionID, out["collection_id"])
	assert.NotContains(t, out, "asset_id")
	shared := list(t, out, "shared")
	require.Len(t, shared, 2)
	assert.Equal(t, lee, shared[0]["shared_with"])
	assert.Equal(t, "created", shared[0]["outcome"])
	assert.Equal(t, true, shared[0]["notified"])
	skipped := list(t, out, "skipped")
	require.Len(t, skipped, 2)
	assert.Equal(t, "John", skipped[0]["recipient"])
	assert.Contains(t, skipped[0]["reason"], "john.baker@example.com")
	assert.Contains(t, skipped[0]["reason"], "john.smith@example.com")
	assert.Contains(t, skipped[1]["reason"], "blank")
	assert.Equal(t, "Shared the collection with 2 of 4 people. Each skipped one says why.", out[fieldMessage])
	require.Len(t, shares.shares, 2, "a name that is nobody's makes no share, and no link")

	out, text = manageItem(ctx, t, tk, manageAssetInput{Action: actionListShares, CollectionID: sharedCollectionID})
	require.NotNil(t, out, text)
	assert.EqualValues(t, 2, out[fieldTotal])

	out, text = manageItem(ctx, t, tk, manageAssetInput{Action: actionShare, CollectionID: sharedCollectionID, Recipient: lee, Permission: "editor"})
	require.NotNil(t, out, text)
	assert.Equal(t, "changed", out["outcome"])
	assert.Equal(t, "viewer", out["was"])
	assert.Equal(t, sharedCollectionID, out["collection_id"])
	require.Len(t, shares.shares, 2, "one share a person")

	out, text = manageItem(ctx, t, tk, manageAssetInput{Action: actionRevokeShare, CollectionID: sharedCollectionID, Recipient: lee})
	require.NotNil(t, out, text)
	assert.Equal(t, lee, out["revoked_from"])
	applied := list(t, out, "applied")
	require.Len(t, applied, 1)
	assert.Equal(t, sharedCollectionID, applied[0]["collection_id"])
	assert.Equal(t, []any{shares.shares[0].ID}, applied[0]["share_ids"])
	assert.Equal(t, []any{}, applied[0]["still_opens"])
	assert.Contains(t, out[fieldMessage], "They no longer have access")
	assert.True(t, shares.shares[0].Revoked)
	assert.False(t, shares.shares[1].Revoked)

	out, text = manageItem(ctx, t, tk, manageAssetInput{Action: actionRevokeShare, ShareID: shares.shares[1].ID})
	require.NotNil(t, out, text)
	assert.Equal(t, sharedCollectionID, out["collection_id"])
	assert.True(t, shares.shares[1].Revoked)
}

// A link to a collection says what it opens.
func TestShareCollectionLink(t *testing.T) {
	shares := &recordingShareStore{}
	tk := itemsToolkit(t, shares)
	out, text := manageItem(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, CollectionID: sharedCollectionID, AccessMode: "public", ExpiresIn: "24h"})
	require.NotNil(t, out, text)
	assert.Contains(t, out[fieldMessage], "can open the collection")
	out, text = manageItem(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionRevokeShare, ShareID: shares.shares[0].ID})
	require.NotNil(t, out, text)
	assert.Equal(t, "Revoked the link. It no longer opens the collection.", out[fieldMessage])
}

// Somebody a collection is shared with to edit may not share it, read who it
// is shared with or take a share away, and somebody it is not shared with is
// told only that it is not there.
func TestCollectionSharingIsItsOwners(t *testing.T) {
	calls := []manageAssetInput{
		{Action: actionShare, CollectionID: sharedCollectionID, Recipient: sam},
		{Action: actionListShares, CollectionID: sharedCollectionID},
		{Action: actionRevokeShare, CollectionID: sharedCollectionID, Recipient: lee},
		{Action: actionRevokeShare, ShareID: "lee"},
	}
	for _, perm := range []portal.SharePermission{portal.PermissionEditor, ""} {
		shares := &recordingShareStore{shares: []portal.Share{{ID: "lee", CollectionID: sharedCollectionID, SharedWithEmail: lee}}}
		shares.collPerm = perm
		tk := itemsToolkit(t, shares)
		for _, in := range calls {
			out, text := manageItem(callerCtx(), t, tk, in)
			assert.Nil(t, out, "%q %s", perm, in.Action)
			if perm == "" {
				assert.Contains(t, text, "not found", in.Action)
				continue
			}
			assert.Contains(t, text, "only the owner", in.Action)
		}
		require.Len(t, shares.shares, 1)
		assert.False(t, shares.shares[0].Revoked)
	}
	tk := itemsToolkit(t, &recordingShareStore{})
	_, missing := manageItem(callerCtx(), t, tk, manageAssetInput{Action: actionListShares, CollectionID: "nope"})
	_, hidden := manageItem(callerCtx(), t, tk, manageAssetInput{Action: actionListShares, CollectionID: sharedCollectionID})
	assert.Equal(t, missing, hidden, "one that is not there and one they cannot open read alike")
	_, text := manageItem(context.Background(), t, tk, manageAssetInput{Action: actionListShares, CollectionID: sharedCollectionID})
	assert.Contains(t, text, shareIdentityRequired)
}

// One person comes off several assets in one call: what they held ends, an
// asset the caller may not manage is skipped with why, and links stay.
func TestRevokeFromSeveralAssets(t *testing.T) {
	shares := &recordingShareStore{shares: []portal.Share{
		{ID: "s1", AssetID: "a1", SharedWithEmail: "Lee@example.com"},
		{ID: "s1b", AssetID: "a1", SharedWithEmail: lee, Permission: portal.PermissionEditor},
		{ID: "s2", AssetID: "a2", SharedWithEmail: lee},
		{ID: "s3", AssetID: "a2", SharedWithEmail: sam},
		{ID: "link", AssetID: "a2"},
		{ID: "h", AssetID: "hidden", SharedWithEmail: lee},
	}}
	tk := itemsToolkit(t, shares)
	out, text := manageItem(ownerCallerCtx(), t, tk, manageAssetInput{
		Action: actionRevokeShare, AssetIDs: []string{"a1", "a2", "a3", "hidden", "nope", "a1"}, Recipient: "Lee Park",
	})
	require.NotNil(t, out, text)
	applied := list(t, out, "applied")
	require.Len(t, applied, 2)
	assert.Equal(t, []any{"s1", "s1b"}, applied[0]["share_ids"], "duplicates end together")
	assert.Equal(t, []any{"it is available to anyone with the link"}, applied[1]["still_opens"])
	skipped := list(t, out, "skipped")
	require.Len(t, skipped, 3)
	assert.Contains(t, skipped[0]["reason"], "not shared with lee@example.com directly")
	assert.Equal(t, assetbulk.ReasonHidden, skipped[1]["reason"])
	assert.Equal(t, assetbulk.ReasonHidden, skipped[2]["reason"])
	for _, s := range shares.shares {
		assert.Equal(t, strings.HasPrefix(s.ID, "s1") || s.ID == "s2", s.Revoked, s.ID)
	}
	msg, _ := out[fieldMessage].(string)
	assert.Contains(t, msg, "on 2 of 5 assets")
	assert.Contains(t, msg, "They can still open 1 of those")
	assert.Contains(t, msg, "3 skipped")
}

// A persona's share is ended by naming it, and the person's is not.
func TestRevokeFromPersona(t *testing.T) {
	shares := &recordingShareStore{shares: []portal.Share{
		{ID: "p", AssetID: "a1", SharedWithPersona: "finance"},
		{ID: "s", AssetID: "a1", SharedWithEmail: lee},
	}}
	tk := itemsToolkit(t, shares)
	out, text := manageItem(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionRevokeShare, AssetID: "a1", Persona: "finance"})
	require.NotNil(t, out, text)
	assert.Equal(t, "finance", out["persona"])
	assert.True(t, shares.shares[0].Revoked)
	assert.False(t, shares.shares[1].Revoked)

	_, text = manageItem(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionRevokeShare, AssetID: "a1", Persona: "finance"})
	assert.Contains(t, text, "not shared with finance directly")
}

// A call that does not say one thing about one kind of item is refused and
// changes nothing: an unknown or shared name above all.
func TestSharingRefusals(t *testing.T) {
	many := make([]string, maxRecipients+1)
	ids := make([]string, assetbulk.MaxAssets+1)
	for i := range ids {
		ids[i] = strings.Repeat("x", i+1)
	}
	for want, in := range map[string]manageAssetInput{
		"more than one person matches":         {Action: actionRevokeShare, AssetID: "a1", Recipient: "John"},
		"nobody in the directory matches":      {Action: actionRevokeShare, AssetID: "a1", Recipient: "Nobody Here"},
		errAssetAndCollection:                  {Action: actionShare, AssetID: "a1", CollectionID: sharedCollectionID, Recipient: lee},
		"one of asset_id, asset_ids or":        {Action: actionRevokeShare, AssetID: "a1", CollectionID: sharedCollectionID, Recipient: lee},
		"say whose access ends on what":        {Action: actionRevokeShare, Recipient: lee},
		errPersonaAndRecipient:                 {Action: actionRevokeShare, AssetID: "a1", Recipient: lee, Persona: "finance"},
		"share_id is required":                 {Action: actionRevokeShare, AssetID: "a1"},
		"recipients is for share":              {Action: actionRevokeShare, AssetID: "a1", Recipients: []string{lee}},
		"not both":                             {Action: actionRevokeShare, ShareID: "s1", Recipient: lee},
		"at most 500 assets":                   {Action: actionRevokeShare, AssetIDs: ids, Recipient: lee},
		"recipients is empty":                  {Action: actionShare, AssetID: "a1", Recipients: []string{}},
		"not more than one of them":            {Action: actionShare, AssetID: "a1", Recipients: []string{sam}, Recipient: lee},
		"at most 50 recipients":                {Action: actionShare, AssetID: "a1", Recipients: many},
		"at most 500 shares":                   {Action: actionShare, AssetIDs: ids[:499], Recipients: []string{lee, sam}},
		"shared with nobody":                   {Action: actionShare, AssetID: "a1", Recipients: []string{"John"}},
		"or one collection with collection_id": {Action: actionShare, AssetIDs: []string{"a1"}, CollectionID: sharedCollectionID, Recipient: sam},
	} {
		shares := &recordingShareStore{shares: []portal.Share{{ID: "s1", AssetID: "a1", SharedWithEmail: "john.smith@example.com"}}}
		out, text := manageItem(ownerCallerCtx(), t, itemsToolkit(t, shares), in)
		assert.Nil(t, out, want)
		assert.Contains(t, text, want)
		require.Len(t, shares.shares, 1, want)
		assert.False(t, shares.shares[0].Revoked, want)
	}
}

// Several assets with several people: an asset is applied when everyone got
// it, and one that did not says whom and why.
func TestBulkShareWithSeveral(t *testing.T) {
	shares := &recordingShareStore{}
	tk := itemsToolkit(t, shares)
	res := decodeBulk(t, callManage(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetIDs: []string{"a1", "a2"}, Recipients: []string{lee, sam}}))
	assert.Equal(t, []string{"a1", "a2"}, res.Applied)
	require.Len(t, shares.shares, 4)

	res = decodeBulk(t, callManage(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetIDs: []string{"a3", "hidden"}, Recipients: []string{lee, "John"}}))
	assert.Empty(t, res.Applied)
	require.Len(t, res.Skipped, 2)
	assert.Contains(t, res.Skipped[0].Reason, `shared with 1 of 2 people; not with "John": more than one person matches`)
	assert.Equal(t, assetbulk.ReasonHidden, res.Skipped[1].Reason)
	require.Len(t, shares.shares, 5)
	assert.Contains(t, tk.shareOneWithEach(ownerCallerCtx(), manageAssetInput{Action: actionShare, AssetID: "gone", Recipients: []string{lee}}), "asset not found",
		"an asset deleted between the check and the share")
}

// A store that fails part way says how far it got.
func TestRevokeStopped(t *testing.T) {
	assert.Equal(t, "down", revokeStopped(revokedItem{}, 2, "down"))
	assert.Equal(t, "1 of their 2 shares ended, then: down", revokeStopped(revokedItem{ShareIDs: []string{"s1"}}, 2, "down"))

	shares := &recordingShareStore{shares: []portal.Share{{ID: "s1", AssetID: "a1", SharedWithEmail: lee}}, revokeErr: errors.New("down")}
	_, text := manageItem(ownerCallerCtx(), t, itemsToolkit(t, shares), manageAssetInput{Action: actionRevokeShare, AssetID: "a1", Recipient: lee})
	assert.Contains(t, text, "failed to revoke share")

	shares.revokeErr, shares.listErr = nil, errors.New("down")
	_, text = manageItem(ownerCallerCtx(), t, itemsToolkit(t, shares), manageAssetInput{Action: actionRevokeShare, AssetID: "a1", Recipient: lee})
	assert.Contains(t, text, "failed to list shares")

	msg := revokedFromMessage(revokeOutput{RevokedFrom: lee, Applied: []revokedItem{{Unchecked: true}}}, 1)
	assert.Contains(t, msg, "1 of those could not be checked")
	assert.Equal(t, assetshare.Removed{Unchecked: true}.Sentence(), "Their remaining access could not be checked.")
}

// What a share or a revoke over several items says counts what happened, and
// says nothing of what did not.
func TestSeveralItemsMessages(t *testing.T) {
	skipped := []skippedRecipient{{Recipient: "Ada", Reason: "no match"}}
	assert.Empty(t, shareManyOutput{Shared: make([]shareOutput, 2)}.reason())
	all := itemsToolkit(t, &recordingShareStore{}).shareWithEach(ownerCallerCtx(), sharedItem{collectionID: sharedCollectionID},
		manageAssetInput{Action: actionShare, Recipients: []string{sam}})
	assert.Equal(t, "Shared the collection with 1 of 1 people.", all.Message)
	assert.Equal(t, `not with "Ada": no match`, shareManyOutput{Skipped: skipped}.reason())
	assert.Equal(t, `shared with 1 of 2 people; not with "Ada": no match`, shareManyOutput{Shared: make([]shareOutput, 1), Skipped: skipped}.reason())

	ended := revokedItem{StillOpens: []string{}}
	assert.Equal(t, "Revoked the shares with a@example.com on 1 of 1 assets.",
		revokedFromMessage(revokeOutput{RevokedFrom: "a@example.com", Applied: []revokedItem{ended}}, 1))
	assert.Equal(t, "Revoked the shares with a@example.com on 3 of 4 assets. They can still open 1 of those; still_opens says how. "+
		"Whether they can still open 1 of those could not be checked. 1 skipped; each says why.",
		revokedFromMessage(revokeOutput{
			RevokedFrom: "a@example.com",
			Applied:     []revokedItem{ended, {StillOpens: []string{"a link"}}, {Unchecked: true}},
			Skipped:     []revokeSkipped{{Reason: "x"}},
		}, 4))
}
