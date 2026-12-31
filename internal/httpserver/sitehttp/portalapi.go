package sitehttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/branchhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/capturehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/certhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/comparehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/dnshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/exporthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/pageshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/pathcheckhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/tilehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/typecheckhttp"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/reqlog"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitenames"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/siteshared"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

const (
	portalSites  = "/api/v1/portal/sites"
	paramSite    = "site"
	paramEmail   = "email"
	paramEnv     = "environment"
	maxBody      = 64 << 10
	pathSite     = portalSites + "/{site}"
	claimUnverif = "email_verified"
)

// Sharer emails someone that a site was shared with them; nil sends nothing.
type Sharer interface {
	Notify(ctx context.Context, recipient, category string, p notification.Payload) (bool, error)
}

// PortalDeps is what the portal routes act through.
type PortalDeps struct {
	Runtime *sitewire.Runtime
	// Persona is the caller's resolved persona, nil for none.
	Persona func(roles []string) *portal.PersonaInfo
	IsAdmin func(roles []string) bool
	// Audit records each write; nil records none.
	Audit audit.Logger
	// Sharer emails a person a site was shared with; nil sends nothing.
	Sharer Sharer
	// Forms lists the endpoints that are forms; nil offers none.
	Forms func(ctx context.Context) ([]string, error)
	// Personas lists every persona an environment can be shared with; nil
	// offers none.
	Personas func() []string
	// Steps keeps what a change replaced, to take it back; nil keeps nothing.
	Steps *undo.Steps
	DB    *sql.DB
	// Directory reads everyone who has signed in, with their personas, and
	// Administers whether a persona administers the platform.
	Directory   roster.Read
	Administers func(persona string) bool
}

type portalAPI struct{ d PortalDeps }

// PortalRegistrar registers the portal's Sites routes; nil where the deployment
// has no sites.
func PortalRegistrar(d PortalDeps) func(*http.ServeMux) {
	if d.Runtime == nil {
		return nil
	}
	return func(mux *http.ServeMux) { (&portalAPI{d: d}).register(mux) }
}

