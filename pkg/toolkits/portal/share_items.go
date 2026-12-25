package portal

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareaccess"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The sharing actions on a collection, on several recipients, and by person
// rather than by share id (#3187). Who may share an item, and what a share of
// it does, is the portal's answer to its own routes for every collection, so
// nothing here decides it a second time.

// The words for what is shared, as notifications and answers say them.
const (
	shareKindAsset      = "asset"
	shareKindCollection = "collection"
)

// maxRecipients is the most people one share names.
const maxRecipients = 50

// errAssetAndCollection refuses a call naming both kinds of item.
const errAssetAndCollection = "name one asset_id or one collection_id, not both"

// sharedItem is the asset or collection a sharing action is about.
type sharedItem struct {
	// asset is set for an asset, collectionID for a collection.
	asset        *portal.Asset
	collectionID string
	// owner says the caller holds owner authority over the asset, so its
	// shares are read and made here. Every other item goes to the portal.
	owner bool
}

// kind is the word for the item.
func (i sharedItem) kind() string {
	if i.asset == nil {
		return shareKindCollection
	}
	return shareKindAsset
}

// ids are the item's id as an answer carries it: one of the two.
func (i sharedItem) ids() itemIDs {
	if i.asset == nil {
		return itemIDs{CollectionID: i.collectionID}
	}
	return itemIDs{AssetID: i.asset.ID}
}

// sharesPath is the portal's route for the item's shares.
func (i sharedItem) sharesPath() string {
	if i.asset == nil {
		return "/api/v1/portal/collections/" + url.PathEscape(i.collectionID) + "/shares"
	}
	return "/api/v1/portal/assets/" + url.PathEscape(i.asset.ID) + "/shares"
}

// itemIDs names the item an answer is about.
type itemIDs struct {
	AssetID      string `json:"asset_id,omitempty"`
	CollectionID string `json:"collection_id,omitempty"`
}

// loadSharedItem finds the asset or collection a sharing action names, for a
// caller who can open it, or is the refusal.
func (t *Toolkit) loadSharedItem(ctx context.Context, input manageAssetInput) (sharedItem, *mcp.CallToolResult) {
	switch {
	case input.AssetID != "" && input.CollectionID != "":
		return sharedItem{}, toolkit.ErrorResult(errAssetAndCollection)
	case input.CollectionID != "":
		return t.loadSharedCollection(ctx, input.CollectionID)
	case input.AssetID == "":
		return sharedItem{}, toolkit.ErrorResult("asset_id is required for " + input.Action + " action, or collection_id for a collection")
	}
	asset, owner, denial := t.loadSharedAsset(ctx, input.AssetID, input.Action)
	return sharedItem{asset: asset, owner: owner}, denial
}

// loadSharedCollection finds the live collection a sharing action names, for a
// caller who can open it.
func (t *Toolkit) loadSharedCollection(ctx context.Context, id string) (sharedItem, *mcp.CallToolResult) {
	if resolveOwnerID(ctx) == anonymousUserName {
		return sharedItem{}, toolkit.ErrorResult(shareIdentityRequired)
	}
	coll, denial := t.readableCollection(ctx, id)
	if denial != nil {
		return sharedItem{}, denial
	}
	if coll.DeletedAt != nil {
		return sharedItem{}, hiddenCollection()
	}
	return sharedItem{collectionID: coll.ID}, nil
}

// readableCollection finds a collection the caller can open, deleted or not.
// One they cannot reads the same as one that is not there.
func (t *Toolkit) readableCollection(ctx context.Context, id string) (*portal.Collection, *mcp.CallToolResult) {
	if t.collectionStore != nil {
		coll, err := t.collectionStore.Get(ctx, id)
		if err == nil && coll != nil && t.canReadCollection(ctx, coll) {
			return coll, nil
		}
	}
	return nil, hiddenCollection()
}

