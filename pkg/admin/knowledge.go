package admin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/admin/insightobs"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const pathParamID = "id"

// KnowledgeHandler provides admin REST endpoints for knowledge management.
type KnowledgeHandler struct {
	insightStore   knowledge.InsightStore
	changesetStore knowledge.ChangesetStore
	catalog        catalog.Store
	pageReverter   knowledge.PageReverter
	instructions   knowledge.InstructionsStore
	transactions   knowledge.Transactions
	observer       *insightobs.Observer
}

// NewKnowledgeHandler creates a new knowledge admin handler. store is the
// platform catalog a catalog changeset is rolled back in; nil refuses that
// rollback. pageReverter may be
// nil when knowledge pages are unavailable and instructions may be nil when the
// config store cannot hold a write; rolling back a promotion of either kind then
// returns a clear "not configured" error rather than mis-reverting. queryProvider
// may be nil or noop; the read path then serves the insight alone, exactly as it
// did before it could observe anything.
func NewKnowledgeHandler(
	insightStore knowledge.InsightStore,
	changesetStore knowledge.ChangesetStore,
	store catalog.Store,
	pageReverter knowledge.PageReverter,
	instructions knowledge.InstructionsStore,
	queryProvider query.Provider,
) *KnowledgeHandler {
	return &KnowledgeHandler{
		insightStore:   insightStore,
		changesetStore: changesetStore,
		catalog:        store,
		pageReverter:   pageReverter,
		instructions:   instructions,
		observer:       insightobs.New(queryProvider),
	}
}

// WithTransactions sets what a changeset of several places is rolled back in
// (#3573) and returns the handler. Without it that rollback is refused.
func (h *KnowledgeHandler) WithTransactions(run knowledge.Transactions) *KnowledgeHandler {
	h.transactions = run
	return h
}

// insightView is an insight as the review path sees it: the stored record and,
// beside it, the warehouse state the platform observed for the entities the
// claim is about (#1219). ObservedEntities is omitted whenever nothing resolved,
// so a deployment with no query provider serves the payload it always did.
type insightView struct {
	knowledge.Insight
	ObservedEntities []insightobs.Observation `json:"observed_entities,omitempty"`
}

// insightViews pairs each insight with its observations, resolved in one pass
// so a page of the review queue costs one round of provider lookups.
func (h *KnowledgeHandler) insightViews(ctx context.Context, insights []knowledge.Insight) []insightView {
	observed := h.observer.Annotate(ctx, insights)
	views := make([]insightView, len(insights))
	for i := range insights {
		views[i] = insightView{Insight: insights[i], ObservedEntities: observed[i]}
	}
	return views
}

// insightListResponse wraps a paginated list of insights.
type insightListResponse struct {
	Data    []insightView `json:"data"`
	Total   int           `json:"total" example:"50"`
	Page    int           `json:"page" example:"1"`
	PerPage int           `json:"per_page" example:"20"`
}

// ListInsights handles GET /api/v1/admin/knowledge/insights.
//
// @Summary      List insights
// @Description  Returns paginated insights with optional filtering.
// @Tags         Knowledge
// @Produce      json
// @Param        status       query  string  false  "Filter by status"
// @Param        category     query  string  false  "Filter by category"
// @Param        entity_urn   query  string  false  "Filter by entity URN"
// @Param        captured_by  query  string  false  "Filter by capturer"
// @Param        confidence   query  string  false  "Filter by confidence level"
// @Param        since        query  string  false  "Insights after this time (RFC 3339)"
// @Param        until        query  string  false  "Insights before this time (RFC 3339)"
// @Param        page         query  integer false  "Page number, 1-based (default: 1)"
// @Param        per_page     query  integer false  "Results per page (default: 20)"
// @Param        order        query  string  false  "Sort by created_at: 'oldest' for oldest-first, default newest-first"
// @Success      200  {object}  insightListResponse
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights [get]
func (h *KnowledgeHandler) ListInsights(w http.ResponseWriter, r *http.Request) {
	filter := parseInsightFilter(r)
	insights, total, err := h.insightStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, insightListResponse{
		Data:    h.insightViews(r.Context(), insights),
		Total:   total,
		Page:    filter.Offset/filter.EffectiveLimit() + 1,
		PerPage: filter.EffectiveLimit(),
	})
}

