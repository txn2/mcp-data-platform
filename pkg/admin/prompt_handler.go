package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// registerPromptRoutes registers prompt management routes if the store is available.
func (h *Handler) registerPromptRoutes() {
	if h.deps.PromptStore == nil {
		return
	}
	h.mux.HandleFunc("GET /api/v1/admin/prompts", h.listPrompts)
	h.mux.HandleFunc("GET /api/v1/admin/prompts/{id}", h.getPrompt)
	h.mux.HandleFunc("POST /api/v1/admin/prompts", h.createPrompt)
	h.mux.HandleFunc("PUT /api/v1/admin/prompts/{id}", h.updatePrompt)
	h.mux.HandleFunc("DELETE /api/v1/admin/prompts/{id}", h.deletePrompt)
	h.mux.HandleFunc("POST /api/v1/admin/prompts/{id}/approve", h.approvePromptPromotion)
	h.mux.HandleFunc("POST /api/v1/admin/prompts/{id}/reject", h.rejectPromptPromotion)
}

// adminPromptListResponse is the paginated response for prompt listing.
type adminPromptListResponse struct {
	Data  []prompt.Prompt `json:"data"`
	Total int             `json:"total" example:"12"`
}

// promptScopeSystem identifies prompts contributed by built-in providers
// rather than stored in the database.
const promptScopeSystem = "system"

// Shared literals for prompt handlers.
const (
	promptPathID       = "id"
	errMsgGetPrompt    = "failed to get prompt"
	errMsgPromptNotErr = "prompt not found"
	// errMsgSystemPromptReadOnly is returned when a caller tries to mutate a
	// prompt ingested from server configuration (source=system).
	errMsgSystemPromptReadOnly = "this prompt is defined in server configuration and is read-only"
)

// adminPromptCreateRequest is the request body for creating a prompt.
type adminPromptCreateRequest struct {
	Name        string            `json:"name" example:"daily-sales-report" validate:"required"`
	DisplayName string            `json:"display_name" example:"Daily Sales Report"`
	Description string            `json:"description" example:"Generate a daily sales summary by region"`
	Content     string            `json:"content" example:"Analyze sales data for {date} grouped by region." validate:"required"`
	Arguments   []prompt.Argument `json:"arguments"`
	Category    string            `json:"category" example:"analysis"`
	Scope       string            `json:"scope" example:"persona"`
	Personas    []string          `json:"personas" example:"analyst,data-engineer"`
	Tags        []string          `json:"tags" example:"sales,reporting"`
	OwnerEmail  string            `json:"owner_email" example:"admin@example.com"`
	Source      string            `json:"source" example:"database"`
	Enabled     *bool             `json:"enabled" example:"true"`
}

// adminPromptUpdateRequest is the request body for updating a prompt.
type adminPromptUpdateRequest struct {
	Name         *string           `json:"name"`
	DisplayName  *string           `json:"display_name"`
	Description  *string           `json:"description"`
	Content      *string           `json:"content"`
	Arguments    []prompt.Argument `json:"arguments"`
	Category     *string           `json:"category"`
	Scope        *string           `json:"scope"`
	Personas     []string          `json:"personas"`
	Tags         []string          `json:"tags"`
	Status       *string           `json:"status"`
	SupersededBy *string           `json:"superseded_by"`
	OwnerEmail   *string           `json:"owner_email"`
	Source       *string           `json:"source"`
	Enabled      *bool             `json:"enabled"`
}