// hiddenCollection is the one answer for a collection that is not there and
// for one the caller cannot open.
func hiddenCollection() *mcp.CallToolResult {
	return middleware.NotFoundResult("collection "+assetbulk.ReasonHidden,
		"Verify the collection_id; call manage_asset action=list_collections to see your collections.")
}

// canReadCollection reports whether the caller owns the collection or holds a
// share of it.
func (t *Toolkit) canReadCollection(ctx context.Context, coll *portal.Collection) bool {
	if t.isAdmin(ctx) || ownsResource(ctx, coll.OwnerID, coll.OwnerEmail) {
		return true
	}
	if t.shareStore == nil {
		return false
	}
	shareCtx, userID, email := shareIdentity(ctx)
	perm, err := t.shareStore.GetUserCollectionPermission(shareCtx, coll.ID, userID, email)
	return err == nil && perm != ""
}

// activeShares are the shares that open the item now, as the caller may see
// them: all of them to an asset's owner, and what the portal's route answers
// to everyone else. A revoked or expired share is left out, by the rule the
// viewer applies: asking who has access is asking about shares that hold.
func (t *Toolkit) activeShares(ctx context.Context, item sharedItem) ([]portal.Share, *mcp.CallToolResult) {
	var all []portal.Share
	if item.owner {
		stored, err := t.shareStore.ListByAsset(ctx, item.asset.ID)
		if err != nil {
			return nil, toolkit.ErrorResult("failed to list shares: " + err.Error())
		}
		all = stored
	} else if refused := t.askPortal(ctx, portalAsk{what: "list the shares", method: http.MethodGet, path: item.sharesPath()}, &all); refused != nil {
		return nil, refused
	}
	now := time.Now()
	live := make([]portal.Share, 0, len(all))
	for _, s := range all {
		if shareaccess.Availability(s.Revoked, s.ExpiresAt, now) == "" {
			live = append(live, s)
		}
	}
	return live, nil
}

// --- several recipients -----------------------------------------------------

// skippedRecipient is somebody an item was not shared with, and why.
type skippedRecipient struct {
	Recipient string `json:"recipient"`
	Reason    string `json:"reason"`
}

// shareManyOutput is the answer to a share with several recipients.
type shareManyOutput struct {
	itemIDs
	Shared  []shareOutput      `json:"shared"`
	Skipped []skippedRecipient `json:"skipped"`
	Message string             `json:"message"`
}

// refuseRecipients is why a share's recipients cannot be taken, "" when they
// can. A list that is there but empty is refused rather than read as no
// recipient, which would make a link anyone signed in can open.
func refuseRecipients(input manageAssetInput) string {
	switch {
	case input.Recipients == nil:
		return ""
	case input.Recipient != "" || input.Persona != "":
		return "name the people with recipients, one person with recipient or a persona with persona, not more than one of them"
	case len(input.Recipients) == 0:
		return "recipients is empty; name at least one person, or omit it to create a link"
	case len(input.Recipients) > maxRecipients:
		return fmt.Sprintf("at most %d recipients per call; this one names %d", maxRecipients, len(input.Recipients))
	case len(input.AssetIDs)*len(input.Recipients) > assetbulk.MaxAssets:
		return fmt.Sprintf("at most %d shares per call; %d assets with %d recipients is more",
			assetbulk.MaxAssets, len(input.AssetIDs), len(input.Recipients))
	}
	return ""
}

// shareWithEach shares an item with each recipient, as its own call would.
func (t *Toolkit) shareWithEach(ctx context.Context, item sharedItem, input manageAssetInput) shareManyOutput {
	out := shareManyOutput{itemIDs: item.ids(), Shared: []shareOutput{}, Skipped: []skippedRecipient{}}
	for _, recipient := range input.Recipients {
		one := input
		one.Recipient, one.Recipients = recipient, nil
		if recipient == "" {
			one.Recipient = " " // blank, which is refused, and not the absence that makes a link
		}
		shared, refused := t.shareItem(ctx, item, one)
		if refused != nil {
			out.Skipped = append(out.Skipped, skippedRecipient{Recipient: recipient, Reason: assetbulk.Reason(refused)})
			continue
		}
		out.Shared = append(out.Shared, shared)
	}
	out.Message = fmt.Sprintf("Shared the %s with %d of %d people.", item.kind(), len(out.Shared), len(input.Recipients))
	if len(out.Skipped) > 0 {
		out.Message += " Each skipped one says why."
	}
	return out
}

