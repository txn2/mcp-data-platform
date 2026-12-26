package apppages

import (
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appvars"
	"github.com/txn2/mcp-data-platform/internal/application/envfacts"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// environment is one environment of the Environments page: what the
// application's own answer does not say.
type environment struct {
	envfacts.EnvironmentFacts
	Release int `json:"release" example:"14"`
	// Before is the environment releases come from, "" for the first, and
	// Behind how many releases this one is behind it. Same is true when both
	// run the same release.
	Before string `json:"before,omitempty" example:"dev"`
	Behind int    `json:"behind" example:"1"`
	Same   bool   `json:"same"`
	// Promote is the release a promotion would bring here, 0 when there is
	// none.
	Promote int `json:"promote" example:"15"`
	// Addresses are where people open it.
	Addresses []string `json:"addresses" example:"https://order-system.pages.example.com"`
	// SharesWith are the environments that use the same tables.
	SharesWith []string `json:"shares_with" example:"prod"`
	// Connections are the ones its variables name, null for a caller who may
	// not read the variables.
	Connections *[]string `json:"connections" example:"supplier-api"`
}

type environments struct {
	Environments []environment `json:"environments"`
}

// facts answers what put each environment where it is.
//
// @Summary      What the environments of an application run, and since when
// @Description  For each environment, in promotion order: who put its release there and when (moved), how many releases it is behind the environment before it, the release a promotion would bring, the environments it shares its tables with, the addresses people open it at, the last migration when it failed there (failed, without what the database said), a move by an assistant that waits for a person (waiting), and the connections its variables name. connections is null, waiting is left out and a failed migration has no name for a caller who is not the owner or an administrator. The rest of an environment is in GET /portal/applications/{app}. Readable by everyone signed in.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  environments
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environment-facts [get]
func (p *pages) facts(w http.ResponseWriter, r *http.Request) {
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	facts, err := envfacts.Environments(r.Context(), p.DB, a.ID)
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	var connections map[string][]string
	if a.MayEdit(actor) {
		vars, err := p.Service.Variables(r.Context(), actor, a.ID)
		if err != nil {
			apphttp.Answer(w, nil, err)
			return
		}
		connections = appvars.Connections(a, vars, p.Reaches(r.Context(), actor))
	}
	out := environments{Environments: make([]environment, 0, len(facts))}
	for _, f := range facts {
		_, i, found := a.EnvironmentNamed(f.Name)
		if !found {
			continue // added between the two reads
		}
		e := environmentAt(a, i)
		f.ToldTo(a.MayEdit(actor))
		e.EnvironmentFacts, e.Addresses = f, append([]string{}, p.Origins(r.Context(), a, f.Name)...)
		if named, told := connections[f.Name]; told {
			e.Connections = &named
		}
		out.Environments = append(out.Environments, e)
	}
	apphttp.Answer(w, out, nil)
}

// environmentAt is where the environment at i stands beside the others.
func environmentAt(a *application.Application, i int) environment {
	e := environment{Release: a.Environments[i].Release, SharesWith: []string{}}
	if a.Schema != "" {
		e.SharesWith = append(e.SharesWith, application.Sharers(a, i)...)
	}
	if i == 0 {
		return e
	}
	before := a.Environments[i-1]
	e.Before, e.Behind = before.Name, max(before.Release-e.Release, 0)
	e.Same = before.Release > 0 && before.Release == e.Release
	if before.Release > 0 && !e.Same {
		e.Promote = before.Release
	}
	return e
}

// preview answers what a promotion or a rollback would do.
//
// @Summary      What a promotion or a rollback would do
// @Description  What POST .../promote from this environment, or POST .../rollback of it, would change, without changing anything: the migrations it applies or takes back (kept says why a rollback takes none back, shared_with that other environments use the tables so none is), the automations and pages that go to another version, the sites that move with it, and, for a rollback of the last environment, the number it is recorded as. same is true when only the number of the release changes. For administrators, who make the move.
// @Param        app      path   string   true   "Application name or id"
// @Param        env      path   string   true   "The environment to promote from, or to roll back"
// @Param        action   query  string   true   "promote or rollback"
// @Param        release  query  integer  false  "For a rollback: the release to go back to; the one before by default"
// @Success      200  {object}  apppreview.Move
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/preview [get]
func (p *pages) preview(w http.ResponseWriter, r *http.Request) {
	a, ok := p.toMove(w, r)
	if !ok {
		return
	}
	switch r.URL.Query().Get("action") {
	case "promote":
		m, err := apppreview.Promote(r.Context(), p.previews(), a, r.PathValue("env"))
		answer(w, m, err)
	case "rollback":
		p.answerRollback(w, r, a, r.PathValue("env"))
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "action is promote or rollback")
	}
}

// toMove is the application of the path for a caller who may move its
// releases; false when the request is answered already.
func (p *pages) toMove(w http.ResponseWriter, r *http.Request) (*application.Application, bool) {
	a, actor, ok := p.opened(w, r)
	if ok && !actor.Admin {
		httpjson.WriteError(w, http.StatusForbidden, "Only administrators can promote and roll back releases.")
		return nil, false
	}
	return a, ok
}

func (p *pages) answerRollback(w http.ResponseWriter, r *http.Request, a *application.Application, env string) {
	to := 0
	if text := r.URL.Query().Get("release"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			httpjson.WriteError(w, http.StatusBadRequest, "release is the number of a release")
			return
		}
		to = n
	}
	m, err := apppreview.Rollback(r.Context(), p.previews(), a, env, to)
	answer(w, m, err)
}

// previewWhole answers what rolling an application back would do.
//
// @Summary      What rolling an application back would do
// @Description  What POST /portal/applications/{app}/rollback would change, without changing anything: that of its last environment, or of the whole application when it has none. The answer is that of .../environments/{env}/preview. For administrators.
// @Param        app      path   string   true   "Application name or id"
// @Param        release  query  integer  false  "The release to go back to; the one before by default"
// @Success      200  {object}  apppreview.Move
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/rollback-preview [get]
func (p *pages) previewWhole(w http.ResponseWriter, r *http.Request) {
	if a, ok := p.toMove(w, r); ok {
		p.answerRollback(w, r, a, application.LastName(a))
	}
}
