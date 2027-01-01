package notifydelivery

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// InboxNotificationsRoute is the Inbox's Notifications tab, where every
// notification a person was sent is listed with its whole text. Every
// signed-in person opens it (#2907).
const InboxNotificationsRoute = "/feedback#notifications"

// InboxWaitingRoute is the Inbox's Waiting on you tab (#2907).
const InboxWaitingRoute = "/feedback#waiting"

// PersonLookup is the person an address belongs to, with the roles the
// directory last recorded for it, or nil when the directory holds no record
// of the address (threadreach.Reach.KnownPerson).
type PersonLookup func(ctx context.Context, userID, email string) (*access.User, string)

// InstallRecipientGuard makes RecipientGuard the guard every enqueuer in the
// process writes a person's row through, whichever built it (#2907).
func InstallRecipientGuard(base string, person PersonLookup, checker *access.Checker) {
	notification.SetGuard(RecipientGuard(base, person, checker))
}

// aboutPage is what a notice about a knowledge page, a project's epic or work
// item among them, names as its item's kind, and aboutProject what one about a
// topic of a project does.
const (
	aboutPage    = "knowledge_page"
	aboutProject = "project"
)

// SendingReach reports whether the person at an address can still open a target
// when a message about it is sent, with an error for a check that could not
// complete. Satisfied by internal/portal/threadreach.Reach.
type SendingReach interface {
	StillOpens(ctx context.Context, email, targetType, targetID string) (bool, error)
}

// StillOpens is the judgment of a message about to be sent (#3596): what was
// said on a page or in a topic of a project is told to nobody who cannot open it
// any more, a person taken off the project's team since it was written.
func StillOpens(reach SendingReach) func(context.Context, notification.Notification) (bool, error) {
	return func(ctx context.Context, n notification.Notification) (bool, error) {
		about := n.Payload.About
		if about == nil || (about.Kind != aboutPage && about.Kind != aboutProject) || !notification.IsThreadKind(n.Payload.Kind) {
			return true, nil
		}
		if _, channel := notification.ChannelName(n.Recipient); channel {
			return true, nil
		}
		return reach.StillOpens(ctx, n.Recipient, about.Kind, about.ID)
	}
}

// RecipientGuard is the enqueuer's guard over a portal (#2907). A recipient
// whose persona does not open the page a notification links to is linked to
// their Inbox's Notifications tab, where the notification is, instead of a
// page that would refuse them; a recipient who reads no feedback thread is
// not told about one. A recipient the directory does not know (an API key's
// identity, an address that has never signed in) reads no thread and keeps
// the link as written: a link carries nothing, and the portal decides when
// it is opened. base is the portal's public address; an empty base writes no
// link, as notification.PortalLink does.
func RecipientGuard(base string, person PersonLookup, checker *access.Checker) notification.Guard {
	inbox := notification.PortalLink(base, InboxNotificationsRoute)
	return func(ctx context.Context, recipient string, p notification.Payload) (string, bool) {
		if person == nil || checker == nil {
			return p.Link, true
		}
		u, _ := person(ctx, "", recipient)
		known := u != nil
		if !known {
			u = &access.User{Email: recipient}
		}
		portal, admin := checker.Portal(u), checker.IsAdmin(u)
		if notification.IsThreadKind(p.Kind) && !portalperm.ReadsThreads(portal, admin) {
			return "", false
		}
		if !known || p.Link == "" || portalperm.PageOpens(portal, admin, p.Link) {
			return p.Link, true
		}
		return inbox, true
	}
}
