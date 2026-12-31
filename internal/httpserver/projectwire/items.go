package projectwire

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcopies"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	pagelist "github.com/txn2/mcp-data-platform/internal/portal/pages"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// pageStore is the knowledge system as a project uses it. The service has
// already decided the caller may read or write the project, so each call runs
// scoped to that one project rather than to the caller's cached reach, which
// would not yet hold a project they made or joined a moment ago.
type pageStore struct{ store knowledgepage.Store }

// authorizedProject marks a context with the one project the project service
// authorized its caller for.
type authorizedProject struct{}

func forProject(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, authorizedProject{}, projectID)
}

// authorizedFor is the project a context was marked for, "" when none.
func authorizedFor(ctx context.Context) string {
	id, _ := ctx.Value(authorizedProject{}).(string)
	return id
}

// ownPages is the pages of projects as their Knowledge tab reads and changes
// them (#3323), nil without a knowledge store.
func ownPages(p *platform.Platform, svc *project.Service, steps *undo.Steps, caller func(context.Context) (project.Actor, bool)) *projectpages.Service {
	store := p.PortalKnowledgePageStore()
	if store == nil {
		return nil
	}
	out := &projectpages.Service{
		DB: p.DB(), Projects: svc, Store: store, Steps: steps, Actor: caller, Within: forProject,
		Revisions: func(ctx context.Context, page string, limit, skip int) ([]projectpages.Revision, int, error) {
			list, total, err := (&pagelist.Store{DB: p.DB(), Pages: store}).Versions(ctx, page, limit, skip)
			if err != nil {
				return nil, 0, fmt.Errorf("read the versions of a page: %w", err)
			}
			out := make([]projectpages.Revision, len(list))
			for i, v := range list {
				out[i] = projectpages.Revision(v)
			}
			return out, total, nil
		},
	}
	out.Register()
	return out
}

// Create adds a page owned by projectID.
func (s pageStore) Create(ctx context.Context, projectID string, in project.PageInput, by string) (string, error) {
	id := knowledgepage.NewID()
	err := s.store.Insert(forProject(ctx, projectID), knowledgepage.Page{
		ID: id, Title: in.Title, Body: in.Body, Tags: []string{}, CreatedBy: by, CreatedEmail: by, UpdatedBy: by,
		ProjectID: projectID, ParentPageID: in.ParentPageID,
	})
	return id, err
}

// List is projectID's pages, without bodies.
func (s pageStore) List(ctx context.Context, projectID string) ([]project.Page, error) {
	ctx = forProject(ctx, projectID)
	out := []project.Page{}
	// The store answers at most MaxHonoredLimit pages at a time, and reads a
	// larger request as its small default, so the list is read in full by
	// turning its pages (#3048).
	for {
		pages, total, err := s.store.List(ctx, knowledgepage.Filter{ProjectID: projectID, Limit: knowledgepage.MaxHonoredLimit, Offset: len(out)})
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			out = append(out, toPage(p, false))
		}
		if len(pages) == 0 || len(out) >= total {
			return out, nil
		}
	}
}

// Read is one page of projectID's, with its body.
func (s pageStore) Read(ctx context.Context, projectID, id string) (*project.Page, error) {
	p, err := s.store.Get(forProject(ctx, projectID), id)
	if err != nil {
		return nil, err
	}
	if p.ProjectID != projectID {
		return nil, knowledgepage.ErrNotFound
	}
	out := toPage(*p, true)
	return &out, nil
}

// Update writes the edit as the page's next version, made against version base
// (#3128). The store holds the check and the write under one row lock.
func (s pageStore) Update(ctx context.Context, projectID string, edit project.PageWrite) error {
	err := s.store.Update(forProject(ctx, projectID), edit.PageID, knowledgepage.Update{
		Title: edit.Title, Body: edit.Body, UpdatedBy: edit.By, BaseVersion: edit.Base, ChangeSummary: edit.Summary,
	})
	if errors.Is(err, knowledgepage.ErrVersionMoved) {
		return project.ErrPageMoved
	}
	return err
}