// listPrompts returns all prompts across all scopes, including system prompts.
//
// @Summary      List prompts
// @Description  Returns all prompts across all scopes, including system-registered prompts. Supports scope, search, and owner_email filters.
// @Tags         Prompts
// @Produce      json
// @Param        scope        query  string  false  "Filter by scope"
// @Param        search       query  string  false  "Search term"
// @Param        owner_email  query  string  false  "Filter by owner email"
// @Success      200  {object}  adminPromptListResponse
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts [get]
func (h *Handler) listPrompts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := prompt.ListFilter{
		Scope:  q.Get("scope"),
		Search: q.Get("search"),
		// Ingested static prompts (source=system) are surfaced read-only via
		// mergeSystemPrompts below (synthetic IDs); exclude the store rows so
		// they are not shown as editable database prompts or double-counted.
		ExcludeSource: prompt.SourceSystem,
	}
	if owner := q.Get("owner_email"); owner != "" {
		filter.OwnerEmail = owner
	}
	// The admin review queue requests review_requested=true; only database
	// prompts carry the flag, so the system-prompt merge is skipped for it.
	queueOnly := q.Get("review_requested") == "true"
	if queueOnly {
		t := true
		filter.ReviewRequested = &t
	}

	prompts, err := h.deps.PromptStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list prompts")
		return
	}
	if prompts == nil {
		prompts = []prompt.Prompt{}
	}

	if !queueOnly {
		prompts = h.mergeSystemPrompts(prompts, filter)
	}

	total, countErr := h.deps.PromptStore.Count(r.Context(), filter)
	if countErr != nil {
		slog.Warn("failed to count prompts", "error", countErr)
	}

	writeJSON(w, http.StatusOK, adminPromptListResponse{
		Data:  prompts,
		Total: total,
	})
}

// mergeSystemPrompts appends system-registered prompts (from MCP server, not DB)
// to the provided list, filtering by scope and search as appropriate.
func (h *Handler) mergeSystemPrompts(prompts []prompt.Prompt, filter prompt.ListFilter) []prompt.Prompt {
	if h.deps.PromptInfoProvider == nil || filter.OwnerEmail != "" {
		return prompts
	}

	seen := make(map[string]bool, len(prompts))
	for _, p := range prompts {
		seen[p.Name] = true
	}

	search := strings.ToLower(filter.Search)
	for _, info := range h.deps.PromptInfoProvider.AllPromptInfos() {
		if seen[info.Name] {
			continue
		}
		seen[info.Name] = true
		if filter.Scope != "" && filter.Scope != promptScopeSystem {
			continue
		}
		if search != "" && !matchesSearch(info, search) {
			continue
		}
		prompts = append(prompts, prompt.Prompt{
			ID:          "system:" + info.Name,
			Name:        info.Name,
			DisplayName: info.Name,
			Description: info.Description,
			Content:     info.Content,
			Category:    info.Category,
			Scope:       promptScopeSystem,
			Source:      promptScopeSystem,
			Enabled:     true,
			Version:     1,
		})
	}
	return prompts
}

// matchesSearch checks if a PromptInfo matches a search query.
func matchesSearch(info registry.PromptInfo, query string) bool {
	return strings.Contains(strings.ToLower(info.Name), query) ||
		strings.Contains(strings.ToLower(info.Description), query) ||
		strings.Contains(strings.ToLower(info.Content), query)
}

