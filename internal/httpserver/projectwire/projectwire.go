// Package projectwire assembles projects (#2892) from the platform: the
// store, the knowledge pages a project owns, the linked items each kind
// resolves by its own rules, the project scope every knowledge page read
// and every resource claim applies, manage_project, and the portal and
// admin routes.
package projectwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/attributewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/calendarwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/namewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/plannedwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projecteventwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectpagewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectsecretwire"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyassigned"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/conversations"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool/viaportal"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	userdir "github.com/txn2/mcp-data-platform/pkg/user"
)

// Deps is what the routes are mounted with: the portal's and the admin
// API's authentication, the administrator test, and who an admin change is
// recorded as.
type Deps struct {
	Wrap      func(http.Handler) http.Handler
	AdminWrap func(http.Handler) http.Handler
	IsAdmin   func([]string) bool
	Author    func(*http.Request) string
	// WritesKnowledge reports whether someone with these roles edits
	// knowledge pages.
	WritesKnowledge func(roles []string) bool
	// Steps keeps what a person can take back for a few minutes (#3584).
	Steps *undo.Steps
	// Portal is the portal areas a person with these roles opens, read from the
	// tools their personas hold (#3588).
	Portal func(roles []string) persona.PortalAccess
	// Assigned tells people what somebody else assigned to them (#3756), nil for
	// nobody.
	Assigned *notifyassigned.Teller
}

const hoursPerDay = 24