// GetInsight handles GET /api/v1/admin/knowledge/insights/{id}.
//
// @Summary      Get insight
// @Description  Returns a single insight by ID.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight ID"
// @Success      200  {object}  insightView
// @Failure      404  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights/{id} [get]
func (h *KnowledgeHandler) GetInsight(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(pathParamID)
	insight, err := h.insightStore.Get(r.Context(), id)
	if err != nil || insight == nil {
		writeError(w, http.StatusNotFound, "insight not found")
		return
	}
	writeJSON(w, http.StatusOK, h.insightViews(r.Context(), []knowledge.Insight{*insight})[0])
}

// statusUpdateRequest represents the body of PUT /insights/:id/status.
type statusUpdateRequest struct {
	Status       string `json:"status" example:"approved"`
	ReviewNotes  string `json:"review_notes" example:"Verified with data engineering team"`
	SupersededBy string `json:"superseded_by,omitempty" example:"mcp:knowledge_page:orders-export"` // for superseded (#3022)
	Version      string `json:"version,omitempty" example:"9f2c1a7be0d4c853"`                       // the version that was read
}

// UpdateInsightStatus handles PUT /api/v1/admin/knowledge/insights/{id}/status.
//
// @Summary      Update insight status
// @Description  Approve, reject or supersede an insight. Status is 'approved', 'rejected' or 'superseded'. Superseding retires a pending or applied insight, with an optional superseded_by (an mcp:insight or mcp:knowledge_page reference) and review notes; an applied insight's changeset stays applied (#3022). version is the insight's version that was read, as the insight's answer gives it: when it has another one by now, answers 409 with who changed it and when, and changes nothing. Without it nothing is compared.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id    path  string               true  "Insight ID"
// @Param        body  body  statusUpdateRequest   true  "Status update"
// @Success      200  {object}  statusResponse
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights/{id}/status [put]
func (h *KnowledgeHandler) UpdateInsightStatus(w http.ResponseWriter, r *http.Request) {
	var req statusUpdateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.Status != knowledge.StatusApproved && req.Status != knowledge.StatusRejected && req.Status != knowledge.StatusSuperseded {
		writeError(w, http.StatusBadRequest, "status must be 'approved', 'rejected' or 'superseded'")
		return
	}

	ctx := r.Context()
	if req.Version != "" {
		ctx = basedon.With(ctx, req.Version)
	}
	if err := h.review(ctx, r.PathValue(pathParamID), req); err != nil {
		if basedon.Write(w, err) {
			return
		}
		code, msg := knowledge.ReviewFailure(err)
		writeError(w, code, msg)
		return
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusUpdated})
}

// review makes one decision on an insight as it stands.
func (h *KnowledgeHandler) review(ctx context.Context, id string, req statusUpdateRequest) error {
	insight, err := h.insightStore.Get(ctx, id)
	if err != nil || insight.Withdrawn {
		return knowledge.ErrInsightNotFound
	}
	if err := knowledge.AsRead(ctx, insight); err != nil {
		return err
	}
	if err := knowledge.ValidateStatusTransition(insight.Status, req.Status); err != nil {
		return err
	}
	reviewedBy := ""
	if user := GetUser(ctx); user != nil {
		reviewedBy = cmp.Or(user.Email, user.UserID)
	}
	return knowledge.Review(ctx, h.insightStore, h.pageReverter, id, knowledge.Decision{
		Status: req.Status, By: reviewedBy, Notes: req.ReviewNotes, SupersededBy: req.SupersededBy,
	})
}

// insightUpdateRequest represents the body of PUT /insights/:id.
type insightUpdateRequest struct {
	InsightText string `json:"insight_text,omitempty" example:"The amount column represents gross margin before returns."`
	Category    string `json:"category,omitempty" example:"correction"`
	Confidence  string `json:"confidence,omitempty" example:"high"`
}

