package portal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/personfind"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// shareOutput is what the share action reports back: enough for the agent to
// tell the person what was done and hand them the link.
type shareOutput struct {
	ShareID string `json:"share_id"`
	itemIDs
	ShareURL   string `json:"share_url,omitempty"`
	SharedWith string `json:"shared_with,omitempty"`
	// Persona names the persona a share is addressed to (#2906).
	Persona    string     `json:"persona,omitempty"`
	Permission string     `json:"permission"`
	AccessMode string     `json:"access_mode"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	// Outcome is created, changed or unchanged, and Was the permission held
	// before (#2947).
	Outcome string `json:"outcome"`
	Was     string `json:"was,omitempty"`
	// Notified reports whether the recipients were told: an Inbox row each,
	// and email as their preferences say. A link share addresses nobody, a
	// share made with notify false tells nobody, and a deployment with no
	// notification substrate tells nobody, so the agent must not tell the
	// user "John has been told" unless this says so.
	Notified bool   `json:"notified"`
	Message  string `json:"message"`
}

// shareView is one active share as list_shares reports it.
type shareView struct {
	ShareID     string     `json:"share_id"`
	SharedWith  string     `json:"shared_with,omitempty"`
	Persona     string     `json:"persona,omitempty"`
	Permission  string     `json:"permission"`
	AccessMode  string     `json:"access_mode"`
	AddedBy     string     `json:"added_by,omitempty"`
	ShareURL    string     `json:"share_url,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	AccessCount int        `json:"access_count"`
	CreatedAt   time.Time  `json:"created_at"`
}

// handleShare grants access to an asset or a collection, to a person, to
// several people, to a persona, or as a link (#1280, #3187).
func (t *Toolkit) handleShare(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if refusal := refuseRecipients(input); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	item, denial := t.loadSharedItem(ctx, input)
	if denial != nil {
		return denial, nil, nil
	}
	if input.Recipients != nil {
		out := t.shareWithEach(ctx, item, input)
		if len(out.Shared) == 0 {
			return toolkit.ErrorResult(fmt.Sprintf("the %s was shared with nobody: %s", item.kind(), out.reason())), nil, nil
		}
		return toolkit.JSONResultTyped(out)
	}
	out, refused := t.shareItem(ctx, item, input)
	if refused != nil {
		return refused, nil, nil
	}
	return toolkit.JSONResultTyped(out)
}

// shareItem makes one share of an item: its owner, or an editor the owner lets
// share an asset (#2940), whom the portal's share route answers, as it answers
// for every collection.
//
// The share itself is built by portaldomain.BuildShare, the same constructor
// the REST share routes use, so what a permission, an access mode and an
// expiry mean here is what they mean in the portal.
func (t *Toolkit) shareItem(ctx context.Context, item sharedItem, input manageAssetInput) (out shareOutput, refused *mcp.CallToolResult) {
	email, refused := t.sharesWith(ctx, input)
	if refused != nil {
		return out, refused
	}
	if !item.owner || input.Persona != "" {
		return t.sharePortal(ctx, item, email, input)
	}

	share, err := portaldomain.BuildShare(
		portaldomain.ShareTarget{AssetID: item.asset.ID},
		resolveOwnerEmail(ctx),
		portaldomain.ShareSpec{
			RecipientEmail: email,
			Permission:     input.Permission,
			AccessMode:     input.AccessMode,
			ExpiresIn:      input.ExpiresIn,
		},
	)
	if err != nil {
		return out, toolkit.ErrorResult(err.Error())
	}

	granted, err := assetshare.Grant(ctx, t.shareStore, &share, input.Permission != "")
	if err != nil {
		return out, toolkit.ErrorResult("failed to create share: " + err.Error())
	}
	notified := wantsNotify(input) && granted.Tells(share) && t.announceShare(ctx, &share, item.asset)
	return t.shareAnswer(item, share, granted, notified), nil
}

