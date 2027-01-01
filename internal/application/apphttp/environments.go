package apphttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appanswer"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/apptool"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// Environments and variables (#2696). The portal is the person: its promote
// and rollback carry out the move in an environment only people release into,
// which manage_application refuses an agent. The owner's promotion out of the
// first environment waits for an administrator (#3753).

const (
	pathEnv     = "env"
	pathVar     = "name"
	keyEnv      = "environment"
	keyVariable = "variable"
)

func (h *handler) mountEnvironments(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("POST "+Prefix+"/{app}/environments", wrap(http.HandlerFunc(h.addEnvironment)))
	mux.Handle("PATCH "+Prefix+"/{app}/environments/{env}", wrap(http.HandlerFunc(h.setEnvironment)))
	mux.Handle("DELETE "+Prefix+"/{app}/environments/{env}", wrap(http.HandlerFunc(h.removeEnvironment)))
	mux.Handle("POST "+Prefix+"/{app}/environments/{env}/promote", wrap(http.HandlerFunc(h.promote)))
	mux.Handle("POST "+Prefix+"/{app}/environments/{env}/rollback", wrap(http.HandlerFunc(h.rollbackEnvironment)))
	mux.Handle("GET "+Prefix+"/{app}/variables", wrap(http.HandlerFunc(h.variables)))
	mux.Handle("PUT "+Prefix+"/{app}/variables/{name}", wrap(http.HandlerFunc(h.setVariable)))
	mux.Handle("DELETE "+Prefix+"/{app}/variables/{name}", wrap(http.HandlerFunc(h.deleteVariable)))
	mux.Handle("GET "+Prefix+"/{app}/prepare", wrap(http.HandlerFunc(h.preparePlan)))
	mux.Handle("POST "+Prefix+"/{app}/prepare", wrap(http.HandlerFunc(h.prepareSave)))
}

// environmentsNamed is the environments a create names, in order.
func environmentsNamed(names []string) []application.Environment {
	out := make([]application.Environment, 0, len(names))
	for _, n := range names {
		out = append(out, application.Environment{Name: n})
	}
	return out
}

// The documented request forms.
type (
	environmentRequest struct {
		Name string `json:"name" example:"stage"`
		// After is the environment the new one follows; empty puts it first.
		After string `json:"after" example:"dev"`
		// WhoMayRelease is who releases into it (#2938), anyone when empty;
		// ReleasedOnly makes it run only what its release holds.
		WhoMayRelease string `json:"who_may_release" enums:"anyone,people"`
		ReleasedOnly  bool   `json:"released_only"`
		// Schema is the schema the environment runs in (#2709), built from
		// the last environment's structure; empty gives it
		// <schema>_<environment>.
		Schema string `json:"schema" example:"orders_dev"`
	}
	variableRequest struct {
		// Environment is the environment the value is for; empty sets the
		// application-wide default.
		Environment string `json:"environment" example:"prod"`
		Value       string `json:"value" example:"https://pay.example.com"`
	}
	variablesResponse struct {
		Variables []application.Variable `json:"variables"`
	}
)

// addEnvironment adds an environment.
//
// @Summary      Add an application environment
// @Description  Adds an environment after another (after; empty puts it first, and none may follow the last, which /endpoints serves). It runs no release until one is promoted or released to it. who_may_release people makes an agent's release, promote or rollback into it a person's to carry out; released_only makes it run only the script versions its release holds. On an application holding a schema it runs in a schema of its own (schema, default <schema>_<environment>), built from the last environment's structure with no rows and recorded at its migration version, logged in as a role granted on that schema alone; refused while the application's scripts, libraries or pending migrations name its schema or roles (see prepare). For administrators, and for the owner of an application with one environment, who puts one before it with the usual rules (#3753).
// @Param        app   path  string              true  "Application name or id"
// @Param        body  body  environmentRequest  true  "The environment"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  migrationProblem
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments [post]
func (h *handler) addEnvironment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[environmentRequest](w, r)
	if !ok || !ok2 {
		return
	}
	a, err := h.cfg.Service.AddEnvironment(r.Context(), actor, r.PathValue(pathApp),
		application.Environment{Name: req.Name, WhoMayRelease: req.WhoMayRelease, ReleasedOnly: req.ReleasedOnly, Schema: req.Schema}, req.After)
	h.record(r, actor, apptool.CmdAddEnvironment, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: req.Name, "after": req.After, "schema": req.Schema}, err)
	h.answer(w, a, err)
}