// getPrompt returns a single prompt by ID.
//
// @Summary      Get prompt
// @Description  Returns a single prompt by ID.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt ID"
// @Success      200  {object}  prompt.Prompt
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id} [get]
func (h *Handler) getPrompt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(promptPathID)
	p, err := h.deps.PromptStore.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errMsgGetPrompt)
		return
	}
	if p == nil {
		writeError(w, http.StatusNotFound, errMsgPromptNotErr)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// createPrompt creates a new prompt.
//
// @Summary      Create prompt
// @Description  Creates a new prompt and registers it with the live MCP server when enabled. A global or persona prompt created here lands approved, with the creating admin stamped as its approver.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        body  body  adminPromptCreateRequest  true  "Prompt definition"
// @Success      201  {object}  prompt.Prompt
// @Failure      400  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts [post]
func (h *Handler) createPrompt(w http.ResponseWriter, r *http.Request) {
	var req adminPromptCreateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	p, errMsg := buildPromptFromCreateRequest(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	// Every caller of the admin API is an admin, and an admin creating a shared
	// prompt is its approver: it lands approved rather than stuck in draft with
	// no approve affordance on its own page (#1124).
	p.ApproveOnAdminCreate(adminUserEmail(r), time.Now().UTC())

	if err := h.deps.PromptStore.Create(r.Context(), p); err != nil {
		writePromptWriteError(w, err, "failed to create prompt")
		return
	}

	// Register with live MCP server
	if h.deps.PromptRegistrar != nil && p.Enabled {
		h.deps.PromptRegistrar.RegisterRuntimePrompt(p)
	}

	writeJSON(w, http.StatusCreated, p)
}

// buildPromptFromCreateRequest validates and builds a Prompt from the create request.
// Returns a non-empty error message on validation failure.
func buildPromptFromCreateRequest(req adminPromptCreateRequest) (result *prompt.Prompt, errMsg string) {
	if err := prompt.ValidateName(req.Name); err != nil {
		return nil, err.Error()
	}
	if req.Content == "" {
		return nil, "content is required"
	}

	scope := req.Scope
	if scope == "" {
		scope = prompt.ScopePersonal
	}
	if err := prompt.ValidateScope(scope); err != nil {
		return nil, err.Error()
	}
	if err := prompt.ValidateTags(req.Tags); err != nil {
		return nil, err.Error()
	}
	source := req.Source
	if source == "" {
		source = prompt.SourceOperator
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	p := &prompt.Prompt{
		Name:        req.Name,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Content:     req.Content,
		Arguments:   req.Arguments,
		Category:    req.Category,
		Scope:       scope,
		Personas:    req.Personas,
		Tags:        req.Tags,
		OwnerEmail:  req.OwnerEmail,
		Source:      source,
		Enabled:     enabled,
	}
	if p.Personas == nil {
		p.Personas = []string{}
	}
	if p.Arguments == nil {
		p.Arguments = []prompt.Argument{}
	}
	return p, ""
}

// updatePrompt updates an existing prompt.
//
// @Summary      Update prompt
// @Description  Updates an existing prompt by ID and re-registers it with the live MCP server. A content or arguments edit to an approved global or persona prompt is deferred as a pending draft version (202): the approved snapshot keeps being served until the draft is approved via the version approval endpoint. If-Match takes the prompt's base_version: 409 changed-since (basedon.Conflict) when somebody changed the prompt since. A scope that gives a personal prompt with a waiting request to others needs it, 409 newer-version (basedon.Newer) without it.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        id        path    string                    true   "Prompt ID"
// @Param        If-Match  header  string                    false  "The prompt's base_version"
// @Param        body      body    adminPromptUpdateRequest  true   "Prompt fields to update"
// @Success      200  {object}  prompt.Prompt
// @Success      202  {object}  prompt.EditOutcome
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id} [put]
func (h *Handler) updatePrompt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(promptPathID)
	existing, err := h.deps.PromptStore.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errMsgGetPrompt)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, errMsgPromptNotErr)
		return
	}
	if existing.Source == prompt.SourceSystem {
		writeError(w, http.StatusForbidden, errMsgSystemPromptReadOnly)
		return
	}

	var req adminPromptUpdateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	oldName := existing.Name
	oldScope := existing.Scope
	before := *existing

	status, msg := h.applyAdminPromptUpdate(r.Context(), existing, req, adminUserEmail(r))
	if status != 0 {
		writeError(w, status, msg)
		return
	}

	outcome, ok := h.applyPromptEdit(w, r, &before, existing)
	if !ok {
		return
	}
	if !outcome.Applied {
		if outcome.RestApplied {
			h.servePrompt(r.Context(), oldName, oldScope, existing)
		}
		writeJSON(w, http.StatusAccepted, outcome)
		return
	}
	writeJSON(w, http.StatusOK, h.servePrompt(r.Context(), oldName, oldScope, existing))
}

// servePrompt gives assistants a changed prompt as it is stored now, and
// returns it.
func (h *Handler) servePrompt(ctx context.Context, oldName, oldScope string, changed *prompt.Prompt) *prompt.Prompt {
	// Re-read to get DB-refreshed updated_at.
	refreshed, _ := h.deps.PromptStore.GetByID(ctx, changed.ID)
	if refreshed != nil {
		changed = refreshed
	}
	if h.deps.PromptRegistrar == nil {
		return changed
	}
	// Personal prompts are not in the name-keyed runtime metadata (their names
	// collide across owners), so the old name is only unregistered for shared
	// scopes; RegisterRuntimePrompt self-skips personal.
	if oldScope != prompt.ScopePersonal {
		h.deps.PromptRegistrar.UnregisterRuntimePrompt(oldName)
	}
	if changed.Enabled {
		h.deps.PromptRegistrar.RegisterRuntimePrompt(changed)
	}
	return changed
}

