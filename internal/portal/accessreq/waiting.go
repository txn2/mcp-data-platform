package accessreq

import (
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
)

// WaitingSource is the access requests waiting on the person, for the Inbox's
// Waiting on you (#2907): the pending requests the list route answers them,
// on items they own, or every one for an administrator. Requests belong to no
// portal area, so every persona but an external one, which is refused the
// routes an answer is given through, sees the ones on its items.
func WaitingSource(d Deps) waiting.Source {
	return waiting.From(waiting.KindAccessRequest, func(r *http.Request, user *access.User) ([]waiting.Entry, error) {
		if !portalperm.Admits(r.Context(), http.MethodGet, listRoute) {
			return nil, nil
		}
		reqs, err := d.Store.ListForOwner(r.Context(), user.Email, "", "", d.IsAdmin != nil && d.IsAdmin(user))
		if err != nil {
			return nil, fmt.Errorf("listing access requests: %w", err)
		}
		out := make([]waiting.Entry, 0, len(reqs))
		for i := range reqs {
			req := reqs[i]
			if d.Resolve != nil {
				if t, err := d.Resolve(r.Context(), req.TargetType, req.TargetID); err == nil {
					req.TargetName = t.Name
				}
			}
			out = append(out, waiting.Entry{
				Kind: waiting.KindAccessRequest, ID: req.ID,
				Title:   fmt.Sprintf("%s asks to open %s", req.RequesterEmail, nameOr(req.TargetName, "an item of yours")),
				AskedBy: req.RequesterEmail,
				About:   &waiting.About{Type: req.TargetType, ID: req.TargetID, Title: req.TargetName},
				Since:   req.CreatedAt, Link: itemLink(req.TargetType, req.TargetID), Record: req,
			})
		}
		return out, nil
	})
}

// listRoute is the owner's list of requests.
const listRoute = "/api/v1/portal/access-requests"

func nameOr(name, fallback string) string {
	if name == "" {
		return fallback
	}
	return name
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
	}
	return "/portal/assets/" + id
}
