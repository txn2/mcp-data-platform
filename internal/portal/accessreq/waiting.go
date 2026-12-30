package accessreq

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// WaitingSource is the access requests waiting on the person, for the Inbox's
// Waiting for you (#2907): the pending requests for items they own, or for
// files they are asked about, an administrator's no more than anybody's
// (#3600). An administrator also has the queue of those no owner can answer:
// for the portal, for one of its sections, and for an item whose owner no
// longer signs in. Requests belong to no portal area, so every persona but an
// external one, which is refused the routes an answer is given through, sees
// the ones on its items.
func WaitingSource(d Deps) waiting.Source {
	return waiting.From(waiting.KindAccessRequest, func(r *http.Request, user *access.User, most int) (waiting.Found, error) {
		if !portalperm.Admits(r.Context(), http.MethodGet, listRoute) {
			return waiting.Found{}, nil
		}
		out, err := d.owned(r.Context(), user, most)
		if err != nil || d.IsAdmin == nil || !d.IsAdmin(user) {
			return out, err
		}
		unanswered, err := d.unanswered(r.Context(), user, most)
		if err != nil {
			return waiting.Found{}, err
		}
		out.Queues = []waiting.Queue{unanswered}
		return out, nil
	})
}

// owned is the requests that wait on who by name.
func (d Deps) owned(ctx context.Context, who *access.User, most int) (waiting.Found, error) {
	f, err := d.asOwner(ctx, who)
	if err != nil {
		return waiting.Found{}, err
	}
	f.Limit = most
	reqs, total, err := d.Store.ListForOwner(ctx, f)
	if err != nil {
		return waiting.Found{}, fmt.Errorf("listing access requests: %w", err)
	}
	out := waiting.Found{Entries: make([]waiting.Entry, 0, len(reqs)), Total: total}
	for i := range reqs {
		out.Entries = append(out.Entries, entry(reqs[i], waitson.ByName(waitson.Owner, nounOf(reqs[i].TargetType), who.Email)))
	}
	return out, nil
}

// unanswered is the queue of the requests nobody but an administrator can
// answer, at most most of them listed.
func (d Deps) unanswered(ctx context.Context, who *access.User, most int) (waiting.Queue, error) {
	reqs, _, err := d.Store.ListForOwner(ctx, ListFilter{Owner: who.Email, OwnerID: who.UserID, All: true})
	if err != nil {
		return waiting.Queue{}, fmt.Errorf("listing access requests no owner answers: %w", err)
	}
	out := waiting.Queue{Name: waitson.Administrators, Entries: []waiting.Entry{}}
	for i := range reqs {
		if !d.nobodyAsked(ctx, reqs[i]) {
			continue
		}
		out.Total++
		if len(out.Entries) < most {
			out.Entries = append(out.Entries, entry(reqs[i], waitson.InQueue()))
		}
	}
	return out, nil
}

// nobodyAsked reports a request that no person but an administrator answers,
// by the rule that chose who was told of it (asks). Who is asked about a file
// depends on where it is, so its request reads the file.
func (d Deps) nobodyAsked(ctx context.Context, r Request) bool {
	switch {
	case r.TargetType == TargetPortal || r.TargetType == TargetSection:
		return true
	case r.TargetType == TargetResource && !r.Gone:
		t, err := d.Resolve(ctx, r.TargetType, r.TargetID)
		return err == nil && len(d.asks(t)) == 0
	}
	return len(d.asks(Target{OwnerEmail: r.owner})) == 0
}

// nounOf is what a person calls an item of the type.
func nounOf(targetType string) string {
	if targetType == TargetResource {
		return "file"
	}
	return targetType
}

// entry is a request as the Inbox lists it.
func entry(req Request, on waitson.On) waiting.Entry {
	return waiting.Entry{
		Kind: waiting.KindAccessRequest, ID: req.ID,
		Title:   title(req),
		AskedBy: req.RequesterEmail,
		About:   &waiting.About{Type: req.TargetType, ID: req.TargetID, Title: req.TargetName},
		Since:   req.CreatedAt, Link: requestLink(req), Record: req, WaitsOn: &on,
	}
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
