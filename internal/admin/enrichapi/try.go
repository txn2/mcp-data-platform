package enrichapi

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

// sample is a call and its answer, for a rule to work on. The fields mirror
// what a real call carries.
type sample struct {
	Args     map[string]any `json:"args"`
	Response any            `json:"response"`
	User     sampleUser     `json:"user"`
}

// sampleUser is who the sample says makes the call.
type sampleUser struct {
	ID    string `json:"id"`
	Email string `json:"email" example:"sam@example.com"`
}

func (s sample) call(connection, tool string) enrichment.CallContext {
	return enrichment.CallContext{
		Connection: connection, ToolName: tool, Args: s.Args,
		User: enrichment.UserSnapshot{ID: s.User.ID, Email: s.User.Email},
	}
}

// dryRunResponse is what a stored rule does with a sample.
type dryRunResponse struct {
	Response any                    `json:"response"`
	Warnings []string               `json:"warnings,omitempty"`
	Fired    []enrichment.FiredRule `json:"fired,omitempty"`
}

// dryRun lets an operator preview a stored rule against a sample call without
// persisting anything or affecting other rules.
//
// @Summary      Dry-run a single enrichment rule
// @Description  Loads the rule, applies it against the provided sample args/response/user without persisting and without invoking the live gateway, and returns the merged response + per-rule trace. Use this in the rule editor to validate bindings and merge strategy.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Param        id    path  string  true  "Rule id"
// @Param        body  body  sample  true  "Sample call"
// @Success      200   {object}  dryRunResponse
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      400   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules/{id}/dry-run [post]
func (h *handler) dryRun(w http.ResponseWriter, r *http.Request) {
	rule, ok := h.stored(w, r)
	if !ok {
		return
	}
	var body sample
	if err := h.cfg.Decode(w, r, &body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	res := enrichment.NewEngine(oneRule{rule: *rule}, h.cfg.Sources).
		Apply(r.Context(), body.call(rule.ConnectionName, rule.ToolName), body.Response)
	h.recordTry(r, *rule)
	httpjson.WriteJSON(w, http.StatusOK, dryRunResponse{Response: res.Response, Warnings: res.Warnings, Fired: res.Fired})
}

// oneRule is a store that holds one rule for the engine to run.
type oneRule struct {
	enrichment.Store
	rule enrichment.Rule
}

// List implements the one method the engine uses.
func (s oneRule) List(context.Context, string, string, bool) ([]enrichment.Rule, error) {
	return []enrichment.Rule{s.rule}, nil
}

// testBody is a rule as it is entered, and the sample it is tried on.
type testBody struct {
	Rule ruleBody `json:"rule"`
	sample
}

// test tries a rule that is not saved, or a changed one before it is saved.
// It runs the lookup once and stores nothing.
//
// @Summary      Test an enrichment rule before saving it
// @Description  Runs the lookup of the rule in the body over a sample answer, and says what the assistant would get: what was added and under which name, the values that went into the lookup, the fields the sample lacks, or why the lookup failed. Nothing is stored, and the tool of the connection is not called. A rule that could not be saved is refused with the same sentence.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string    true  "Gateway connection name"
// @Param        body  body  testBody  true  "The rule and a sample call"
// @Success      200   {object}  enrichment.Trial
// @Failure      400   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/enrichment-rules/test [post]
func (h *handler) test(w http.ResponseWriter, r *http.Request) {
	var body testBody
	if err := h.cfg.Decode(w, r, &body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rule := body.Rule.over(enrichment.Rule{ConnectionName: r.PathValue(pathName)})
	rule.Enabled = true
	if err := h.check(rule, enrichment.Rule{}); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.recordTry(r, rule)
	httpjson.WriteJSON(w, http.StatusOK, h.cfg.Sources.Try(r.Context(), rule, body.call(rule.ConnectionName, rule.ToolName), body.Response))
}

// tryTool names a try in the audit log.
const tryTool = "enrichment_rule_try"

// recordTry records who ran which lookup. The sample is not kept: it may hold
// what a service answered.
func (h *handler) recordTry(r *http.Request, rule enrichment.Rule) {
	params := map[string]any{"connection": rule.ConnectionName, "tool": rule.ToolName, "source": rule.EnrichAction.Source, "operation": rule.EnrichAction.Operation}
	if rule.ID != "" {
		params["rule"] = rule.ID
	}
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r.Context()), tryTool, params, nil)
}