// applyPromptEdit lands the edited prompt through the shared review gate
// (prompt.ApplyEdit): a content edit to an approved shared prompt defers to a
// pending draft version (202 with the pending version number; it is served
// only after POST /admin/prompts/{id}/versions/{version}/approve), what else
// the edit changed applies at once, and so does every other edit. Returns
// false when the edit failed and was answered.
func (h *Handler) applyPromptEdit(w http.ResponseWriter, r *http.Request, before, existing *prompt.Prompt) (prompt.EditOutcome, bool) {
	outcome, err := prompt.ApplyEdit(r.Context(), h.deps.PromptStore, before, existing, adminUserEmail(r))
	if err != nil {
		writePromptWriteError(w, err, "failed to update prompt")
		return outcome, false
	}
	return outcome, true
}

// writePromptWriteError maps a failed prompt write to a response. The store
// refuses an edit whose attached materials would be unreachable at the prompt's
// new scope (#1013); that message names the resource and belongs to the author,
// so it surfaces as a conflict rather than as an opaque failure.
func writePromptWriteError(w http.ResponseWriter, err error, failure string) {
	if basedon.Write(w, err) {
		return
	}
	if errors.Is(err, prompt.ErrAttachmentScope) || errors.Is(err, prompt.ErrNameTaken) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, prompt.ErrLimit) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, failure)
}

// applyAdminPromptUpdate validates name rename and applies field updates.
// Returns (0, "") on success, or (httpStatus, errorMessage) on failure.
func (h *Handler) applyAdminPromptUpdate(ctx context.Context, existing *prompt.Prompt, req adminPromptUpdateRequest, actorEmail string) (status int, errMsg string) {
	oldScope := existing.Scope
	if status, errMsg := h.applyAdminPromptRename(ctx, existing, req); status != 0 {
		return status, errMsg
	}
	if errMsg := applyAdminPromptUpdateFields(existing, req); errMsg != "" {
		return http.StatusBadRequest, errMsg
	}
	if status, errMsg := h.applyAdminPromptScopeChange(ctx, existing, oldScope); status != 0 {
		return status, errMsg
	}
	was := *existing
	if errMsg := applyAdminPromptStatus(existing, req, actorEmail); errMsg != "" {
		return http.StatusBadRequest, errMsg
	}
	if err := prompt.LinkSuccessor(ctx, h.deps.PromptStore, &was, existing); err != nil {
		return http.StatusBadRequest, err.Error()
	}
	return 0, ""
}

// applyAdminPromptScopeChange handles a direct admin scope change. It obsoletes
// any pending promotion request and, when promoting a personal prompt into the
// shared namespace, enforces the same global-name uniqueness the queue-approval
// path enforces.
func (h *Handler) applyAdminPromptScopeChange(ctx context.Context, existing *prompt.Prompt, oldScope string) (status int, errMsg string) {
	if existing.Scope == oldScope {
		return 0, ""
	}
	// A direct scope change resolves any pending promotion request.
	existing.RejectPromotion()
	if oldScope == prompt.ScopePersonal && existing.Scope != prompt.ScopePersonal {
		dup, err := h.deps.PromptStore.Get(ctx, existing.Name)
		if err != nil {
			return http.StatusInternalServerError, "failed to check prompt name"
		}
		if dup != nil && dup.ID != existing.ID {
			return http.StatusConflict, "a shared prompt with this name already exists"
		}
	}
	return 0, ""
}

// applyAdminPromptRename validates and applies a name change, detecting a
// collision in the prompt's own name namespace. Returns (0, "") when there is no
// rename or it succeeds.
func (h *Handler) applyAdminPromptRename(ctx context.Context, existing *prompt.Prompt, req adminPromptUpdateRequest) (status int, errMsg string) {
	if req.Name == nil || *req.Name == existing.Name {
		return 0, ""
	}
	if err := prompt.ValidateName(*req.Name); err != nil {
		return http.StatusBadRequest, err.Error()
	}
	// Names are scoped: personal names are unique per owner, shared
	// (global/persona) names are globally unique. Check the namespace the prompt
	// actually lives in so a personal-prompt rename detects a same-owner
	// collision instead of surfacing an opaque DB error.
	var dup *prompt.Prompt
	if existing.Scope == prompt.ScopePersonal {
		dup, _ = h.deps.PromptStore.GetPersonal(ctx, existing.OwnerEmail, *req.Name)
	} else {
		dup, _ = h.deps.PromptStore.Get(ctx, *req.Name)
	}
	if dup != nil && dup.ID != existing.ID {
		return http.StatusConflict, "prompt name already exists"
	}
	existing.Name = *req.Name
	return 0, ""
}

