package auditapi

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"

	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// auditEventResponse wraps a paginated list of audit events.
type auditEventResponse struct {
	Data []audit.Event `json:"data"`
	// Total is how many events match, counted no further than 10,000
	// (#2272); TotalCapped says it stopped there, so there are at least that
	// many.
	Total       int  `json:"total" example:"196"`
	TotalCapped bool `json:"total_capped,omitempty" example:"false"`
	Page        int  `json:"page" example:"1"`
	PerPage     int  `json:"per_page" example:"50"`
}

// totalCap is the most matching events the listing counts. Counting every
// match of an unfiltered view reads the whole table on every load and every
// refresh, which on tens of millions of rows is seconds (#2272); nobody pages
// to the ten-thousandth event, and a narrower filter is how to reach it.
const totalCap = 10_000

// boundedCounter is a store that can stop counting at a limit. The platform's
// PostgreSQL store is one; a store that is not is counted in full.
type boundedCounter interface {
	CountUpTo(ctx context.Context, filter audit.QueryFilter, limit int) (int, error)
}

// countEvents counts the events matching filter, no further than totalCap
// where the store can stop, and reports whether it stopped there.
func (h *handler) countEvents(ctx context.Context, filter audit.QueryFilter) (total int, capped bool, err error) {
	bc, ok := h.cfg.Events.(boundedCounter)
	if !ok {
		total, err = h.cfg.Events.Count(ctx, filter)
		return total, false, err
	}
	if total, err = bc.CountUpTo(ctx, filter, totalCap+1); err != nil {
		return 0, false, err
	}
	if total > totalCap {
		return totalCap, true, nil
	}
	return total, false, nil
}

// auditFiltersResponse holds unique values for dropdown filters.
type auditFiltersResponse struct {
	Users        []string          `json:"users" example:"marcus.johnson@example.com,lisa.chang@example.com"`
	Tools        []string          `json:"tools" example:"trino_query,search,s3_list"`
	ToolkitKinds []string          `json:"toolkit_kinds" example:"api,trino,s3,memory"`
	Sources      []string          `json:"sources" example:"mcp,rest,admin"`
	Connections  []string          `json:"connections" example:"warehouse,crm-api"`
	EventKinds   []string          `json:"event_kinds" example:"admin,mcp_tool_call,apigateway_invoke,prompt_serve,resource_read,resource_move,resource_delete,script_run,endpoint_request,form_decrypt"`
	UserLabels   map[string]string `json:"user_labels,omitempty"`
}

// auditStatsResponse holds aggregate audit statistics.
type auditStatsResponse struct {
	Total    int `json:"total" example:"1500"`
	Success  int `json:"success" example:"1423"`
	Failures int `json:"failures" example:"77"`
}

const (
	defaultAuditLimit = 50
	colUserID         = "user_id"
	colToolName       = "tool_name"
	colToolkitKind    = "toolkit_kind"
	colSource         = "source"
	colEventKind      = "event_kind"
	colConnection     = "connection"
)

