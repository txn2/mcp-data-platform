// Package enrichapi serves the enrichment rules of an MCP server connection
// under /api/v1/admin/gateway/connections/{name}/enrichment-rules: what the
// platform looks up when a tool answers, and adds to the answer.
//
// pkg/admin registers it on the admin mux, so every route is behind the admin
// persona gate. A rule runs with the rights of the platform for everyone who
// may use the tool, so a stored one may only read (#3466).
package enrichapi

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

const (
	pathName        = "name"
	pathID          = "id"
	msgRuleNotFound = "enrichment rule not found"
)

// Config carries what the routes need.
type Config struct {
	Rules enrichment.Store
	// Sources is nil on a deployment without a lookup; a rule can then be
	// stored and not tried.
	Sources *enrichment.SourceRegistry
	// Tools names the tools of a connection; live is false while they are not
	// known.
	Tools func(connection string) (tools []string, live bool)
	// Decode reads a body and refuses a field it does not know.
	Decode func(w http.ResponseWriter, r *http.Request, dst any) error
	// Author names the acting administrator.
	Author func(ctx context.Context) string
	// Trail records each try with who made it.
	Trail adminchange.Trail
}

type handler struct{ cfg Config }

// Register mounts the routes.
func Register(mux *http.ServeMux, cfg Config) {
	h := &handler{cfg: cfg}
	const base = "/api/v1/admin/gateway/connections/{name}/enrichment-rules"
	mux.HandleFunc("GET "+base, h.list)
	mux.HandleFunc("POST "+base, h.create)
	mux.HandleFunc("GET "+base+"/{id}", h.get)
	mux.HandleFunc("PUT "+base+"/{id}", h.update)
	mux.HandleFunc("DELETE "+base+"/{id}", h.remove)
	if cfg.Sources != nil {
		mux.HandleFunc("POST "+base+"/{id}/dry-run", h.dryRun)
		mux.HandleFunc("POST "+base+"/test", h.test)
	}
}

// ruleView is a rule as the admin API answers it.
type ruleView struct {
	enrichment.Rule
	// Version goes with a change in If-Match, so that it is refused when
	// somebody else changed the rule since.
	Version string `json:"version" example:"1782300000000000"`
	// ToolMissing is true when the connection answers and has no such tool
	// any more: the rule adds nothing.
	ToolMissing bool `json:"tool_missing"`
}

func (h *handler) view(rule enrichment.Rule) ruleView {
	out := ruleView{Rule: rule, Version: rule.Version()}
	if h.cfg.Tools != nil {
		tools, live := h.cfg.Tools(rule.ConnectionName)
		out.ToolMissing = live && !slices.Contains(tools, rule.ToolName)
	}
	return out
}

// list returns every enrichment rule of a connection.
//
// @Summary      List enrichment rules for a connection
// @Description  Returns the rules in the order they run, the oldest first.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Param        tool_name    query  string  false  "Filter by proxied tool name"
// @Param        enabled_only query  bool    false  "Only return enabled rules"
// @Success      200  {array}  ruleView
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rules, err := h.cfg.Rules.List(r.Context(), r.PathValue(pathName), q.Get("tool_name"), q.Get("enabled_only") == "true")
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list enrichment rules")
		return
	}
	out := make([]ruleView, 0, len(rules))
	for _, rule := range rules {
		out = append(out, h.view(rule))
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// stored reads the rule a request names. A rule of another connection answers
// like one that is not there.
func (h *handler) stored(w http.ResponseWriter, r *http.Request) (*enrichment.Rule, bool) {
	rule, err := h.cfg.Rules.Get(r.Context(), r.PathValue(pathID))
	if err != nil && !errors.Is(err, enrichment.ErrRuleNotFound) {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load enrichment rule")
		return nil, false
	}
	if err != nil || rule.ConnectionName != r.PathValue(pathName) {
		httpjson.WriteError(w, http.StatusNotFound, msgRuleNotFound)
		return nil, false
	}
	return rule, true
}

// get returns a single rule by id.
//
// @Summary      Get an enrichment rule
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Param        id    path  string  true  "Rule id"
// @Success      200  {object}  ruleView
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules/{id} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	if rule, ok := h.stored(w, r); ok {
		httpjson.WriteJSON(w, http.StatusOK, h.view(*rule))
	}
}