// UpdateInsight handles PUT /api/v1/admin/knowledge/insights/{id}.
//
// @Summary      Update insight
// @Description  Update insight text, category, or confidence. Cannot edit an applied insight.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id    path  string                true  "Insight ID"
// @Param        body  body  insightUpdateRequest  true  "Fields to update"
// @Success      200  {object}  statusResponse
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights/{id} [put]
func (h *KnowledgeHandler) UpdateInsight(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(pathParamID)

	var req insightUpdateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Check if insight is already applied
	insight, err := h.insightStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "insight not found")
		return
	}
	if insight.Status == knowledge.StatusApplied {
		writeError(w, http.StatusConflict, "cannot edit an applied insight")
		return
	}

	updates := knowledge.InsightUpdate{
		InsightText: req.InsightText,
		Category:    req.Category,
		Confidence:  req.Confidence,
	}
	if err := h.insightStore.Update(r.Context(), id, updates); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusUpdated})
}

// GetStats handles GET /api/v1/admin/knowledge/insights/stats.
//
// @Summary      Get insight stats
// @Description  Returns aggregated insight statistics by entity, category, confidence, and status.
// @Tags         Knowledge
// @Produce      json
// @Param        status       query  string  false  "Filter by status"
// @Param        category     query  string  false  "Filter by category"
// @Param        entity_urn   query  string  false  "Filter by entity URN"
// @Param        captured_by  query  string  false  "Filter by capturer"
// @Param        confidence   query  string  false  "Filter by confidence level"
// @Param        since        query  string  false  "Insights after this time (RFC 3339)"
// @Param        until        query  string  false  "Insights before this time (RFC 3339)"
// @Success      200  {object}  knowledge.InsightStats
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights/stats [get]
func (h *KnowledgeHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	filter := parseInsightFilter(r)
	stats, err := h.insightStore.Stats(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// changesetListResponse wraps a paginated list of changesets.
type changesetListResponse struct {
	Data    []knowledge.Changeset `json:"data"`
	Total   int                   `json:"total" example:"8"`
	Page    int                   `json:"page" example:"1"`
	PerPage int                   `json:"per_page" example:"20"`
}

// ListChangesets handles GET /api/v1/admin/knowledge/changesets.
//
// @Summary      List changesets
// @Description  Returns paginated changesets with optional filtering.
// @Tags         Knowledge
// @Produce      json
// @Param        entity_urn   query  string  false  "Filter by entity URN"
// @Param        applied_by   query  string  false  "Filter by applier"
// @Param        rolled_back  query  boolean false  "Filter by rollback state"
// @Param        since        query  string  false  "Changesets after this time (RFC 3339)"
// @Param        until        query  string  false  "Changesets before this time (RFC 3339)"
// @Param        page         query  integer false  "Page number, 1-based (default: 1)"
// @Param        per_page     query  integer false  "Results per page (default: 20)"
// @Success      200  {object}  changesetListResponse
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/changesets [get]
func (h *KnowledgeHandler) ListChangesets(w http.ResponseWriter, r *http.Request) {
	h.ListChangesetsAmong(w, r, nil)
}

// ListChangesetsAmong answers the same list, of the changesets with one of the
// ids alone. Nil lists every one.
func (h *KnowledgeHandler) ListChangesetsAmong(w http.ResponseWriter, r *http.Request, ids []string) {
	filter := parseChangesetFilter(r)
	filter.IDs = ids
	changesets, total, err := h.changesetStore.ListChangesets(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if changesets == nil {
		changesets = []knowledge.Changeset{}
	}

	writeJSON(w, http.StatusOK, changesetListResponse{
		Data:    changesets,
		Total:   total,
		Page:    filter.Offset/filter.EffectiveLimit() + 1,
		PerPage: filter.EffectiveLimit(),
	})
}

// GetChangeset handles GET /api/v1/admin/knowledge/changesets/{id}.
//
// @Summary      Get changeset
// @Description  Returns a single changeset by ID.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Changeset ID"
// @Success      200  {object}  knowledge.Changeset
// @Failure      404  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/changesets/{id} [get]
func (h *KnowledgeHandler) GetChangeset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(pathParamID)
	cs, err := h.changesetStore.GetChangeset(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "changeset not found")
		return
	}
	writeJSON(w, http.StatusOK, cs)
}

// RollbackChangeset handles POST /api/v1/admin/knowledge/changesets/{id}/rollback.
//
// @Summary      Rollback changeset
// @Description  Reverts the catalog aspects a changeset wrote back to their pre-change
// @Description  state, transitions the source insights to rolled_back, and marks the
// @Description  changeset rolled back. Refused (409) when already rolled back or when a
// @Description  newer changeset has since touched the same aspect, and (422) when the
// @Description  changeset contains change types whose prior state was not captured.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Changeset ID"
// @Success      200  {object}  knowledge.RollbackResult
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      422  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/changesets/{id}/rollback [post]
func (h *KnowledgeHandler) RollbackChangeset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(pathParamID)

	cs, err := h.changesetStore.GetChangeset(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "changeset not found")
		return
	}

	rolledBackBy := ""
	if user := GetUser(r.Context()); user != nil {
		rolledBackBy = cmp.Or(user.Email, user.UserID)
	}

	deps := knowledge.RollbackDeps{
		Catalog: h.catalog, Changesets: h.changesetStore, Insights: h.insightStore,
		Pages: h.pageReverter, Instructions: h.instructions, Transactions: h.transactions,
	}
	result, err := knowledge.RevertChangeset(r.Context(), deps, cs, rolledBackBy)
	if err != nil {
		writeRollbackError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// writeRollbackError maps a RevertChangeset failure onto the appropriate HTTP status.
func writeRollbackError(w http.ResponseWriter, err error) {
	var unrevertible *knowledge.UnrevertibleError
	var conflict *knowledge.RollbackConflictError
	var pageEdited *knowledge.PageEditedError
	var instructionsEdited *knowledge.InstructionsEditedError
	var places *knowledge.PlacesChangedError
	switch {
	case errors.As(err, &places) && places.OfNewerWrites():
		writeError(w, http.StatusConflict, places.Error())
	case errors.Is(err, knowledge.ErrChangesetAlreadyRolledBack):
		writeError(w, http.StatusConflict, "changeset already rolled back")
	// A changeset written to DataHub before the catalog replaced it has no
	// catalog history; that is the changeset's state, not a server fault.
	case errors.Is(err, knowledge.ErrDataHubChangeset):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, conflict.Error())
	case errors.As(err, &pageEdited):
		writeError(w, http.StatusConflict, pageEdited.Error())
	case errors.As(err, &instructionsEdited):
		writeError(w, http.StatusConflict, instructionsEdited.Error())
	case errors.As(err, &unrevertible):
		writeError(w, http.StatusUnprocessableEntity, unrevertible.Error())
	default:
		writeError(w, http.StatusInternalServerError, "rollback failed: "+err.Error())
	}
}

