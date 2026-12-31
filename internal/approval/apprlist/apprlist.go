// Package apprlist is the Approvals queue as the portal's pages read it: the
// list of requests (#3331), one request with what a yes and a no do (#3332),
// and the requests that wait for one person in the Inbox (#3306).
//
// Who may see what is the queue's own rule (approval.Reads): an administrator
// every request, anyone else the ones they made, the ones that name them to
// decide, and the file versions their own automations need. It is part of
// every statement, the numbers beside a filter included.
package apprlist

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/waitson"
)

// The parts of the list: what waits for the reader's decision, what the reader
// asked for, and all they may read.
const (
	PartDecide = "decide"
	PartAsked  = "asked"
	PartAll    = "all"
)

// Type is what a request asks for, as the list names and filters it.
type Type struct {
	Key   string `json:"type" example:"site_release"`
	Label string `json:"label" example:"Site releases"`
	Means string `json:"means" example:"A new version of a site"`
}

// The types, in the order the filter shows them.
const (
	TypeCall        = "call"
	TypePlan        = "plan"
	TypeFile        = "file"
	TypeHandler     = "handler_version"
	TypeForm        = "form"
	TypeRelease     = "site_release"
	TypePublic      = "site_public"
	TypeRedirect    = "site_redirect"
	TypeFolder      = "site_folder"
	TypeApplication = "site_application"
	TypeIdentity    = "application_identity"
	TypeMove        = "application_release"
	TypeRename      = "rename"
)

// Types is every type with what it is called.
var Types = []Type{
	{TypeCall, "Calls", "A call to a connection that needs approval"},
	{TypePlan, "Automation runs", "API calls an automation is about to make"},
	{TypeFile, "File versions", "A new version of a file used by an automation"},
	{TypeHandler, "Scripts that check calls", "A new version of a script that checks every call"},
	{TypeForm, "Public forms", "A form available without sign-in"},
	{TypeRelease, "Site releases", "A new version of a site"},
	{TypePublic, "Public sites", "A site available without sign-in"},
	{TypeRedirect, "Site redirects", "Redirect of site visitors to another website"},
	{TypeFolder, "Site folders", "A change of the Resources folder a site uses"},
	{TypeApplication, "Sites for an application", "Access to a site for everyone who signs in to an application"},
	{TypeIdentity, "Application sign-in", "A change of the sign-in service of an application"},
	{TypeMove, "Application releases", "A new version of an application"},
	{TypeRename, "Renames", "A new name for an application or automation"},
}

// Item is one request in the list.
type Item struct {
	ID   string `json:"id" example:"apr_0f3c9d2e"`
	Type string `json:"type" example:"site_release"`
	// Asks is what is asked, in a sentence.
	Asks   string `json:"asks" example:"Put release 15 of “store-finder” on production"`
	Reason string `json:"reason,omitempty" example:"The page of the new store"`
	// Status is pending, approved, denied, withdrawn or expired.
	Status      string `json:"status" example:"pending"`
	RequestedBy string `json:"requested_by" example:"sam@example.com"`
	// ByAgent is whether an assistant made the request.
	ByAgent   bool      `json:"by_agent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// ExpiresAt is when a request nobody decides ends, absent for one that
	// waits until somebody does.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// DecidedBy is empty for a request nobody decided, taken back or not.
	DecidedBy string     `json:"decided_by,omitempty" example:"dana@example.com"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
	// CanDecide and CanWithdraw are what the reader may do now.
	CanDecide   bool `json:"can_decide"`
	CanWithdraw bool `json:"can_withdraw"`
	// WaitsOn is who a request that waits is waiting on (#3600), absent for one
	// that does not. Being asked grants nothing: can_decide says who may.
	WaitsOn *waitson.On `json:"waits_on,omitempty"`
}

// Part is how many requests one part of the list holds, and how many of them
// the search and the filters leave.
type Part struct {
	All   int `json:"all" example:"74"`
	Total int `json:"total" example:"3"`
}

// List is a page of requests.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// Parts are the numbers of each part for the same search and filters. A
	// filter that means nothing in a part is left out there.
	Parts map[string]Part `json:"parts"`
	// Types say what each value of the filter type is.
	Types []Type `json:"types"`
}

// Lists reads the queue.
type Lists struct {
	DB *sql.DB
	// Disconnected are the requests whose connection was deleted since
	// (approval.Service).
	Disconnected func(ctx context.Context, of []*approval.Request) map[string]bool
	// WaitsOn is who each request that waits is waiting on, by its id, for a
	// reader (approval.Service).
	WaitsOn func(ctx context.Context, reader approval.Actor, of []*approval.Request) (map[string]waitson.On, error)
}

// The filters and orders named more than once.
const (
	filterType      = "type"
	filterStatus    = "status"
	filterDecidedBy = "decided_by"
	filterClosed    = "closed"
)

