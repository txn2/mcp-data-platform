package webhookwire

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/admin/webhookapi"
	"github.com/txn2/mcp-data-platform/internal/admin/webhooklistapi"
	"github.com/txn2/mcp-data-platform/internal/admin/webhooktryapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/httpserver/adminportaluser"
	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// kindTrino is the kind of connection that keeps a source's events.
const kindTrino = "trino"

// MountAdmin registers the webhook source routes behind the admin API's
// authentication, when there are webhooks and the admin API is enabled.
func (w *Webhooks) MountAdmin(
	mux *http.ServeMux, p *platform.Platform,
	auth func(*platform.Platform) func(http.Handler) http.Handler, author func(*http.Request) string,
) {
	if w == nil || p == nil || !p.Config().Admin.IsEnabled() {
		return
	}
	webhookapi.Register(mux, auth(p), webhookapi.Config{Service: w.Service, Author: author, Audit: p.Audit().Logger()})
	trail := adminchange.Trail{Audit: p.Audit().Logger(), DB: p.DB()}
	webhooklistapi.Register(mux, adminportaluser.Behind(auth(p)), webhooklistapi.Config{
		Service: w.Service, Facts: w.facts, Rules: w.alertDeps.Settings, DB: p.DB(), Trail: trail, Author: author,
	})
	webhooktryapi.Register(mux, auth(p), webhooktryapi.Config{
		Service: w.Service, Trail: trail, Author: author,
		Connections: func(context.Context) ([]webhooktryapi.Named, error) { return trinoConnections(p), nil },
	})
	slog.Info("Webhook source admin API enabled on /api/v1/admin/webhooks/sources and /api/v1/admin/webhooks/status")
}

// trinoConnections are the Trino connections this server runs.
func trinoConnections(p *platform.Platform) []webhooktryapi.Named {
	var out []webhooktryapi.Named
	for _, c := range connserved.Merge(connserved.Serving(p.ToolkitRegistry().All(), p.Config().Toolkits), nil) {
		if c.Kind == kindTrino {
			out = append(out, webhooktryapi.Named{Name: c.Name, Description: c.Description})
		}
	}
	return out
}

// profilePath is where a person enters the password of a mailbox.
const profilePath = "/portal/profile"

// platformSender is who a reminder is from when an administrator has no name.
const platformSender = "platform"

// EnableReminders lets an administrator remind the person who has a mailbox's
// password (#3495), by a message in their Inbox and by email as they chose.
// Called before Start; a nil Webhooks does nothing.
func (w *Webhooks) EnableReminders(enq *notification.Enqueuer, base string) {
	if w == nil || enq == nil {
		return
	}
	base = strings.TrimRight(base, "/")
	w.Service.EnableReminders(func(ctx context.Context, r whadmin.Reminder) error {
		sent, err := notifypeople.Notify(ctx, enq, reminder(r, base))
		switch {
		case err != nil:
			return fmt.Errorf("writing the message: %w", err)
		case len(sent.Sent) == 0:
			return errNotReminded
		}
		return nil
	})
}

var errNotReminded = errors.New("the message was not written: the person has no address, or too many messages were sent")

// reminder is the message to the person who has a mailbox's password.
func reminder(r whadmin.Reminder, base string) notifypeople.Send {
	link := base + profilePath
	return notifypeople.Send{
		To: []notifypeople.To{{Address: r.To}}, Sender: cmp.Or(r.By, platformSender),
		Document: notification.Document{
			Title: "Please enter the password of a mailbox",
			Body: fmt.Sprintf("The portal is to read the mailbox `%s` on `%s` for the webhook source `%s`. It waits for the password, which only you can enter.\n\n"+
				"Open your profile and enter it under Mailbox passwords. The password is not visible to anyone, including administrators.",
				plain(r.Username), plain(r.Host), plain(r.Source)),
			Link: link, Type: notification.DocumentNotifySent,
			Source: &notification.DocumentSource{Kind: notification.DocumentSourceAdmin},
		},
	}
}

// plain keeps a value from ending the code it is shown in.
func plain(s string) string { return strings.NewReplacer("`", "'", "\n", " ", "\r", " ").Replace(s) }
