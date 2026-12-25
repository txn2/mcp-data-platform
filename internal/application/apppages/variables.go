package apppages

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appaudit"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/appvars"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

type variableList struct {
	Variables []appvars.Variable `json:"variables"`
}

// maxVariableBody bounds a save: a value for each of the most environments.
const maxVariableBody = 1 << 20

// variables answers an application's variables by name.
//
// @Summary      List the variables of an application by name
// @Description  Each variable once, with its value for all environments (environment "") and for each that has its own, who set it and when, the secrets a value names and whether each still exists, and the automations whose newest version reads it with platform.env and its name written out (read_by). version goes back in If-Match with a save. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  variableList
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables/list [get]
func (p *pages) variables(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	p.answerVariables(w, r, a, actor)
}

func (p *pages) answerVariables(w http.ResponseWriter, r *http.Request, a *application.Application, actor application.Actor) {
	vars, err := p.Service.Variables(r.Context(), actor, a.ID)
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	out, err := appvars.List(r.Context(), p.DB, a, vars)
	apphttp.Answer(w, variableList{Variables: out}, err)
}

// variableSave is everything set for one variable.
type variableSave struct {
	// Values is its value by environment, "" for all of them. One left out has
	// no value of its own afterwards.
	Values map[string]string `json:"values"`
	// New refuses the save when there is a variable with this name.
	New bool `json:"new"`
}

// saveVariable sets a variable in every environment at once.
//
// @Summary      Set a variable in every environment
// @Description  Saves everything set for one variable in one step: values holds its value by environment, with "" for all environments; an environment left out has no value of its own afterwards. new true refuses with 409 when there is a variable with this name. If-Match with the version of the list refuses the save when somebody changed the variable since. The next run reads it; no release is needed. A value may be empty and has at most 8,192 characters. For the owner and administrators.
// @Accept       json
// @Param        app   path  string        true  "Application name or id"
// @Param        name  path  string        true  "Variable name"
// @Param        body  body  variableSave  true  "Its values"
// @Success      200  {object}  variableList
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables/{name}/values [put]
func (p *pages) saveVariable(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	var in variableSave
	if err := httpjson.DecodeBody(w, r, &in, maxVariableBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "send {\"values\": {\"\": \"...\", \"prod\": \"...\"}}")
		return
	}
	p.changeVariable(w, r, variableWrite{app: a, actor: actor, command: "set_variable", build: func(now []application.Variable) (application.VariableChange, error) {
		name := r.PathValue("name")
		if in.New && len(valuesOf(now, name)) > 0 {
			return application.VariableChange{}, &takenError{name: name}
		}
		return appvars.Check(a, now, appvars.Change{Name: name, Values: in.Values}, actor.Email)
	}})
}

// deleteVariable deletes a variable in every environment.
//
// @Summary      Delete a variable in every environment
// @Description  Deletes a variable with its value for all environments and each one's own. An automation that reads it gets the default written in the automation, or none. For the owner and administrators.
// @Param        app   path  string  true  "Application name or id"
// @Param        name  path  string  true  "Variable name"
// @Success      200  {object}  variableList
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/variables/{name}/values [delete]
func (p *pages) deleteVariable(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	p.changeVariable(w, r, variableWrite{app: a, actor: actor, command: "delete_variable", build: func(now []application.Variable) (application.VariableChange, error) {
		name := r.PathValue("name")
		c := application.VariableChange{Name: name, Remove: valuesOf(now, name), By: actor.Email}
		if len(c.Remove) == 0 {
			return c, &application.RefusedError{Msg: "the application has no variable " + name}
		}
		return c, nil
	}})
}

// takenError refuses a new variable whose name is in use.
type takenError struct{ name string }

func (e *takenError) Error() string { return "A variable called " + e.name + " exists already." }

// Unwrap makes it a conflict like any other name in use.
func (*takenError) Unwrap() error { return application.ErrNameTaken }

// valuesOf is the environments a variable has a value in.
func valuesOf(vars []application.Variable, name string) []string {
	out := []string{}
	for _, v := range vars {
		if v.Name == name {
			out = append(out, v.Environment)
		}
	}
	return out
}

// variableWrite is one command on a variable: build makes the change from what
// is set now.
type variableWrite struct {
	app     *application.Application
	actor   application.Actor
	command string
	build   func(now []application.Variable) (application.VariableChange, error)
}

// changeVariable saves the change v builds, records it without a value, and
// answers the variables as they are then.
func (p *pages) changeVariable(w http.ResponseWriter, r *http.Request, v variableWrite) {
	a, actor := v.app, v.actor
	now, err := p.Service.Variables(r.Context(), actor, a.ID)
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	c, err := v.build(now)
	if err == nil {
		err = p.Service.Environments.SaveVariable(r.Context(), a.ID, c)
	}
	set := []string{}
	for env := range c.Set {
		set = append(set, env)
	}
	appaudit.Record(p.Audit, appaudit.Act{Request: r, Actor: actor, Command: v.command, Err: err, Params: map[string]any{
		"application": a.Name, "name": r.PathValue("name"), "environments": set, "removed_from": c.Remove,
	}})
	if err != nil {
		answer(w, nil, err)
		return
	}
	p.answerVariables(w, r, a, actor)
}
