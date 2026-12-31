package webhooklistapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
)

// Answer is the list.
type Answer struct {
	Items []Item `json:"items"`
	listquery.Counts
	// NeedAttention counts the sources somebody has to act on, whatever the
	// list was narrowed to.
	NeedAttention int `json:"need_attention" example:"2"`
}

const (
	whatList   = "the webhook sources"
	whatSource = "the webhook source"
	notFound   = "webhook source not found"
	paramName  = "name"
	fieldState = "state"
)

// list handles GET /api/v1/admin/webhooks/list.
//
// @Summary      List webhook sources with their state
// @Description  Lists every source with what is wrong with it and why, what it accepted and refused in the last 24 hours, when it last received an event, what it holds, the automations it starts, and after how long people are told that it is silent, the ones somebody has to act on first. Orders: state (the default, problems first), name, last_event, accepted, refused, answered, silent_after, bytes. No secret is in the answer.
// @Tags         Webhooks
// @Produce      json
// @Param        q            query  string    false  "Every word has to be in the name, what it reads, its connection, table, kind, state, who made it, an automation or a project"
// @Param        f.state      query  []string  false  "failing, silent, receiving or off"  collectionFormat(multi)
// @Param        f.kind       query  []string  false  "http, imap, postgres or form"  collectionFormat(multi)
// @Param        f.attention  query  string    false  "yes: only sources somebody has to act on"
// @Param        f.refused    query  string    false  "yes: only sources that refused something in the last 24 hours"
// @Param        f.project    query  []string  false  "A project's id, or none"  collectionFormat(multi)
// @Param        sort         query  string    false  "state, name, last_event, accepted, refused, answered, silent_after or bytes; a leading minus turns it round. A search without one puts the best match of the name first"
// @Param        page         query  int       false  "Page, from 1"
// @Param        per_page     query  int       false  "Sources on a page, at most 200"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	of, req, err := question(r)
	if err != nil {
		listanswer.Failed(w, r, whatList, err)
		return
	}
	items, err := h.every(r.Context())
	if err != nil {
		listanswer.Failed(w, r, whatList, err)
		return
	}
	out := Answer{}
	for i := range items {
		if items[i].Problem != nil {
			out.NeedAttention++
		}
	}
	out.Items, out.Counts = of.Of(items, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// question is the list a request asks for.
func question(r *http.Request) (listquery.Memory[Item], listquery.Request, error) {
	projects, err := linkfilter.ProjectsOf(r.Context(), project.KindWebhookSource, "")
	if err != nil {
		return listquery.Memory[Item]{}, listquery.Request{}, fmt.Errorf("reading the projects: %w", err)
	}
	of := fields(projects)
	req, err := listquery.Read(r, of.Fields())
	if err != nil {
		return of, req, fmt.Errorf("reading the list's question: %w", err)
	}
	if req.Query != "" && req.Sort == "" {
		of.Default = bestFirst(req.Query, of.Default)
	}
	projects.Keep(&req)
	return of, req, nil
}

func (h *handler) every(ctx context.Context) ([]Item, error) {
	projects, err := linkfilter.ProjectsOf(ctx, project.KindWebhookSource, "")
	if err != nil {
		return nil, fmt.Errorf("reading the projects: %w", err)
	}
	items, err := h.items(ctx, "")
	for i := range items {
		items[i].projectValues = projects.ValuesOf(items[i].Projects)
	}
	return items, err
}

func fields(projects *linkfilter.Projects) listquery.Memory[Item] {
	byName := func(a, b Item) int { return cmp.Or(namesort.Compare(a.Name, b.Name), cmp.Compare(a.Name, b.Name)) }
	byState := func(a, b Item) int { return cmp.Compare(a.rank(), b.rank()) }
	number := func(of func(Item) int64) func(a, b Item) int {
		return func(a, b Item) int { return cmp.Compare(of(a), of(b)) }
	}
	return listquery.Memory[Item]{
		Text:   Item.text,
		Owners: func(i Item) []listquery.Owner { return []listquery.Owner{{Address: i.CreatedBy}} },
		Name:   func(i Item) []string { return []string{i.Name} },
		Filters: map[string]func(Item) []string{
			fieldState:               func(i Item) []string { return []string{i.State} },
			"kind":                   func(i Item) []string { return []string{i.Kind} },
			"attention":              func(i Item) []string { return yes(i.Problem != nil) },
			"refused":                func(i Item) []string { return yes(i.Refused > 0) },
			linkfilter.ProjectFilter: func(i Item) []string { return i.projectValues },
		},
		Sorts: map[string]func(a, b Item) int{
			fieldState: byState, "name": byName,
			"last_event":   func(a, b Item) int { return timeOf(a.LastEventAt).Compare(timeOf(b.LastEventAt)) },
			"accepted":     number(func(i Item) int64 { return i.Accepted }),
			"refused":      number(func(i Item) int64 { return i.Refused }),
			"answered":     number(func(i Item) int64 { return deref(i.AnsweredMS) }),
			"silent_after": number(func(i Item) int64 { return int64(i.SilentAfterMinutes) }),
			"bytes":        number(func(i Item) int64 { return i.Bytes }),
		},
		Default: func(a, b Item) int { return cmp.Or(byState(a, b), byName(a, b)) },
		Labels: map[string]func(string) string{
			linkfilter.ProjectFilter: projects.Label,
			fieldState:               func(v string) string { return stateWords[v] },
			"kind":                   func(v string) string { return kindWords[v] },
		},
	}
}

func yes(is bool) []string {
	if is {
		return []string{"yes"}
	}
	return nil
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func deref(n *int64) int64 {
	if n == nil {
		return -1
	}
	return *n
}

// foundElsewhere ranks a source that a search finds, but not by its name.
const foundElsewhere = 3

// bestFirst puts the sources a search names before the ones it is found
// elsewhere in: the whole name, its start, a part of it, then the rest.
func bestFirst(query string, then func(a, b Item) int) func(a, b Item) int {
	q := strings.ToLower(strings.TrimSpace(query))
	rank := func(i Item) int {
		switch {
		case i.Name == q:
			return 0
		case strings.HasPrefix(i.Name, q):
			return 1
		case strings.Contains(i.Name, q):
			return 2
		}
		return foundElsewhere
	}
	return func(a, b Item) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), then(a, b)) }
}

