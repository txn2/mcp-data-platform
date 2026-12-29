// Package namewire makes projects, sites, applications and collections sources of
// search (#3588), each read as its own list reads it, for the caller.
package namewire

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/namesearch"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Deps is what the wiring needs beside the platform.
type Deps struct {
	Projects *project.Service
	Work     *workitem.Service
	// Portal is the portal areas a person with these roles opens.
	Portal func(roles []string) persona.PortalAccess
	// External reports whether an address belongs to an external persona.
	External func(ctx context.Context, email string) bool
	// Actor and SiteActor are a search's caller as the project and site stores
	// judge them.
	Actor     func(knowledge.Caller) project.Actor
	SiteActor func(context.Context, project.Actor) sitesvc.Actor
}

// finds is what search reads by name. Each is read on every search.
type finds struct {
	Deps
	sites       siteenv.Ops
	apps        *appstore.Store
	collections *assetlist.Store
	// base is the portal's address, "" for none.
	base string
}

// Add adds the sources to search.
func Add(p *platform.Platform, d Deps) {
	f := &finds{
		Deps: d, apps: appstore.New(p.DB()), collections: &assetlist.Store{DB: p.DB()},
		sites: siteenv.New(&sitesvc.Service{Store: sitestore.New(p.DB()), External: d.External}),
		base:  strings.TrimRight(p.Config().Portal.PublicBaseURL, "/"),
	}
	for _, from := range []namesearch.Source{
		{Name: namesearch.Projects, Kind: "project", List: f.projectNames, Admits: f.opens("projects")},
		{Name: namesearch.Sites, Kind: "site", List: f.siteNames, Admits: f.opens("sites")},
		{Name: namesearch.Applications, Kind: "application", List: f.applicationNames, Admits: f.opens("applications")},
		{Name: namesearch.Collections, Kind: "collection", List: f.collectionNames, Admits: f.opens("collections"), Holds: f.assetsIn},
	} {
		p.KnowledgeRouter().Add(namesearch.New(from))
	}
}

// opens reports whether a caller's personas let them open the portal's list of
// a kind. An external persona's people open no list of projects, sites or
// applications.
func (f *finds) opens(list string) func(knowledge.Caller) bool {
	return func(c knowledge.Caller) bool {
		return c.IsAdmin || portalperm.Refused(f.Portal(c.Roles), http.MethodGet, "/api/v1/portal/"+list) == ""
	}
}

// page is where a thing opens, "" without a portal address.
func (f *finds) page(list, id string) string {
	if f.base == "" {
		return ""
	}
	return f.base + "/portal/" + list + "/" + url.PathEscape(id)
}

type projectRecord struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	Status  string `json:"status"`
	WorkKey string `json:"work_key,omitempty"`
	Role    string `json:"role,omitempty"`
	Parent  string `json:"parent,omitempty"`
}

func (f *finds) projectNames(ctx context.Context, c knowledge.Caller) ([]namesearch.Thing, error) {
	list, err := f.Projects.List(ctx, f.Actor(c), project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	keys, err := f.Work.Keys(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]namesearch.Thing, 0, len(list))
	for _, p := range list {
		n := namesearch.Thing{
			ID: p.ID, Name: p.Name, Description: p.Description, Status: p.Status, PortalURL: f.page("projects", p.ID), UpdatedAt: p.UpdatedAt,
			Unlisted: p.Status == project.StatusArchived,
			Record:   projectRecord{Name: p.Name, Purpose: p.Description, Status: p.Status, WorkKey: keys[p.ID], Role: p.Role, Parent: p.Parent},
		}
		if key := keys[p.ID]; key != "" {
			n.Also = []string{key}
		}
		out = append(out, n)
	}
	return out, nil
}

type siteRecord struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Owner        string   `json:"owner_email"`
	Environments []string `json:"environments"`
	Domains      []string `json:"domains"`
}