// setEnvironment changes who may release into an environment and what it runs.
//
// @Summary      Change an application environment
// @Description  Sets who_may_release (anyone who manages the application, agents and scripts included, or people: an agent's release, promote or rollback into the environment is refused, for a person to carry out here) and released_only (the environment runs only the script versions its release holds). own_schema true moves an environment that shares its schema onto <schema>_<env> of its own, built from the application's migrations with no rows; the rows stay in the shared schema with the last environment, which is never moved, and the move is refused while a job of the environment runs (#3151). A field left out is left alone. For administrators.
// @Param        app   path  string            true  "Application name or id"
// @Param        env   path  string            true  "Environment"
// @Param        body  body  application.EnvironmentRules  true  "The setting"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env} [patch]
func (h *handler) setEnvironment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[application.EnvironmentRules](w, r)
	if !ok || !ok2 {
		return
	}
	a, err := h.cfg.Service.SetEnvironmentRules(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv), req)
	h.record(r, actor, apptool.CmdSetEnvironment, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv), "rules": req}, err)
	h.answer(w, a, err)
}

// removeEnvironment removes an environment other than the last.
//
// @Summary      Remove an application environment
// @Description  Removes an environment and its variables. The last environment, which /endpoints serves, cannot be removed. For administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Success      200  {object}  application.Application
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env} [delete]
func (h *handler) removeEnvironment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	a, err := h.cfg.Service.RemoveEnvironment(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv))
	h.record(r, actor, apptool.CmdRemoveEnvironment, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv)}, err)
	h.answer(w, a, err)
}

// promoteRequest is the body of a promotion; it may be left out.
type promoteRequest struct {
	// Release is the one {env} ran when it was looked at. When it runs another
	// one now, nothing is promoted. Without it, what {env} runs is promoted.
	// The owner may name the one that an administrator approved.
	Release int `json:"release,omitempty" example:"8"`
	// Ask files a request in Approvals when the promotion waits for an
	// administrator, and Reason is what they read with it.
	Ask    bool   `json:"ask,omitempty" example:"true"`
	Reason string `json:"reason,omitempty" example:"The stores need the photos on Monday."`
}

// promotionAsked is the answer of a promotion that waits for an administrator.
type promotionAsked struct {
	Waiting waitingRequest `json:"waiting"`
}

// waitingRequest is the request in Approvals.
type waitingRequest struct {
	ID       string `json:"id" example:"apr_1f3a..."`
	Question string `json:"question" example:"The owner of the application asks to promote release 8 of application store from dev to prod, which runs release 6 now."`
}

