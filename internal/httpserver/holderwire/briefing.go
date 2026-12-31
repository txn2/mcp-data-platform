package holderwire

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Briefing is what a session start tells an agent waits on the person it works
// for (#3710): the approvals and the requests for access of their Inbox, read
// by the Inbox's own list and with their portal permissions, and none of its
// queues. baseURL is the platform's public address.
func Briefing(list *waiting.Service, permissions func(*access.User) persona.PortalAccess, baseURL string) notices.WaitingSource {
	kinds := []string{waiting.KindApproval, waiting.KindAccessRequest}
	return func(ctx context.Context, pc *middleware.PlatformContext, most int) ([]notices.WaitingNotice, int, error) {
		who := &access.User{UserID: pc.UserID, Email: pc.UserEmail, Roles: pc.Roles, AuthType: pc.AuthType}
		as := portalperm.WithAccess(access.ContextWithUser(ctx, who), permissions(who))
		r, err := http.NewRequestWithContext(as, http.MethodGet, waiting.Route, http.NoBody)
		if err != nil {
			return nil, 0, fmt.Errorf("asking the Inbox: %w", err)
		}
		found := list.List(r, who, kinds, most)
		total := 0
		for _, n := range found.Kinds {
			total += n
		}
		first := found.Entries
		if len(first) > most {
			first = first[:most]
		}
		out := make([]notices.WaitingNotice, 0, len(first))
		for _, e := range first {
			n := notices.WaitingNotice{
				Kind: e.Kind, ID: e.ID, Title: e.Title, AskedBy: e.AskedBy,
				Since: e.Since.UTC().Format(time.RFC3339), Link: strings.TrimRight(baseURL, "/") + e.Link,
			}
			if e.WaitsOn != nil {
				n.Why = e.WaitsOn.Why
			}
			out = append(out, n)
		}
		return out, total, nil
	}
}