func toPage(p knowledgepage.Page, body bool) project.Page {
	out := project.Page{ID: p.ID, Title: p.Title, Summary: p.Summary, ParentPageID: p.ParentPageID, UpdatedBy: p.UpdatedBy, UpdatedAt: p.UpdatedAt, Version: p.CurrentVersion}
	if body {
		out.Body = p.Body
	}
	return out
}

// items resolves linked items by each kind's own read rule. A store the
// deployment lacks is nil, and its kind resolves to nothing.
type items struct {
	assets interface {
		Get(ctx context.Context, id string) (*portaldomain.Asset, error)
	}
	collections interface {
		Get(ctx context.Context, id string) (*portaldomain.Collection, error)
	}
	prompts interface {
		Get(ctx context.Context, name string) (*prompt.Prompt, error)
		GetByID(ctx context.Context, id string) (*prompt.Prompt, error)
	}
	pages interface {
		Get(ctx context.Context, id string) (*knowledgepage.Page, error)
	}
	resources interface {
		Get(ctx context.Context, id string) (*resource.Resource, error)
	}
	checker checker
	// siteRule says who manages a site and what of it anyone else knows; writesKnowledge and changesProject,
	// who edits a knowledge page (#3157).
	siteRule interface {
		PermissionsOf(ctx context.Context, actor sitesvc.Actor, st *site.Site) (sitesvc.Permissions, error)
		Visible(ctx context.Context, actor sitesvc.Actor, sites []site.Site, reaches map[string]*site.Reach) ([]sitesvc.Seen, error)
		OpenableEnvironments(ctx context.Context, actor sitesvc.Actor, st *site.Site) ([]site.Environment, error)
		See(ctx context.Context, actor sitesvc.Actor, st *site.Site) (*sitesvc.Seen, error)
	}
	writesKnowledge func(roles []string) bool
	changesProject  func(ctx context.Context, actor project.Actor, projectID string) bool
	apps            interface {
		GetByName(ctx context.Context, name string) (*application.Application, error)
		Owners(ctx context.Context, names []string) (map[string]string, error)
	}
	scripts interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
	}
	// scriptList finds an automation by its script's name (#3002); nil
	// names one by its id alone.
	scriptList interface {
		List(ctx context.Context, f script.ListFilter) ([]script.Script, error)
	}
	sites interface {
		GetByName(ctx context.Context, name string) (*site.Site, error)
		Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error)
	}
	conns interface {
		ForPersona(ctx context.Context, personaName string, unrestricted bool) []connreach.Connection
	}
	// webhooks reads source summaries without their auth (#2996), handlers
	// the automations a source starts, catalog a linked table.
	webhooks webhookSummaries
	// adminPersona is the library a source naming no persona keeps its files in.
	adminPersona string
	handlers     interface {
		List(ctx context.Context, f scripthandler.Filter) ([]scripthandler.Handler, int, error)
	}
	// A retired table is shown by its live entry where the reader reaches it,
	// and without its old description where they do not (#3039).
	catalog interface {
		Current(ctx context.Context, ref catalog.Ref, reach func(reference string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error)
	}
	// secrets reads a stored secret's description, never its value (#3158).
	secrets interface {
		Get(ctx context.Context, name string) (secretstore.Secret, error)
	}
	// batch reads a kind's links in one statement where its store can (#3000).
	batch batchReads
}

// checker is the portal's read rule for the kinds it governs.
type checker interface {
	CanViewAsset(ctx context.Context, assetID string, asset *portaldomain.Asset, user *access.User) bool
	CanViewCollection(ctx context.Context, coll *portaldomain.Collection, user *access.User) bool
	CanViewPrompt(ctx context.Context, user *access.User, pr *prompt.Prompt) bool
	// EditsAsset and CanEditCollection are who changes one (#3157).
	EditsAsset(ctx context.Context, asset *portaldomain.Asset, user *access.User) bool
	// VersionReach is what a caller reads of an asset's versions (#3159).
	VersionReach(ctx context.Context, asset *portaldomain.Asset, user *access.User) (newest int, history bool)
	CanEditCollection(ctx context.Context, coll *portaldomain.Collection, user *access.User) bool
}