// promote copies an environment's release to the next.
//
// @Summary      Promote an application environment
// @Description  The environment after {env} runs the release {env} runs. The migrations of that release that the next environment's schema does not have are applied to it first, and applied lists them; when one fails, nothing is promoted and the environment keeps the release it ran. The sites that call the next environment move with it. GET .../environments/{env}/preview?action=promote answers all of it before. With release, the one that was looked at, nothing is promoted when {env} runs another one now: 409 with both. While another move of the application runs: 409, and nothing is changed. For administrators, and for the owner out of the first environment once an administrator approved it (#3753): with ask, a promotion nobody approved is filed in Approvals (202) and changes nothing; without it, it is refused (409 APPROVAL_REQUIRED). An approval is for one release and one environment and is used by the promotion; release names the approved one when {env} runs a newer one.
// @Param        app   path  string          true   "Application name or id"
// @Param        env   path  string          true   "The environment promoted from"
// @Param        body  body  promoteRequest  false  "The release that was looked at"
// @Success      200  {object}  appsvc.Promoted
// @Success      202  {object}  promotionAsked
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Newer
// @Failure      422  {object}  migrationProblem
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/promote [post]
func (h *handler) promote(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	req, ok := decode[promoteRequest](w, r)
	if !ok {
		return
	}
	p, err := h.cfg.Service.Promote(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv), req.Release)
	var waits *promotionAsked
	if req.Ask {
		waits, err = h.askToPromote(r.Context(), actor, req.Reason, err)
	}
	h.record(r, actor, apptool.CmdPromote, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv), "release": req.Release, "asked": waits != nil}, err)
	if waits != nil {
		httpjson.WriteJSON(w, http.StatusAccepted, waits)
		return
	}
	h.answer(w, p, err)
}

// askToPromote files the request of a promotion that was refused because it
// waits for an administrator. Any other refusal stands.
func (h *handler) askToPromote(ctx context.Context, actor application.Actor, reason string, refused error) (*promotionAsked, error) {
	wait, ok := errors.AsType[*appsvc.MoveWaitingError](refused)
	if !ok || !wait.Move.Asked {
		return nil, refused
	}
	req, err := h.cfg.Service.RequestMove(ctx, actor, wait.Move, reason)
	if err != nil {
		return nil, err
	}
	return &promotionAsked{Waiting: waitingRequest{ID: req.ID, Question: wait.Move.Question()}}, nil
}

// rollbackEnvironment moves one environment back.
//
// @Summary      Roll back an application environment
// @Description  {env} runs an earlier release: to_release, or the one before the release it runs. In the last environment it is the application's rollback, recorded as a release; in another it points the environment at the earlier release. The migrations the releases since applied are taken back when each has a down migration; one applied beside the releases never is: 422 names it, and so it does a migration the earlier release needs and the schema does not have. Right after a rollback of {env}, a second one names to_release, which is answered with the rollback that was made, or running; with neither it is refused (422), since it may be the same request sent again. With running and reverts, what the preview showed, nothing is rolled back when another release runs now (409) or another migration would be taken back (422). While another move of the application runs: 409, and nothing is changed. For administrators, and for the owner in the first environment of two or more (#3753).
// @Param        app   path  string           true  "Application name or id"
// @Param        env   path  string           true  "Environment"
// @Param        body  body  rollbackRequest  true  "The release"
// @Success      200  {object}  application.Release
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  migrationProblem
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/rollback [post]
func (h *handler) rollbackEnvironment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[rollbackRequest](w, r)
	if !ok || !ok2 {
		return
	}
	rel, err := h.cfg.Service.RollbackShown(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv), req.back())
	h.record(r, actor, apptool.CmdRollback, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv), "to_release": req.ToRelease}, err)
	h.answer(w, rel, err)
}

// variables lists an application's variables.
//
// @Summary      List an application's variables
// @Description  Each NAME=value, per environment, and the application-wide defaults (environment empty). A value is plain text; one referencing a stored secret holds {{secret:<name>}}, never the secret. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  variablesResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables [get]
func (h *handler) variables(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	vars, err := h.cfg.Service.Variables(r.Context(), actor, r.PathValue(pathApp))
	h.answer(w, variablesResponse{Variables: vars}, err)
}

