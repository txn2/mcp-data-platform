package knowsearch

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

const (
	searchPath = "/api/v1/portal/search/results"
	kindsPath  = "/api/v1/portal/search/kinds"
	shortest   = 2
	longest    = 200
)

// Mount returns the hook that registers the routes on the portal's mux, whose
// gate admits the people whose persona has Search. lists is where every list
// of the portal is served.
func Mount(s *Service, lists http.Handler) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, _ *access.Checker) {
		mux.HandleFunc("GET "+searchPath, s.serveSearch)
		mux.HandleFunc("GET "+kindsPath, s.serveKinds(lists))
	}
}

func callerOf(w http.ResponseWriter, r *http.Request) (knowledge.Caller, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return knowledge.Caller{}, false
	}
	return knowledge.Caller{UserID: user.UserID, Email: user.Email, Persona: portaldomain.CallerPersona(r.Context())}, true
}

// serveSearch handles GET /api/v1/portal/search/results.
//
// @Summary      Search everything that is known
// @Description  One list of the best results of every kind (#3333), at most 50: those whose name holds every word first, then by how well each fits. kinds has the number of each kind whatever kinds the search is narrowed to, more when there are more than that, hidden for those of connections the caller does not reach, and failed for a kind that did not answer. It looks where the assistants' search looks and by the same rules. words are the pieces of a result's name and text to mark, as they stand there; matched says how it was found when neither shows it, such as an attribute.
// @Tags         Knowledge
// @Produce      json
// @Param        q     query  string    false  "Words, 2 to 200 characters; may be left out with attr"
// @Param        kind  query  []string  false  "page, table, term, tag, insight, memory, asset, file, prompt, automation, call, session, operation, connection, attribute, feedback or work"  collectionFormat(multi)
// @Param        attr  query  []string  false  "Attribute filters, as on /portal/search"  collectionFormat(multi)
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/search/results [get]
func (s *Service) serveSearch(w http.ResponseWriter, r *http.Request) {
	caller, ok := callerOf(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	in := Asked{Text: strings.TrimSpace(q.Get("q")), Kinds: httpjson.Values(r, "kind"), Attributes: q["attr"], Caller: caller}
	if why := in.refused(); why != "" {
		httpjson.WriteError(w, http.StatusBadRequest, why)
		return
	}
	if s.OpensOf != nil {
		in.Opens = s.OpensOf(r)
	}
	out, err := s.Search(r.Context(), in)
	var refused interface{ Refusal() string }
	switch {
	case err == nil:
		httpjson.WriteJSON(w, http.StatusOK, out)
	case errors.As(err, &refused):
		httpjson.WriteError(w, http.StatusBadRequest, refused.Refusal())
	case errors.Is(err, context.Canceled):
	default:
		reqlog.Failed(r, "a search failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The search did not work. Try again.")
	}
}

func (in Asked) refused() string {
	switch n := utf8.RuneCountInString(in.Text); {
	case n == 0 && len(in.Attributes) == 0, n > 0 && n < shortest:
		return "Type at least 2 characters."
	case n > longest:
		return "Type at most 200 characters."
	}
	for _, name := range in.Kinds {
		if !slices.ContainsFunc(kinds, func(k kind) bool { return k.name == name }) {
			return "kind must be one of the kinds that GET /portal/search/kinds answers"
		}
	}
	return ""
}

type kindsView struct {
	Kinds []Held `json:"kinds"`
}

// serveKinds handles GET /api/v1/portal/search/kinds.
//
// @Summary      What can be searched, with numbers
// @Description  Every kind the search looks through and how many of each the caller can open, for the page before anything is typed (#3333). A kind without a count is one that is not part of the caller's portal, or whose number is not known.
// @Tags         Knowledge
// @Produce      json
// @Success      200  {object}  kindsView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/search/kinds [get]
func (s *Service) serveKinds(lists http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		caller, ok := callerOf(w, r)
		if !ok {
			return
		}
		httpjson.WriteJSON(w, http.StatusOK, kindsView{Kinds: held(r, lists, s.Router.Reachable(caller))})
	}
}
