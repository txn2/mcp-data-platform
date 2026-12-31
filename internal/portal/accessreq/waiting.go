package accessreq

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// WaitingSource is the access requests waiting on the person, for the Inbox's
// Waiting for you (#2907): the pending requests for items they own, or for
// files they are asked about, an administrator's no more than anybody's
// (#3600), and the ones they took or were handed (#3710). An administrator also
// has the queue of those no owner can answer: for the portal, for one of its
// sections, and for an item whose owner no longer signs in. Requests belong to
// no portal area, so every persona but an external one, which is refused the
// routes an answer is given through, sees the ones on its items.
func WaitingSource(d Deps) waiting.Source {
	return waiting.From(waiting.KindAccessRequest, func(r *http.Request, user *access.User, most int) (waiting.Found, error) {
		if !portalperm.Admits(r.Context(), http.MethodGet, listRoute) {
			return waiting.Found{}, nil
		}
		return d.Waits(r.Context(), user, most)
	})
}

// Waits is what waits on who by name, and what is in the queues they may
// answer: at most most requests of each, and how many there are.
func (d Deps) Waits(ctx context.Context, who *access.User, most int) (waiting.Found, error) {
	of, err := d.answerable(ctx, who)
	if err != nil {
		return waiting.Found{}, err
	}
	asked, err := d.read(ctx, who, of)
	if err != nil {
		return waiting.Found{}, err
	}
	reading := d.reading(ctx)
	mine, queues := waiting.Queue{}, map[string]*waiting.Queue{}
	for i := range of {
		on := reading.On(who.Email, asked[i])
		if on.Is(who.Email) {
			put(&mine, of[i].Request, on, most)
			continue
		}
		if on.Queue == "" {
			continue
		}
		if queues[on.Queue] == nil {
			queues[on.Queue] = &waiting.Queue{Name: on.Queue, Entries: []waiting.Entry{}}
		}
		put(queues[on.Queue], of[i].Request, on, most)
	}
	out := waiting.Found{Entries: mine.Entries, Total: mine.Total}
	for _, name := range slices.Sorted(maps.Keys(queues)) {
		out.Queues = append(out.Queues, *queues[name])
	}
	return out, nil
}

func put(q *waiting.Queue, r Request, on waitson.On, most int) {
	q.Total++
	if len(q.Entries) < most {
		q.Entries = append(q.Entries, entry(r, on))
	}
}

// waits is a request and who it waits on by the rules.
type waits struct {
	Request
	on waitson.On
}