// applyAdminPromptStatus applies a lifecycle status transition if requested.
// Admin API callers are admins, so approval is permitted. Returns a non-empty
// error message on an invalid or unauthorized transition.
func applyAdminPromptStatus(existing *prompt.Prompt, req adminPromptUpdateRequest, actorEmail string) string {
	if req.Status == nil {
		return ""
	}
	supersededBy := ""
	if req.SupersededBy != nil {
		supersededBy = *req.SupersededBy
	}
	if err := existing.ApplyStatusTransition(*req.Status, supersededBy, actorEmail, true, time.Now().UTC()); err != nil {
		return err.Error()
	}
	return ""
}

// applyAdminPromptUpdateFields applies non-nil fields from the update request to the prompt.
// Returns a non-empty error message on validation failure.
func applyAdminPromptUpdateFields(existing *prompt.Prompt, req adminPromptUpdateRequest) string {
	applyAdminPromptContentFields(existing, req)
	if req.Scope != nil {
		if err := prompt.ValidateScope(*req.Scope); err != nil {
			return err.Error()
		}
		existing.Scope = *req.Scope
	}
	if req.Tags != nil {
		if err := prompt.ValidateTags(req.Tags); err != nil {
			return err.Error()
		}
	}
	applyAdminPromptMetaFields(existing, req)
	return ""
}

// applyAdminPromptContentFields applies content-related fields from the update request.
func applyAdminPromptContentFields(existing *prompt.Prompt, req adminPromptUpdateRequest) {
	if req.DisplayName != nil {
		existing.DisplayName = *req.DisplayName
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Content != nil {
		existing.Content = *req.Content
	}
	if req.Arguments != nil {
		existing.Arguments = req.Arguments
	}
	if req.Category != nil {
		existing.Category = *req.Category
	}
}

// applyAdminPromptMetaFields applies metadata fields from the update request.
func applyAdminPromptMetaFields(existing *prompt.Prompt, req adminPromptUpdateRequest) {
	if req.Personas != nil {
		existing.Personas = req.Personas
	}
	if req.Tags != nil {
		existing.Tags = req.Tags
	}
	if req.OwnerEmail != nil {
		existing.OwnerEmail = *req.OwnerEmail
	}
	if req.Source != nil {
		existing.Source = *req.Source
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
}

// deletePrompt deletes a prompt by ID.
//
// @Summary      Delete prompt
// @Description  Deletes a prompt by ID and unregisters it from the live MCP server.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt ID"
// @Success      200  {object}  statusResponse
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id} [delete]
func (h *Handler) deletePrompt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(promptPathID)
	existing, err := h.deps.PromptStore.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errMsgGetPrompt)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, errMsgPromptNotErr)
		return
	}
	if existing.Source == prompt.SourceSystem {
		writeError(w, http.StatusForbidden, errMsgSystemPromptReadOnly)
		return
	}

	if err := h.deps.PromptStore.DeleteByID(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete prompt")
		return
	}

	// Unregister the name-keyed runtime metadata. Personal prompts are not
	// tracked there (names collide across owners), so skip them.
	if h.deps.PromptRegistrar != nil && existing.Scope != prompt.ScopePersonal {
		h.deps.PromptRegistrar.UnregisterRuntimePrompt(existing.Name)
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusDeleted})
}

