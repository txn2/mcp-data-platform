package projectwire

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectpagewire"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyassigned"
	"github.com/txn2/mcp-data-platform/internal/notification/notifybudget"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/loghttp"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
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
	who, err := j.as(ctx, email)
	return err == nil && slices.ContainsFunc(who, func(a project.Actor) bool { return j.opens(ctx, a, projectID) })
}

// as is the person with an address by each set of roles they hold, without the
// ones that make them external.
func (j teamJudge) as(ctx context.Context, email string) ([]project.Actor, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	sets, err := j.rolesOf(ctx, email)
	if err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		sets = [][]string{nil}
	}
	out := make([]project.Actor, 0, len(sets))
	for _, roles := range sets {
		a := personOf(email, roles, j.reg)
		a.Admin = j.isAdmin != nil && j.isAdmin(roles)
		if !a.External || a.Admin {
			out = append(out, a)
		}
	}
	return out, nil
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

// reporting is the logs with what reads them and the work items as reports.
type reporting struct {
	logs    *worklog.Service
	reports *logreport.Service
	saved   *savedreport.Service
}

// reportsOf assembles the reports over logs and work items (#3714, #3739), and
// registers what takes back a deleted entry or a deleted report.
func reportsOf(logs *worklog.Service, works *workitem.Service, reg *persona.Registry, steps *undo.Steps, caller func(context.Context) (project.Actor, bool)) *reporting {
	r := &reporting{
		logs: logs, reports: &logreport.Service{Entries: logs, Items: &worklist.Service{DB: works.DB, Work: works}},
		saved: &savedreport.Service{Entries: logs, MayShare: mayShare(reg)},
	}
	logs.RegisterUndo(steps, caller)
	r.saved.RegisterUndo(steps, caller)
	return r
}

// mayShare decides whether a person shares what they have saved (#2241): the
// persona their roles resolve to has to let them. nil with no registry, which
// lets everyone.
func mayShare(reg *persona.Registry) func(project.Actor) bool {
	if reg == nil {
		return nil
	}
	return func(a project.Actor) bool {
		per, ok := reg.GetForRoles(a.Roles)
		return ok && per.SharingAllowed()
	}
}

// commands is the logs as manage_project answers them.
func (r *reporting) commands(base string, named func(ctx context.Context, a project.Actor, ref, in string) (kind, id string, err error)) *logtool.Tool {
	return &logtool.Tool{Entries: r.logs, Reports: r.reports, Saved: r.saved, Named: named, PortalBase: base}
}

// mount serves the logs.
func (r *reporting) mount(mux *http.ServeMux, d Deps, caller func(context.Context) (project.Actor, bool)) {
	(&loghttp.API{
		Entries: r.logs, Reports: r.reports, Saved: r.saved, Author: d.Author,
		Actor: func(r *http.Request) (project.Actor, bool) { return caller(r.Context()) },
	}).Register(mux, d.Wrap, d.AdminWrap)
}

// As is the person at an address by each set of roles they hold, as they would be if
// they signed in now, for who judges somebody other than the caller.
func As(p *platform.Platform) func(ctx context.Context, email string) ([]project.Actor, error) {
	reg := p.PersonaRegistry()
	return teamJudge{rolesOf: externalfiles.NewStore(p.DB()).RolesOf, reg: reg, isAdmin: reg.AdminRule(p.Config().Admin.Persona)}.as
}

// byPlatform is who the platform's own act is audited as.
const byPlatform = "platform"

// BudgetNotices is what tells people that a budget of a project reached a
// percentage (#3738), and the automations that run for it (#3740), who are told
// where notifications are off too. It is nil for a server without a database. It
// judges every email about a budget, so it is made before the first is sent.
func BudgetNotices(p *platform.Platform, notify *notifydelivery.Handle) *notifybudget.Teller {
	if p == nil || p.DB() == nil {
		return nil
	}
	svc := &project.Service{Repo: projectstore.New(p.DB())}
	logs := logsOf(p, svc, nil, func(context.Context, project.Actor, string) bool { return false })
	logs.Attributes = &attribute.Service{Repo: attrstore.New(p.DB())}
	record := recorderOf(p.Audit().Logger(), logsTool)
	teller := &notifybudget.Teller{
		DB: p.DB(), Logs: logs, Leads: svc.LeadLines, People: projectpagewire.Directory(p), As: As(p),
		Notify: notify.Enqueuer(), BaseURL: p.Config().Portal.PublicBaseURL,
		Record: func(ctx context.Context, detail map[string]any) {
			record(ctx, project.Actor{Email: byPlatform}, "tell_budget", detail)
		},
	}
	notify.TellOnly(teller.MayRead)
	return teller
}

// AssignedNotices is what tells people that somebody else assigned work to them
// (#3756), nil for a server without a database. It judges every email about such
// work, so it is made before the first is sent.
func AssignedNotices(p *platform.Platform, notify *notifydelivery.Handle) *notifyassigned.Teller {
	if p == nil || p.DB() == nil {
		return nil
	}
	teller := &notifyassigned.Teller{
		DB: p.DB(), Projects: &project.Service{Repo: projectstore.New(p.DB())}, As: As(p),
		Notify: notify.Enqueuer(), BaseURL: p.Config().Portal.PublicBaseURL,
	}
	notify.TellOnly(teller.MayTell)
	return teller
}

// assigning is how the work service tells people of what is assigned to them.
func assigning(t *notifyassigned.Teller) func(ctx context.Context, by string, addresses []string) (workitem.Told, error) {
	if t == nil {
		return nil
	}
	return func(ctx context.Context, by string, addresses []string) (workitem.Told, error) {
		return t.Ready(ctx, by, addresses)
	}
}