func newItems(p *platform.Platform, conns *connreach.Lister, isAdmin func([]string) bool) *items {
	scripts, sites := scriptstore.New(p.DB()), sitestore.New(p.DB())
	it := &items{
		conns: conns,
		checker: access.New(access.Config{
			Assets: p.PortalAssetStore(), Collections: p.PortalCollectionStore(), Shares: p.PortalShareStore(),
			Prompts: p.PromptStore(), AdminRule: isAdmin,
			PortalPermissions: portalPermissions(p.PersonaRegistry()),
		}),
		apps: appstore.New(p.DB()), scripts: scripts, scriptList: scripts, sites: sites, siteRule: &sitesvc.Service{Store: sites},
		webhooks: whsource.NewStore(p.DB(), nil), handlers: scripthandler.View{DB: p.DB()},
		catalog: catalogcopies.Over(p.DB(), p.ToolkitRegistry().All),
	}
	// The persona webhookwire writes a source naming none to.
	it.adminPersona = "admin"
	if cfg := p.Config(); cfg != nil && cfg.Admin.Persona != "" {
		it.adminPersona = cfg.Admin.Persona
	}
	// A typed nil in an interface is not nil: each store is set only when
	// the deployment has one.
	if s := p.PortalAssetStore(); s != nil {
		it.assets, it.batch.assets = s, s
	}
	if s := p.PortalCollectionStore(); s != nil {
		it.collections, it.batch.collections = s, s
	}
	if s := p.PromptStore(); s != nil {
		it.prompts = s
	}
	if s := p.PortalKnowledgePageStore(); s != nil {
		it.pages = s
	}
	if s := p.ResourceStore(); s != nil {
		it.resources, it.batch.resources = s, s
	}
	return it
}

// user is the portal identity the item checks read.
func user(actor project.Actor) *access.User {
	return &access.User{UserID: actor.Subject, Email: actor.Email, Roles: actor.Roles}
}

func (i *items) one(ctx context.Context, actor project.Actor, kind, id string) (project.Item, bool) {
	switch kind {
	case project.KindAsset:
		return i.asset(ctx, actor, id)
	case project.KindCollection:
		return i.collection(ctx, actor, id)
	case project.KindPrompt:
		return i.prompt(ctx, actor, id)
	case project.KindKnowledgePage:
		return i.page(ctx, id)
	case project.KindApplication:
		return i.application(ctx, id)
	case project.KindAutomation:
		return i.automation(ctx, id)
	case project.KindSite:
		return i.site(ctx, actor, id)
	case project.KindConnection:
		return i.connection(ctx, actor, id)
	case project.KindResourceFolder:
		return resourceFolder(actor, id)
	case project.KindResource:
		return i.resourceFile(ctx, actor, id)
	case project.KindWebhookSource:
		return i.webhookSource(ctx, actor, id)
	case project.KindDataset:
		return i.dataset(ctx, actor, id)
	case project.KindSecret:
		return i.secret(ctx, actor, id)
	}
	return project.Item{}, false
}

func (i *items) asset(ctx context.Context, actor project.Actor, id string) (project.Item, bool) {
	if i.assets == nil {
		return project.Item{}, false
	}
	a, err := i.assets.Get(ctx, id)
	if err != nil || a == nil {
		return project.Item{}, false
	}
	return i.assetItem(ctx, actor, a)
}