func (a *portalAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/portal/application-addresses/{name}", a.applicationAddresses)
	mux.HandleFunc("GET "+portalSites, a.list)
	mux.HandleFunc(siteshared.Route, siteshared.Handler(a.d.Runtime.Store, a.svc().Addressing, func(w http.ResponseWriter, r *http.Request) (siteshared.Reader, bool) {
		c, _, ok := a.who(w, r)
		if !ok {
			return siteshared.Reader{}, false
		}
		external := !c.actor.Admin && c.info != nil && c.info.Portal.External
		return siteshared.Reader{Actor: c.actor, Told: func(address string) string { return access.Told(external, address, c.actor.Email) }}, true
	}))
	mux.HandleFunc("POST "+portalSites, a.create)
	mux.HandleFunc("POST "+portalSites+"/check-name", a.checkName)
	mux.HandleFunc("GET "+pathSite, a.get)
	mux.HandleFunc("PATCH "+pathSite, a.update)
	mux.HandleFunc("DELETE "+pathSite, a.remove)
	mux.HandleFunc("GET "+pathSite+"/releases", a.releases)
	mux.HandleFunc("GET "+pathSite+"/releases/{number}", a.release)
	exporthttp.Register(mux, exporthttp.Deps{Exports: func() exporthttp.Exporter { return exporthttp.Of(a.d.Runtime.Exports) }, Who: a.teamCaller, Fail: fail})
	typecheckhttp.Register(mux, typecheckhttp.Deps{Site: a.typecheckSite, Queue: a.d.Runtime.Typechecks, Releases: a.svc(), Fail: fail})
	capturehttp.Register(mux, capturehttp.Deps{Capturer: a.d.Runtime.Captures, Fail: fail, Who: a.actorOf})
	dnshttp.Register(mux, dnshttp.Deps{Service: a.svc(), Who: a.teamCaller, Fail: fail})
	certhttp.Register(mux, certhttp.Deps{Certificates: func() *sitecert.Service { return a.d.Runtime.Certificates }, Service: a.svc(), Belongs: a.belongs, Who: a.teamCaller, Fail: fail})
	pathcheckhttp.Register(mux, pathcheckhttp.Deps{Checker: a.d.Runtime.Paths, Fail: fail, Who: a.actorOf})
	if b := a.d.Runtime.Branches; b != nil {
		branchhttp.Register(mux, branchhttp.Deps{Branches: b, Fail: fail, Who: a.teamCaller, Names: func(ctx context.Context, emails []string) (map[string]string, error) {
			return sitenames.Of(ctx, a.d.Runtime.People, emails)
		}})
	}
	if a.d.Runtime.Teams != nil {
		teamhttp.Register(mux, teamhttp.Deps{Teams: a.d.Runtime.Teams, Fail: fail, Who: a.teamCaller})
	}
	comparehttp.Register(mux, comparehttp.Deps{Files: a.svc(), Pages: a.d.Runtime.Compare, Fail: fail, Who: a.actorOf})
	mux.HandleFunc("GET "+pathSite+"/deployments", a.deployments)
	mux.HandleFunc("GET "+pathSite+"/traffic", a.traffic)
	mux.HandleFunc("POST "+pathSite+"/publish", a.publish)
	mux.HandleFunc("POST "+pathSite+"/copy", a.copySite)
	mux.HandleFunc("GET "+pathSite+"/forms", a.forms)
	mux.HandleFunc("GET "+pathSite+"/jobs", a.jobs)
	mux.HandleFunc("GET "+pathSite+"/jobs/{id}", a.job)
	mux.HandleFunc("POST "+pathSite+"/jobs/{id}/stop", a.stopJob)
	mux.HandleFunc("POST "+pathSite+"/promote", a.promote)
	mux.HandleFunc("POST "+pathSite+"/rollback", a.rollback)
	mux.HandleFunc("PUT "+pathSite+"/environments/{name}", a.setEnvironment)
	tilehttp.Register(mux, tilehttp.Deps{Look: a.lookAt, Fail: fail, Tiles: func() *sitetile.Store { return a.d.Runtime.Tiles }, Objects: a.svc().Objects, Bucket: a.svc().Bucket, Draws: a.d.Runtime.Captures.Draws})
	mux.HandleFunc("DELETE "+pathSite+"/environments/{name}", a.removeEnvironment)
	mux.HandleFunc("PUT "+pathSite+"/main-environment", a.setMainEnvironment)
	mux.HandleFunc("POST "+pathSite+"/domains", a.addDomain)
	mux.HandleFunc("PUT "+pathSite+"/domains/{hostname}", a.setDomainAccess)
	mux.HandleFunc("DELETE "+pathSite+"/domains/{hostname}", a.removeDomain)
	mux.HandleFunc("POST "+pathSite+"/routing/retry", a.retryRouting)
	mux.HandleFunc("GET "+pathSite+"/access", a.access)
	mux.HandleFunc("PUT "+pathSite+"/access", a.grant)
	mux.HandleFunc("DELETE "+pathSite+"/access", a.revoke)
	a.registerFiles(mux)
	pageshttp.Register(mux, pageshttp.Deps{
		Sites: a.svc(), Who: a.teamCaller, Fail: fail,
		Runtime: a.d.Runtime, DB: a.d.DB, Steps: a.d.Steps, Directory: a.d.Directory, Administers: a.d.Administers, Forms: a.d.Forms,
		Undoer: a.undoer, Tell: a.tell,
	})
}

// caller is who a portal request is from.
type caller struct {
	user  *portal.User
	info  *portal.PersonaInfo
	actor sitesvc.Actor
}

// who resolves the caller, carrying the identity a background job and the
// managed-resource reader act under.
func (a *portalAPI) who(w http.ResponseWriter, r *http.Request) (*caller, *http.Request, bool) {
	user := portal.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil, nil, false
	}
	ctx, c := a.identify(r.Context(), user)
	return c, r.WithContext(ctx), true
}

// identify is the caller, and ctx carrying them.
func (a *portalAPI) identify(ctx context.Context, user *portal.User) (context.Context, *caller) {
	c := a.callerOf(ctx, user)
	pc := middleware.NewPlatformContext("")
	pc.UserID, pc.UserEmail, pc.PersonaName, pc.Roles, pc.IsAdmin = user.UserID, user.Email, c.personaName(), user.Roles, c.actor.Admin
	return middleware.WithPlatformContext(ctx, pc), c
}

// callerOf is a signed-in person as the site services judge them.
func (a *portalAPI) callerOf(ctx context.Context, user *portal.User) *caller {
	c := &caller{user: user}
	if a.d.Persona != nil {
		c.info = a.d.Persona(user.Roles)
	}
	verified, stated := user.Claims[claimUnverif].(bool)
	c.actor = sitesvc.Actor{Email: user.Email, Persona: c.personaName(), Admin: a.d.IsAdmin != nil && a.d.IsAdmin(user.Roles), EmailUnverified: stated && !verified}
	// A request an agent's tool call made to the platform's own API is the
	// agent's, not the person's (#2643): its moves wait on the person too.
	c.actor.Agent = selfcall.ByTool(ctx)
	return c
}