// sharesWith is the address a share names, "" for a link or a persona, and the
// refusal of a caller who may not share or who names both.
func (t *Toolkit) sharesWith(ctx context.Context, input manageAssetInput) (email string, refused *mcp.CallToolResult) {
	if !t.mayShare(ctx) {
		return "", toolkit.ErrorResult(access.ErrSharingNotAllowed)
	}
	if input.Persona != "" && input.Recipient != "" {
		return "", toolkit.ErrorResult(errPersonaAndRecipient)
	}
	email, err := t.resolveRecipient(ctx, input.Recipient)
	if err != nil {
		return "", toolkit.ErrorResult(err.Error())
	}
	return email, nil
}

// shareAnswer reports a share and what granting it did.
func (t *Toolkit) shareAnswer(item sharedItem, share portal.Share, granted assetshare.Result, notified bool) shareOutput {
	out := shareOutput{
		ShareID:    share.ID,
		itemIDs:    item.ids(),
		SharedWith: cmp.Or(share.SharedWithEmail, share.SharedWithPersona),
		Persona:    share.SharedWithPersona,
		Permission: string(share.Permission),
		AccessMode: string(share.AccessMode),
		ExpiresAt:  share.ExpiresAt,
		Outcome:    granted.Outcome,
		Was:        string(granted.Was),
		Notified:   notified,
		Message:    shareMessage(item.kind(), share, granted, notified),
	}
	if share.Token != "" {
		out.ShareURL = t.shareURL(share.Token)
	}
	return out
}

// handleListShares reports the shares that open an asset or a collection now:
// all of them to its owner, and to an editor who may share an asset the people
// and groups, as the portal answers them.
func (t *Toolkit) handleListShares(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	item, denial := t.loadSharedItem(ctx, input)
	if denial != nil {
		return denial, nil, nil
	}
	shares, refused := t.activeShares(ctx, item)
	if refused != nil {
		return refused, nil, nil
	}
	views := make([]shareView, 0, len(shares))
	for _, s := range shares {
		views = append(views, t.viewShare(s))
	}
	return toolkit.JSONResultTyped(listSharesOutput{itemIDs: item.ids(), Shares: views, Total: len(views)})
}

// listSharesOutput is the answer to list_shares.
type listSharesOutput struct {
	itemIDs
	Shares []shareView `json:"shares"`
	Total  int         `json:"total"`
}

func (t *Toolkit) viewShare(s portal.Share) shareView {
	v := shareView{
		ShareID:     s.ID,
		SharedWith:  cmp.Or(s.SharedWithEmail, s.SharedWithPersona),
		Persona:     s.SharedWithPersona,
		Permission:  string(s.Permission),
		AccessMode:  string(s.AccessMode),
		AddedBy:     s.CreatedBy,
		ExpiresAt:   s.ExpiresAt,
		AccessCount: s.AccessCount,
		CreatedAt:   s.CreatedAt,
	}
	if s.Token != "" {
		v.ShareURL = t.shareURL(s.Token)
	}
	return v
}