// assetItem is an asset actor may open: not deleted, which the portal reads
// as gone, and theirs or shared with them.
func (i *items) assetItem(ctx context.Context, actor project.Actor, a *portaldomain.Asset) (project.Item, bool) {
	if a.DeletedAt != nil || (!actor.Admin && !i.checker.CanViewAsset(ctx, a.ID, a, user(actor))) {
		return project.Item{}, false
	}
	version, _ := i.checker.VersionReach(ctx, a, user(actor))
	return project.Item{Name: a.Name, Path: "/portal/assets/" + a.ID, Facts: map[string]any{
		"type": a.ContentType, "version": version, factOwner: a.OwnerEmail, factUpdatedAt: a.UpdatedAt, factDescription: a.Description,
	}}, true
}

func (i *items) collection(ctx context.Context, actor project.Actor, id string) (project.Item, bool) {
	if i.collections == nil {
		return project.Item{}, false
	}
	c, err := i.collections.Get(ctx, id)
	if err != nil || c == nil {
		return project.Item{}, false
	}
	return i.collectionItem(ctx, actor, c)
}

// collectionItem is a collection actor may open: not deleted, and theirs or
// shared with them.
func (i *items) collectionItem(ctx context.Context, actor project.Actor, c *portaldomain.Collection) (project.Item, bool) {
	if c.DeletedAt != nil || (!actor.Admin && !i.checker.CanViewCollection(ctx, c, user(actor))) {
		return project.Item{}, false
	}
	return project.Item{Name: c.Name, Path: "/portal/collections/" + c.ID, Facts: map[string]any{
		factOwner: c.OwnerEmail, factUpdatedAt: c.UpdatedAt,
	}}, true
}

func (i *items) prompt(ctx context.Context, actor project.Actor, name string) (project.Item, bool) {
	if i.prompts == nil {
		return project.Item{}, false
	}
	pr := i.promptOf(ctx, name)
	if pr == nil || (!actor.Admin && !i.checker.CanViewPrompt(ctx, user(actor), pr)) {
		return project.Item{}, false
	}
	display := pr.DisplayName
	if display == "" {
		display = pr.Name
	}
	return project.Item{Name: display, Path: "/portal/prompts/" + pr.Name, Facts: map[string]any{
		factOwner: pr.OwnerEmail, factDescription: pr.Description, factScope: pr.Scope, factUpdatedAt: pr.UpdatedAt,
	}}, true
}

// siteByName reads a site once for a read that asks about it more than once,
// nil when there is none.
func (i *items) siteByName(ctx context.Context, name string) *site.Site {
	return project.Remember(ctx, "site\x00"+name, func() *site.Site {
		st, err := i.sites.GetByName(ctx, name)
		if err != nil {
			return nil
		}
		return st
	})
}

// promptOf reads a linked prompt by its id, which tells two owners' personal
// prompts of one name apart, and then as the name of a shared prompt, which
// is how a link made before personal prompts could be linked names one.
func (i *items) promptOf(ctx context.Context, ref string) *prompt.Prompt {
	if pr, err := i.prompts.GetByID(ctx, ref); err == nil && pr != nil {
		return pr
	}
	if pr, err := i.prompts.Get(ctx, ref); err == nil {
		return pr
	}
	return nil
}

// page reads a knowledge page through the store, which applies the caller's
// vendor and project scope.
func (i *items) page(ctx context.Context, id string) (project.Item, bool) {
	if i.pages == nil {
		return project.Item{}, false
	}
	pg, err := i.pages.Get(ctx, id)
	if err != nil || pg == nil {
		return project.Item{}, false
	}
	return project.Item{Name: pg.Title, Path: "/portal/knowledge/pages/" + id, Facts: map[string]any{
		"updated_by": pg.UpdatedBy, factUpdatedAt: pg.UpdatedAt, "version": pg.CurrentVersion,
		// What Find a page matches besides the title (#3145).
		factDescription: pg.Summary,
	}}, true
}

// application: everyone signed in reads an application.
func (i *items) application(ctx context.Context, name string) (project.Item, bool) {
	a, err := i.apps.GetByName(ctx, name)
	if err != nil || a == nil {
		return project.Item{}, false
	}
	return project.Item{Name: a.Name, Path: "/portal/applications/" + a.Name, Facts: map[string]any{
		factOwner: a.OwnerEmail, factDescription: a.Description, "release": a.CurrentRelease, factUpdatedAt: a.UpdatedAt,
	}}, true
}