// answerable is the requests who is asked about and those they have by hand,
// and for an administrator every other one: newest first.
func (d Deps) answerable(ctx context.Context, who *access.User) ([]waits, error) {
	f, err := d.asOwner(ctx, who)
	if err != nil {
		return nil, err
	}
	if d.Holdings != nil {
		if f.IDs, err = d.Holdings.Held(ctx, holding.KindAccessRequest, who.Email); err != nil {
			return nil, fmt.Errorf("reading the requests a person was handed: %w", err)
		}
	}
	reqs, _, err := d.Store.ListForOwner(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("listing access requests: %w", err)
	}
	out := d.theirs(ctx, who, f, reqs)
	if d.IsAdmin == nil || !d.IsAdmin(who) {
		return out, nil
	}
	rest, err := d.besides(ctx, who, out)
	if err != nil {
		return nil, err
	}
	out = append(out, rest...)
	slices.SortStableFunc(out, func(a, b waits) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// theirs is the requests f found for who: those they are asked about, and those
// they have by hand and may still answer.
func (d Deps) theirs(ctx context.Context, who *access.User, f ListFilter, reqs []Request) []waits {
	out := make([]waits, 0, len(reqs))
	for i := range reqs {
		r := reqs[i]
		switch {
		case !slices.Contains(f.IDs, r.ID) || f.owns(r):
			out = append(out, waits{Request: r, on: waitson.ByName(waitson.Owner, nounOf(r.TargetType), who.Email)})
		case d.mayGive(ctx, who, r):
			out = append(out, waits{Request: r, on: waitson.InQueue()})
		}
	}
	return out
}

// besides is every request an administrator may answer but theirs.
func (d Deps) besides(ctx context.Context, admin *access.User, theirs []waits) ([]waits, error) {
	has := make(map[string]bool, len(theirs))
	for i := range theirs {
		has[theirs[i].ID] = true
	}
	all, _, err := d.Store.ListForOwner(ctx, ListFilter{Owner: admin.Email, OwnerID: admin.UserID, All: true})
	if err != nil {
		return nil, fmt.Errorf("listing every access request: %w", err)
	}
	out := make([]waits, 0, len(all))
	for i := range all {
		if on, ok := d.waitsOn(ctx, all[i]); ok && !has[all[i].ID] {
			out = append(out, waits{Request: all[i], on: on})
		}
	}
	return out, nil
}

// owns reports a request that f chooses for what it is about.
func (f ListFilter) owns(r Request) bool {
	if r.TargetType == TargetResource && !r.Gone {
		return slices.Contains(f.Files, r.TargetID)
	}
	return same(r.owner, f.Owner)
}

// waitsOn is who r waits on by the rule that chose who was told of it (asks):
// the people who are asked, or the administrators for none. Who is asked about
// a file depends on where it is, so its request reads the file; ok is false for
// one that cannot be read.
func (d Deps) waitsOn(ctx context.Context, r Request) (on waitson.On, ok bool) {
	t := Target{OwnerEmail: r.owner}
	switch {
	case r.TargetType == TargetPortal || r.TargetType == TargetSection:
		return waitson.InQueue(), true
	case r.TargetType == TargetResource && !r.Gone:
		var err error
		if t, err = d.Resolve(ctx, r.TargetType, r.TargetID); err != nil {
			return waitson.On{}, false
		}
	}
	return d.asksOf(r.TargetType, t), true
}

// asksOf is who a request for t waits on: the people who are asked, or the
// administrators for none.
func (d Deps) asksOf(targetType string, t Target) waitson.On {
	if to := d.asks(t); len(to) > 0 {
		return waitson.ByName(waitson.Owner, nounOf(targetType), to...)
	}
	return waitson.InQueue()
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

// Holdings reads whose requests are by hand (holding.Store).
type Holdings interface {
	States(ctx context.Context, kind string, ids []string) (map[string]holding.State, error)
	Held(ctx context.Context, kind, email string) ([]string, error)
}

// Others judges people who are not asking, by what the directory holds of
// them, for the time of one reading.
type Others struct {
	// Admin reports whether the person with the address is an administrator.
	Admin func(email string) bool
	// Gives reports whether they may give access to an item now.
	Gives func(email, targetType, targetID string) bool
	// All is everybody who may give access to an item now, administrators
	// among them. No item is the portal or one of its sections.
	All func(targetType, targetID string) []string
}

// item is the item of a request as Others knows one: none for the portal, for
// a section, and for what was deleted.
func (r *Request) item() (targetType, id string) {
	if r.TargetType == TargetPortal || r.TargetType == TargetSection || r.Gone {
		return "", ""
	}
	return r.TargetType, r.TargetID
}

// mayGive is the rule of handler.mayAnswer for who, once their request is not
// their own: an administrator, whoever may give access to the item now, or the
// owner who was recorded for one deleted since.
func (d Deps) mayGive(ctx context.Context, who *access.User, r Request) bool {
	if d.IsAdmin != nil && d.IsAdmin(who) {
		return true
	}
	if r.Gone {
		return same(r.OwnerEmail, who.Email)
	}
	targetType, id := r.item()
	return targetType != "" && d.MayGive(ctx, who, targetType, id)
}

// may is mayGive for somebody else, by their address.
func (d Deps) may(o Others, email string, r *Request) bool {
	if d.ownerLeft(email) || same(r.RequesterEmail, email) || o.Admin == nil {
		return false
	}
	if o.Admin(email) {
		return true
	}
	if r.Gone {
		return same(r.OwnerEmail, email)
	}
	targetType, id := r.item()
	return targetType != "" && o.Gives(email, targetType, id)
}

// everybody is who may answer r now, each once in order.
func (d Deps) everybody(o Others, r *Request) []string {
	if o.All == nil {
		return []string{}
	}
	all := []string{}
	for _, email := range append(o.All(r.item()), r.OwnerEmail) {
		if email = strings.ToLower(email); d.may(o, email, r) {
			all = append(all, email)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// group is the queue of those who may answer a request, as who is told it.
func (d Deps) group(who *access.User) string {
	if d.IsAdmin != nil && who != nil && d.IsAdmin(who) {
		return waitson.Administrators
	}
	return waitson.Approvers
}

// read is what says who each request waits on, in their order. who is nobody
// for the platform itself.
func (d Deps) read(ctx context.Context, who *access.User, of []waits) ([]holding.Asked, error) {
	out := make([]holding.Asked, len(of))
	if len(of) == 0 {
		return out, nil
	}
	states := map[string]holding.State{}
	if d.Holdings != nil {
		ids := make([]string, len(of))
		for i := range of {
			ids[i] = of[i].ID
		}
		var err error
		if states, err = d.Holdings.States(ctx, holding.KindAccessRequest, ids); err != nil {
			return nil, fmt.Errorf("reading who requests wait on: %w", err)
		}
	}
	others := Others{}
	if d.Others != nil {
		others = d.Others(ctx)
	}
	for i := range of {
		r := of[i].Request
		out[i] = holding.Asked{
			On: of[i].on, Since: r.CreatedAt, Group: d.group(who), State: states[r.ID],
			May: func(email string) bool {
				if who != nil && same(who.Email, email) {
					return !r.by(who) && d.mayGive(ctx, who, r)
				}
				return d.may(others, email, &r)
			},
			All: func() []string { return d.everybody(others, &r) },
		}
	}
	return out, nil
}

// reading is a reading of who requests wait on now, by the periods in force.
func (d Deps) reading(ctx context.Context) holding.Reading {
	days := holding.Days{Show: holding.DefaultShowDays}
	if d.Days != nil {
		days = d.Days(ctx)
	}
	return holding.Reading{Now: time.Now(), Show: days.Show}
}

// Holding is the requests for access as people take them and hand them over
// (#3710).
func Holding(d Deps) holder.Kind { return holdable{h: &handler{d: d}} }

type holdable struct{ h *handler }

// Open implements holder.Kind: a request opens for whoever may answer it, and
// for nobody else, its sender included.
func (k holdable) Open(r *http.Request, id string) (*holder.Request, error) {
	ctx, who := r.Context(), access.GetUser(r.Context())
	if who == nil || !portalperm.Admits(ctx, http.MethodGet, listRoute) {
		return nil, holder.ErrNotFound
	}
	a, err := k.h.mayAnswer(ctx, who, id)
	if errors.Is(err, ErrNotFound) {
		return nil, holder.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading a request for access: %w", err)
	}
	out := &holder.Request{ID: id, MayDecide: true, Ended: howEnded(a.req)}
	if out.Ended != "" {
		return out, nil
	}
	on := waitson.InQueue()
	if targetType, _ := a.req.item(); targetType != "" || a.req.Gone {
		on = k.h.d.asksOf(a.req.TargetType, a.item)
	}
	asked, err := k.h.d.read(ctx, who, []waits{{Request: *a.req, on: on}})
	if err != nil {
		return nil, err
	}
	out.Asked = asked[0]
	return out, nil
}

// howEnded says how a request ended, "" for one that waits.
func howEnded(r *Request) string {
	switch r.Status {
	case StatusPending:
		return ""
	case StatusExpired:
		return "This request ran out, so there is nothing to answer."
	}
	return fmt.Sprintf("This request was answered: %s %s it.", r.DecidedBy, r.Status)
}

// Pending implements holder.Kind.
func (k holdable) Pending(ctx context.Context) ([]holder.Request, error) {
	d := k.h.d
	all, _, err := d.Store.ListForOwner(ctx, ListFilter{All: true})
	if err != nil {
		return nil, fmt.Errorf("listing the requests that wait: %w", err)
	}
	of := make([]waits, 0, len(all))
	for i := range all {
		if on, ok := d.waitsOn(ctx, all[i]); ok {
			of = append(of, waits{Request: all[i], on: on})
		}
	}
	asked, err := d.read(ctx, nil, of)
	if err != nil {
		return nil, err
	}
	out := make([]holder.Request, len(of))
	for i := range of {
		out[i] = holder.Request{ID: of[i].ID, Asked: asked[i]}
	}
	return out, nil
}

// Say implements holder.Kind.
func (k holdable) Say(ctx context.Context, id string) (asks, path string, err error) {
	r, err := k.h.d.Store.Get(ctx, id)
	if err != nil {
		return "", "", fmt.Errorf("reading a request for access: %w", err)
	}
	switch r.TargetType {
	case TargetPortal:
	case TargetSection:
		r.TargetName = sectionNames[r.TargetID]
	default:
		if t, err := k.h.d.Resolve(ctx, r.TargetType, r.TargetID); err == nil {
			r.TargetName = t.Name
		}
	}
	return title(*r), "/feedback?open=" + url.QueryEscape(waiting.KindAccessRequest+"-"+r.ID) + "#waiting", nil
}
