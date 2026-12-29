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

// A collection's share is ended by its id, by the collection's owner alone.
func TestRevokeACollectionsShareByID(t *testing.T) {
	for who, ctx := range map[string]context.Context{"owner": ownerCallerCtx(), "editor": callerCtx()} {
		shares := &recordingShareStore{shares: []portal.Share{{ID: "lee", CollectionID: sharedCollectionID, SharedWithEmail: lee}, {ID: "link", CollectionID: sharedCollectionID}}}
		shares.collPerm = portal.PermissionEditor
		tk := itemsToolkit(t, shares)
		out, text := manageItem(ctx, t, tk, manageAssetInput{Action: actionRevokeShare, ShareID: "lee"})
		if who == "editor" {
			assert.Nil(t, out)
			assert.Contains(t, text, "only the owner")
			assert.False(t, shares.shares[0].Revoked)
			continue
		}
		require.NotNil(t, out, text)
		assert.Equal(t, sharedCollectionID, out["collection_id"])
		assert.True(t, shares.shares[0].Revoked)
		out, text = manageItem(ctx, t, tk, manageAssetInput{Action: actionRevokeShare, ShareID: "link"})
		require.NotNil(t, out, text)
		assert.Equal(t, "Revoked the link. It no longer opens the collection.", out[fieldMessage])
	}
	shares := &recordingShareStore{shares: []portal.Share{{ID: "lee", CollectionID: sharedCollectionID, SharedWithEmail: lee}}}
	_, text := manageItem(callerCtx(), t, itemsToolkit(t, shares), manageAssetInput{Action: actionRevokeShare, ShareID: "lee"})
	assert.Contains(t, text, "not found", "one they cannot open reads as one that is not there")
}

// A call that does not say one thing about one kind of item is refused and
// changes nothing: an unknown or shared name above all.
func TestSharingRefusals(t *testing.T) {
	ids := make([]string, assetbulk.MaxAssets+1)
	for i := range ids {
		ids[i] = strings.Repeat("x", i+1)
	}
	for want, in := range map[string]manageAssetInput{
		`share no longer takes \"collection_id\"`:        {Action: actionShare, CollectionID: sharedCollectionID, Recipient: lee},
		`list_shares no longer takes \"collection_id\"`:  {Action: actionListShares, CollectionID: sharedCollectionID},
		`revoke_share no longer takes \"collection_id\"`: {Action: actionRevokeShare, AssetID: "a1", CollectionID: sharedCollectionID, Recipient: lee},
		"one of asset_id or asset_ids":                   {Action: actionRevokeShare, AssetID: "a1", AssetIDs: []string{"a2"}, Recipient: lee},
		"more than one person matches":                   {Action: actionRevokeShare, AssetID: "a1", Recipient: "John"},
		"nobody in the directory matches":                {Action: actionRevokeShare, AssetID: "a1", Recipient: "Nobody Here"},
		"say whose access ends on what":                  {Action: actionRevokeShare, Recipient: lee},
		errPersonaAndRecipient:                           {Action: actionRevokeShare, AssetID: "a1", Recipient: lee, Persona: "finance"},
		"share_id is required":                           {Action: actionRevokeShare, AssetID: "a1"},
		"not both":                                       {Action: actionRevokeShare, ShareID: "s1", Recipient: lee},
		"at most 500 assets":                             {Action: actionRevokeShare, AssetIDs: ids, Recipient: lee},
	} {
		shares := &recordingShareStore{shares: []portal.Share{{ID: "s1", AssetID: "a1", SharedWithEmail: "john.smith@example.com"}}}
		out, text := manageItem(ownerCallerCtx(), t, itemsToolkit(t, shares), in)
		assert.Nil(t, out, want)
		assert.Contains(t, text, want)
		require.Len(t, shares.shares, 1, want)
		assert.False(t, shares.shares[0].Revoked, want)
	}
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