// approvePromptPromotion approves a pending promotion request: it applies the
// requested scope and personas, marks the prompt approved, and clears the
// request. The promoted name must be free in the shared namespace.
//
// @Summary      Approve prompt promotion
// @Description  Approves a personal prompt's pending promotion request, moving it to the requested persona/global scope and marking it approved. If-Match takes the prompt's base_version, so that a text saved since it was read is not approved: 409 changed-since, and nothing is changed. It is needed: 409 newer-version (basedon.Newer) without it.
// @Tags         Prompts
// @Produce      json
// @Param        id        path    string  true   "Prompt ID"
// @Param        If-Match  header  string  false  "The prompt's base_version"
// @Success      200  {object}  prompt.Prompt
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id}/approve [post]
// loadApprovablePrompt fetches a prompt and validates it can be promoted: it
// must exist, have a pending request, and its target shared name must be free.
// Returns (prompt, 0, "") on success or (nil, httpStatus, message) otherwise.
func (h *Handler) loadApprovablePrompt(ctx context.Context, id string) (p *prompt.Prompt, status int, errMsg string) {
	existing, err := h.deps.PromptStore.GetByID(ctx, id)
	if err != nil {
		return nil, http.StatusInternalServerError, errMsgGetPrompt
	}
	if existing == nil {
		return nil, http.StatusNotFound, errMsgPromptNotErr
	}
	if !existing.ReviewRequested {
		return nil, http.StatusBadRequest, "prompt has no pending promotion request"
	}
	// The promoted prompt enters the shared namespace, where names are globally
	// unique. Reject if the name is already taken so the owner renames first. A
	// store error must not be read as "no duplicate".
	dup, dupErr := h.deps.PromptStore.Get(ctx, existing.Name)
	if dupErr != nil {
		return nil, http.StatusInternalServerError, "failed to check prompt name"
	}
	if dup != nil && dup.ID != existing.ID {
		return nil, http.StatusConflict, "a shared prompt with this name already exists; rename before promoting"
	}
	return existing, 0, ""
}

func (h *Handler) approvePromptPromotion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(promptPathID)
	existing, status, msg := h.loadApprovablePrompt(r.Context(), id)
	if status != 0 {
		writeError(w, status, msg)
		return
	}

	if !h.answerPromotion(w, r, id, func(p *prompt.Prompt) error {
		return p.ApprovePromotion(adminUserEmail(r), time.Now().UTC())
	}) {
		return
	}
	if refreshed, _ := h.deps.PromptStore.GetByID(r.Context(), id); refreshed != nil {
		existing = refreshed
	}

	// The prompt is now shared, so register its runtime metadata.
	if h.deps.PromptRegistrar != nil && existing.Enabled {
		h.deps.PromptRegistrar.RegisterRuntimePrompt(existing)
	}

	writeJSON(w, http.StatusOK, existing)
}

var errNoRequest = errors.New("prompt has no pending promotion request")

// answerPromotion writes the answer to a promotion request and nothing else of
// the prompt. It reports false when it has answered the request with an error.
func (h *Handler) answerPromotion(w http.ResponseWriter, r *http.Request, id string, answer func(*prompt.Prompt) error) bool {
	var refused error
	err := prompt.ChangeRequest(r.Context(), h.deps.PromptStore, id, func(p *prompt.Prompt) error {
		refused = answer(p)
		return refused
	})
	switch {
	case err == nil:
		return true
	case refused != nil:
		writeError(w, http.StatusBadRequest, refused.Error())
	default:
		writePromptWriteError(w, err, "failed to update prompt")
	}
	return false
}

// rejectPromptPromotion clears a pending promotion request, leaving the prompt
// personal and unchanged.
//
// @Summary      Reject prompt promotion
// @Description  Clears a personal prompt's pending promotion request, leaving it personal.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt ID"
// @Success      200  {object}  prompt.Prompt
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id}/reject [post]
func (h *Handler) rejectPromptPromotion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(promptPathID)
	existing, err := h.deps.PromptStore.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errMsgGetPrompt)
		return
	}
	if existing == nil {
		writeError(w, http.StatusNotFound, errMsgPromptNotErr)
		return
	}
	if !existing.ReviewRequested {
		writeError(w, http.StatusBadRequest, "prompt has no pending promotion request")
		return
	}

	if !h.answerPromotion(w, r, id, func(p *prompt.Prompt) error {
		if !p.ReviewRequested {
			return errNoRequest
		}
		p.RefusePromotion(adminUserEmail(r), "", time.Now().UTC())
		return nil
	}) {
		return
	}
	if refreshed, _ := h.deps.PromptStore.GetByID(r.Context(), id); refreshed != nil {
		existing = refreshed
	}

	writeJSON(w, http.StatusOK, existing)
}