// The columns of a request's id and of when it was made.
const (
	requestID   = "r.id"
	requestedAt = "r.created_at"
	requester   = "r.requester_email"
)

// status is a request's status as it is now: one whose time is up waits no
// longer, also before it is marked.
const status = "CASE WHEN r.status = 'pending' AND r.expires_at <= now() THEN 'expired' ELSE r.status END"

// decider is who decided: nobody for a request that was taken back or ran out.
const decider = "CASE " + status + " WHEN 'pending' THEN 'not_yet' WHEN 'withdrawn' THEN 'nobody' WHEN 'expired' THEN 'nobody' ELSE r.decided_by END"

// ignored are the filters that mean nothing in a part: all that waits for a
// decision is waiting, and all that the reader asked for is by them.
var ignored = map[string][]string{PartDecide: {filterStatus, filterDecidedBy, filterClosed}, PartAsked: {"by"}}

func inPart(part string, actor approval.Actor) sq.Sqlizer {
	switch part {
	case PartDecide:
		return approval.Decides(actor)
	case PartAsked:
		return approval.Asked(actor)
	}
	return approval.Reads(actor)
}

func listOf(part string, actor approval.Actor) listquery.SQL {
	l := listquery.SQL{
		Interpreted: true,
		From:        approval.ListFrom,
		Reach:       inPart(part, actor),
		Search: func(text string) sq.Sqlizer {
			return listquery.Owned(text, []listquery.Owner{{Address: requester}, {Address: "r.decided_by"}}, asks, "r.reason", requestID)
		},
		Filters: map[string]listquery.Filter{
			filterType:      {Column: kind},
			filterStatus:    {Column: status},
			"by":            {Column: "lower(r.requester_email)"},
			"at":            {Time: requestedAt},
			filterDecidedBy: {Column: "lower(" + decider + ")"},
			filterClosed:    {Time: "r.decided_at"},
			"agent":         {Column: "CASE WHEN r.by_agent THEN 'yes' ELSE 'no' END"},
		},
		Sorts: map[string]string{
			"name": "lower(" + asks + ")",
			"ends": "r.expires_at", "at": requestedAt, filterClosed: "r.decided_at", filterType: typeOrder,
			"by":            listquery.ByName(requester),
			filterDecidedBy: "CASE WHEN " + status + " IN ('approved', 'denied') THEN " + listquery.ByName("r.decided_by") + " END",
			filterStatus:    "array_position(ARRAY['pending', 'approved', 'denied', 'withdrawn', 'expired'], " + status + ")",
		},
		Default: "r.created_at DESC", Tie: requestID,
	}
	if part == PartDecide {
		// What ends soonest first, and then what waited longest.
		l.Default = "r.expires_at ASC NULLS LAST, r.created_at ASC"
	}
	return l
}

// Fields are the filters and orders of the list.
func Fields() listquery.Fields { return listOf(PartAll, approval.Actor{Admin: true}).Fields() }