// handleRevokeShare ends a share of an asset or a collection by its id, or,
// without one, a person's or persona's shares of the items named (revokeFrom).
// The portal decides whether the caller may (its owner, or the editor who
// added an asset's share) and says what still lets the recipient in. A share
// is found first: the item it belongs to is what that decision is about, so a
// caller cannot revoke someone else's share by naming their own asset.
func (t *Toolkit) handleRevokeShare(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if resolveOwnerID(ctx) == anonymousUserName {
		return toolkit.ErrorResult(shareIdentityRequired), nil, nil
	}
	if input.ShareID == "" {
		return t.revokeFrom(ctx, input)
	}
	if input.Recipient != "" || input.Persona != "" || input.Recipients != nil {
		return toolkit.ErrorResult("name the share with share_id, or whose access ends with recipient or persona, not both"), nil, nil
	}

	share, err := t.shareStore.GetByID(ctx, input.ShareID)
	if err != nil || share == nil {
		return shareNotFound(), nil, nil
	}
	if share.PromptID != "" {
		return toolkit.ErrorResult("that share is on a prompt, not an asset or a collection; revoke it from the portal"), nil, nil
	}
	item, denial := t.loadSharedItem(ctx, manageAssetInput{
		Action: actionRevokeShare, AssetID: share.AssetID, CollectionID: share.CollectionID,
	})
	if denial != nil {
		if share.CollectionID != "" {
			return shareNotFound(), nil, nil
		}
		return denial, nil, nil
	}

	var left assetshare.Removed
	if refused := t.askRevoke(ctx, share.ID, &left); refused != nil {
		return refused, nil, nil
	}
	return toolkit.JSONResultTyped(revokedShareOutput{
		ShareID: share.ID, itemIDs: item.ids(), StillOpens: left.StillOpens,
		Message: revokedMessage(item.kind(), *share, left),
	})
}

// revokedShareOutput is the answer to a revoke by share id.
type revokedShareOutput struct {
	ShareID string `json:"share_id"`
	itemIDs
	StillOpens []string `json:"still_opens"`
	Message    string   `json:"message"`
}

func shareNotFound() *mcp.CallToolResult {
	return middleware.NotFoundResult("share not found",
		"Call manage_asset action=list_shares with the asset_id or collection_id to see its shares.")
}

// shareIdentityRequired is the refusal an unauthenticated caller gets. Sharing
// records who granted the access and, for a person share, mails them; neither
// is meaningful without a caller identity, and the "anonymous" owner sentinel
// is shared by every unauthenticated session, so matching on it would let one
// anonymous caller share another's asset.
const shareIdentityRequired = "sharing requires an authenticated user"

// loadSharedAsset fetches the asset a share action names for a caller who may
// do something about its sharing, and whether they hold owner authority over
// it. Anyone else it is shared with to edit is answered by the portal's routes
// (#2940). Returns an error result (and nil asset) when the action must stop.
func (t *Toolkit) loadSharedAsset(ctx context.Context, assetID, action string) (asset *portal.Asset, owner bool, denial *mcp.CallToolResult) {
	if assetID == "" {
		return nil, false, toolkit.ErrorResult("asset_id is required for " + action + " action")
	}
	if resolveOwnerID(ctx) == anonymousUserName {
		return nil, false, toolkit.ErrorResult(shareIdentityRequired)
	}
	asset, err := t.assetStore.Get(ctx, assetID)
	if err != nil || asset == nil {
		return nil, false, middleware.NotFoundResult("asset not found", assetNotFoundHint)
	}
	if asset.DeletedAt != nil {
		return nil, false, toolkit.ErrorResult("asset has been deleted")
	}
	owner = t.isAdmin(ctx) || ownsResource(ctx, asset.OwnerID, asset.OwnerEmail)
	if !owner && t.sharedPermission(ctx, asset) != portal.PermissionEditor {
		return nil, false, toolkit.ErrorResult(assetshare.ErrNotSharer)
	}
	return asset, owner, nil
}

// mayShare reports whether the caller's persona lets them create a share: an
// administrator always, anyone else unless their persona withholds it (#2241).
func (t *Toolkit) mayShare(ctx context.Context) bool {
	if t.sharingAllowed == nil || t.isAdmin(ctx) {
		return true
	}
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && t.sharingAllowed(pc.PersonaName)
}

