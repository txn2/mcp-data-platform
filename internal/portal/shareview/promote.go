package shareview

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// object is what a link shares, with its owner and the link.
type object struct {
	kind, id, ownerID string
	link              *portaldomain.Share
}

// opensInPortal reports whether the signed-in viewer can open o in the portal,
// giving them a viewer share of their own when they have none, so that it is
// in their portal and they can write feedback. That share ends when the link
// does. An existing share is never changed, and an account the portal does not
// admit gets none. A failure answers no, which keeps them on the shared page rather
// than sending them to one that would refuse them.
func (p *Pages) opensInPortal(ctx context.Context, o object, viewer *access.User) bool {
	return viewer != nil && p.admits(viewer) && p.reaches(ctx, o, viewer)
}

func (p *Pages) reaches(ctx context.Context, o object, viewer *access.User) bool {
	if o.id == "" {
		return false
	}
	// A share with a persona is already theirs while they hold it.
	if o.ownerID == viewer.UserID || o.link.SharedWithPersona != "" {
		return true
	}
	warn := func(what string, err error) bool {
		slog.WarnContext(ctx, "shared page: "+what, "error", logsan.SanitizeForLog(err.Error()), "target", logsan.SanitizeForLog(o.id))
		return false
	}
	existing, err := p.Shares.GetActiveShareForTarget(ctx, o.kind, o.id, viewer.UserID, viewer.Email)
	if err != nil {
		return warn("looking up the viewer's share failed", err)
	}
	if existing != nil {
		return true
	}
	token, err := portaldomain.GenerateShareToken()
	if err != nil {
		return warn("making a share token failed", err)
	}
	share := portaldomain.Share{
		ID: uuid.New().String(), Token: token, CreatedBy: o.link.CreatedBy, FromLink: o.link.ID, SharedWithUserID: viewer.UserID, SharedWithEmail: viewer.Email,
		Permission: portaldomain.PermissionViewer, AccessMode: portaldomain.AccessModeRestricted, Origin: portaldomain.OriginPublicLinkLogin,
	}
	if o.kind == portaldomain.TargetTypeCollection {
		share.CollectionID = o.id
	} else {
		share.AssetID = o.id
	}
	if err := p.Shares.Insert(ctx, &share); err != nil {
		return warn("saving the viewer's share failed", err)
	}
	return true
}
