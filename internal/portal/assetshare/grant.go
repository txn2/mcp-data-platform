package assetshare

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Grants is the shares a grant reads and writes (portaldomain.ShareStore).
type Grants interface {
	Insert(ctx context.Context, share *portaldomain.Share) error
	ListByAsset(ctx context.Context, assetID string) ([]portaldomain.Share, error)
	ListByCollection(ctx context.Context, collectionID string) ([]portaldomain.Share, error)
	ListByPrompt(ctx context.Context, promptID string) ([]portaldomain.Share, error)
	SetPermission(ctx context.Context, id string, perm portaldomain.SharePermission) error
}

// What granting a share did.
const (
	Created   = "created"
	Changed   = "changed"
	Unchanged = "unchanged"
)

// Result is what granting a share did. Was is the permission the recipient
// held before, for a share changed or left as it was.
type Result struct {
	Outcome string
	Was     portaldomain.SharePermission
}

// Tells reports whether the recipient is told: of a new share, and of one that
// now lets them edit.
func (r Result) Tells(share portaldomain.Share) bool {
	return r.Outcome == Created || r.Outcome == Changed && share.Permission == portaldomain.PermissionEditor
}

// Grant stores an item's share, or, for a person or persona already given
// one, changes the permission of what they hold (#2947): there is one share a
// recipient, and a lowered permission takes effect. share becomes the one that
// stands. stated says the permission was asked for rather than defaulted,
// which is what lowers one. A share somebody got by signing in on a link ends
// with that link, so it is not one they were given: it is lowered with the
// rest, and never stands for the one made here.
func Grant(ctx context.Context, shares Grants, share *portaldomain.Share, stated bool) (Result, error) {
	all, err := heldBy(ctx, shares, *share)
	if err != nil {
		return Result{}, err
	}
	want := share.Permission
	if !stated && len(all) > 0 {
		want = highest(all)
	}
	held, ofLinks := given(all)
	if want == portaldomain.PermissionViewer {
		if err := setAll(ctx, shares, ofLinks, want); err != nil {
			return Result{}, err
		}
	}
	if len(held) == 0 {
		share.Permission = want
		return Result{Outcome: Created}, insert(ctx, shares, share)
	}
	out := Result{Outcome: Unchanged, Was: highest(all)}
	if err := setAll(ctx, shares, held, want); err != nil {
		return Result{}, err
	}
	if out.Was != want {
		out.Outcome = Changed
	}
	share.Permission = want
	// A link with a life of its own (public, with an expiry) is not the
	// standing share a person is given, so it is not changed into one.
	for _, h := range held {
		if h.AccessMode == share.AccessMode && h.ExpiresAt == nil && share.ExpiresAt == nil {
			*share = h
			share.Permission = want
			return out, nil
		}
	}
	return Result{Outcome: Created}, insert(ctx, shares, share)
}

// given parts the shares a recipient was given from those they got by signing
// in on a link.
func given(all []portaldomain.Share) (byName, ofLinks []portaldomain.Share) {
	for _, s := range all {
		if s.Origin == portaldomain.OriginPublicLinkLogin {
			ofLinks = append(ofLinks, s)
		} else {
			byName = append(byName, s)
		}
	}
	return byName, ofLinks
}

// SetPermission changes a share's permission, and that of every other live
// share its recipient was given of the same item. One they got by signing in on
// a link is lowered with them and never raised, as in Grant: the page shows one
// permission a person, and taking the named share away ends what it gave.
// Choosing it for somebody who came by a link gives them a share of their own,
// which share then is.
func SetPermission(ctx context.Context, shares Grants, share *portaldomain.Share, perm portaldomain.SharePermission) error {
	if share.Origin == portaldomain.OriginPublicLinkLogin && share.SharedWithEmail != "" {
		own, err := portaldomain.BuildShare(portaldomain.ShareTarget{AssetID: share.AssetID, CollectionID: share.CollectionID, PromptID: share.PromptID},
			share.CreatedBy, portaldomain.ShareSpec{RecipientEmail: share.SharedWithEmail, Permission: string(perm)})
		if err != nil {
			return fmt.Errorf("changing a share: %w", err)
		}
		if _, err := Grant(ctx, shares, &own, true); err != nil {
			return err
		}
		*share = own
		return nil
	}
	held, err := heldBy(ctx, shares, *share)
	if err != nil {
		return err
	}
	change, ofLinks := given(held)
	if perm == portaldomain.PermissionViewer {
		change = append(change, ofLinks...)
	}
	for _, h := range append(change, *share) {
		if err := shares.SetPermission(ctx, h.ID, perm); err != nil {
			return fmt.Errorf("changing a share: %w", err)
		}
	}
	share.Permission = perm
	return nil
}

// setAll gives each share that has another permission perm.
func setAll(ctx context.Context, shares Grants, held []portaldomain.Share, perm portaldomain.SharePermission) error {
	for _, h := range held {
		if h.Permission == perm {
			continue
		}
		if err := shares.SetPermission(ctx, h.ID, perm); err != nil {
			return fmt.Errorf("changing a share: %w", err)
		}
	}
	return nil
}

func insert(ctx context.Context, shares Grants, share *portaldomain.Share) error {
	if err := shares.Insert(ctx, share); err != nil {
		return fmt.Errorf("storing a share: %w", err)
	}
	return nil
}

// heldBy is the other live shares share's recipient holds of its item, none
// for a link.
func heldBy(ctx context.Context, shares Grants, share portaldomain.Share) ([]portaldomain.Share, error) {
	if !named(share) {
		return nil, nil
	}
	list, id := shares.ListByAsset, share.AssetID
	switch {
	case share.CollectionID != "":
		list, id = shares.ListByCollection, share.CollectionID
	case share.PromptID != "":
		list, id = shares.ListByPrompt, share.PromptID
	}
	all, err := list(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the shares: %w", err)
	}
	return SharesOf(all, share), nil
}

// SharesOf is the live shares among all addressed to the person or persona
// whose names, and not whose itself. A link is addressed to nobody.
func SharesOf(all []portaldomain.Share, whose portaldomain.Share) []portaldomain.Share {
	var held []portaldomain.Share
	for _, s := range all {
		if (whose.ID == "" || s.ID != whose.ID) && access.IsShareActive(s) && sameRecipient(s, whose) {
			held = append(held, s)
		}
	}
	return held
}

// named reports whether a share is addressed to somebody, rather than a link.
func named(s portaldomain.Share) bool {
	return s.SharedWithEmail != "" || s.SharedWithUserID != "" || s.SharedWithPersona != ""
}

func sameRecipient(a, b portaldomain.Share) bool {
	if a.SharedWithPersona != "" || b.SharedWithPersona != "" {
		return a.SharedWithPersona == b.SharedWithPersona
	}
	return a.SharedWithUserID != "" && a.SharedWithUserID == b.SharedWithUserID ||
		sameAddress(a.SharedWithEmail, b.SharedWithEmail)
}

func sameAddress(a, b string) bool {
	return a != "" && b != "" &&
		strings.EqualFold(portaldomain.RecordAddress(a), portaldomain.RecordAddress(b))
}

func highest(shares []portaldomain.Share) portaldomain.SharePermission {
	for _, s := range shares {
		if s.Permission == portaldomain.PermissionEditor {
			return s.Permission
		}
	}
	return portaldomain.PermissionViewer
}
