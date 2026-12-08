package portal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareaccess"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// directoryCandidateLimit caps how many directory matches a recipient lookup
// considers. A name that matches more people than this is ambiguous many times
// over, and the error only has to prove that.
const directoryCandidateLimit = 25

// shareKind is the notification's word for what was shared.
const shareKind = "asset"

// shareOutput is what the share action reports back: enough for the agent to
// tell the person what was done and hand them the link.
type shareOutput struct {
	ShareID    string `json:"share_id"`
	AssetID    string `json:"asset_id"`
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

// handleShare grants access to an asset, to a named person, to a persona, or
// as a link (#1280): its owner, or an editor the owner lets share it (#2940),
// whom the portal's share route answers.
//
// The share itself is built by portaldomain.BuildShare, the same constructor
// the REST share routes use, so what a permission, an access mode and an
// expiry mean here is what they mean in the portal.
func (t *Toolkit) handleShare(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	asset, owner, denial := t.loadSharedAsset(ctx, input.AssetID, actionShare)
	if denial != nil {
		return denial, nil, nil
	}
	if !t.mayShare(ctx) {
		return toolkit.ErrorResult(access.ErrSharingNotAllowed), nil, nil
	}
	if input.Persona != "" && input.Recipient != "" {
		return toolkit.ErrorResult(errPersonaAndRecipient), nil, nil
	}

	email, lookupErr := t.resolveRecipient(ctx, input.Recipient)
	if lookupErr != nil {
		return toolkit.ErrorResult(lookupErr.Error()), nil, nil
	}
	if !owner || input.Persona != "" {
		return t.sharePortal(ctx, asset, email, input)
	}

	share, err := portaldomain.BuildShare(
		portaldomain.ShareTarget{AssetID: asset.ID},
		resolveOwnerEmail(ctx),
		portaldomain.ShareSpec{
			RecipientEmail: email,
			Permission:     input.Permission,
			AccessMode:     input.AccessMode,
			ExpiresIn:      input.ExpiresIn,
		},
	)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	granted, err := assetshare.Grant(ctx, t.shareStore, &share, input.Permission != "")
	if err != nil {
		return toolkit.ErrorResult("failed to create share: " + err.Error()), nil, nil
	}
	notified := wantsNotify(input) && granted.Tells(share) && t.announceShare(ctx, &share, asset)
	return t.shareAnswer(asset.ID, share, granted, notified)
}

// shareAnswer reports a share and what granting it did.
func (t *Toolkit) shareAnswer(assetID string, share portal.Share, granted assetshare.Result, notified bool) (*mcp.CallToolResult, any, error) {
	out := shareOutput{
		ShareID:    share.ID,
		AssetID:    assetID,
		SharedWith: cmp.Or(share.SharedWithEmail, share.SharedWithPersona),
		Persona:    share.SharedWithPersona,
		Permission: string(share.Permission),
		AccessMode: string(share.AccessMode),
		ExpiresAt:  share.ExpiresAt,
		Outcome:    granted.Outcome,
		Was:        string(granted.Was),
		Notified:   notified,
		Message:    shareMessage(share, granted, notified),
	}
	if share.Token != "" {
		out.ShareURL = t.shareURL(share.Token)
	}
	return toolkit.JSONResultTyped(out)
}

// handleListShares reports the shares that currently grant access to an asset:
// all of them to its owner, and to an editor who may share it the people and
// groups, as the portal answers them.
func (t *Toolkit) handleListShares(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	asset, owner, denial := t.loadSharedAsset(ctx, input.AssetID, actionListShares)
	if denial != nil {
		return denial, nil, nil
	}

	var shares []portal.Share
	if !owner {
		if refused := t.askPortal(ctx, portalAsk{what: "list the shares", method: http.MethodGet, path: sharesPath(asset.ID)}, &shares); refused != nil {
			return refused, nil, nil
		}
	} else {
		all, err := t.shareStore.ListByAsset(ctx, asset.ID)
		if err != nil {
			return toolkit.ErrorResult("failed to list shares: " + err.Error()), nil, nil
		}
		shares = all
	}

	now := time.Now()
	views := make([]shareView, 0, len(shares))
	for _, s := range shares {
		// A revoked or expired share is listed by the REST view because the
		// portal renders its dead state; an agent asking who has access is
		// asking about grants that still hold, so the same liveness rule the
		// viewer gate applies decides what appears here.
		if shareaccess.Availability(s.Revoked, s.ExpiresAt, now) != "" {
			continue
		}
		views = append(views, t.viewShare(s))
	}

	return toolkit.JSONResultTyped(map[string]any{
		fieldAssetID: asset.ID,
		"shares":     views,
		fieldTotal:   len(views),
	})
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

// handleRevokeShare ends one share of an asset, through the portal, which
// decides whether the caller may (its owner, or the editor who added it) and
// says what still lets the recipient in. The share is found first: the asset
// it belongs to is what that decision is about, so a caller cannot revoke
// someone else's share by naming their own asset.
func (t *Toolkit) handleRevokeShare(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.ShareID == "" {
		return toolkit.ErrorResult("share_id is required for revoke_share action"), nil, nil
	}
	if resolveOwnerID(ctx) == anonymousUserName {
		return toolkit.ErrorResult(shareIdentityRequired), nil, nil
	}

	share, err := t.shareStore.GetByID(ctx, input.ShareID)
	if err != nil || share == nil {
		return middleware.NotFoundResult("share not found",
			"Call manage_asset action=list_shares with the asset_id to see its shares."), nil, nil
	}
	if share.AssetID == "" {
		return toolkit.ErrorResult(
			"that share is on a collection or a prompt, not an asset; revoke it from the portal"), nil, nil
	}
	if _, _, denial := t.loadSharedAsset(ctx, share.AssetID, actionRevokeShare); denial != nil {
		return denial, nil, nil
	}

	var left assetshare.Removed
	if refused := t.askPortal(ctx, portalAsk{what: "revoke the share", method: http.MethodDelete, path: "/api/v1/portal/shares/" + url.PathEscape(share.ID)}, &left); refused != nil {
		return refused, nil, nil
	}

	return toolkit.JSONResultTyped(map[string]any{
		"share_id":    share.ID,
		fieldAssetID:  share.AssetID,
		"still_opens": left.StillOpens,
		fieldMessage:  revokedMessage(*share, left),
	})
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

	match, err := t.lookupPeople(ctx, recipient)
	if err != nil {
		return "", err
	}
	switch len(match.people) {
	case 0:
		return "", fmt.Errorf(
			"nobody in the directory matches %q; give the recipient's email address instead", recipient)
	case 1:
		return match.people[0].Email, nil
	default:
		return "", fmt.Errorf("more than one person matches %q (%d%s): %s; name one of them by email address",
			recipient, len(match.people), match.moreLabel(), strings.Join(describePeople(match.people), ", "))
	}
}

// peopleMatch is what a directory lookup found, and whether the directory had
// more to say. A page that came back full may have been cut short, so the count
// is reported as a floor rather than as the answer.
type peopleMatch struct {
	people    []user.User
	truncated bool
}

func (m peopleMatch) moreLabel() string {
	if m.truncated {
		return " or more"
	}
	return ""
}

// lookupPeople resolves free text to directory entries.
//
// The store matches one substring at a time against email, first name and last
// name, so a full name ("John Smith") matches no single column. When the whole
// string finds nobody and it holds more than one word, the longest word is
// queried instead and the results are narrowed to the entries every word
// appears in — which is how a person is usually named out loud.
func (t *Toolkit) lookupPeople(ctx context.Context, query string) (peopleMatch, error) {
	people, total, err := t.directory.List(ctx, user.Filter{Query: query, Limit: directoryCandidateLimit})
	if err != nil {
		return peopleMatch{}, fmt.Errorf("looking up %q in the user directory: %w", query, err)
	}
	words := strings.Fields(query)
	if len(people) > 0 || len(words) < 2 {
		return peopleMatch{people: people, truncated: total > len(people)}, nil
	}

	people, total, err = t.directory.List(ctx, user.Filter{Query: longestWord(words), Limit: directoryCandidateLimit})
	if err != nil {
		return peopleMatch{}, fmt.Errorf("looking up %q in the user directory: %w", query, err)
	}
	// The narrowing runs over one page, so a page the directory cut short may
	// hold matches this never sees.
	return peopleMatch{people: matchingAllWords(people, words), truncated: total > len(people)}, nil
}

// longestWord returns the most selective word to query the directory with. The
// longest is the best available guess: a query is a substring match, so a short
// word ("de", "van") matches half the directory.
func longestWord(words []string) string {
	longest := words[0]
	for _, w := range words[1:] {
		if len(w) > len(longest) {
			longest = w
		}
	}
	return longest
}

// matchingAllWords keeps the people whose name or address contains every word
// the caller typed, so "John Smith" resolves John Smith and not John Baker.
func matchingAllWords(people []user.User, words []string) []user.User {
	matched := make([]user.User, 0, len(people))
	for _, p := range people {
		haystack := strings.ToLower(strings.Join([]string{p.FirstName, p.LastName, p.Email}, " "))
		if containsAll(haystack, words) {
			matched = append(matched, p)
		}
	}
	return matched
}

// containsAll reports whether haystack (already lower-cased) contains every
// word.
func containsAll(haystack string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(haystack, strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// describePeople renders ambiguous candidates for the error that refuses to
// guess between them, sorted so the same ambiguity always reads the same way.
func describePeople(people []user.User) []string {
	described := make([]string, 0, len(people))
	for _, p := range people {
		name := strings.TrimSpace(p.FirstName + " " + p.LastName)
		if name == "" {
			described = append(described, p.Email)
			continue
		}
		described = append(described, fmt.Sprintf("%s <%s>", name, p.Email))
	}
	sort.Strings(described)
	return described
}

// announceShare tells the recipient of a person share and reports whether
// anything was queued. A link share addresses nobody, and a deployment without
// the notification substrate has no notifier, so both leave the share silent.
func (t *Toolkit) announceShare(ctx context.Context, share *portal.Share, asset *portal.Asset) bool {
	if share.SharedWithEmail == "" || t.notifier == nil {
		return false
	}
	t.notifier.NotifyShare(ctx, share, portal.ShareEvent{
		Kind: shareKind, ItemID: asset.ID, ItemTitle: asset.Name,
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
func shareMessage(share portal.Share, granted assetshare.Result, notified bool) string {
	var b strings.Builder
	_, _ = b.WriteString(grantSentence(share, granted))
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
func grantSentence(share portal.Share, granted assetshare.Result) string {
	who := share.SharedWithEmail
	if share.SharedWithPersona != "" {
		who = fmt.Sprintf("everyone in the %s persona", share.SharedWithPersona)
	}
	switch {
	case who == "" && share.AccessMode == portal.AccessModePublic:
		return "Created a public link: anyone holding it can open the asset without signing in."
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
func revokedMessage(share portal.Share, left assetshare.Removed) string {
	if named(share) {
		return fmt.Sprintf("Revoked the share with %s. %s", cmp.Or(share.SharedWithEmail, share.SharedWithPersona), left.Sentence())
	}
	return "Revoked the link. It no longer opens the asset."
}
