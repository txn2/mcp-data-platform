package accessreq

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// WaitingSource is the access requests waiting on the person, for the Inbox's
// Waiting on you (#2907): the pending requests the list route answers them,
// on items they own, or every one for an administrator. Requests belong to no
// portal area, so every persona but an external one, which is refused the
// routes an answer is given through, sees the ones on its items.
func WaitingSource(d Deps) waiting.Source {
	return waiting.From(waiting.KindAccessRequest, func(r *http.Request, user *access.User, most int) (waiting.Found, error) {
		if !portalperm.Admits(r.Context(), http.MethodGet, listRoute) {
			return waiting.Found{}, nil
		}
		f, err := d.waitingOn(r.Context(), user)
		if err != nil {
			return waiting.Found{}, err
		}
		f.Limit = most
		reqs, total, err := d.Store.ListForOwner(r.Context(), f)
		if err != nil {
			return waiting.Found{}, fmt.Errorf("listing access requests: %w", err)
		}
		out := make([]waiting.Entry, 0, len(reqs))
		for i := range reqs {
			req := reqs[i]
			out = append(out, waiting.Entry{
				Kind: waiting.KindAccessRequest, ID: req.ID,
				Title:   title(req),
				AskedBy: req.RequesterEmail,
				About:   &waiting.About{Type: req.TargetType, ID: req.TargetID, Title: req.TargetName},
				Since:   req.CreatedAt, Link: requestLink(req), Record: req,
			})
		}
		return waiting.Found{Entries: out, Total: total}, nil
	})
}

// listRoute is the owner's list of requests.
const listRoute = "/api/v1/portal/access-requests"

// title is a request in a line.
func title(r Request) string {
	who := user.Shown("", r.RequesterEmail)
	switch {
	case r.TargetType == TargetPortal && r.Wanted == WantMore:
		return who + " requests more access"
	case r.TargetType == TargetPortal || r.TargetType == TargetSection:
		return who + " requests access to " + nameOr(r.TargetName, portalName)
	case r.Wanted == WantEdit:
		return fmt.Sprintf("%s requests edit access to %s", who, nameOr(r.TargetName, "one of your items"))
	}
	return fmt.Sprintf("%s requests access to %s", who, nameOr(r.TargetName, "one of your items"))
}

func nameOr(name, fallback string) string {
	if name == "" {
		return fallback
	}
	return name
}

// requestLink is where a request is answered from: the item it is for, or the
// person whom an administrator gives access.
func requestLink(r Request) string {
	if r.TargetType == TargetPortal || r.TargetType == TargetSection {
		return "/portal/admin/users/" + url.PathEscape(r.RequesterEmail)
	}
	return itemLink(r.TargetType, r.TargetID)
}

// itemLink is the portal page of an item a request is about.
func itemLink(targetType, id string) string {
	switch targetType {
	case TargetCollection:
		return "/portal/collections/" + id
	case TargetPrompt:
		return "/portal/prompts/" + id
	case TargetResource:
		return "/portal/resources/" + id
	case TargetSite:
		return "/portal/sites/" + id
	}
	return "/portal/assets/" + id
}