// listAuditEvents handles GET /api/v1/admin/audit/events.
//
// @Summary      List audit events
// @Description  Returns paginated audit events with optional filtering. total counts matching events no further than 10,000; total_capped says it stopped there. Filters combine: an event matches all of them. A query parameter not listed here answers 400 naming it.
// @Tags         Audit
// @Produce      json
// @Param        user_id       query  string  false  "Filter by user ID"
// @Param        tool_name     query  string  false  "Filter by tool name"
// @Param        toolkit_kind  query  string  false  "Filter by toolkit kind (e.g. api, trino, s3, memory)"
// @Param        connection    query  string  false  "Filter by connection, by its exact name"
// @Param        source        query  string  false  "Filter by event source (e.g. mcp)"
// @Param        event_kind    query  string  false  "Filter by event kind: admin, mcp_tool_call, apigateway_invoke, prompt_serve, resource_read, resource_move, resource_delete, script_run, endpoint_request, form_decrypt. GET /admin/audit/events/filters returns the kinds present in the data."
// @Param        session_id    query  string  false  "Filter by MCP session ID"
// @Param        success       query  boolean false  "Filter by success/failure"
// @Param        api_key       query  string  false  "Calls made with this API key, by its exact name"
// @Param        secret        query  string  false  "Calls that sent this stored secret, by its exact name"
// @Param        search        query  string  false  "Events with this text, in any case, in their user ID, tool name, toolkit kind, connection, persona, error message or purpose"
// @Param        start_time    query  string  false  "Events after this time (RFC 3339)"
// @Param        end_time      query  string  false  "Events before this time (RFC 3339)"
// @Param        sort_by       query  string  false  "Sort column (default: timestamp)"
// @Param        sort_order    query  string  false  "Sort direction: asc, desc (default: desc)"
// @Param        page          query  integer false  "Page number, 1-based (default: 1)"
// @Param        per_page      query  integer false  "Results per page (default: 50)"
// @Success      200  {object}  auditEventResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events [get]
func (h *handler) listAuditEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !accepts(w, q, eventParams) {
		return
	}
	filter := eventFilter(q)
	filter.SortBy = q.Get("sort_by")

	if order := audit.SortOrder(q.Get("sort_order")); order == audit.SortAsc || order == audit.SortDesc {
		filter.SortOrder = order
	}

	filter.Limit = httpjson.ParseLimit(q)
	if filter.Limit <= 0 {
		filter.Limit = defaultAuditLimit
	}
	effectiveLimit := filter.Limit
	filter.Offset = httpjson.ParsePageOffset(q, effectiveLimit)

	events, err := h.cfg.Events.Query(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to query audit events")
		return
	}

	// Count without limit/offset for total
	countFilter := filter
	countFilter.Limit = 0
	countFilter.Offset = 0
	total, capped, err := h.countEvents(r.Context(), countFilter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count audit events")
		return
	}

	if events == nil {
		events = []audit.Event{}
	}

	page := filter.Offset/effectiveLimit + 1
	httpjson.WriteJSON(w, http.StatusOK, auditEventResponse{
		Data:        events,
		Total:       total,
		TotalCapped: capped,
		Page:        page,
		PerPage:     effectiveLimit,
	})
}

// eventFilter is which events q asks for, the list's and the export's alike.
func eventFilter(q url.Values) audit.QueryFilter {
	filter := audit.QueryFilter{
		UserID:      q.Get(colUserID),
		ToolName:    q.Get(colToolName),
		ToolkitKind: q.Get(colToolkitKind),
		Connection:  q.Get(colConnection),
		Source:      q.Get(colSource),
		EventKind:   q.Get(colEventKind),
		APIKey:      q.Get("api_key"),
		Secret:      q.Get("secret"),
		SessionID:   q.Get("session_id"),
		Search:      q.Get("search"),
		StartTime:   httpjson.ParseTimeParam(q, paramStartTime),
		EndTime:     httpjson.ParseTimeParam(q, paramEndTime),
	}
	if b, err := strconv.ParseBool(q.Get(paramSuccess)); err == nil {
		filter.Success = &b
	}
	return filter
}

// named is values without the empty one, which an event that has none stores
// and no filter can choose. It is never nil: the dropdowns expect an array.
func named(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// listAuditEventFilters handles GET /api/v1/admin/audit/events/filters.
//
// @Summary      Get audit event filter values
// @Description  Returns the distinct values present in the audit log for each filter dropdown (user IDs, tool names, toolkit kinds, connections, sources, and event kinds), sorted alphabetically, plus a user ID to email map for display labels. The event kinds it returns are the ones this deployment has actually produced, which is what the event_kind filter on the other audit endpoints should be driven from.
// @Tags         Audit
// @Produce      json
// @Param        start_time  query  string  false  "Events after this time (RFC 3339)"
// @Param        end_time    query  string  false  "Events before this time (RFC 3339)"
// @Success      200  {object}  auditFiltersResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/filters [get]
func (h *handler) listAuditEventFilters(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !accepts(w, q, filterParams) {
		return
	}
	startTime := httpjson.ParseTimeParam(q, paramStartTime)
	endTime := httpjson.ParseTimeParam(q, paramEndTime)

	// One distinct query per filter dropdown, in this order: the first
	// failure decides the response, so the messages stay tied to their
	// column.
	var resp auditFiltersResponse
	columns := []struct {
		column string
		errMsg string
		dest   *[]string
	}{
		{colUserID, "failed to query distinct users", &resp.Users},
		{colToolName, "failed to query distinct tools", &resp.Tools},
		{colToolkitKind, "failed to query distinct toolkit kinds", &resp.ToolkitKinds},
		{colConnection, "failed to query distinct connections", &resp.Connections},
		{colSource, "failed to query distinct sources", &resp.Sources},
		{colEventKind, "failed to query distinct event kinds", &resp.EventKinds},
	}
	for _, c := range columns {
		values, err := h.cfg.Events.Distinct(r.Context(), c.column, startTime, endTime)
		if err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, c.errMsg)
			return
		}
		*c.dest = named(values)
	}

	// Fetch user_id → user_email mapping for display labels. Non-fatal:
	// labels are optional.
	if labels, err := h.cfg.Events.DistinctPairs(r.Context(), colUserID, "user_email", startTime, endTime); err == nil {
		resp.UserLabels = labels
	}

	httpjson.WriteJSON(w, http.StatusOK, resp)
}

