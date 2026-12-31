// Package connlistapi answers the administrators' list of connections (#3461)
// and the state on a connection's own page (#3462): where each goes, whether it
// works, and why not.
package connlistapi

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/connceiling"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connkeys"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// Config is what the routes read.
type Config struct {
	// All is every connection of the deployment with the configuration it runs
	// on and what it waits for. Secrets are in it: an answer is made of the
	// fields of Item alone, never of a configuration.
	All func(ctx context.Context) ([]connserved.Connection, error)
	// SignsIn is whether a person signs in to a connection, and the longest
	// time an administrator gave its sign-in, zero for none.
	SignsIn func(c connserved.Connection) (longest time.Duration, yes bool)
	// DB is nil on a deployment without a database, whose list has no states,
	// sign-ins and projects.
	DB *sql.DB
	// Databases is how each application database stands, by its connection's
	// name; nil is a deployment that checks none.
	Databases func(ctx context.Context) (map[string]connhealth.Database, error)
	// Changes is whether connections can be changed here at all.
	Changes bool
	// Author names the administrator who asks.
	Author func(*http.Request) string
}

// Answer is the list.
type Answer struct {
	Items []Item `json:"items"`
	listquery.Counts
	// NeedAttention counts the connections somebody has to act on, whatever
	// the list was narrowed to.
	NeedAttention int `json:"need_attention" example:"5"`
	// SignInsKnown is false when the state of the sign-ins could not be read:
	// a list without problems then does not say that there are none.
	SignInsKnown bool `json:"sign_ins_known"`
	// HasDatabase is false on a deployment without one, which has no states,
	// sign-ins, projects and attributes.
	HasDatabase bool `json:"has_database"`
}

type handler struct{ cfg Config }

// Register adds the routes to mux, each behind the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, cfg Config) {
	h := &handler{cfg: cfg}
	mux.Handle("GET /api/v1/admin/connection-instances/list", auth(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/v1/admin/connection-instances/{kind}/{name}/state", auth(http.HandlerFunc(h.state)))
	mux.Handle("GET /api/v1/admin/connection-instances/{kind}/{name}/uses", auth(http.HandlerFunc(h.uses)))
}

// what names what could not be loaded, in the answer to a failed request.
const what = "the connections"

// list handles GET /api/v1/admin/connection-instances/list.
//
// @Summary      List connections with their state
// @Description  Lists every connection, the ones set in the configuration file among them, with its address, its projects, and everything to say of its state, the worst first. A connection works when a call or a test was answered in the last 24 hours, and a refused key is told apart from no answer. Orders: state (the default, problems first), kind, name, tools, changed. No secret is in the answer, and no part of an address that signs a request in.
// @Tags         Connections
// @Produce      json
// @Param        q            query  string    false  "Every word has to be in the name, description, address, kind, state, reason or project"
// @Param        f.kind       query  []string  false  "trino, s3, mcp, api, graphql or appdb"  collectionFormat(multi)
// @Param        f.state      query  []string  false  "A state that any of its problems has"  collectionFormat(multi)
// @Param        f.attention  query  string    false  "yes: only connections somebody has to act on"
// @Param        f.project    query  []string  false  "A project's id, or none"  collectionFormat(multi)
// @Param        f.set_in     query  []string  false  "file, portal or system"  collectionFormat(multi)
// @Param        f.added_by   query  []string  false  "Who added it"  collectionFormat(multi)
// @Param        attr         query  []string  false  "An attribute, as group.key=value"  collectionFormat(multi)
// @Param        sort         query  string    false  "state, kind, name, tools or changed; a leading minus turns it round. A search without one puts the best match of the name first"
// @Param        page         query  int       false  "Page, from 1"
// @Param        per_page     query  int       false  "Connections on a page, at most 200"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/list [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	l, err := h.narrowed(r)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	l.answer.Items, l.answer.Counts = l.of.Of(l.items, l.req)
	httpjson.WriteJSON(w, http.StatusOK, l.answer)
}

// narrowed is what a request's list is made of.
type narrowed struct {
	answer Answer
	of     listquery.Memory[Item]
	req    listquery.Request
	// every is each connection, items the ones the attributes leave.
	every, items []Item
}

func (h *handler) narrowed(r *http.Request) (narrowed, error) {
	out := narrowed{answer: Answer{HasDatabase: h.cfg.DB != nil}}
	var projects *linkfilter.Projects
	var held []string
	var narrows bool
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		if projects, err = linkfilter.ProjectsOf(ctx, project.KindConnection, ""); err != nil {
			return fmt.Errorf("reading the projects: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if held, narrows, err = linkfilter.AttributedIDs(ctx, r, project.KindConnection); err != nil {
			return fmt.Errorf("reading the attributes: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) { out.every, err = h.items(ctx, &out.answer); return err })
	err := g.Wait()
	if err != nil {
		return out, fmt.Errorf("reading the connections: %w", err)
	}
	out.of = fields(projects)
	if out.req, err = listquery.Read(r, out.of.Fields()); err != nil {
		return out, fmt.Errorf("reading the list's question: %w", err)
	}
	if out.req.Query != "" && out.req.Sort == "" {
		out.of.Default = bestFirst(out.req.Query, out.of.Default)
	}
	projects.Keep(&out.req)
	for i := range out.every {
		out.every[i].filters = projects.ValuesOf(out.every[i].Projects)
	}
	out.items = slices.DeleteFunc(slices.Clone(out.every), func(i Item) bool {
		return narrows && !slices.Contains(held, i.ID) && !slices.Contains(held, i.Name)
	})
	return out, nil
}

// bestFirst puts the connections a search names before the ones it is found
// elsewhere in: the whole name, its start, a part of it, then the rest.
func bestFirst(query string, then func(a, b Item) int) func(a, b Item) int {
	q := strings.ToLower(strings.TrimSpace(query))
	const (
		wholeName = iota
		startOfName
		partOfName
		elsewhere
	)
	rank := func(i Item) int {
		name := strings.ToLower(i.Name)
		switch {
		case name == q:
			return wholeName
		case strings.HasPrefix(name, q):
			return startOfName
		case strings.Contains(name, q):
			return partOfName
		}
		return elsewhere
	}
	return func(a, b Item) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), then(a, b)) }
}