// parseInsightFilter parses query parameters into an InsightFilter.
func parseInsightFilter(r *http.Request) knowledge.InsightFilter {
	q := r.URL.Query()
	filter := knowledge.InsightFilter{
		Status:     q.Get("status"),
		Category:   q.Get("category"),
		EntityURN:  q.Get("entity_urn"),
		CapturedBy: q.Get("captured_by"),
		Confidence: q.Get("confidence"),
		Since:      httpjson.ParseTimeParam(q, "since"),
		Until:      httpjson.ParseTimeParam(q, "until"),
		Limit:      httpjson.ParseLimit(q),
		// order=oldest sorts the review queue oldest-first so reviewers can work
		// the stalest debt first (#764); any other value keeps newest-first.
		OrderCreatedAsc: q.Get("order") == "oldest",
	}
	filter.Offset = httpjson.ParsePageOffset(q, filter.EffectiveLimit())

	return filter
}

// parseChangesetFilter parses query parameters into a ChangesetFilter.
func parseChangesetFilter(r *http.Request) knowledge.ChangesetFilter {
	q := r.URL.Query()
	filter := knowledge.ChangesetFilter{
		EntityURN: q.Get("entity_urn"),
		AppliedBy: q.Get("applied_by"),
		Since:     httpjson.ParseTimeParam(q, "since"),
		Until:     httpjson.ParseTimeParam(q, "until"),
		Limit:     httpjson.ParseLimit(q),
	}

	if v := q.Get("rolled_back"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			filter.RolledBack = &b
		}
	}
	filter.Offset = httpjson.ParsePageOffset(q, filter.EffectiveLimit())

	return filter
}