// ruleBody is what a person enters for a rule.
type ruleBody struct {
	ToolName string `json:"tool_name" example:"calendar__get_event"`
	// Name is what people and warnings call the rule, up to 200 characters.
	// Left out of a change, the stored name stays.
	Name          *string              `json:"name,omitempty" example:"Store of the event"`
	WhenPredicate enrichment.Predicate `json:"when_predicate"`
	EnrichAction  enrichment.Action    `json:"enrich_action"`
	MergeStrategy enrichment.Merge     `json:"merge_strategy"`
	Description   string               `json:"description"`
	Enabled       bool                 `json:"enabled"`
}

// over is the rule prior with the entered values.
func (b ruleBody) over(prior enrichment.Rule) enrichment.Rule {
	prior.ToolName, prior.Description, prior.Enabled = b.ToolName, b.Description, b.Enabled
	prior.WhenPredicate, prior.EnrichAction, prior.MergeStrategy = b.WhenPredicate, b.EnrichAction, b.MergeStrategy
	if b.Name != nil {
		prior.Name = *b.Name
	}
	return prior
}

// check judges a rule before it is stored or tried. A stored rule whose lookup
// is refused can still be renamed and turned off as long as its lookup stays as
// it is and it is not on.
func (h *handler) check(rule, prior enrichment.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	if err := rule.CheckLimits(prior); err != nil {
		return err
	}
	if h.cfg.Sources == nil || !rule.Enabled && reflect.DeepEqual(rule.EnrichAction, prior.EnrichAction) {
		return nil
	}
	return h.cfg.Sources.Check(rule.EnrichAction)
}

// create inserts a new rule under the named connection.
//
// @Summary      Create an enrichment rule
// @Description  Refuses a query that does more than read.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string    true  "Gateway connection name"
// @Param        body  body  ruleBody  true  "Rule"
// @Success      201  {object}  ruleView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules [post]
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var body ruleBody
	if err := h.cfg.Decode(w, r, &body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	author := h.cfg.Author(r.Context())
	rule := body.over(enrichment.Rule{
		ConnectionName: r.PathValue(pathName), CreatedBy: author, UpdatedBy: author, CreatedAt: time.Now().UTC(),
	})
	if err := h.check(rule, enrichment.Rule{}); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := h.cfg.Rules.Create(r.Context(), rule)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to create enrichment rule")
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, h.view(created))
}

// update replaces the values of an existing rule.
//
// @Summary      Update an enrichment rule
// @Description  Refuses a query that does more than read. With If-Match, a rule that somebody else changed since is left as it is and answers 409.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name      path    string    true   "Gateway connection name"
// @Param        id        path    string    true   "Rule id"
// @Param        If-Match  header  string    false  "The version the change began from"
// @Param        body      body    ruleBody  true   "Rule"
// @Success      200  {object}  ruleView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules/{id} [put]
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	prior, ok := h.stored(w, r)
	if !ok {
		return
	}
	var body ruleBody
	if err := h.cfg.Decode(w, r, &body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rule := body.over(*prior)
	if err := h.check(rule, *prior); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rule.UpdatedBy = h.cfg.Author(r.Context())
	if rule.Enabled || !reflect.DeepEqual(rule.EnrichAction, prior.EnrichAction) {
		rule.OffReason = ""
	}
	updated, err := h.cfg.Rules.Update(r.Context(), rule)
	if err != nil {
		writeStoreError(w, err, "failed to update enrichment rule")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, h.view(updated))
}

func writeStoreError(w http.ResponseWriter, err error, msg string) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, enrichment.ErrRuleNotFound):
		httpjson.WriteError(w, http.StatusNotFound, msgRuleNotFound)
	default:
		httpjson.WriteError(w, http.StatusInternalServerError, msg)
	}
}

// remove deletes a rule by id.
//
// @Summary      Delete an enrichment rule
// @Tags         Connections
// @Param        name  path  string  true  "Gateway connection name"
// @Param        id    path  string  true  "Rule id"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules/{id} [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	rule, ok := h.stored(w, r)
	if !ok {
		return
	}
	if err := h.cfg.Rules.Delete(r.Context(), rule.ID); err != nil {
		writeStoreError(w, err, "failed to delete enrichment rule")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