func (f *finds) siteNames(ctx context.Context, c knowledge.Caller) ([]namesearch.Thing, error) {
	list, err := f.sites.Sites(ctx, f.SiteActor(ctx, f.Actor(c)))
	if err != nil {
		return nil, err
	}
	out := make([]namesearch.Thing, 0, len(list))
	for i := range list {
		st, record := &list[i].Site, siteRecord{Environments: []string{}, Domains: []string{}}
		record.Name, record.Description, record.Owner = st.Name, st.Description, st.OwnerEmail
		for _, e := range st.Environments {
			record.Environments = append(record.Environments, e.Name)
		}
		for _, d := range list[i].Domains {
			record.Domains = append(record.Domains, d.Hostname)
		}
		out = append(out, namesearch.Thing{
			ID: st.Name, Name: st.Name, Description: st.Description, Also: record.Domains,
			PortalURL: f.page("sites", st.Name), UpdatedAt: st.UpdatedAt, Record: record,
		})
	}
	return out, nil
}

type applicationRecord struct {
	Name         string                    `json:"name"`
	Description  string                    `json:"description"`
	Owner        string                    `json:"owner_email"`
	Release      int                       `json:"current_release"`
	Environments []application.Environment `json:"environments"`
}

// applicationNames is every application: whoever opens the list of them reads
// all. Of its parts only the names everyone reads are compared: its automations'
// and its webhook sources'. An asset or a site that is a part is found by its own
// name, by who can open it.
func (f *finds) applicationNames(ctx context.Context, _ knowledge.Caller) ([]namesearch.Thing, error) {
	var apps []application.Application
	var scripts map[string][]string
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { apps, err = f.apps.List(gctx); return err })
	g.Go(func() (err error) { scripts, err = f.apps.ScriptNames(gctx); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the applications: %w", err)
	}
	out := make([]namesearch.Thing, 0, len(apps))
	for i := range apps {
		a := &apps[i]
		within := scripts[a.ID]
		for _, part := range a.Parts {
			if part.Kind == application.KindSource {
				within = append(within, part.ID)
			}
		}
		out = append(out, namesearch.Thing{
			ID: a.Name, Name: a.Name, Description: a.Description, Within: within, PortalURL: f.page("applications", a.Name), UpdatedAt: a.UpdatedAt,
			Record: applicationRecord{Name: a.Name, Description: a.Description, Owner: a.OwnerEmail, Release: a.CurrentRelease, Environments: a.Environments},
		})
	}
	return out, nil
}

type collectionRecord struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Owner       string `json:"owner_email"`
}

// reader is the caller as the list of collections knows them. A run of a script
// is not the person it acts for here, as it is not for assets.
func reader(c knowledge.Caller) assetlist.Caller {
	return assetlist.Caller{Reach: portaldomain.NewReach(c.UserID, c.Email, c.Persona, portaldomain.ScopeAll)}
}

func (f *finds) collectionNames(ctx context.Context, c knowledge.Caller) ([]namesearch.Thing, error) {
	list, err := f.collections.CollectionNames(ctx, reader(c))
	if err != nil {
		return nil, err
	}
	out := make([]namesearch.Thing, 0, len(list))
	for _, n := range list {
		out = append(out, namesearch.Thing{
			ID: n.ID, Name: n.Name, Description: n.Description, PortalURL: f.page("collections", n.ID), UpdatedAt: n.UpdatedAt,
			Record: collectionRecord{Name: n.Name, Description: n.Description, Owner: n.OwnerEmail},
		})
	}
	return out, nil
}

// assetsIn is the assets of a collection the caller can open, as references.
func (f *finds) assetsIn(ctx context.Context, c knowledge.Caller, id string) ([]knowledge.DocumentRef, error) {
	ids, err := f.collections.OpenedIn(ctx, reader(c), id)
	if err != nil {
		return nil, err
	}
	out := make([]knowledge.DocumentRef, 0, len(ids))
	for _, asset := range ids {
		out = append(out, knowledge.DocumentRef{Reference: refscheme.Asset + asset, Type: "asset"})
	}
	return out, nil
}