// items is every connection, and the facts of the list as a whole.
func (h *handler) items(ctx context.Context, out *Answer) ([]Item, error) {
	all, err := h.cfg.All(ctx)
	if err != nil {
		return nil, err
	}
	in, err := h.read(ctx, all)
	if err != nil {
		return nil, err
	}
	out.SignInsKnown = in.signInsKnown
	items := make([]Item, 0, len(all))
	for _, c := range all {
		item := h.item(c, in)
		if item.NeedsAttention {
			out.NeedAttention++
		}
		items = append(items, item)
	}
	return items, nil
}

// One is a connection on its own page.
type One struct {
	Item
	Place listquery.Place `json:"place"`
	// Unused are the settings its kind does not read.
	Unused []string `json:"unused" example:"old_timeout"`
	// OverLimit are the settings that are higher than a save takes now. They
	// work, and can be saved again as they are.
	OverLimit []connceiling.Setting `json:"over_limit"`
}

// state handles GET /api/v1/admin/connection-instances/{kind}/{name}/state.
//
// @Summary      Get a connection's state
// @Description  Returns one connection as the list shows it: its address, whether it works and why not, its last test, its sign-in, its projects, the settings nothing reads (unused) and those that are higher than a save takes now (over_limit). With the list's own q, f.*, attr and sort, place says where the connection stands in that list and which come before and after it, by their id.
// @Tags         Connections
// @Produce      json
// @Param        kind  path   string  true   "Kind (trino, s3, mcp, api, graphql, appdb)"
// @Param        name  path   string  true   "Name"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  One
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name}/state [get]
func (h *handler) state(w http.ResponseWriter, r *http.Request) {
	l, err := h.narrowed(r)
	if err != nil {
		listanswer.Failed(w, r, "the connection", err)
		return
	}
	id := connhealth.ID{Kind: r.PathValue(fieldKind), Name: r.PathValue("name")}.String()
	at := slices.IndexFunc(l.every, func(i Item) bool { return i.ID == id })
	if at < 0 {
		httpjson.WriteError(w, http.StatusNotFound, "connection not found")
		return
	}
	l.req.Page, l.req.PerPage = 1, len(l.every)
	listed, _ := l.of.Of(l.items, l.req)
	ids := make([]string, len(listed))
	for i, item := range listed {
		ids[i] = item.ID
	}
	item := l.every[at]
	httpjson.WriteJSON(w, http.StatusOK, One{
		Item: item, Place: listquery.PlaceOf(ids, id),
		Unused: connkeys.Unknown(item.Kind, item.config), OverLimit: connceiling.Over(item.Kind, item.config),
	})
}

// named is the connection the path names, and answers for one there is not.
func (h *handler) named(w http.ResponseWriter, r *http.Request) (connserved.Connection, bool) {
	all, err := h.cfg.All(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the connection", err)
		return connserved.Connection{}, false
	}
	at := slices.IndexFunc(all, func(c connserved.Connection) bool {
		return c.Kind == r.PathValue(fieldKind) && c.Name == r.PathValue("name")
	})
	if at < 0 {
		httpjson.WriteError(w, http.StatusNotFound, "connection not found")
		return connserved.Connection{}, false
	}
	return all[at], true
}

const (
	fieldKind  = "kind"
	fieldState = "state"
)

// fields are the list's search, filters and orders.
func fields(projects *linkfilter.Projects) listquery.Memory[Item] {
	byName := func(a, b Item) int {
		return cmp.Or(namesort.Compare(a.Name, b.Name), namesort.Compare(a.Kind, b.Kind))
	}
	byState := func(a, b Item) int { return cmp.Compare(connhealth.Rank(a.State), connhealth.Rank(b.State)) }
	return listquery.Memory[Item]{
		Text: Item.text,
		Name: func(i Item) []string { return []string{i.Name, i.Connection} },
		Filters: map[string]func(Item) []string{
			fieldKind:                func(i Item) []string { return []string{i.Kind} },
			fieldState:               Item.states,
			"attention":              Item.attention,
			linkfilter.ProjectFilter: func(i Item) []string { return i.filters },
			"set_in":                 func(i Item) []string { return []string{i.SetIn} },
			"added_by": func(i Item) []string {
				return slices.DeleteFunc([]string{i.AddedBy}, func(s string) bool { return s == "" })
			},
		},
		Sorts: map[string]func(a, b Item) int{
			fieldState: byState, "name": byName,
			fieldKind: func(a, b Item) int { return strings.Compare(kindWords[a.Kind], kindWords[b.Kind]) },
			"tools":   func(a, b Item) int { return cmp.Compare(a.Tools, b.Tools) },
			"changed": func(a, b Item) int { return timeOf(a.UpdatedAt).Compare(timeOf(b.UpdatedAt)) },
		},
		Default: func(a, b Item) int { return cmp.Or(byState(a, b), byName(a, b)) },
		Labels: map[string]func(string) string{
			linkfilter.ProjectFilter: projects.Label,
			fieldKind:                func(v string) string { return kindWords[v] },
			fieldState:               func(v string) string { return stateWords[v] },
		},
	}
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