// automation: a script's definition is readable by everyone signed in.
func (i *items) automation(ctx context.Context, id string) (project.Item, bool) {
	s, err := i.scripts.GetByID(ctx, id)
	if err != nil || s == nil {
		return project.Item{}, false
	}
	return automationItem(s), true
}

func automationItem(s *script.Script) project.Item {
	name := s.DisplayName
	if name == "" {
		name = s.Name
	}
	return project.Item{Name: name, Path: "/portal/automations/" + s.ID, Facts: map[string]any{
		factOwner: s.OwnerEmail, factDescription: s.Description, factUpdatedAt: s.UpdatedAt,
	}}
}

// site: its owner, an administrator, and anyone an environment opens for —
// one public environment, or a grant to their address or persona.
func (i *items) site(ctx context.Context, actor project.Actor, name string) (project.Item, bool) {
	st := i.siteByName(ctx, name)
	if st == nil {
		return project.Item{}, false
	}
	seen, err := i.siteRule.See(ctx, siteActor(ctx, actor), st)
	if err != nil {
		return project.Item{}, false
	}
	envs := make([]string, 0, len(seen.Site.Environments))
	for _, e := range seen.Site.Environments {
		envs = append(envs, e.Name)
	}
	slices.Sort(envs)
	return project.Item{Name: st.Name, Path: "/portal/sites/" + st.Name, Facts: map[string]any{
		factOwner: st.OwnerEmail, factDescription: st.Description, factUpdatedAt: st.UpdatedAt,
		"environments": strconv.Itoa(len(envs)), "environment_names": envs,
		// Who manages it says what the team may do with it, and only who owns it
		// lets the team manage it (#3317).
		"manages": seen.Perms.Manage, "owns": seen.Perms.Own,
	}}, true
}

// connection: one the actor's personas reach, by its kind and name
// (project.ConnectionID) or, for a link made by name, its name alone (#2999).
func (i *items) connection(ctx context.Context, actor project.Actor, id string) (project.Item, bool) {
	kind, name := project.SplitConnectionID(id)
	for _, c := range i.reach(ctx, actor) {
		if c.Name == name && (kind == "" || c.Kind == kind) {
			return project.Item{Name: c.Name, Path: "/portal/apis", Facts: map[string]any{factKind: c.Kind, factDescription: c.Description}}, true
		}
	}
	return project.Item{}, false
}

// secret is a secret an administrator stored, for an administrator alone
// (#3158): the team of a project it is linked to is told only that there is
// one more.
func (i *items) secret(ctx context.Context, actor project.Actor, name string) (project.Item, bool) {
	if i.secrets == nil || !actor.Admin {
		return project.Item{}, false
	}
	s, err := i.secrets.Get(ctx, name)
	if err != nil {
		return project.Item{}, false
	}
	return project.Item{Name: s.Name, Path: "/portal/admin/secrets/" + urlSegment(s.Name), Facts: map[string]any{
		factKind: s.Kind, factDescription: s.Description, "updated_by": s.UpdatedBy, factUpdatedAt: s.UpdatedAt,
	}}, true
}

// connections is every connection the actor reaches, as linkable items.
func (i *items) connections(ctx context.Context, actor project.Actor) []project.Item {
	conns := i.reach(ctx, actor)
	out := make([]project.Item, 0, len(conns))
	for _, c := range conns {
		out = append(out, project.Item{
			Kind: project.KindConnection, ID: c.Name, Name: c.Name, Path: "/portal/apis",
			Facts: map[string]any{factKind: c.Kind, factDescription: c.Description},
		})
	}
	return out
}

// resourceFile is one resource the actor may open, by its id (#2989), with
// the library it lives in.
func (i *items) resourceFile(ctx context.Context, actor project.Actor, id string) (project.Item, bool) {
	if i.resources == nil {
		return project.Item{}, false
	}
	r, err := i.resources.Get(ctx, id)
	if err != nil || r == nil {
		return project.Item{}, false
	}
	return resourceItem(actor, r)
}

