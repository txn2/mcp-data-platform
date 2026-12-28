package shareditems

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Route serves the list.
const Route = "/api/v1/portal/shared-items"

// Lister reads the list; *Store is it.
type Lister interface {
	List(ctx context.Context, in Asked) ([]Item, error)
}

// Items is the answer.
type Items struct {
	Items []Item `json:"items"`
}

type api struct {
	store  Lister
	access *access.Checker
}

// Mount returns the hook that serves the list on the portal's authenticated
// mux.
func Mount(store Lister) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		mux.HandleFunc("GET "+Route, (&api{store: store, access: checker}).list)
	}
}

// list handles GET /api/v1/portal/shared-items.
//
// @Summary      What is shared with me
// @Description  The assets, collections, files and prompts other people shared with the caller, by address or with a persona they hold, the last shared first (#3661). An item shared more than once is listed once, with its latest share and the most any share allows. What is open to everyone or by a link was not shared with the caller and is not listed, nor is an item whose share ended or was revoked, or that was deleted. new says the caller has not opened it. Files and prompts are listed for a person whose persona opens them, and prompts for nobody from outside.
// @Tags         Library
// @Produce      json
// @Param        kind      query  []string  false  "asset, collection, file or prompt; repeat for several, all when left out"  collectionFormat(multi)
// @Param        unopened  query  bool      false  "Only what the caller has not opened"
// @Param        limit     query  int       false  "Items (default 20, at most 200)"
// @Success      200  {object}  Items
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/shared-items [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	q := r.URL.Query()
	asked := q["kind"]
	if slices.ContainsFunc(asked, func(k string) bool { return !slices.Contains(Kinds, k) }) {
		httpjson.WriteError(w, http.StatusBadRequest, "kind is asset, collection, file or prompt")
		return
	}
	unopened, err := strconv.ParseBool(q.Get("unopened"))
	if err != nil && q.Has("unopened") {
		httpjson.WriteError(w, http.StatusBadRequest, "unopened is true or false")
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	may := a.access.Portal(user)
	reach := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(r.Context()), portaldomain.ScopeAll)
	reach.External = may.External
	items, err := a.store.List(r.Context(), Asked{
		Reach: reach, Key: library.UserKey(user.UserID, user.Email), Kinds: kindsFor(may, asked), Unopened: unopened, Limit: library.ClampLimit(limit),
	})
	if err != nil {
		reqlog.Failed(r, "shared items: listing failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "What is shared with you could not be loaded. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Items{Items: items})
}

// kindsFor is the kinds asked for that the person's portal has.
func kindsFor(may persona.PortalAccess, asked []string) []string {
	out := []string{}
	for _, k := range Kinds {
		switch {
		case len(asked) > 0 && !slices.Contains(asked, k):
		case k == kindFile && may.Resources == persona.PortalNone:
		case k == kindPrompt && (may.External || !persona.On(may.Prompts)):
		default:
			out = append(out, k)
		}
	}
	return out
}