// undoer is who takes a change back: the person the undo request is from.
func (a *portalAPI) undoer(ctx context.Context) (context.Context, sitesvc.Actor, bool) {
	user := portal.GetUser(ctx)
	if user == nil {
		return ctx, sitesvc.Actor{}, false
	}
	ctx, c := a.identify(ctx, user)
	return ctx, c.actor, true
}

// actorOf is who as a route of another package asks it.
func (a *portalAPI) actorOf(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool) {
	c, r, ok := a.who(w, r)
	if !ok {
		return sitesvc.Actor{}, r, false
	}
	return c.actor, r, true
}

// teamCaller is the caller of a team grant route (#2910), audited as the
// manage_site call each write stands for.
func (a *portalAPI) teamCaller(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
	c, r, ok := a.who(w, r)
	if !ok {
		return teamhttp.Caller{}, r, false
	}
	return teamhttp.Caller{Actor: c.actor, CanCreate: c.canCreate(), Record: func(ctx context.Context, command string, params map[string]any, err error) {
		a.record(ctx, c, command, params, err)
	}}, r, true
}

func (c *caller) personaName() string {
	if c.info == nil {
		return ""
	}
	return c.info.Name
}

func (a *portalAPI) svc() *sitesvc.Service { return a.d.Runtime.Service }

// ops is the environment operations over the service (#2648).
func (a *portalAPI) ops() siteenv.Ops { return siteenv.New(a.d.Runtime.Service) }

// fail answers an error from the service: what the caller can act on in its
// own words, and anything else in general terms.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	if basedon.Write(w, err) {
		return
	}
	if wait, ok := siteenv.IsPersonDecision(err); ok {
		// An agent reached the portal's API through the platform-admin
		// connection (#2643): its move waits on a person, decided in Approvals.
		httpjson.WriteError(w, http.StatusConflict, wait.Error()+" Only a person can do this in the portal: give them the address to review.")
		return
	}
	if refused, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, refused.Msg)
		return
	}
	for _, m := range errorStatuses {
		if errors.Is(err, m.err) {
			httpjson.WriteError(w, m.status, m.msg)
			return
		}
	}
	reqlog.Failed(r, "sites: a portal request failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "something went wrong; try again")
}

var errorStatuses = []struct {
	err    error
	status int
	msg    string
}{
	{site.ErrNotAllowed, http.StatusForbidden, "you do not have permission to do this on this site"},
	{site.ErrFindTooLong, http.StatusBadRequest, site.ErrFindTooLong.Error()},
	{site.ErrNotFound, http.StatusNotFound, "this site does not exist"},
	{site.ErrNoEnvironment, http.StatusNotFound, "this environment does not exist"},
	{site.ErrNoRelease, http.StatusNotFound, "this release does not exist"},
	{site.ErrNoDomain, http.StatusNotFound, "this domain does not exist"},
	{site.ErrNoGrant, http.StatusNotFound, "this person does not have access to the site"},
	{site.ErrNoJob, http.StatusNotFound, "this job does not exist"},
	{application.ErrNotFound, http.StatusNotFound, "this application does not exist"},
	{site.ErrNameTaken, http.StatusConflict, "a site with this name already exists"},
	{site.ErrDomainTaken, http.StatusConflict, "this domain is already in use"},
	{site.ErrDomainsChanged, http.StatusConflict, "the domains of this site were changed by someone else; reload the page and try again"},
	{site.ErrStale, http.StatusConflict, "this environment was changed by someone else; reload the page and try again"},
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return false
	}
	return true
}

// record audits one write as the manage_site call it stands for, made from the
// portal. A failure to record is logged, never the request's.
func (a *portalAPI) record(ctx context.Context, c *caller, command string, params map[string]any, opErr error) {
	if a.d.Audit == nil {
		return
	}
	ev := audit.NewEvent(sitetool.ToolName)
	ev.UserID, ev.UserEmail, ev.Persona = c.user.UserID, c.user.Email, c.personaName()
	ev.ToolkitKind = paramSite
	params["command"] = command
	ev.Parameters = params
	ev.Source, ev.Transport = "portal", "http"
	ev.EventKind = audit.EventTypeMCPToolCall
	ev.Authorized, ev.Success = true, opErr == nil
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := a.d.Audit.Log(ctx, *ev); err != nil {
		slog.WarnContext(ctx, "sites: audit log failed", "error", logsan.SanitizeForLog(err.Error()), "command", command)
	}
}