// resolveRecipient turns what the caller typed into the bare address a share is
// addressed to. An omitted recipient stays empty: that is a link share, not a
// missing recipient. A recipient that is present but blank is refused rather
// than read as one, because silently turning "share with <nothing>" into a link
// any signed-in user can open widens the audience the caller asked for. An
// address is taken as written (the directory is a convenience, not an
// allowlist — a share may name someone who has never signed in); anything else
// is looked up as a person's name.
func (t *Toolkit) resolveRecipient(ctx context.Context, recipient string) (string, error) {
	if recipient == "" {
		return "", nil
	}
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return "", errors.New(
			"recipient is blank; name a person by email address or by name, or omit it to create a link")
	}
	if addr, err := portaldomain.ParseEmail(recipient); err == nil {
		return addr, nil
	}
	if t.directory == nil {
		return "", fmt.Errorf(
			"cannot look up %q: this deployment has no user directory; give the recipient's email address instead",
			recipient)
	}

	person, err := personfind.One(ctx, t.directory, recipient)
	if errors.Is(err, personfind.ErrNobody) {
		return "", fmt.Errorf(
			"nobody in the directory matches %q; give the recipient's email address instead", recipient)
	}
	return person.Email, err //nolint:wrapcheck // the message is the caller's to act on
}

// announceShare tells the recipient of a person share and reports whether
// anything was queued. A link share addresses nobody, and a deployment without
// the notification substrate has no notifier, so both leave the share silent.
func (t *Toolkit) announceShare(ctx context.Context, share *portal.Share, asset *portal.Asset) bool {
	if share.SharedWithEmail == "" || t.notifier == nil {
		return false
	}
	t.notifier.NotifyShare(ctx, share, portal.ShareEvent{
		Kind: shareKindAsset, ItemID: asset.ID, ItemTitle: asset.Name,
	})
	return true
}

// shareURL renders the viewer link for a token, or "" when the deployment
// configured no base URL. Returning a bare token in its place would put a
// non-URL value in the model-visible share_url field.
func (t *Toolkit) shareURL(token string) string {
	if t.baseURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/portal/view/%s", t.baseURL, token)
}

// shareMessage states what the share grants and how it ends, because those are
// the two things the person who asked for it needs to hear back.
func shareMessage(kind string, share portal.Share, granted assetshare.Result, notified bool) string {
	var b strings.Builder
	_, _ = b.WriteString(grantSentence(kind, share, granted))
	if notified && share.SharedWithEmail != "" {
		_, _ = b.WriteString(" They were told in their Inbox, and by email as their preferences say.")
	}
	if notified && share.SharedWithPersona != "" {
		_, _ = b.WriteString(" Each member was told in their Inbox, and by email as their preferences say.")
	}
	if share.ExpiresAt != nil {
		fmt.Fprintf(&b, " It expires at %s.", share.ExpiresAt.UTC().Format(time.RFC3339))
	} else {
		b.WriteString(" It lasts until revoked (manage_asset action=revoke_share).")
	}
	return b.String()
}

// grantSentence says what sharing did.
func grantSentence(kind string, share portal.Share, granted assetshare.Result) string {
	who := share.SharedWithEmail
	if share.SharedWithPersona != "" {
		who = fmt.Sprintf("everyone in the %s persona", share.SharedWithPersona)
	}
	switch {
	case who == "" && share.AccessMode == portal.AccessModePublic:
		return "Created a public link: anyone holding it can open the " + kind + " without signing in."
	case who == "":
		return "Created a link any signed-in platform user can open."
	case granted.Outcome == assetshare.Changed:
		return fmt.Sprintf("Changed the share with %s from %s to %s.", who, granted.Was, share.Permission)
	case granted.Outcome == assetshare.Unchanged:
		return fmt.Sprintf("Already shared with %s as %s; nothing changed.", who, share.Permission)
	}
	return fmt.Sprintf("Shared with %s as %s.", who, share.Permission)
}

// revokedMessage names whose share ended and what still lets them in, so a
// revoke by share id reads back as something the caller can check.
func revokedMessage(kind string, share portal.Share, left assetshare.Removed) string {
	if named(share) {
		return fmt.Sprintf("Revoked the share with %s. %s", cmp.Or(share.SharedWithEmail, share.SharedWithPersona), left.Sentence())
	}
	return "Revoked the link. It no longer opens the " + kind + "."
}
