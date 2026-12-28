package assetwire

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/site/sitelist"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// kinds holds the items a person opened and starred outside of Assets to the
// rules of their own sections (#3654): files to the one of Resources, prompts
// to the one of their list, and the others to the one of an item's page.
type kinds struct {
	db *sql.DB
	// fileCaller says whose files a request reads, nil on a deployment
	// without files.
	fileCaller func(r *http.Request, user *access.User) (filelist.Caller, error)
	prompts    promptlist.Store
	viewer     func(user *access.User) promptlist.Viewer
	// personaName is what people call a persona, "" for one that is not there.
	personaName func(name string) string
	sites       *sitewire.Runtime
}

func sectionsOf(deps *portal.Deps, p *platform.Platform, files resources, isAdmin func(*access.User) bool) *kinds {
	k := &kinds{
		db: p.DB(), prompts: promptlist.Store{DB: p.DB(), Runs: p.Audit().Store() != nil},
		viewer:      func(user *access.User) promptlist.Viewer { return viewerOf(deps, p, user, isAdmin(user)) },
		personaName: personaNames(p),
	}
	if files.files != nil && files.with.Claims != nil {
		k.fileCaller = files.caller()
	}
	if e := p.Endpoints(); e != nil {
		k.sites = e.Sites
	}
	return k
}

// viewerOf is a person as the list of prompts knows them.
func viewerOf(deps *portal.Deps, p *platform.Platform, user *access.User, admin bool) promptlist.Viewer {
	v := promptlist.Viewer{UserID: user.UserID, Email: user.Email, Everything: admin}
	if deps.PersonaResolver != nil {
		if info := deps.PersonaResolver(user.Roles); info != nil {
			v.Persona = info.Name
		}
	}
	v.PersonaName = personaNames(p)
	return v
}

// personaNames gives a persona the name people know, "" for one that is not
// there.
func personaNames(p *platform.Platform) func(string) string {
	return func(name string) string {
		if reg := p.PersonaRegistry(); reg != nil {
			if def, ok := reg.Get(name); ok {
				return def.DisplayName
			}
		}
		return ""
	}
}

// of is the rules for the person of one request. They say what the person may
// read, whatever the request does with it: Resources would take the POST that
// records an open for an upload, and refuse it to those who only view.
func (k *kinds) of(r *http.Request) library.Opener {
	read := r.WithContext(r.Context())
	read.Method = http.MethodGet
	return &openings{kinds: k, r: read}
}

// openings is kinds for one request.
type openings struct {
	*kinds
	r *http.Request
	// environments is those of each site the person may know of.
	mu           sync.Mutex
	environments map[string][]string
}

// routes are the portal's route of one item of each kind, by which the
// persona's areas are asked. What a person from outside does not reach is
// refused them there too.
var routes = map[library.Kind]string{
	library.KindProject: "projects/x", library.KindPage: "knowledge-pages/x", library.KindFile: "resources/x/place", library.KindPrompt: "prompts/x",
	library.KindAutomation: "scripts/x", library.KindApplication: "applications/x", library.KindSite: "sites/x",
}

// Reaches implements library.Opener.
func (*openings) Reaches(ctx context.Context, kind library.Kind) bool {
	route, ok := routes[kind]
	return ok && portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/"+route)
}

// Open implements library.Opener.
func (o *openings) Open(ctx context.Context, kind library.Kind, ids []string) (map[string]library.Item, error) {
	switch kind {
	case library.KindFile:
		return o.files(ctx, ids)
	case library.KindPrompt:
		return o.ofPrompts(ctx, ids)
	default:
		return o.linked(ctx, kind, ids)
	}
}

func (o *openings) files(ctx context.Context, ids []string) (map[string]library.Item, error) {
	user := access.GetUser(ctx)
	if o.fileCaller == nil || user == nil {
		return map[string]library.Item{}, nil
	}
	caller, err := o.fileCaller(o.r, user)
	if err != nil {
		return nil, err
	}
	rows, err := (&filelist.Store{DB: o.db}).Some(ctx, caller, ids)
	if err != nil {
		return nil, fmt.Errorf("reading the files a person opens: %w", err)
	}
	out := make(map[string]library.Item, len(rows))
	for i := range rows {
		f := &rows[i]
		out[f.ID] = library.Item{
			Name: f.Name, ContentType: f.ContentType, OwnerEmail: f.UploaderEmail, UpdatedAt: f.UpdatedAt,
			Library: f.Library, LibraryName: f.LibraryName, Path: f.Path, SizeBytes: &f.SizeBytes,
		}
	}
	return out, nil
}