func (a *portalAPI) limits() SiteLimits {
	s := a.d.Runtime.Live.Get().Settings()
	return SiteLimits{
		MaxFiles: s.MaxFiles, MaxFileBytes: s.MaxFileBytes, MaxReleaseBytes: s.MaxReleaseBytes,
		CrawlMaxPages: s.CrawlMaxPages, CrawlMaxBytes: s.CrawlMaxBytes,
	}
}

// view is a site as the portal shows it to someone who sees seen of it. The
// environments they cannot open, and those they are shared with, are for the
// people who manage the site to know, and so are the domains on them.
func (a *portalAPI) view(ctx context.Context, seen *sitesvc.Seen, domains []site.Domain) SiteView {
	domains = siteenv.DomainsOf(&seen.Site, domains)
	st := withApplications(ctx, &seen.Site)
	at := a.svc().Addressing()
	address, more := at.ProductionAddress(st, domains)
	return SiteView{
		Address: address, MoreDomains: more,
		Site: *st, Addresses: at.Addresses(st, domains), PagesAddresses: at.PagesAddresses(st),
		EnvironmentNameRoom: site.EnvironmentNameRoom(st.Name),
		AddressNote:         at.AddressNote(st), Domains: domains, Permissions: seen.Perms,
		Applications: site.ApplicationsOf(st.Environments),
	}
}

// named is a site to someone who can open nothing of it.
func named(st *site.Site) SiteView {
	return SiteView{
		Site: *st.Named(), Addresses: map[string]string{}, PagesAddresses: map[string]string{},
		Domains: []site.Domain{}, Applications: []site.Application{},
	}
}

// withApplications is st as the caller may see it: the applications its
// environments are parts of are named only to a caller whose persona reaches
// the Applications pages, where the name links to (#2735).
func withApplications(ctx context.Context, st *site.Site) *site.Site {
	if portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/applications") {
		return st
	}
	trimmed := st.WithoutApplications()
	return &trimmed
}

// envScope is what a caller may know of a site's environments: every one for
// someone who manages it, and otherwise the ones they can open, the rule view
// applies to the site itself. The release, history and job routes answer
// through it, so a private environment is named to its managers only.
type envScope struct {
	manage bool
	open   map[string]bool
}

func scopeOf(seen *sitesvc.Seen) envScope {
	open := make(map[string]bool, len(seen.Site.Environments))
	for _, e := range seen.Site.Environments {
		open[e.Name] = true
	}
	return envScope{manage: seen.Perms.Manage, open: open}
}

func (s envScope) sees(env string) bool { return s.manage || s.open[env] }

// names keeps what the caller may know of: for someone who does not manage
// the site, the environments they can open, and none of the other reasons
// (an application's pin, a pending approval), which are the managers' too.
func (s envScope) names(in []string) []string {
	out := []string{}
	for _, n := range in {
		if s.sees(n) {
			out = append(out, n)
		}
	}
	return out
}

// releaseView is a release as the caller may see it: where it came from and
// the names of its files are for the managers.
func (s envScope) releaseView(st *site.Site, rel site.Release, kept []string) ReleaseView {
	if kept == nil || rel.Pruned {
		kept = []string{}
	}
	if !s.manage {
		rel = *rel.ForViewers()
	}
	return ReleaseView{Release: rel, ServedIn: s.names(site.ServedBy(st, rel.Number)), KeptBy: s.names(kept)}
}

// scopedSite is a site a request names and what the caller may know of its
// environments.
type scopedSite struct {
	*site.Site
	seen  *sitesvc.Seen
	scope envScope
	// email is who asks.
	email string
}

// lookAt is siteAndScope for the tile routes.
func (a *portalAPI) lookAt(w http.ResponseWriter, r *http.Request) (*tilehttp.Looked, *http.Request, bool) {
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return nil, r, false
	}
	note := func(ctx context.Context, environment string, err error) {
		if c, _, ok := a.who(w, r); ok {
			a.record(ctx, c, "preview", map[string]any{paramSite: ss.Name, paramEnv: environment}, err)
		}
	}
	return &tilehttp.Looked{Site: ss.Site, Sees: ss.scope.sees, Manages: ss.scope.manage, Record: note}, r, true
}

