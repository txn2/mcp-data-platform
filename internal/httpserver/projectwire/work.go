package projectwire

import (
	"context"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/loghttp"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/internal/project/worksearch"
	"github.com/txn2/mcp-data-platform/internal/project/workundo"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	userdir "github.com/txn2/mcp-data-platform/pkg/user"
)

// work assembles a project's epics and work items (#3259, #3261) and adds them
// to search as the work source.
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

// logsTool is what a change to a log, or to an entry of one, made in the portal
// is kept in the audit log as.
const logsTool = "logs"

// logsOf assembles the logs of projects and their work (#3712). Its budgets are
// the attributes of svc, given to it once those are assembled.
func logsOf(
	p *platform.Platform, svc *project.Service, team func(ctx context.Context, projectID, email string) bool,
	visible func(ctx context.Context, a project.Actor, name string) bool,
) *worklog.Service {
	secrets := secretscan.Detector{Known: platformfeedbackwire.KnownValues(p)}
	record := recorderOf(p.Audit().Logger(), logsTool)
	return &worklog.Service{
		DB: p.DB(), Projects: svc, Team: team, Secrets: secrets, Record: record,
		Names: userdir.NewPostgresStore(p.DB()).Names, Zone: outsidebrand.Zone(p),
		Logs: &logdef.Service{DB: p.DB(), Record: func(ctx context.Context, who attribute.Who, action string, detail map[string]any) {
			record(ctx, project.Actor(who), action, detail)
		}},
		Fields: &attribute.Service{
			Repo: attrstore.Logs(p.DB()), Logs: true, Secrets: secrets, Person: people.NewStore(p.DB()).Exists,
			ConnectionVisible: func(ctx context.Context, who attribute.Who, name string) bool {
				return visible(ctx, project.Actor(who), name)
			},
		},
	}
}

// logCommands is the logs as manage_project answers them.
func logCommands(
	logs *worklog.Service, base string, named func(ctx context.Context, a project.Actor, ref, in string) (kind, id string, err error),
) *logtool.Tool {
	return &logtool.Tool{Entries: logs, Reports: &logreport.Service{Entries: logs}, Named: named, PortalBase: base}
}

// mountLogs serves the logs.
func mountLogs(mux *http.ServeMux, logs *worklog.Service, d Deps, caller func(context.Context) (project.Actor, bool)) {
	(&loghttp.API{
		Entries: logs, Reports: &logreport.Service{Entries: logs}, Author: d.Author,
		Actor: func(r *http.Request) (project.Actor, bool) { return caller(r.Context()) },
	}).Register(mux, d.Wrap, d.AdminWrap)
}