// reason says whom an asset of a bulk share was not shared with, "" when it
// was with everyone.
func (o shareManyOutput) reason() string {
	if len(o.Skipped) == 0 {
		return ""
	}
	var parts []string
	if len(o.Shared) > 0 {
		parts = append(parts, fmt.Sprintf("shared with %d of %d people", len(o.Shared), len(o.Shared)+len(o.Skipped)))
	}
	for _, s := range o.Skipped {
		parts = append(parts, fmt.Sprintf("not with %q: %s", s.Recipient, s.Reason))
	}
	return strings.Join(parts, "; ")
}

// --- revoke by person or persona --------------------------------------------

// revokedItem is an item a person's or persona's shares of it ended on.
type revokedItem struct {
	itemIDs
	ShareIDs []string `json:"share_ids"`
	// StillOpens is what still lets them open it, and Unchecked that this
	// could not be read.
	StillOpens []string `json:"still_opens"`
	Unchecked  bool     `json:"unchecked,omitempty"`
}

// revokeSkipped is an item nobody's share of ended, and why.
type revokeSkipped struct {
	itemIDs
	Reason string `json:"reason"`
}

// revokeOutput is the answer to a revoke by person or persona.
type revokeOutput struct {
	RevokedFrom string          `json:"revoked_from"`
	Persona     string          `json:"persona,omitempty"`
	Applied     []revokedItem   `json:"applied"`
	Skipped     []revokeSkipped `json:"skipped"`
	Message     string          `json:"message"`
}

// revokeRefusal is why a revoke by person or persona cannot be taken.
func revokeRefusal(input manageAssetInput, assetIDs []string) string {
	named := 0
	for _, given := range []bool{input.AssetID != "", len(assetIDs) > 0, input.CollectionID != ""} {
		if given {
			named++
		}
	}
	switch {
	case input.Recipients != nil:
		return "revoke_share takes one recipient or one persona; recipients is for share"
	case input.Recipient == "" && input.Persona == "":
		return "share_id is required for revoke_share action, or recipient or persona with asset_id, asset_ids or collection_id"
	case input.Recipient != "" && input.Persona != "":
		return errPersonaAndRecipient
	case named != 1:
		return "say whose access ends on what: one of asset_id, asset_ids or collection_id"
	case len(assetIDs) > assetbulk.MaxAssets:
		return fmt.Sprintf("at most %d assets per call; this one names %d", assetbulk.MaxAssets, len(assetIDs))
	}
	return ""
}

// revokeFrom ends a person's or persona's own shares of the items named, each
// as its own call would (#3187). A name that matches nobody, or more than one
// person, ends nothing. Links are left alone.
func (t *Toolkit) revokeFrom(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	assetIDs := assetbulk.Distinct(input.AssetIDs)
	if refusal := revokeRefusal(input, assetIDs); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	email, err := t.resolveRecipient(ctx, input.Recipient)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	whose := portal.Share{SharedWithEmail: email, SharedWithPersona: input.Persona}
	out := revokeOutput{
		RevokedFrom: cmp.Or(email, input.Persona), Persona: input.Persona,
		Applied: []revokedItem{}, Skipped: []revokeSkipped{},
	}
	if len(assetIDs) == 0 {
		item, denial := t.loadSharedItem(ctx, input)
		if denial != nil {
			return denial, nil, nil
		}
		done, reason := t.revokeOn(ctx, item, whose)
		if reason != "" {
			return toolkit.ErrorResult(reason), nil, nil
		}
		out.Applied = append(out.Applied, done)
		out.Message = fmt.Sprintf("Revoked the share with %s. %s", out.RevokedFrom,
			assetshare.Removed{StillOpens: done.StillOpens, Unchecked: done.Unchecked}.Sentence())
		return toolkit.JSONResultTyped(out)
	}
	for _, id := range assetIDs {
		done, reason := t.revokeOnAsset(ctx, id, whose)
		if reason != "" {
			out.Skipped = append(out.Skipped, revokeSkipped{AssetID: id, Reason: reason})
			continue
		}
		out.Applied = append(out.Applied, done)
	}
	out.Message = revokedFromMessage(out, len(assetIDs))
	return toolkit.JSONResultTyped(out)
}