// typecheckSite is the site a type check route names and who asks (#2793),
// for someone who manages it: a check's errors quote the release's source,
// which only its managers read.
func (a *portalAPI) typecheckSite(w http.ResponseWriter, r *http.Request) (typecheckhttp.Caller, *http.Request, bool) {
	ss, r, ok := a.siteAndScope(w, r)
	if ok && !ss.scope.manage {
		fail(w, r, fmt.Errorf("a site's type checks are read by its owner, the people they add, or an administrator: %w", site.ErrNotAllowed))
	}
	if !ok || !ss.scope.manage {
		return typecheckhttp.Caller{}, r, false
	}
	c, r, _ := a.who(w, r)
	return typecheckhttp.Caller{SiteID: ss.ID, Actor: c.actor}, r, true
}

// siteAndScope resolves the site a request names and what the caller may know
// of its environments, answering the request itself on a failure. A site they
// can open nothing of answers as one that is not there.
func (a *portalAPI) siteAndScope(w http.ResponseWriter, r *http.Request) (*scopedSite, *http.Request, bool) {
	c, r, ok := a.who(w, r)
	if !ok {
		return nil, nil, false
	}
	st, err := a.svc().Find(r.Context(), r.PathValue(paramSite))
	if err != nil {
		fail(w, r, err)
		return nil, nil, false
	}
	seen, err := a.svc().See(r.Context(), c.actor, st)
	if err != nil {
		fail(w, r, err)
		return nil, nil, false
	}
	return &scopedSite{Site: st, seen: seen, scope: scopeOf(seen), email: c.actor.Email}, r, true
}

// canCreate reports whether the caller's persona may create a site: it holds
// manage_site, the tool a site is otherwise created with.
func (c *caller) canCreate() bool {
	return c.actor.Admin || (c.info != nil && slices.Contains(c.info.Tools, sitetool.ToolName))
}

