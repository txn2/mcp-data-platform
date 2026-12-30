package portal

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// SearchRouter is the unified knowledge-search federation behind the portal's
// GET /api/v1/portal/search endpoint. It is a portal-local interface (rather
// than a direct dependency on pkg/knowledge) because that package already
// imports pkg/portal for the asset and knowledge-page stores; importing it back
// would form a cycle. main wires a thin adapter over *knowledge.Router that maps
// to these types, so the REST surface returns the same grouped, scope-enforced
// result set as the MCP search tool.
type SearchRouter interface {
	Search(ctx context.Context, q SearchQuery) (SearchResult, error)
}

// SearchQuery is one unified search. Intent is natural-language text;
// EntityURNs is an exact entity-keyed lookup; at least one is set. Caller is the
// per-user scope boundary. These fields mirror knowledge.Query; the adapter in
// main maps between them.
type SearchQuery struct {
	Intent     string
	EntityURNs []string
	Status     string
	Sources    []string
	Caller     SearchCaller
	Limit      int
	// Attributes is the attribute filters an address carries (#3156):
	// client-project.billing-code:is:ACME-2041.
	Attributes []string
	// ByWords compares words alone and gives each source less time (#3698):
	// what a person sees at once, before the full search adds to it.
	ByWords bool
}

// SearchCaller is the resolved requester identity per-user providers scope on.
type SearchCaller struct {
	UserID  string
	Email   string
	Persona string
	// Roles and Admin are what a project, a site and the others decide who
	// opens them by (#3588).
	Roles []string
	Admin bool
}

// SearchResult is the grouped-by-source response. It mirrors knowledge.Result.
type SearchResult struct {
	Groups         []SearchGroup
	Coverage       []SearchCoverage
	Ranking        string
	UnknownSources []string
	// WithheldNotice explains, in one line, results the caller's persona hid
	// because they belong to connections it is not granted (#1108). Empty when
	// nothing was withheld. The adapter builds it from the router's coverage so
	// the portal and the MCP search tool render identical copy.
	WithheldNotice string
	// Failed is the sources that did not answer and that the caller may use
	// (#3699).
	Failed []string
	// NoMeaning is true when only words were compared because the embedding
	// provider did not answer (#3716).
	NoMeaning bool
}

// SearchGroup is one source's slice of the balanced display set.
type SearchGroup struct {
	Source string      `json:"source"`
	Hits   []SearchHit `json:"hits"`
}

// SearchHit is one matched record. The JSON shape matches the MCP search tool's
// hit so the portal and agent surfaces render identical results.
type SearchHit struct {
	Text   string  `json:"text"`
	Source string  `json:"source"`
	Ref    string  `json:"ref"`
	Score  float64 `json:"score"`
	// Match is how the hit matched the query: name, name_part, text or meaning.
	// Rank is its place among the hits of every group, 1 the best: the order the
	// portal shows them in.
	Match      string   `json:"match,omitempty" enums:"name,name_part,text,meaning" example:"name"`
	Rank       int      `json:"rank,omitempty" example:"1"`
	Status     string   `json:"status,omitempty"`
	EntityURNs []string `json:"entity_urns,omitempty"`
	Dimension  string   `json:"dimension,omitempty"`
	// Matched is how an item matched by its attributes, and PortalURL where
	// it opens.
	Matched   []string `json:"matched,omitempty" example:"Billing code ACME-2041, through Acme website"`
	PortalURL string   `json:"portal_url,omitempty" example:"/portal/sites/acme-web"`
}

// SearchCoverage reports, per source, how many records matched versus how many
// are shown, the anti-tunnel signal that breadth exists beyond the display set,
// plus how many the caller's persona hid (#1108) so "nothing matched" and
// "matches you may not see" render differently.
//
// MatchedCapped says the source had more matches than the search ranked, so
// Matched is a floor rather than a total (#1585). The reader of a portal search
// draws the same wrong conclusion from an unflagged capped count that an agent
// does: that the list on screen is the whole of it.
type SearchCoverage struct {
	Source        string `json:"source"`
	Matched       int    `json:"matched"`
	Shown         int    `json:"shown"`
	MatchedCapped bool   `json:"matched_capped,omitempty"`
	Withheld      int    `json:"withheld,omitempty"`
}

// registerSearchRoutes wires the unified knowledge-search endpoint. It is
// registered only when a SearchRouter is configured (at least one searchable
// source exists); a store-less deployment omits it entirely.
func (h *Handler) registerSearchRoutes() {
	if h.deps.SearchRouter == nil {
		return
	}
	h.mux.HandleFunc("GET /api/v1/portal/search", h.search)
}

