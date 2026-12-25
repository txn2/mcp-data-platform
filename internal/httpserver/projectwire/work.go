package projectwire

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worksearch"
	"github.com/txn2/mcp-data-platform/internal/project/workundo"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// work assembles a project's epics and work items (#3259, #3261) and adds them
// to search as the work source, which answers only a search that names it.
func work(p *platform.Platform, svc *project.Service, reg *persona.Registry, isAdmin func([]string) bool) *workitem.Service {
	people := externalfiles.NewStore(p.DB())
	team := teamJudge{opens: svc.Opens, rolesOf: people.RolesOf, reg: reg, isAdmin: isAdmin}
	w := &workitem.Service{
		DB: p.DB(), Projects: svc, Team: team.opensAs,
		Secrets: secretscan.Detector{Known: platformfeedbackwire.KnownValues(p)},
	}
	p.KnowledgeRouter().Add(&worksearch.Searcher{
		Service: w, PortalBase: p.Config().Portal.PublicBaseURL,
		Actor: func(c knowledge.Caller) project.Actor { return callerActor(c, reg) },
	})
	return w
}

// workUndo is what takes back work made or archived in the portal a moment ago
// (#3318), registered with steps.
func workUndo(w *workitem.Service, svc *project.Service, steps *undo.Steps, caller func(context.Context) (project.Actor, bool)) (*workundo.Service, *workarchive.Undo) {
	made := &workundo.Service{DB: w.DB, Projects: svc, Steps: steps, Actor: caller}
	made.Register()
	archived := &workarchive.Undo{Steps: steps, Actor: caller}
	archived.Register(&workarchive.Service{DB: w.DB, Work: w})
	return made, archived
}

// teamJudge decides whether a person who is not the caller can open a project.
type teamJudge struct {
	opens   func(ctx context.Context, actor project.Actor, id string) bool
	rolesOf func(ctx context.Context, email string) ([][]string, error)
	reg     *persona.Registry
	isAdmin func([]string) bool
}

// opensAs reports whether the person with an address can open a project,
// judged as they would be if they signed in now: by each set of roles the
// known-users directory holds for them, or by their address alone when it
// holds none. An external persona is refused, as on a team.
func (j teamJudge) opensAs(ctx context.Context, projectID, email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	sets, err := j.rolesOf(ctx, email)
	if err != nil {
		return false
	}
	if len(sets) == 0 {
		sets = [][]string{nil}
	}
	for _, roles := range sets {
		a := personOf(email, roles, j.reg)
		a.Admin = j.isAdmin != nil && j.isAdmin(roles)
		if (!a.External || a.Admin) && j.opens(ctx, a, projectID) {
			return true
		}
	}
	return false
}

// personOf is a person with an address and roles, as a project reads them.
func personOf(email string, roles []string, reg *persona.Registry) project.Actor {
	a := project.Actor{Email: strings.ToLower(strings.TrimSpace(email)), Personas: []string{}, Roles: roles}
	if reg != nil {
		for _, per := range reg.HeldForRoles(roles) {
			a.Personas = append(a.Personas, per.Name)
			a.External = a.External || per.External
		}
	}
	return a
}

// callerActor is the person a search is made for: the one an agent acts for
// when it acts for someone.
func callerActor(c knowledge.Caller, reg *persona.Registry) project.Actor {
	email := c.Email
	if c.OnBehalfOf != "" {
		email = c.OnBehalfOf
	}
	a := personOf(email, c.Roles, reg)
	a.Admin, a.Subject = c.IsAdmin, c.UserID
	return a
}