func (o *openings) ofPrompts(ctx context.Context, ids []string) (map[string]library.Item, error) {
	user := access.GetUser(ctx)
	if user == nil {
		return map[string]library.Item{}, nil
	}
	rows, err := o.prompts.Some(ctx, o.viewer(user), ids)
	if err != nil {
		return nil, fmt.Errorf("reading the prompts a person opens: %w", err)
	}
	out := make(map[string]library.Item, len(rows))
	for i := range rows {
		p := &rows[i]
		name := p.DisplayName
		if name == "" {
			name = p.Name
		}
		it := library.Item{Name: name, OwnerEmail: p.Owner, UpdatedAt: p.UpdatedAt, Runs: p.Runs}
		it.AvailableTo, it.Personas = availableTo(p)
		out[p.ID] = it
	}
	return out, nil
}

// availableTo is who has a prompt, as its list says it to the reader.
func availableTo(p *promptlist.Row) (who string, personas []string) {
	switch {
	case p.Scope == prompt.ScopeGlobal:
		return "everyone", nil
	case p.Scope == prompt.ScopePersona:
		for _, name := range p.Personas {
			if title := p.PersonaTitles[name]; title != "" {
				name = title
			}
			personas = append(personas, name)
		}
		return "personas", personas
	case p.SharedBy != "":
		return "shared", nil
	default:
		return "owner", nil
	}
}

// linkKinds are the kinds held to the rule of an item's page, as the projects
// that links are resolved by name them.
var linkKinds = map[library.Kind]string{
	library.KindProject: "project", library.KindPage: project.KindKnowledgePage, library.KindAutomation: project.KindAutomation,
	library.KindApplication: project.KindApplication, library.KindSite: project.KindSite,
}

func (o *openings) linked(ctx context.Context, kind library.Kind, ids []string) (map[string]library.Item, error) {
	found, err := linkfilter.Items(ctx, linkKinds[kind], ids)
	if err != nil {
		return nil, fmt.Errorf("reading the items a person opens: %w", err)
	}
	out := make(map[string]library.Item, len(found))
	for id, f := range found {
		it := library.Item{Name: f.Name, OwnerEmail: textOf(f, "owner")}
		it.UpdatedAt, _ = f.Facts["updated_at"].(time.Time)
		if kind == library.KindPage {
			it.ChangedBy = textOf(f, "updated_by")
		}
		if kind == library.KindSite {
			o.knows(id, f)
		}
		out[id] = it
	}
	return out, nil
}

func textOf(it project.Item, fact string) string {
	s, _ := it.Facts[fact].(string)
	return s
}

// knows keeps the environments of a site the person may know of.
func (o *openings) knows(name string, it project.Item) {
	envs, _ := it.Facts["environment_names"].([]string)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.environments == nil {
		o.environments = map[string][]string{}
	}
	o.environments[name] = envs
}

// Describe implements library.Opener: the work of the projects, the name of a
// persona that leads one, and the addresses of the sites.
func (o *openings) Describe(ctx context.Context, items []library.Item) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sitesAtOnce)
	projects := map[string]*library.Item{}
	for i := range items {
		switch it := &items[i]; it.Kind {
		case library.KindProject:
			projects[it.ID] = it
			if name := o.personaName(it.LeadPersona); name != "" {
				it.LeadPersona = name
			}
		case library.KindSite:
			g.Go(func() (err error) { it.Address, err = o.addressOf(gctx, it.ID); return err })
		}
	}
	if len(projects) > 0 {
		g.Go(func() error { return o.work(gctx, projects) })
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("describing the items of a library: %w", err)
	}
	return nil
}

const sitesAtOnce = 8

func (o *openings) work(ctx context.Context, projects map[string]*library.Item) error {
	ids := make([]string, 0, len(projects))
	for id := range projects {
		ids = append(ids, id)
	}
	facts, err := projectlist.Facts(ctx, o.db, ids, time.Now().UTC().Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("reading the work of the projects: %w", err)
	}
	for id, it := range projects {
		f := facts[id]
		it.OpenItems, it.LateItems = &f.Open, &f.Late
	}
	return nil
}

// addressOf is where visitors reach a site, from the environments the person
// may know of.
func (o *openings) addressOf(ctx context.Context, name string) (string, error) {
	if o.sites == nil {
		return "", nil
	}
	st, err := o.sites.Store.GetByName(ctx, name)
	if err != nil {
		return "", fmt.Errorf("reading a site: %w", err)
	}
	domains, err := o.sites.Store.SiteDomains(ctx, st.ID)
	if err != nil {
		return "", fmt.Errorf("reading the domains of a site: %w", err)
	}
	o.mu.Lock()
	known := o.environments[name]
	o.mu.Unlock()
	return sitelist.AddressOf(st, known, domains, o.sites.Service.Addressing()), nil
}