// searchResponse is the GET /api/v1/portal/search envelope. It serializes the
// router's grouped-by-source contract directly, so the portal renders the same
// balanced display set and coverage summary the MCP search tool returns.
type searchResponse struct {
	Groups         []SearchGroup    `json:"groups"`
	Coverage       []SearchCoverage `json:"coverage"`
	Count          int              `json:"count"`
	Ranking        string           `json:"ranking"`
	UnknownSources []string         `json:"unknown_sources,omitempty"`
	WithheldNotice string           `json:"withheld_notice,omitempty"`
	// FailedSources did not answer: their results are missing, so an empty
	// answer with any of them does not mean that nothing matches.
	FailedSources []string `json:"failed_sources,omitempty" example:"assets,scripts"`
	// MeaningMissing is true when the embedding provider did not answer, so only
	// words were compared: results close in meaning are missing.
	MeaningMissing bool `json:"meaning_missing,omitempty" example:"false"`
}

// search handles GET /api/v1/portal/search. It is a thin REST adapter over the
// existing knowledge router: it resolves the caller identity (the per-user scope
// boundary), forwards the query, and returns the router's grouped result
// unchanged. No new ranking or allocation logic lives here.
//
// @Summary      Unified knowledge search
// @Description  One query fans across every source the caller can access (projects, sites, applications, collections, epics and work items, catalog, context documents, knowledge pages, memory, insights, feedback, assets, prompts, endpoints, connections), grouped by source and scope-enforced. by=words compares words alone and answers in about a second, whatever the embedding provider does; without it, results close in meaning are found too. failed_sources names the sources that did not answer, whose results are missing. meaning_missing is true when the embedding provider did not answer in time, so results close in meaning are missing; by=words never sets it.
// @Tags         Knowledge
// @Produce      json
// @Param        q            query  string  false  "Natural-language intent"
// @Param        entity_urns  query  string  false  "Entity-keyed lookup (repeatable)"
// @Param        status       query  string  false  "Insight review status filter"
// @Param        sources      query  string  false  "Narrow to specific sources (repeatable)"
// @Param        attr         query  []string  false  "Attribute filters, every one of which must match: <group>.<attribute>:<is|contains|before|after|between|set|not_set|id>:<value>"  collectionFormat(multi)
// @Param        by           query  string  false  "words: compare words alone, without what is close in meaning"  Enums(words)
// @Param        limit        query  int     false  "Display budget across all sources"
// @Success      200  {object}  searchResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/search [get]
func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	intent := strings.TrimSpace(r.URL.Query().Get(paramQuery))
	entityURNs := httpjson.Values(r, "entity_urns")
	attributes := r.URL.Query()["attr"]
	if intent == "" && len(entityURNs) == 0 && len(attributes) == 0 {
		writeError(w, http.StatusBadRequest, "query parameter 'q', 'entity_urns' or 'attr' is required")
		return
	}

	res, err := h.deps.SearchRouter.Search(r.Context(), SearchQuery{
		Intent:     intent,
		EntityURNs: entityURNs,
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		Sources:    httpjson.Values(r, "sources"),
		Caller:     h.callerFor(user),
		Limit:      intParam(r, paramLimit, 0),
		Attributes: attributes,
		ByWords:    r.URL.Query().Get("by") == "words",
	})
	if r.Context().Err() != nil {
		return // whoever asked is gone: they typed on or left the page
	}
	var refused interface{ Refusal() string }
	if errors.As(err, &refused) {
		writeError(w, http.StatusBadRequest, refused.Refusal())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search failed")
		return
	}

	groups := res.Groups
	if groups == nil {
		groups = []SearchGroup{}
	}
	coverage := res.Coverage
	if coverage == nil {
		coverage = []SearchCoverage{}
	}
	shown := 0
	for _, g := range groups {
		shown += len(g.Hits)
	}
	writeJSON(w, http.StatusOK, searchResponse{
		Groups:         groups,
		Coverage:       coverage,
		Count:          shown,
		Ranking:        res.Ranking,
		UnknownSources: res.UnknownSources,
		WithheldNotice: res.WithheldNotice,
		FailedSources:  res.Failed,
		MeaningMissing: res.NoMeaning,
	})
}

// callerFor builds the SearchCaller for a portal user. The persona name is
// resolved the same way GET /me resolves it, so per-user scope and persona-scoped
// content match between the REST search and the MCP search tool.
func (h *Handler) callerFor(user *User) SearchCaller {
	c := SearchCaller{UserID: user.UserID, Email: user.Email, Roles: user.Roles, Admin: h.access.IsAdmin(user)}
	if h.deps.PersonaResolver != nil {
		if info := h.deps.PersonaResolver(user.Roles); info != nil {
			c.Persona = info.Name
		}
	}
	return c
}

// userHasApplyKnowledge reports whether the user effectively holds the
// apply_knowledge capability.
func (h *Handler) userHasApplyKnowledge(user *User) bool {
	return h.access.HasApplyKnowledge(user)
}