// list handles GET /api/v1/portal/sites.
//
// @Summary      List sites
// @Description  The sites the caller manages or can open an environment of that q names (every word is in the name, the description, a domain of the site's own or the owner's address before the @, any case, and a word with an @ is compared with the whole address; every site without it), limit at a time from offset, each with its environments, its production address and its domains, what the caller may do to each, the pages domain and the limits a release is held to. total counts every one of them q names. Of a site they do not manage they see only the environments they can open and the domains on those.
// @Tags         Sites
// @Produce      json
// @Param        q       query  string   false  "Words of a site's name, description, owner or own domain"
// @Param        limit   query  integer  false  "How many sites to return, at most 200; every match without it"
// @Param        offset  query  integer  false  "How many matching sites to skip"
// @Success      200  {object}  SiteList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites [get]
func (a *portalAPI) list(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	page, ok := listPage(w, r)
	if !ok {
		return
	}
	matched, err := a.ops().Sites(r.Context(), c.actor)
	if err != nil {
		fail(w, r, err)
		return
	}
	matched = slices.DeleteFunc(matched, func(l siteenv.Listed) bool { return !site.Matches(&l.Site, l.Domains, page.q) })
	out := SiteList{
		Sites: []SiteView{}, Total: len(matched), PagesDomain: a.d.Runtime.Live.Get().PagesDomain,
		Limits: a.limits(), CanCreate: c.canCreate(), Admin: c.actor.Admin,
	}
	matched = page.of(matched)
	traffic := a.listTraffic(r.Context())
	for i := range matched {
		v := a.view(r.Context(), &matched[i].Seen, matched[i].Domains)
		if traffic != nil {
			v.Traffic = siteTraffic(traffic[matched[i].Site.ID], &v.Site)
		}
		out.Sites = append(out.Sites, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// The most sites one list answer holds.
const maxListLimit = 200

// listQuery is a list's query and page.
type listQuery struct {
	q             string
	limit, offset int
}

// listPage reads q, limit and offset, answering a malformed one 400.
func listPage(w http.ResponseWriter, r *http.Request) (listQuery, bool) {
	out := listQuery{q: r.URL.Query().Get("q")}
	for name, dst := range map[string]*int{"limit": &out.limit, "offset": &out.offset} {
		raw := r.URL.Query().Get(name)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || (name == "limit" && n > maxListLimit) {
			httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit is 0 to %d and offset 0 or more", maxListLimit))
			return listQuery{}, false
		}
		*dst = n
	}
	return out, true
}

// of is the page of in the query asks for: everything from offset, at most
// limit of it when limit is set.
func (q listQuery) of(in []siteenv.Listed) []siteenv.Listed {
	if q.offset >= len(in) {
		return nil
	}
	in = in[q.offset:]
	if q.limit > 0 && q.limit < len(in) {
		in = in[:q.limit]
	}
	return in
}

// create handles POST /api/v1/portal/sites.
//
// @Summary      Create a site
// @Description  Creates a site with dev and prod. The name given is what a person typed: it becomes the name every address of the site uses (lowercase, separators as hyphens, other characters dropped), the same rule POST /portal/sites/check-name answers. The caller, whose persona must hold manage_site, is its owner.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      SiteRequest  true  "The site"
// @Success      201   {object}  SiteView
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites [post]
func (a *portalAPI) create(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	if !c.canCreate() {
		httpjson.WriteError(w, http.StatusForbidden, "your persona does not include creating sites")
		return
	}
	var in SiteRequest
	if !decode(w, r, &in) {
		return
	}
	st, err := a.svc().Create(r.Context(), c.actor, in.Name, in.Description)
	a.record(r.Context(), c, sitetool.CmdCreate, map[string]any{"name": in.Name}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	seen, err := a.svc().See(r.Context(), c.actor, st)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.view(r.Context(), seen, nil))
}

// checkName handles POST /api/v1/portal/sites/check-name.
//
// @Summary      Check a new site's name
// @Description  What the name a person typed becomes, the addresses dev and prod would answer at, how long an environment name it leaves room for, and why it would be refused, if it would. Creates nothing. The one copy of the site-name rule: the New site dialog asks it as the person types (#2636).
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      SiteRequest  true  "The typed name; description is ignored"
// @Success      200   {object}  siteenv.NameCheck
// @Failure      403   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/check-name [post]
func (a *portalAPI) checkName(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	if !c.canCreate() {
		httpjson.WriteError(w, http.StatusForbidden, "your persona does not include creating sites")
		return
	}
	var in SiteRequest
	if !decode(w, r, &in) {
		return
	}
	out, err := a.ops().CheckName(r.Context(), in.Name)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// get handles GET /api/v1/portal/sites/{site}.
//
// @Summary      Read a site
// @Description  One site with its environments, addresses and what the caller may do to it. Someone who does not manage it sees the environments they can open and the domains on those; someone who can open none is told its name and its owner, whom they can ask, and nothing else. An environment of a site that is a part of an application carries a warning when the application has no environment of its name, so its /endpoints/ answer 404 (#3023).
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      200   {object}  SiteView
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site} [get]
func (a *portalAPI) get(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	st, err := a.svc().Find(r.Context(), r.PathValue(paramSite))
	if err != nil {
		fail(w, r, err)
		return
	}
	a.ops().Mark(r.Context(), c.actor, st)
	v, err := a.fullView(r.Context(), c, st)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// withRouting adds the routing script's status (#2659) and each domain's
// certificate (#3114) to a site's domains and pages addresses, and the DNS
// instructions for someone who manages it (#3045): never on the list.
func (a *portalAPI) withRouting(ctx context.Context, c *caller, v SiteView) SiteView {
	v.Domains, v.PagesRouting = a.d.Runtime.Routing.Site(ctx, c.actor.Admin, &v.Site, v.Domains)
	v.Domains = a.d.Runtime.Certificates.DecorateFor(ctx, v.Domains, v.Permissions.Manage)
	if v.Permissions.Manage {
		v.Managers = sitedns.ForManagers(a.svc().DNSFor, a.d.Runtime.Live.Get().DomainAddresses, v.Domains)
	}
	return v
}

// retryRouting handles POST /api/v1/portal/sites/{site}/routing/retry.
//
// @Summary      Retry site routing
// @Description  Asks the Site routing script to run now with every hostname (#2659). An administrator may ask at any time. Anyone else who can see the site may ask when one of its addresses or domains failed or has waited over an hour to be ready (#3746), as the Retry on such a row offers, and not within 15 seconds of the script's last run starting (429, saying when). 409 when nothing of the site failed or has waited that long; 404 when no routing script is chosen.
// @Tags         Sites
// @Produce      json
// @Param        site  path      string  true  "Site name or id"
// @Success      202   {object}  site.RoutingRetry
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      429   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/routing/retry [post]
func (a *portalAPI) retryRouting(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	domains, err := a.svc().Store.SiteDomains(r.Context(), ss.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	v := a.view(r.Context(), ss.seen, domains)
	err = a.d.Runtime.Routing.Retry(r.Context(), c.actor.Admin, &v.Site, v.Domains)
	a.record(r.Context(), c, "retry_routing", map[string]any{paramSite: ss.Name}, err)
	if status, msg := a.d.Runtime.Routing.Refusal(err); err != nil {
		httpjson.WriteError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusAccepted, site.RoutingRetry{Site: ss.Name, Retried: true})
}

// update handles PATCH /api/v1/portal/sites/{site}.
//
// @Summary      Change a site
// @Description  Changes the description and the owner (owner and administrators), and the resource folders the site serves as media at URL prefixes (media: the whole list, [] for none; anyone who manages the site, for folders they can read; a mounted folder's files are public on a public environment and its HTML, SVG, JavaScript and XML are sent as downloads). undo takes a change of the description and the owner back.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path      string      true  "Site name or id"
// @Param        body  body      SiteUpdate  true  "The change"
// @Success      200   {object}  SiteChanged
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site} [patch]
func (a *portalAPI) update(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	var in SiteUpdate
	if !decode(w, r, &in) {
		return
	}
	if err := a.unchangedSite(r.Context(), c, r.PathValue(paramSite)); err != nil {
		fail(w, r, err)
		return
	}
	var before was
	if in.Media == nil { // folders are taken back by their own route
		before = a.before(r)
	}
	st, err := a.ops().Update(site.Comparing(r.Context(), site.OfSite), c.actor, r.PathValue(paramSite), sitesvc.UpdateRequest{
		Description: in.Description, Owner: in.Owner, KeepOwner: in.KeepOwner, Media: in.Media,
	})
	a.record(r.Context(), c, sitetool.CmdUpdate, map[string]any{paramSite: r.PathValue(paramSite)}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, SiteChanged{Site: st, Version: st.Version(), Undo: a.wayBack(r.Context(), c, before, before.about(st))})
}

// remove handles DELETE /api/v1/portal/sites/{site}.
//
// @Summary      Delete a site
// @Description  Deletes a site, its releases and its domains. Administrators only.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site} [delete]
func (a *portalAPI) remove(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	err := a.svc().Delete(r.Context(), c.actor, r.PathValue(paramSite))
	a.record(r.Context(), c, sitetool.CmdDelete, map[string]any{paramSite: r.PathValue(paramSite)}, err)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// releases handles GET /api/v1/portal/sites/{site}/releases.
//
// @Summary      List a site's releases
// @Description  One page of the site's releases, newest first, each with the environments serving it and what keeps it from the next cleanup, and how many releases match in all (#3091). Someone who does not manage the site sees only the environments they can open, and no release's source, redirects or headers; to someone who can open none there is no such site.
// @Tags         Sites
// @Produce      json
// @Param        site         path      string  true   "Site name or id"
// @Param        find         query     string  false  "Only the releases whose note holds this text, ignoring case (at most 200 characters); for someone who manages the site, or a path of a file the release wrote"
// @Param        environment  query     string  false  "Only the releases this environment has served"
// @Param        limit        query     int     false  "How many releases to answer, 0 to 200 (0 or none is 20)"
// @Param        offset       query     int     false  "How many matching releases to skip, newest first"
// @Success      200   {object}  ReleaseList
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases [get]
func (a *portalAPI) releases(w http.ResponseWriter, r *http.Request) {
	offset, limit, err := site.ParseReleasePage(r.URL.Query().Get("offset"), r.URL.Query().Get("limit"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	rels, err := a.matchingReleases(r, ss)
	if err != nil {
		fail(w, r, err)
		return
	}
	rels, page, _ := site.PageReleases(rels, offset, limit)
	kept, err := a.keptBy(r, ss.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := ReleaseList{Releases: make([]ReleaseView, 0, len(rels)), Total: page.Total, Limit: page.Limit, Offset: page.Offset}
	for _, rel := range rels {
		out.Releases = append(out.Releases, ss.scope.releaseView(ss.Site, rel, kept[rel.Number]))
	}
	writeJSON(w, http.StatusOK, out)
}

// matchingReleases is the releases the request's find and environment keep.
func (a *portalAPI) matchingReleases(r *http.Request, ss *scopedSite) ([]site.Release, error) {
	env, _ := site.CanonicalEnvironment(r.URL.Query().Get("environment"))
	if env != "" && (ss.Environment(env) == nil || !ss.scope.sees(env)) {
		return nil, site.ErrNoEnvironment
	}
	return site.MatchingReleases(r.Context(), a.svc().Store, ss.ID, site.ReleaseSearch{Find: r.URL.Query().Get("find"), Environment: env, Files: ss.scope.manage})
}

// keptBy is what keeps each of the site's releases; none where the deployment
// runs without the store (a test of the routes alone).
func (a *portalAPI) keptBy(r *http.Request, siteID string) (map[int][]string, error) {
	if a.d.Runtime.Store == nil {
		return map[int][]string{}, nil
	}
	return a.d.Runtime.Store.KeptBy(r.Context(), siteID)
}

// release handles GET /api/v1/portal/sites/{site}/releases/{number}.
//
// @Summary      Read a release
// @Description  The release's file list, redirect map, what it changed from the release before it, and every move that put it into an environment or took it out, newest first. Its files are served only on the site's own origins, never by this route. Someone who does not manage the site sees only the environments they can open, and their moves, and not its files, redirects, headers or source; to someone who can open none there is no such site. For someone who does, warnings lists what the source holds or reads to no effect: a file directly under _data, or a template reading a site.data name with no folder.
// @Tags         Sites
// @Produce      json
// @Param        site    path      string  true  "Site name or id"
// @Param        number  path      int     true  "Release number"
// @Success      200     {object}  ReleaseDetail
// @Failure      404     {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/releases/{number} [get]
func (a *portalAPI) release(w http.ResponseWriter, r *http.Request) {
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "number: a release number")
		return
	}
	rel, err := a.svc().Store.Release(r.Context(), ss.ID, number)
	if err != nil {
		fail(w, r, err)
		return
	}
	files, warnings, err := a.contents(r, ss.scope, rel)
	if err != nil {
		fail(w, r, err)
		return
	}
	kept, err := a.keptBy(r, ss.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	moves, err := a.svc().Store.ReleaseDeployments(r.Context(), ss.ID, number)
	if err != nil {
		fail(w, r, err)
		return
	}
	moves = slices.DeleteFunc(moves, func(d site.Deployment) bool { return !ss.scope.sees(d.Environment) })
	if moves == nil {
		moves = []site.Deployment{}
	}
	writeJSON(w, http.StatusOK, ReleaseDetail{
		ReleaseView: ss.scope.releaseView(ss.Site, *rel, kept[number]), Files: files, Deployments: moves, Warnings: warnings,
	})
}

// contents is a release's files and what its source holds to no effect, none
// for someone who does not manage the site.
func (a *portalAPI) contents(r *http.Request, s envScope, rel *site.Release) (files []site.File, warnings []siterender.Warning, err error) {
	files, warnings = []site.File{}, []siterender.Warning{}
	if !s.manage {
		return files, warnings, nil
	}
	if !rel.Pruned {
		// A pruned release's own rows are gone, and resolving its chain would
		// read a kept ancestor's files as if they were its own.
		if files, err = a.svc().Store.Files(r.Context(), rel.ID); err != nil {
			return nil, nil, err
		}
	}
	warnings, err = a.svc().Warnings(r.Context(), rel)
	return files, warnings, err
}

// applicationAddresses handles GET /api/v1/portal/application-addresses/{name}.
//
// @Summary      Where an application answers
// @Description  The application's page origin and the domains mapped to it.
// @Tags         Sites
// @Produce      json
// @Param        name  path      string  true  "Application name"
// @Success      200   {object}  ApplicationAddresses
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/application-addresses/{name} [get]
func (a *portalAPI) applicationAddresses(w http.ResponseWriter, r *http.Request) {
	c, r, ok := a.who(w, r)
	if !ok {
		return
	}
	origin, domains, err := a.d.Runtime.ApplicationAddresses(r.Context(), r.PathValue("name"))
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, "this application does not exist")
		return
	}
	out := ApplicationAddresses{PageOrigin: origin, Domains: domains}
	out.PageOriginRouting = a.d.Runtime.Routing.Origin(r.Context(), c.actor.Admin, origin)
	writeJSON(w, http.StatusOK, out)
}

// deployments handles GET /api/v1/portal/sites/{site}/deployments.
//
// @Summary      A site's history
// @Description  Every move of the site's environments, newest first, or of one environment. Someone who does not manage the site sees the moves of the environments they can open.
// @Tags         Sites
// @Produce      json
// @Param        site         path      string  true   "Site name or id"
// @Param        environment  query     string  false  "One environment"
// @Success      200          {object}  DeploymentList
// @Failure      404          {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/deployments [get]
func (a *portalAPI) deployments(w http.ResponseWriter, r *http.Request) {
	ss, r, ok := a.siteAndScope(w, r)
	if !ok {
		return
	}
	env, _ := site.CanonicalEnvironment(r.URL.Query().Get("environment"))
	list, err := a.svc().Store.Deployments(r.Context(), ss.ID, env, 0)
	if err != nil {
		fail(w, r, err)
		return
	}
	list = slices.DeleteFunc(list, func(d site.Deployment) bool { return !ss.scope.sees(d.Environment) })
	if list == nil {
		list = []site.Deployment{}
	}
	writeJSON(w, http.StatusOK, DeploymentList{Deployments: list})
}