// Mount assembles projects and mounts them: a deployment with no database
// has none.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	wrap, isAdmin := d.Wrap, d.IsAdmin
	if p.DB() == nil {
		return
	}
	reg := p.PersonaRegistry()
	lister := connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: reg, Stored: platform.StoredConnections(p)})
	linkable := newItems(p, lister, isAdmin)
	store := projectstore.New(p.DB())
	svc := &project.Service{
		Repo:   store,
		Record: recorder(p.Audit().Logger()),
		Persona: func(name string) (bool, bool) {
			def, ok := reg.Get(name)
			if !ok {
				return false, false
			}
			return true, def.External
		},
	}
	if pages := p.PortalKnowledgePageStore(); pages != nil {
		svc.Pages = pageStore{store: pages}
	}
	svc.Items = linkable
	linkable.writesKnowledge = d.WritesKnowledge
	linkable.changesProject = func(ctx context.Context, a project.Actor, id string) bool {
		levels, err := svc.AttributeLevels(ctx, a, []string{id})
		return err == nil && levels[id] >= attribute.Write
	}
	svc.Uses = &uses{
		handlers: linkable.handlers, scripts: linkable.scripts, apps: linkable.apps, lineage: lineageReads{db: p.DB()},
		// Every connection of the deployment: which one a use names is a
		// fact about the work; whether the reader may open it is the item
		// read's decision.
		conns: func(ctx context.Context) []connreach.Connection {
			return linkable.reach(ctx, project.Actor{Admin: true})
		},
		toolKind: func(tool string) string {
			if m := p.ToolkitRegistry().GetToolkitForTool(tool); m.Found {
				return m.Kind
			}
			return ""
		},
	}
	finder, secrets := projectsecretwire.New(p, svc)
	projectsecret.Install(finder)
	linkable.secrets = secrets
	reach := newReach(svc)
	// A change to a project or its team drops every replica's held reach:
	// this one's at once, the others' when the notification reaches them (and
	// within reachTTL when it does not).
	record := svc.Record
	svc.Record = func(ctx context.Context, a project.Actor, action, id string, detail map[string]any) {
		reach.forget()
		announce(ctx, p.DB())
		if record != nil {
			record(ctx, a, action, id, detail)
		}
	}
	listen(p.Config().Database.DSN, reach)
	// A site grant to a project's team (#2910): the access check reads the
	// team through this reader, and the grant goes with the link.
	teams := siteTeams{svc: svc, reg: reg}
	teamgrant.Install(teams)
	siteteam.Install(teams)
	sites := sitestore.New(p.DB())
	siteAccess := &siteteam.Service{
		Sites: &sitesvc.Service{Store: sites}, Store: sites, SiteAudit: siteAudit(p.Audit().Logger()), Changes: (&sitehistory.Store{DB: p.DB()}).Record,
	}
	svc.Unlinked = unlinkedSites(siteAccess)
	knowledgepage.SetProjectScope(pageScope(reg, isAdmin, reach))
	resource.InstallProjectFolderRule(folderRule(reg, reach))
	accessreqwire.InstallTeams(&fileTeams{reach: reach, svc: svc})
	libscope.InstallProjects(projectExists(svc.Repo))
	linkfilter.Install(listFilter(svc, reg, isAdmin))
	linkfilter.InstallRows(rowsOf(svc, reg, isAdmin))
	linkfilter.InstallItems(func(ctx context.Context, kind string, ids []string) (map[string]project.Item, error) {
		a, ok := actorOf(ctx, reg, isAdmin)
		if !ok {
			return map[string]project.Item{}, nil
		}
		if kind == attribute.KindProject {
			return openedProjects(ctx, svc, a, ids)
		}
		return linkable.Resolve(ctx, a, kind, ids)
	})
	linkfilter.InstallTrees(func(ctx context.Context) ([][]project.Ref, error) {
		a, ok := actorOf(ctx, reg, isAdmin)
		if !ok {
			return nil, nil
		}
		trees, err := svc.Trees(ctx, a, true)
		if err != nil {
			return nil, fmt.Errorf("reading the projects a list is filtered by: %w", err)
		}
		return trees, nil
	})
	history := &timeline.Service{
		Projects: svc, Histories: linkable, DB: p.DB(), RunsKeptDays: int(p.Config().Scripts.RunRetention().Hours() / hoursPerDay),
		Names: userdir.NewPostgresStore(p.DB()).Names, Why: why, Discussions: discusses(d.Portal),
	}
	caller := func(ctx context.Context) (project.Actor, bool) { return actorOf(ctx, reg, isAdmin) }
	external := func(ctx context.Context, email string) bool { return externalAddress(ctx, p, reg, email) }
	works := work(p, svc, reg, isAdmin)
	works.Assigned = assigning(d.Assigned)
	namewire.Add(p, namewire.Deps{
		Projects: svc, Work: works, Portal: d.Portal, External: external, SiteActor: siteActor,
		Actor: func(c knowledge.Caller) project.Actor { return callerActor(c, reg) },
	})
	undoNew, undoArchive := workUndo(works, svc, d.Steps, caller)
	logs := logsOf(p, svc, works.Team, linkable.connectionVisible)
	history.Logs = logs
	reports := reportsOf(logs, works, reg, d.Steps, caller)
	plans := plannedwire.New(p, svc, d.Steps, caller)
	(&projecttool.Tool{
		Work:       works,
		Archive:    &workarchive.Service{DB: p.DB(), Work: works},
		Logs:       reports.commands(p.Config().Portal.PublicBaseURL, works.KindOf),
		Service:    svc,
		Secrets:    finder,
		Timeline:   plans.Ahead(history),
		Actor:      func(ctx context.Context) project.Actor { a, _ := actorOf(ctx, reg, isAdmin); return a },
		External:   external,
		CountFiles: countFiles(p.ResourceStore()),
		PortalBase: p.Config().Portal.PublicBaseURL,
		// What the portal does, by its own routes and rules (#3742).
		Via: &viaportal.Commands{
			Portal: portalcall.Client{Handler: mux},
			ThreadOf: func(ctx context.Context, comment string) (string, error) {
				return conversations.ThreadOf(ctx, p.DB(), comment)
			},
			RemovedEntry: logs.PutsBack, Work: works, Pages: svc, PortalBase: p.Config().Portal.PublicBaseURL,
		},
	}).Register(p.MCPServer())
	api := &projecthttp.API{
		Service:  svc,
		Secrets:  finder,
		Timeline: history,
		Work:     works,
		UndoNew:  undoNew, UndoArchive: undoArchive,
		Actor: func(r *http.Request) (project.Actor, bool) { return actorOf(r.Context(), reg, isAdmin) },
		External: func(r *http.Request, email string) bool {
			return external(r.Context(), email)
		},
		Connections: func(r *http.Request, a project.Actor) []project.Item { return linkable.connections(r.Context(), a) },
		WebhookSources: func(r *http.Request, a project.Actor) []project.Item {
			return linkable.webhookSources(r.Context(), a)
		},
	}
	api.Register(mux, wrap)
	attributewire.Mount(mux, svc, attributesOf(p, svc, linkable), attributewire.Routes{
		Wrap: wrap, AdminWrap: d.AdminWrap, Author: d.Author,
		Search: p.KnowledgeRouter(), PortalBase: strings.TrimRight(p.Config().Portal.PublicBaseURL, "/"),
		Actor: caller,
	})
	logs.Attributes = svc.Attributes
	works.Attributes = &workattr.Service{Attributes: svc.Attributes, Logged: logs.LoggedEach}
	reports.mount(mux, d, caller)
	projectpagewire.Mount(mux, p, wrap, projectpagewire.Deps{
		Service: svc, Store: store, External: external, Work: works, Links: takenOut(p.DB(), svc, d.Steps, caller, siteAccess),
		Pages: ownPages(p, svc, d.Steps, caller), Discusses: discusses(d.Portal),
		Actor: caller,
	})
	calendarwire.Mount(mux, p, wrap, works, caller)
	plans.Mount(mux, wrap)
	projecteventwire.Mount(mux, p, projecteventwire.Deps{ // what happens in a project starts an automation (#3740)
		Wrap: wrap, Projects: svc, Items: linkable, Logs: logs, Discusses: discusses(d.Portal), Actor: caller, IsAdmin: isAdmin,
		Person: func(email string, roles []string) project.Actor { return personOf(email, roles, reg) },
	})
	slog.Info("Projects enabled on /api/v1/portal/projects and manage_project")
}