// resourceItem is a resource actor may open.
func resourceItem(actor project.Actor, r *resource.Resource) (project.Item, bool) {
	claims := resource.Claims{Email: actor.Email, Personas: actor.Personas, Roles: actor.Roles, IsAdmin: actor.Admin, Sub: actor.Subject}
	if !actor.Admin && !resource.CanAccessResource(claims, r) {
		return project.Item{}, false
	}
	name := r.DisplayName
	if name == "" {
		name = r.Filename
	}
	return project.Item{Name: name, Path: "/portal/resources/" + url.PathEscape(r.ID), Facts: map[string]any{
		factScope: string(r.Scope), "scope_id": r.ScopeID, factPath: pathSep + r.Path, "type": r.MIMEType,
		factOwner: r.UploaderEmail, factUpdatedAt: r.UpdatedAt, "size_bytes": r.SizeBytes,
	}}, true
}

// resourceFolder reads "<scope>/<scope id>/<path>" ("global/<path>" for
// Global): a folder of a library the actor sees.
func resourceFolder(actor project.Actor, id string) (project.Item, bool) {
	lib, path := folderOf(id)
	if resource.ValidateScope(lib.Scope, lib.ScopeID) != nil {
		return project.Item{}, false
	}
	claims := resource.Claims{Email: actor.Email, Personas: actor.Personas, Roles: actor.Roles, IsAdmin: actor.Admin, Sub: actor.Subject}
	if !resource.CanSeeLibrary(claims, lib) {
		return project.Item{}, false
	}
	name := path
	if name == "" {
		name = string(lib.Scope) + " " + lib.ScopeID
	}
	return project.Item{Name: name, Path: libraryPath(actor, lib, path), Facts: map[string]any{factScope: string(lib.Scope), "scope_id": lib.ScopeID, factPath: pathSep + path}}, true
}

// folderOf is the library and the path a resource folder's id names.
func folderOf(id string) (lib resource.ScopeFilter, path string) {
	scope, rest, _ := strings.Cut(id, "/")
	lib.Scope = resource.Scope(scope)
	if lib.Scope == resource.ScopeGlobal {
		return lib, rest
	}
	lib.ScopeID, path, _ = strings.Cut(rest, "/")
	return lib, path
}

// libraryPath is where the Resources page opens a folder: the library's tab
// (global, the caller's own user folder, a person's, a persona's) and the
// folder inside it; a project's folder opens on that project's page.
func libraryPath(actor project.Actor, lib resource.ScopeFilter, path string) string {
	var tab string
	switch lib.Scope {
	case resource.ScopeGlobal:
		tab = "global"
	case resource.ScopeUser:
		tab = "person:" + lib.ScopeID
		if strings.EqualFold(lib.ScopeID, actor.Email) || lib.ScopeID == actor.Subject {
			tab = "user"
		}
	case resource.ScopeProject:
		return "/portal/projects/" + url.PathEscape(lib.ScopeID) + "/resources"
	default:
		tab = lib.ScopeID
	}
	var out strings.Builder
	_, _ = out.WriteString("/portal/resources/lib/" + url.PathEscape(tab))
	for seg := range strings.SplitSeq(path, pathSep) {
		if seg != "" {
			_, _ = out.WriteString(pathSep + url.PathEscape(seg))
		}
	}
	return out.String()
}

// urlSegment escapes one path segment of a portal address.
func urlSegment(s string) string { return url.PathEscape(s) }

// queryValue escapes one query value of a portal address.
func queryValue(s string) string { return url.QueryEscape(s) }

// The fact names several kinds share, and the separator of a folder path.
const (
	factOwner       = "owner"
	factDescription = "description"
	factUpdatedAt   = "updated_at"
	factPath        = "path"
	factScope       = "scope"
	factKind        = "kind"
	pathSep         = "/"
)
