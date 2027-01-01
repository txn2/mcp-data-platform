package apppages

import (
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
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
	// Approved is the promotion into this environment that an administrator
	// approved and that was not made yet, for the owner who asked (#3753).
	Approved *approvedMove `json:"approved,omitempty"`
}

// approvedMove is an approved request of the owner. It lets them promote
// Release once, while nothing else changed since.
type approvedMove struct {
	ID      string    `json:"id" example:"apr_1f3a..."`
	Release int       `json:"release" example:"15"`
	By      string    `json:"by" example:"admin@example.com"`
	At      time.Time `json:"at"`
}

type environments struct {
	Environments []environment `json:"environments"`
}

// facts answers what put each environment where it is.
//
// @Summary      What the environments of an application run, and since when
// @Description  For each environment, in promotion order: who put its release there and when (moved), how many releases it is behind the environment before it, the release a promotion would bring, the environments it shares its tables with, the addresses people open it at, the last migration when it failed there (failed, without what the database said), a move that waits for a person (waiting: an assistant's, or the owner's promotion), the promotion an administrator approved for the owner and that was not made yet (approved), and the connections its variables name. connections is null, waiting and approved are left out and a failed migration has no name for a caller who is not the owner or an administrator. The rest of an environment is in GET /portal/applications/{app}. Readable by everyone signed in.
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
		if ok := p.Service.ApprovedPromotion(r.Context(), actor, a, f.Name); ok != nil {
			e.Approved = &approvedMove{ID: ok.ID, Release: ok.Release, By: ok.By, At: ok.At}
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
// @Description  What POST .../promote from this environment, or POST .../rollback of it, would change, without changing anything: the migrations it applies or takes back (kept says why a rollback takes none back, shared_with that other environments use the tables so none is), the automations and pages that go to another version, the sites that move with it, and, for a rollback of the last environment, the number it is recorded as. same is true when only the number of the release changes. For administrators, and for the owner in the first environment of two or more, who rolls it back and asks for the promotion out of it (#3753).
// @Param        app      path   string   true   "Application name or id"
// @Param        env      path   string   true   "The environment to promote from, or to roll back"
// @Param        action   query  string   true   "promote or rollback"
// @Param        release  query  integer  false  "For a rollback: the release to go back to; the one before by default. For a promotion: the release that was approved; the one the environment runs by default"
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
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	env := r.PathValue("env")
	switch r.URL.Query().Get("action") {
	case "promote":
		answerMove(w, r, appsvc.MayPromote(actor, env)(a), func(release int) (*apppreview.Move, error) {
			return apppreview.Promote(r.Context(), p.previews(), a, env, release)
		})
	case "rollback":
		answerMove(w, r, appsvc.MayRollBack(actor, env)(a), func(release int) (*apppreview.Move, error) {
			return apppreview.Rollback(r.Context(), p.previews(), a, env, release)
		})
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "action is promote or rollback")
	}
}

// answerMove answers what a move with the release the request names would do,
// 0 for none, or refused, why its caller may neither make it nor ask for it.
func answerMove(w http.ResponseWriter, r *http.Request, refused error, move func(release int) (*apppreview.Move, error)) {
	if refused != nil {
		answer(w, nil, refused)
		return
	}
	release := 0
	if text := r.URL.Query().Get("release"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			httpjson.WriteError(w, http.StatusBadRequest, "release is the number of a release")
			return
		}
		release = n
	}
	m, err := move(release)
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
	a, actor, ok := p.opened(w, r)
	if !ok {
		return
	}
	answerMove(w, r, appsvc.MayRollBack(actor, "")(a), func(release int) (*apppreview.Move, error) {
		return apppreview.Rollback(r.Context(), p.previews(), a, application.LastName(a), release)
	})
}
