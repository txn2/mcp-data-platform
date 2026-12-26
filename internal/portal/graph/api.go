package graph

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	base     = "/api/v1/portal/knowledge-pages/graph"
	maxSteps = 3
	maxQuery = 200
)

// Config is what the routes are mounted with.
type Config struct {
	Store *Store
	// Lists holds the lists a name is looked for in.
	Lists http.Handler
}

type api struct {
	Config
	access *access.Checker
}

// Mount returns the hook that registers the routes on the portal's mux. They
// are below the Knowledge pages' address, so the portal's gate asks for the
// same access.
func Mount(c Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{Config: c, access: checker}
		if c.Store.Named == nil {
			c.Store.Named = NamedBy(mux)
		}
		mux.HandleFunc("GET "+base+"/around", a.around)
		mux.HandleFunc("GET "+base+"/everything", a.everything)
		mux.HandleFunc("GET "+base+"/way", a.way)
		mux.HandleFunc("GET "+base+"/reach", a.reach)
		mux.HandleFunc("GET "+base+"/find", a.find)
	}
}

func (a *api) caller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return Caller{}, false
	}
	return Caller{UserID: user.UserID, Email: user.Email, Admin: a.access.IsAdmin(user)}, true
}

// refOf reads one item from the query, in the form links are kept in.
func refOf(w http.ResponseWriter, r *http.Request, param string) (string, bool) {
	ref, err := knowledgepage.ParseEntityRef(r.URL.Query().Get(param))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, param+" must be a reference such as mcp:knowledge_page:kp_1")
		return "", false
	}
	return ref.URN(), true
}

func answer(w http.ResponseWriter, r *http.Request, what any, err error) {
	switch {
	case err == nil:
		httpjson.WriteJSON(w, http.StatusOK, what)
	case errors.Is(err, errNotThere):
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, context.Canceled):
	default:
		reqlog.Failed(r, "the knowledge graph could not be read", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the graph could not be read")
	}
}

// around handles GET /api/v1/portal/knowledge-pages/graph/around.
//
// @Summary      What is connected with one item
// @Description  The items up to three steps away from one, both ways, with every link between them (#3335). A link goes from what refers, reads or makes to what it refers to, reads or makes, and how says which: text, hand, insight, reads, made_from, makes, uses. An item the caller cannot open is not there: hidden counts those next to an item whose links were followed. At most 1,500 items; cut says that there are more.
// @Tags         Knowledge
// @Produce      json
// @Param        ref    query  string  true   "The item in the middle, such as mcp:knowledge_page:kp_1"
// @Param        steps  query  int     false  "1, 2 or 3 (default 1)"
// @Success      200  {object}  Drawing
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/around [get]
func (a *api) around(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	ref, ok := refOf(w, r, "ref")
	if !ok {
		return
	}
	steps, err := strconv.Atoi(r.URL.Query().Get("steps"))
	if err != nil {
		steps = 1
	}
	out, err := a.Store.Around(r, who, ref, min(max(1, steps), maxSteps))
	answer(w, r, out, err)
}

// everything handles GET /api/v1/portal/knowledge-pages/graph/everything.
//
// @Summary      Everything knowledge is connected with
// @Description  The knowledge pages the caller reads and what they are linked with, two steps from a page, or with a tag the pages that have it and one step (#3335). alone counts the pages linked with nothing, deleted the items that are gone while something refers to them. Items and links are those of the route around one item, at most 1,500 items.
// @Tags         Knowledge
// @Produce      json
// @Param        tag  query  string  false  "Only what belongs to the pages with this tag"
// @Success      200  {object}  Whole
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/everything [get]
func (a *api) everything(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	out, err := a.Store.Everything(r, who, r.URL.Query().Get("tag"))
	answer(w, r, out, err)
}

// way handles GET /api/v1/portal/knowledge-pages/graph/way.
//
// @Summary      How two items are connected
// @Description  A shortest way from one item to another through items the caller can open, looked for among everything and not only what is drawn (#3335). nodes are in order; the link at a place joins its item with the next one, in the direction it has. found is false when there is none; cut then says that the search ended after 10 steps or 1,500 items.
// @Tags         Knowledge
// @Produce      json
// @Param        from  query  string  true  "The first item"
// @Param        to    query  string  true  "The other item"
// @Success      200  {object}  Way
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/way [get]
func (a *api) way(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	from, ok := refOf(w, r, "from")
	if !ok {
		return
	}
	to, ok := refOf(w, r, "to")
	if !ok {
		return
	}
	if from == to {
		httpjson.WriteError(w, http.StatusBadRequest, "Choose two different items.")
		return
	}
	out, err := a.Store.Between(r, who, from, to)
	answer(w, r, out, err)
}

// reach handles GET /api/v1/portal/knowledge-pages/graph/reach.
//
// @Summary      How much depends on one item
// @Description  How many items the caller can open lead to one, and how many it leads to, through any number of steps up to 10 (#3335). more is true when the counting stopped at 1,500 items or at the last step.
// @Tags         Knowledge
// @Produce      json
// @Param        ref  query  string  true  "The item"
// @Success      200  {object}  Reach
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/reach [get]
func (a *api) reach(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	ref, ok := refOf(w, r, "ref")
	if !ok {
		return
	}
	out := Reach{}
	var before, after bool
	var g errgroup.Group
	g.Go(func() (err error) { out.Before, before, err = a.Store.follow(r, who, ref, inward); return err })
	g.Go(func() (err error) { out.After, after, err = a.Store.follow(r, who, ref, outward); return err })
	err := g.Wait()
	out.More = before || after
	answer(w, r, out, err)
}

type found struct {
	Items []Match `json:"items"`
}

// find handles GET /api/v1/portal/knowledge-pages/graph/find.
//
// @Summary      Find an item by its name
// @Description  Knowledge pages, terms, tags, domains, data products, tables, files, assets, collections, automations and prompts the caller can open whose name or text holds the words, at most 8 of each kind and the best first within a kind (#3335, #3337). For choosing an item of the graph, and for a reference of a page.
// @Tags         Knowledge
// @Produce      json
// @Param        q     query  string    true   "Words, at most 200 characters"
// @Param        kind  query  []string  false  "Only these kinds, as in the graph"  collectionFormat(multi)
// @Success      200  {object}  found
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/find [get]
func (a *api) find(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.caller(w, r); !ok {
		return
	}
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if text == "" || utf8.RuneCountInString(text) > maxQuery {
		httpjson.WriteError(w, http.StatusBadRequest, "Type 1 to 200 characters.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, found{Items: find(r, a.Lists, text, r.URL.Query()["kind"])})
}
