// Package holderwire assembles whose a waiting request is by hand (#3710) from
// the platform: the store, the people directory, the notices and the audit
// log. Each feature whose requests can be taken adds its kind as it is mounted.
package holderwire

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Build is the service, nil on a deployment without a database.
func Build(p *platform.Platform, notify *notifydelivery.Handle) *holder.Service {
	if p == nil || p.DB() == nil {
		return nil
	}
	reg := p.PersonaRegistry()
	out := &holder.Service{
		Store: holding.NewStore(p.DB()), People: directory(people.Directory(user.NewPostgresStore(p.DB()), p.BoundPrincipals()), reg.IsExternalRoles),
		Audit: p.Audit().Logger(), PersonaName: personaName(reg), Days: reviewalert.PersonDays(p.DB()),
	}
	if bridge := notify.PortalNotifier(notifydelivery.PortalStores{}, p.Config().Portal.PublicBaseURL); bridge != nil {
		out.Tell = teller{bridge}
	}
	return out
}

// directory is the people who signed in, by address in lower case, with
// whether the roles they would present now are those of an external persona.
func directory(from people.Lister, external func(roles []string) bool) func(ctx context.Context) (map[string]holder.Person, error) {
	return func(ctx context.Context) (map[string]holder.Person, error) {
		known, err := people.Everybody(ctx, from)
		if err != nil {
			return nil, fmt.Errorf("reading the people of the platform: %w", err)
		}
		out := make(map[string]holder.Person, len(known))
		for _, p := range known {
			out[strings.ToLower(p.Email)] = holder.Person{Name: strings.TrimSpace(p.FirstName + " " + p.LastName), External: external(p.Roles)}
		}
		return out, nil
	}
}

func personaName(reg *persona.Registry) func(roles []string) string {
	return func(roles []string) string {
		if found, ok := reg.GetForRoles(roles); ok && found != nil {
			return found.Name
		}
		return ""
	}
}

// bridge is the portal's notices about requests (notifydelivery.PortalNotifier).
type bridge interface {
	NotifyRequestHanded(ctx context.Context, a notifydelivery.AccessNotice) bool
	NotifyRequestReminder(ctx context.Context, a notifydelivery.AccessNotice) bool
	WithdrawRequestHanded(ctx context.Context, requestID string)
}

type teller struct{ b bridge }

func notice(n holder.Notice) notifydelivery.AccessNotice {
	return notifydelivery.AccessNotice{To: n.To, Actor: n.By, ItemID: n.ID, ItemTitle: n.Title, Message: n.Note, Link: n.Path}
}

// Handed implements holder.Teller.
func (t teller) Handed(ctx context.Context, n holder.Notice) bool {
	return t.b.NotifyRequestHanded(ctx, notice(n))
}

// Reminder implements holder.Teller.
func (t teller) Reminder(ctx context.Context, n holder.Notice) bool {
	return t.b.NotifyRequestReminder(ctx, notice(n))
}

// Unhanded implements holder.Teller.
func (t teller) Unhanded(ctx context.Context, id string) { t.b.WithdrawRequestHanded(ctx, id) }