// getAuditEvent handles GET /api/v1/admin/audit/events/{id}.
//
// @Summary      Get audit event
// @Description  Returns a single audit event by ID.
// @Tags         Audit
// @Produce      json
// @Param        id  path  string  true  "Audit event ID"
// @Success      200  {object}  audit.Event
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/{id} [get]
func (h *handler) getAuditEvent(w http.ResponseWriter, r *http.Request) {
	if !accepts(w, r.URL.Query(), nil) {
		return
	}
	id := r.PathValue(pathParamID)
	filter := audit.QueryFilter{ID: id, Limit: 1}
	events, err := h.cfg.Events.Query(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to query audit event")
		return
	}
	if len(events) == 0 {
		httpjson.WriteError(w, http.StatusNotFound, "audit event not found")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, events[0])
}

// getAuditStats handles GET /api/v1/admin/audit/stats.
//
// @Summary      Get audit stats
// @Description  Returns aggregate counts for total, successful, and failed events. Supports time and filter parameters.
// @Tags         Audit
// @Produce      json
// @Param        user_id       query  string  false  "Filter by user ID"
// @Param        tool_name     query  string  false  "Filter by tool name"
// @Param        toolkit_kind  query  string  false  "Filter by toolkit kind"
// @Param        source        query  string  false  "Filter by event source"
// @Param        event_kind    query  string  false  "Filter by event kind: admin, mcp_tool_call, apigateway_invoke, prompt_serve, resource_read, resource_move, resource_delete, script_run, endpoint_request, form_decrypt. GET /admin/audit/events/filters returns the kinds present in the data."
// @Param        start_time    query  string  false  "Events after this time (RFC 3339)"
// @Param        end_time      query  string  false  "Events before this time (RFC 3339)"
// @Success      200  {object}  auditStatsResponse
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/stats [get]
func (h *handler) getAuditStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	baseFilter := audit.QueryFilter{
		UserID:      q.Get(colUserID),
		ToolName:    q.Get(colToolName),
		ToolkitKind: q.Get(colToolkitKind),
		Source:      q.Get(colSource),
		EventKind:   q.Get(colEventKind),
		StartTime:   httpjson.ParseTimeParam(q, paramStartTime),
		EndTime:     httpjson.ParseTimeParam(q, paramEndTime),
	}

	total, err := h.cfg.Events.Count(r.Context(), baseFilter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count audit events")
		return
	}

	successVal := true
	successFilter := baseFilter
	successFilter.Success = &successVal
	successCount, err := h.cfg.Events.Count(r.Context(), successFilter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count successful events")
		return
	}

	// Counted, not subtracted: a call held for a person is neither.
	failed := false
	failureFilter := baseFilter
	failureFilter.Success = &failed
	failureCount, err := h.cfg.Events.Count(r.Context(), failureFilter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count failed events")
		return
	}

	httpjson.WriteJSON(w, http.StatusOK, auditStatsResponse{
		Total:    total,
		Success:  successCount,
		Failures: failureCount,
	})
}