// attributesOf is what the attributes of p's items are assembled from: each
// kind's own rule, a project's being its team's.
func attributesOf(p *platform.Platform, svc *project.Service, linkable *items) attributewire.Deps {
	rules := linkable.rules()
	rules[attribute.KindProject] = svc.AttributeLevels
	workRules(rules, p.DB(), svc.AttributeLevels)
	audited := recorderOf(p.Audit().Logger(), attributesTool)
	return attributewire.Deps{
		DB: p.DB(), Secrets: secretscan.Detector{Known: platformfeedbackwire.KnownValues(p)}, Record: audited,
		Person: people.NewStore(p.DB()).Exists,
		Left: func(email string) bool {
			svc := peoplewire.Service(p)
			return svc != nil && svc.Resolver.NoAccess(svc.Resolver.RecordOf(email))
		},
		Rules:             attributewire.Rules{ByKind: rules, Projects: svc.EveryID},
		ConnectionVisible: linkable.connectionVisible,
	}
}

// pageScope is the project pages a caller reads: the one project the service
// authorized a call for, every project for an administrator and for a call
// with no persona-resolved identity (an internal read), none for a person of
// an external persona, and otherwise the projects their team roles reach.
func pageScope(reg *persona.Registry, isAdmin func([]string) bool, r *reach) func(context.Context) knowledgepage.ProjectAccess {
	projects := projectScope(reg, isAdmin, r)
	return func(ctx context.Context) knowledgepage.ProjectAccess {
		in := projects(ctx)
		in.Person, in.Chats = access.InPerson(ctx), portalperm.ShowsChats(ctx)
		return in
	}
}

func projectScope(reg *persona.Registry, isAdmin func([]string) bool, r *reach) func(context.Context) knowledgepage.ProjectAccess {
	return func(ctx context.Context) knowledgepage.ProjectAccess {
		if id := authorizedFor(ctx); id != "" {
			return knowledgepage.ProjectAccess{Projects: []string{id}, Writes: []string{id}}
		}
		a, ok := actorOf(ctx, reg, isAdmin)
		if !ok || a.Admin {
			return knowledgepage.ProjectAccess{All: true}
		}
		if a.External {
			return knowledgepage.ProjectAccess{Projects: []string{}}
		}
		in, err := r.of(ctx, a.Email, a.Personas)
		return knowledgepage.ProjectAccess{Projects: in.Read, Writes: in.Write, Leads: in.Lead, Err: err}
	}
}

// folderRule is the project folders a person reads and writes: none for a
// person of an external persona, else their team's.
func folderRule(reg *persona.Registry, r *reach) func(address string, personas []string) (read, write []string) {
	return func(address string, personas []string) (read, write []string) {
		if externalPersonas(reg, personas) {
			return nil, nil
		}
		in, _ := r.of(context.Background(), address, personas) // logged; no folder is theirs then
		return in.Read, in.Write
	}
}