// List answers a page of one part of the list.
func (s Lists) List(ctx context.Context, actor approval.Actor, part string, req listquery.Request) (*List, error) {
	out := &List{Items: []Item{}, Parts: map[string]Part{}, Types: Types}
	l := listOf(part, actor)
	parts := []string{PartDecide, PartAsked, PartAll}
	numbers := make([]Part, len(parts))
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Counts, err = l.Count(ctx, s.DB, req)
		return err
	})
	g.Go(func() (err error) {
		out.Items, err = s.items(ctx, actor, l, req)
		return err
	})
	g.Go(func() (err error) {
		for i, p := range parts {
			if numbers[i], err = s.part(ctx, actor, p, req); err != nil {
				return err
			}
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing requests: %w", err)
	}
	for i, p := range parts {
		out.Parts[p] = numbers[i]
	}
	for i, v := range out.Filters[filterType] {
		out.Filters[filterType][i].Label = labelOf(v.Value)
	}
	return out, nil
}

func labelOf(key string) string {
	for _, t := range Types {
		if t.Key == key {
			return t.Label
		}
	}
	return ""
}

func (s Lists) part(ctx context.Context, actor approval.Actor, part string, req listquery.Request) (Part, error) {
	l := listOf(part, actor)
	narrowed := req
	narrowed.Filters = maps.Clone(req.Filters)
	for _, name := range ignored[part] {
		delete(narrowed.Filters, name)
	}
	all, err := l.Rows(listquery.Request{PerPage: 1}, "count(*) OVER ()")
	if err != nil {
		return Part{}, err
	}
	narrowed.Page, narrowed.PerPage, narrowed.Sort = 1, 1, ""
	some, err := l.Rows(narrowed, "count(*) OVER ()")
	if err != nil {
		return Part{}, err
	}
	var out Part
	if err := l.Read(ctx, s.DB, all, func(rows *sql.Rows) error { return rows.Scan(&out.All) }); err != nil {
		return out, err
	}
	err = l.Read(ctx, s.DB, some, func(rows *sql.Rows) error { return rows.Scan(&out.Total) })
	return out, err
}

// askedColumns are what says who a request waits on (approval.Service.WaitsOn).
var askedColumns = []string{
	requestID, status, "r.subject_kind", requester, "r.approvers", approval.OwnerColumn, requestedAt,
	`ARRAY(SELECT DISTINCT n.owner_email FROM script_runs w JOIN scripts n ON n.id = w.script_id WHERE r.subject_kind = 'file_version' AND w.request_id = r.id)`,
}

// asking is a request as far as who it waits on, scanned from askedColumns.
type asking struct {
	approval.Request
	needed []string
}

func (a *asking) into() []any {
	return []any{&a.ID, &a.Status, &a.SubjectKind, &a.RequesterEmail, pq.Array(&a.Approvers), &a.Owner, &a.CreatedAt, pq.Array(&a.needed)}
}

func (a *asking) request() *approval.Request {
	r := a.Request
	if r.SubjectKind == approval.SubjectFile {
		r.File = &approval.File{}
		for _, owner := range a.needed {
			r.File.NeededBy = append(r.File.NeededBy, approval.FileNeed{Owner: owner})
		}
	}
	return &r
}

// itemColumns are what an item reads, beside what its reader may do.
var itemColumns = []string{
	requestID, kind, asks, "r.reason", status, requester, "r.by_agent", requestedAt, "r.expires_at",
	"CASE WHEN " + status + " IN ('approved', 'denied') THEN r.decided_by ELSE '' END",
	"CASE WHEN " + status + " = 'expired' THEN COALESCE(r.decided_at, r.expires_at) ELSE r.decided_at END",
}

// itemsSQL is a page of the list l with what actor may do with each request.
func itemsSQL(actor approval.Actor, l listquery.SQL, req listquery.Request) (sq.SelectBuilder, error) {
	q, err := l.Rows(req, slices.Concat(itemColumns, askedColumns)...)
	if err != nil {
		return q, fmt.Errorf("asking for requests: %w", err)
	}
	return q.Column(sq.Alias(approval.Decides(actor), "can_decide")).Column(sq.Alias(approval.Withdraws(actor), "can_withdraw")), nil
}

func (s Lists) items(ctx context.Context, actor approval.Actor, l listquery.SQL, req listquery.Request) ([]Item, error) {
	q, err := itemsSQL(actor, l, req)
	if err != nil {
		return nil, err
	}
	out, of := []Item{}, []*approval.Request{}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var (
			i Item
			a asking
		)
		if err := rows.Scan(slices.Concat([]any{
			&i.ID, &i.Type, &i.Asks, &i.Reason, &i.Status, &i.RequestedBy, &i.ByAgent, &i.CreatedAt, &i.ExpiresAt, &i.DecidedBy, &i.ClosedAt,
		}, a.into(), []any{&i.CanDecide, &i.CanWithdraw})...); err != nil {
			return fmt.Errorf("reading a request: %w", err)
		}
		out, of = append(out, i), append(of, a.request())
		return nil
	})
	if err != nil {
		return nil, err
	}
	waits, err := s.waitsOn(ctx, actor, of)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if on, ok := waits[out[i].ID]; ok {
			out[i].WaitsOn = &on
		}
	}
	return out, nil
}

// waitsOn is who each request waits on, nobody's without a rule.
func (s Lists) waitsOn(ctx context.Context, actor approval.Actor, of []*approval.Request) (map[string]waitson.On, error) {
	if s.WaitsOn == nil {
		return map[string]waitson.On{}, nil
	}
	return s.WaitsOn(ctx, actor, of)
}

// one is a request actor may read, ErrNotFound for any other.
func (s Lists) one(ctx context.Context, actor approval.Actor, id string) (*Item, error) {
	l := listOf(PartAll, actor)
	l.Reach = sq.And{l.Reach, sq.Eq{requestID: id}}
	found, err := s.items(ctx, actor, l, listquery.Request{Page: 1, PerPage: 1})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, approval.ErrNotFound
	}
	return &found[0], nil
}

// place is where a request stands among those that wait for actor. For one
// that does not, Next is the first that does.
func (s Lists) place(ctx context.Context, actor approval.Actor, id string) (listquery.Place, error) {
	l := listOf(PartDecide, actor)
	at, err := l.Place(ctx, s.DB, listquery.Request{}, requestID, id)
	if err != nil || at.Position > 0 || at.Total == 0 {
		return at, err
	}
	first, err := s.items(ctx, actor, l, listquery.Request{Page: 1, PerPage: 1})
	if err == nil && len(first) > 0 {
		at.Next = first[0].ID
	}
	return at, err
}