// revokeOnAsset is revokeOn for one of several assets: one the caller cannot
// open reads as one that is not there.
func (t *Toolkit) revokeOnAsset(ctx context.Context, id string, whose portal.Share) (done revokedItem, reason string) {
	if _, refused := t.loadReadableAsset(ctx, id); refused != nil {
		return done, assetbulk.ReasonHidden
	}
	item, denial := t.loadSharedItem(ctx, manageAssetInput{Action: actionRevokeShare, AssetID: id})
	if denial != nil {
		return done, assetbulk.Reason(denial)
	}
	return t.revokeOn(ctx, item, whose)
}

// revokeOn ends every share whose names on the item, through the portal, which
// decides each. reason is why not all of them ended.
func (t *Toolkit) revokeOn(ctx context.Context, item sharedItem, whose portal.Share) (done revokedItem, reason string) {
	shares, refused := t.activeShares(ctx, item)
	if refused != nil {
		return done, assetbulk.Reason(refused)
	}
	held := assetshare.SharesOf(shares, whose)
	if len(held) == 0 {
		return done, fmt.Sprintf("the %s is not shared with %s directly, so there was nothing to revoke; a persona, a collection or a link may still open it to them",
			item.kind(), cmp.Or(whose.SharedWithEmail, whose.SharedWithPersona))
	}
	done = revokedItem{itemIDs: item.ids(), ShareIDs: []string{}, StillOpens: []string{}}
	for _, s := range held {
		var left assetshare.Removed
		if refused := t.askRevoke(ctx, s.ID, &left); refused != nil {
			return done, revokeStopped(done, len(held), assetbulk.Reason(refused))
		}
		done.ShareIDs = append(done.ShareIDs, s.ID)
		done.Unchecked = left.Unchecked
		if left.StillOpens != nil {
			done.StillOpens = left.StillOpens
		}
	}
	return done, ""
}

// revokeStopped is why a person's shares did not all end, saying how many did.
func revokeStopped(done revokedItem, held int, reason string) string {
	if len(done.ShareIDs) == 0 {
		return reason
	}
	return fmt.Sprintf("%d of their %d shares ended, then: %s", len(done.ShareIDs), held, reason)
}

// askRevoke ends one share through the portal.
func (t *Toolkit) askRevoke(ctx context.Context, shareID string, left *assetshare.Removed) *mcp.CallToolResult {
	return t.askPortal(ctx, portalAsk{
		what: "revoke the share", method: http.MethodDelete, path: "/api/v1/portal/shares/" + url.PathEscape(shareID),
	}, left)
}

// revokedFromMessage says in a sentence what a revoke over several assets did.
func revokedFromMessage(out revokeOutput, asked int) string {
	msg := fmt.Sprintf("Revoked the shares with %s on %d of %d assets.", out.RevokedFrom, len(out.Applied), asked)
	still, unchecked := 0, 0
	for _, a := range out.Applied {
		switch {
		case a.Unchecked:
			unchecked++
		case len(a.StillOpens) > 0:
			still++
		}
	}
	if still > 0 {
		msg += fmt.Sprintf(" They can still open %d of those; still_opens says how.", still)
	}
	if unchecked > 0 {
		msg += fmt.Sprintf(" Whether they can still open %d of those could not be checked.", unchecked)
	}
	if len(out.Skipped) > 0 {
		msg += fmt.Sprintf(" %d skipped; each says why.", len(out.Skipped))
	}
	return msg
}
