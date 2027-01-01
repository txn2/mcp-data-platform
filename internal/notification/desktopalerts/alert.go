package desktopalerts

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Alert is what a computer shows of a notification.
type Alert struct {
	// ID is the notification's, by which a computer shows it once.
	ID    string `json:"id" example:"18342"`
	Title string `json:"title" example:"Dana Park mentioned you on “Quarterly numbers”"`
	// Body is what was written, empty for a person who has it hidden.
	Body string `json:"body" example:"Can you check the third table?"`
	// Path is the page of this portal it opens.
	Path string `json:"path" example:"/portal/feedback#notifications"`
}

// Alerts decides what alerts a person.
type Alerts struct {
	Store Store
	// Inbox is the notification id as the Inbox of the person on ctx shows it now,
	// nil when it does not, and whether it is unread.
	Inbox func(ctx context.Context, person string, id int64) (n *notification.Notification, unread bool, err error)
	// MayTell judges a notification as an email of it is judged before it is sent.
	MayTell func(ctx context.Context, n notification.Notification) (bool, error)
	// Names gives the name of each address that has an account.
	Names func(addresses []string) map[string]string
	// Portal is the portal's public address, which links begin with.
	Portal string
	// Now is the clock.
	Now func() time.Time
}

// decimal is the base that the id of a notification is written in.
const (
	decimal   = 10
	int64Bits = 64
)

// longestPath is the longest address of a page that the app opens.
const longestPath = 2048

// inboxPage is what an alert opens when its notification leads to no page of the
// portal.
const inboxPage = "/portal/feedback#notifications"

// Of is the alert to a notification, nil when the person is not to be alerted to
// it now: their Inbox does not show it, they read it already, they turned its type
// off, or it is a quiet hour. shown is whether their Inbox shows it as new.
func (a *Alerts) Of(ctx context.Context, person string, id int64) (alert *Alert, shown bool, err error) {
	n, unread, err := a.Inbox(ctx, person, id)
	if err != nil || n == nil || !unread {
		return nil, false, err
	}
	chosen, err := a.Store.Get(ctx, person, "")
	if err != nil {
		return nil, false, err
	}
	if !chosen.alerts(n.Category, a.Now()) {
		return nil, true, nil
	}
	if told, err := a.MayTell(ctx, *n); err != nil || !told {
		return nil, err == nil, err
	}
	return a.write(*n, chosen.ShowMessage), true, nil
}

func (a *Alerts) write(n notification.Notification, message bool) *Alert {
	var people map[string]string
	if n.Payload.Actor != "" {
		people = a.Names([]string{notification.NormalizeAddress(n.Payload.Actor)})
	}
	out := &Alert{ID: strconv.FormatInt(n.ID, decimal), Path: a.path(n.Payload.Link)}
	out.Title, out.Body = notifyrender.Alert(n, people, message)
	return out
}

// path is the page of the portal that link opens. A link that leads elsewhere, as a
// site's or an address a message carried, opens the Inbox: an alert takes nobody
// out of the portal. So does one that is too long for the app, which would show
// nothing.
func (a *Alerts) path(link string) string {
	rest, ok := strings.CutPrefix(link, strings.TrimSuffix(a.Portal, "/"))
	if a.Portal == "" || !ok || !strings.HasPrefix(rest, "/portal/") {
		return inboxPage
	}
	u, err := url.Parse(rest)
	if err != nil || u.IsAbs() || u.Host != "" || strings.Contains(u.Path, "..") {
		return inboxPage
	}
	if page := u.String(); len(page) <= longestPath {
		return page
	}
	return inboxPage
}