// setVariable writes one variable.
//
// @Summary      Set an application variable
// @Description  Writes NAME=value for an environment, or the application-wide default when environment is empty. The next run reads it; no release is needed. For the owner and administrators.
// @Param        app   path  string           true  "Application name or id"
// @Param        name  path  string           true  "Variable name"
// @Param        body  body  variableRequest  true  "The value"
// @Success      200  {object}  variablesResponse
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables/{name} [put]
func (h *handler) setVariable(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[variableRequest](w, r)
	if !ok || !ok2 {
		return
	}
	v := application.Variable{Environment: req.Environment, Name: r.PathValue(pathVar), Value: req.Value}
	err := h.cfg.Service.SetVariable(r.Context(), actor, r.PathValue(pathApp), v)
	// The value is never recorded: an audit row names what changed.
	h.record(r, actor, apptool.CmdSetVariable, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: req.Environment, keyVariable: v.Name}, err)
	h.answerVariables(w, r, actor, err)
}

// deleteVariable removes one variable.
//
// @Summary      Delete an application variable
// @Description  Removes NAME from an environment (?environment=), or the application-wide default when it is absent. For the owner and administrators.
// @Param        app          path   string  true   "Application name or id"
// @Param        name         path   string  true   "Variable name"
// @Param        environment  query  string  false  "Environment; the default when absent"
// @Success      200  {object}  variablesResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables/{name} [delete]
func (h *handler) deleteVariable(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	env := r.URL.Query().Get(keyEnv)
	err := h.cfg.Service.DeleteVariable(r.Context(), actor, r.PathValue(pathApp), env, r.PathValue(pathVar))
	h.record(r, actor, apptool.CmdDeleteVariable, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: env, keyVariable: r.PathValue(pathVar)}, err)
	h.answerVariables(w, r, actor, err)
}

// answerVariables answers a variable write with the variables as they now
// stand.
func (h *handler) answerVariables(w http.ResponseWriter, r *http.Request, actor application.Actor, err error) {
	if err != nil {
		h.answer(w, nil, err)
		return
	}
	vars, err := h.cfg.Service.Variables(r.Context(), actor, r.PathValue(pathApp))
	h.answer(w, variablesResponse{Variables: vars}, err)
}

// preparePlan shows what prepare changes.
//
// @Summary      Show what preparing an application changes
// @Description  Each script, library and pending migration of the application that names its schema or its roles, with the text prepare proposes (the schema qualifier and the role statements removed) and, for a script or library, the recorded runs the save gate replayed against it and any difference (#2709). An application whose files name none is ready for an environment of its own. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  appprepare.Plan
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/prepare [get]
func (h *handler) preparePlan(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	plan, err := h.cfg.Service.Prepare(r.Context(), actor, r.PathValue(pathApp), false)
	h.answer(w, plan, err)
}

// prepareSave saves what prepare changes.
//
// @Summary      Save what preparing an application changes
// @Description  Saves each change prepare shows as a new version: each library first, then each script loading the libraries' new versions, then each pending migration replaced. Nothing is saved while the save gate refuses a script or library, as when a replayed run answers differently (#2709). Release the new versions to put them live. For administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  appprepare.Plan
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Newer
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/prepare [post]
func (h *handler) prepareSave(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	plan, err := h.cfg.Service.Prepare(r.Context(), actor, r.PathValue(pathApp), true)
	h.record(r, actor, apptool.CmdPrepare, map[string]any{keyApplication: r.PathValue(pathApp), "save": true}, err)
	if err != nil && plan != nil {
		// A refusal still shows the plan, so the page can name each file.
		h.answerRefused(w, plan, err)
		return
	}
	h.answer(w, plan, err)
}

// prepareRefusal is a refused save of prepare's changes: the problem and the
// plan, whose files carry each refusal and difference.
type prepareRefusal struct {
	Status int              `json:"status" example:"422"`
	Detail string           `json:"detail"`
	Plan   *appprepare.Plan `json:"plan"`
}

// answerRefused writes a refused save with its plan, and for a file that was
// changed meanwhile who did it.
func (*handler) answerRefused(w http.ResponseWriter, plan *appprepare.Plan, err error) {
	if basedon.Write(w, err) {
		return
	}
	code := appanswer.Status(err)
	httpjson.WriteJSON(w, code, prepareRefusal{Status: code, Detail: err.Error(), Plan: plan})
}