// Page is a source on its own page.
type Page struct {
	Item
	Place listquery.Place `json:"place"`
	// Waiting are the rows of a database's outbox that are not events yet,
	// null for any other source, and WaitingError why they could not be
	// counted.
	Waiting      *whadmin.OutboxWaiting `json:"waiting"`
	WaitingError string                 `json:"waiting_error,omitempty"`
	// RemindedAt is when the person with the mailbox's password was last
	// reminded, null when never.
	RemindedAt *time.Time `json:"reminded_at"`
}

// waitingTimeout bounds asking an application's database: the page shows the
// rest without it.
const waitingTimeout = 10 * time.Second

// page handles GET /api/v1/admin/webhooks/sources/{name}/page.
//
// @Summary      Get a webhook source for its page
// @Description  Returns one source as the list shows it, with the rows that wait in a database's outbox, the age of the oldest, and when the person with a mailbox's password was last reminded. With the list's own q, f.* and sort, place says where the source stands in that list and which come before and after it, by name.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path   string  true   "Source name"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/sources/{name}/page [get]
func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	of, req, err := question(r)
	if err != nil {
		listanswer.Failed(w, r, whatSource, err)
		return
	}
	name := r.PathValue(paramName)
	out := Page{}
	var items []Item
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) { items, err = h.every(ctx); return err })
	g.Go(func() error { return h.beside(ctx, name, &out) })
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, whatSource, err)
		return
	}
	at := slices.IndexFunc(items, func(i Item) bool { return i.Name == name })
	if at < 0 {
		httpjson.WriteError(w, http.StatusNotFound, notFound)
		return
	}
	out.Item = items[at]
	out.Place = of.Place(items, req, func(i Item) string { return i.Name }, name)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// beside reads what only the page shows of the source named; nothing for one
// there is not.
func (h *handler) beside(ctx context.Context, name string, out *Page) error {
	sources, err := h.cfg.Service.List(ctx)
	if err != nil {
		return fmt.Errorf("reading the source: %w", err)
	}
	for _, src := range sources {
		if src.Name != name {
			continue
		}
		if src.Auth.SecretSetter != "" {
			at, err := h.cfg.Service.LastReminded(ctx, name)
			if err != nil {
				return fmt.Errorf("reading the last reminder: %w", err)
			}
			if !at.IsZero() {
				out.RemindedAt = &at
			}
		}
		h.waiting(ctx, src.WithDefaults(), out)
	}
	return nil
}
