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

// Grant stores an item's share, or, for a person or persona already holding
// one, changes the permission of what they hold (#2947): there is one share a
// recipient, and a lowered permission takes effect. share becomes the one that
// stands. stated says the permission was asked for rather than defaulted,
// which is what lowers one.
func Grant(ctx context.Context, shares Grants, share *portaldomain.Share, stated bool) (Result, error) {
	held, err := heldBy(ctx, shares, *share)
	if err != nil {
		return Result{}, err
	}
	if len(held) == 0 {
		return Result{Outcome: Created}, insert(ctx, shares, share)
	}
	out := Result{Outcome: Unchanged, Was: highest(held)}
	want := share.Permission
	if !stated {
		want = out.Was
	}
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

// SetPermission changes a share's permission, and that of every other live
// share its recipient holds of the same item.
func SetPermission(ctx context.Context, shares Grants, share portaldomain.Share, perm portaldomain.SharePermission) error {
	held, err := heldBy(ctx, shares, share)
	if err != nil {
		return err
	}
	for _, h := range append(held, share) {
		if err := shares.SetPermission(ctx, h.ID, perm); err != nil {
			return fmt.Errorf("changing a share: %w", err)
		}
	}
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