// projectExists looks a project up by its id, for a file filed in its folder.
func projectExists(repo project.Repo) func(ctx context.Context, id string) (bool, error) {
	return func(ctx context.Context, id string) (bool, error) {
		_, err := repo.Get(ctx, id)
		if errors.Is(err, project.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
}

// countFiles counts what a project's Resources folder holds, nil with no
// resource library.
func countFiles(store resource.Store) func(ctx context.Context, projectID string) (int, error) {
	if store == nil {
		return nil
	}
	return func(ctx context.Context, projectID string) (int, error) {
		_, total, err := store.List(ctx, resource.Filter{
			Scopes: []resource.ScopeFilter{{Scope: resource.ScopeProject, ScopeID: projectID}}, Limit: 1,
		})
		return total, err
	}
}

// actorOf is the caller on ctx: an MCP tool call's, else a portal request's.
// A caller with no persona-resolved identity reads as no actor. A portal request
// a tool made for them is an agent's: that tool call is what the audit log has.
func actorOf(ctx context.Context, reg *persona.Registry, isAdmin func([]string) bool) (project.Actor, bool) {
	var email, subject string
	var roles []string
	var admin bool
	switch {
	case middleware.GetPlatformContext(ctx) != nil:
		pc := middleware.GetPlatformContext(ctx)
		email, subject = pc.ActingPerson()
		roles, admin = pc.Roles, pc.IsAdmin
	case access.GetUser(ctx) != nil:
		u := access.GetUser(ctx)
		email, subject, roles = u.Email, u.UserID, u.Roles
		admin = isAdmin != nil && isAdmin(roles)
	default:
		return project.Actor{}, false
	}
	a := project.Actor{Email: strings.ToLower(email), Admin: admin, Agent: selfcall.ByTool(ctx), Personas: []string{}, Subject: subject, Roles: roles}
	if reg != nil {
		for _, per := range reg.HeldForRoles(roles) {
			a.Personas = append(a.Personas, per.Name)
			a.External = a.External || per.External
		}
	}
	return a, true
}

// openedProjects is the projects among ids that a sees, archived ones too
// (#3654).
func openedProjects(ctx context.Context, svc *project.Service, a project.Actor, ids []string) (map[string]project.Item, error) {
	all, err := svc.List(ctx, a, project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, fmt.Errorf("reading the projects a person sees: %w", err)
	}
	out := map[string]project.Item{}
	for _, p := range all {
		if slices.Contains(ids, p.ID) {
			out[p.ID] = project.Item{Kind: attribute.KindProject, ID: p.ID, Name: p.Name, Path: "/portal/projects/" + p.ID, Facts: map[string]any{factUpdatedAt: p.UpdatedAt}}
		}
	}
	return out, nil
}

// externalAddress reports whether the person with this address has signed
// in with roles resolving to an external persona. A person who never signed
// in is not known to be external; their address is refused at sign-in if
// their roles turn out external, since a team names nothing they can reach
// beyond what their persona already allows.
func externalAddress(ctx context.Context, p *platform.Platform, reg *persona.Registry, email string) bool {
	if reg == nil || p.DB() == nil {
		return false
	}
	sets, err := externalfiles.NewStore(p.DB()).RolesOf(ctx, email)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(sets, reg.IsExternalRoles)
}

// externalPersonas reports whether any of the personas is external.
func externalPersonas(reg *persona.Registry, names []string) bool {
	if reg == nil {
		return false
	}
	return slices.ContainsFunc(names, func(n string) bool { per, ok := reg.Get(n); return ok && per.External })
}

// recorder writes a portal change to the audit log; a manage_project call is
// audited by the tool-call middleware already. The detail names members and
// items.
func recorder(log middleware.AuditLogger) project.Recorder {
	record := recorderOf(log, projecttool.ToolName)
	return func(ctx context.Context, actor project.Actor, action, projectID string, detail map[string]any) {
		params := map[string]any{"project": projectID}
		maps.Copy(params, detail)
		record(ctx, actor, action, params)
	}
}

// attributesTool is what a change to an item's attributes made in the portal
// is audited as.
const attributesTool = "attributes"

// recorderOf writes a portal change to the audit log as a call of tool; a
// tool's own call is audited by the tool-call middleware.
func recorderOf(log middleware.AuditLogger, tool string) func(ctx context.Context, actor project.Actor, action string, detail map[string]any) {
	return func(ctx context.Context, actor project.Actor, action string, detail map[string]any) {
		if log == nil || actor.Agent {
			return
		}
		params := map[string]any{"action": action}
		maps.Copy(params, detail)
		ev := middleware.AuditEvent{
			ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, ToolkitKind: "portal",
			Source: "portal", Transport: "http", Authorized: true, Success: true,
			UserID: actor.Email, UserEmail: actor.Email, Parameters: params,
		}
		if err := log.Log(ctx, ev); err != nil {
			slog.WarnContext(ctx, "portal change audit failed", "tool", tool, "action", action, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
		}
	}
}

// reach caches each person's project reach for a few seconds: every
// knowledge page read and resource listing asks it.
type reach struct {
	svc  reacher
	mu   sync.Mutex
	held map[string]reachEntry
}

type reachEntry struct {
	project.Folders
	at time.Time
}

const reachTTL = 5 * time.Second

// maxHeld is how many people's reach a replica holds before it starts over.
const maxHeld = 4096

// reacher answers the projects a person reads and writes (project.Service).
type reacher interface {
	Reach(ctx context.Context, email string, personas []string) (project.Folders, error)
}

func newReach(svc reacher) *reach { return &reach{svc: svc, held: map[string]reachEntry{}} }

// Changed is the channel a change to a project or a team is announced on.
const Changed = "projects_changed"

// announce tells every replica a project or a team changed.
func announce(ctx context.Context, db *sql.DB) {
	if _, err := db.ExecContext(context.WithoutCancel(ctx), "SELECT pg_notify($1, '')", Changed); err != nil {
		slog.WarnContext(ctx, "projects: change not announced; other replicas see it within seconds",
			"error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}

// listen drops r's held reach on every announced change, for the life of the
// process; with no DSN the held reach only expires.
func listen(dsn string, r *reach) {
	if dsn == "" {
		return
	}
	l := pglisten.New(dsn, Changed, r)
	go func() {
		if err := l.Start(context.Background()); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Warn("projects: not told of other replicas' changes; held reach expires within seconds",
				"error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
		}
	}()
}

// Notify drops every held reach; the listener calls it on every change.
func (r *reach) Notify() { r.forget() }

// forget drops every held reach, after a change to a project or a team.
func (r *reach) forget() {
	r.mu.Lock()
	r.held = map[string]reachEntry{}
	r.mu.Unlock()
}

// of is the projects a person reaches, held for a few seconds. An error is
// logged, and comes with none.
func (r *reach) of(ctx context.Context, email string, personas []string) (project.Folders, error) {
	key := strings.ToLower(email) + "\x00" + strings.Join(personas, "\x00")
	r.mu.Lock()
	if e, ok := r.held[key]; ok && time.Since(e.at) < reachTTL {
		r.mu.Unlock()
		return e.Folders, nil
	}
	r.mu.Unlock()
	in, err := r.svc.Reach(ctx, email, personas)
	if err != nil {
		slog.WarnContext(ctx, "project reach failed", "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
		return project.Folders{Read: []string{}, Write: []string{}, Lead: []string{}}, fmt.Errorf("reading a person's projects: %w", err)
	}
	r.mu.Lock()
	if len(r.held) > maxHeld {
		r.held = map[string]reachEntry{}
	}
	r.held[key] = reachEntry{Folders: in, at: time.Now()}
	r.mu.Unlock()
	return in, nil
}

// why says why a run failed, as far as the reader may know it.
func why(admin bool, trigger, cause, text string) string {
	f := runfact.For(admin, trigger, cause, text)
	if f.Withheld {
		return f.Reason + " " + f.Advice
	}
	return f.Reason
}

// listFilter answers each kind's list tool which items a project holds
// (#2990), for the caller of the tool call, refusing as manage_project does.
func listFilter(svc *project.Service, reg *persona.Registry, isAdmin func([]string) bool) linkfilter.Source {
	return func(ctx context.Context, id, kind string, sub bool) ([]string, error) {
		a, ok := actorOf(ctx, reg, isAdmin)
		if !ok {
			return nil, &project.RefusedError{Msg: projecttool.Message(project.ErrNotFound, id)}
		}
		ids, err := svc.LinkedIDs(ctx, a, id, kind, sub)
		if err != nil {
			return nil, &project.RefusedError{Msg: projecttool.Message(err, id)}
		}
		return ids, nil
	}
}
