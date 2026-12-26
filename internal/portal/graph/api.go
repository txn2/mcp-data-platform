package graph

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	base     = "/api/v1/portal/knowledge-pages/graph"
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
		mux.HandleFunc("GET "+base+"/everything", a.everything)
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

// everything handles GET /api/v1/portal/knowledge-pages/graph/everything.
//
// @Summary      The network of linked items
// @Description  The knowledge pages the caller reads, and all pages, tables, terms, files, assets, collections, automations and prompts that are linked with something (#3335, #3618). A link goes from what refers, reads or makes to what it refers to, reads or makes, and how says which: text, hand, insight, reads, made_from, makes, uses, contains. An item the caller cannot open is not in the answer: hidden counts those next to an item. At most 1,500 items, the ones nearest to a page first; cut says that there are more. With ref, that item and its links come first, also when nothing is linked with it.
// @Tags         Knowledge
// @Produce      json
// @Param        ref  query  string  false  "An item that has to be in the answer, such as mcp:knowledge_page:kp_1"
// @Success      200  {object}  Network
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/graph/everything [get]
func (a *api) everything(w http.ResponseWriter, r *http.Request) {
	who, ok := a.caller(w, r)
	if !ok {
		return
	}
	ref := r.URL.Query().Get("ref")
	if ref != "" {
		parsed, err := knowledgepage.ParseEntityRef(ref)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "ref must be a reference such as mcp:knowledge_page:kp_1")
			return
		}
		ref = parsed.URN()
	}
	out, err := a.Store.Network(r, who, ref)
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
