// Package siteportalwire assembles the portal's Sites routes from the platform
// (#2559): the site runtime, the persona and administrator rules, the forms a
// copied page may post to, the audit store and the share notifier.
package siteportalwire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/servedat"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// maxListedForms bounds the endpoints read for the Import a website form picker.
const maxListedForms = 500

// Registrar is the portal's Sites routes, nil where the deployment serves no
// sites (#2559).
func Registrar(p *platform.Platform, resolver portal.PersonaResolver, notify *notifydelivery.Handle) func(*http.ServeMux) {
	if !sitehttp.Serving(p) {
		return nil
	}
	d := sitehttp.PortalDeps{
		Runtime: p.Endpoints().Sites, Persona: resolver,
		IsAdmin: p.PersonaRegistry().AdminRule(p.Config().Admin.Persona),
		Forms:   siteForms(p),
		Personas: func() []string {
			return p.PersonaRegistry().Names()
		},
	}
	if s := p.Audit().Store(); s != nil {
		d.Audit = s
	}
	if n := notify.Enqueuer(); n != nil {
		d.Sharer = n
	}
	return sitehttp.PortalRegistrar(d)
}

// siteForms lists the endpoints whose scripts are forms, which a copied page's
// forms can post to.
func siteForms(p *platform.Platform) func(ctx context.Context) ([]string, error) {
	bindings, scripts := p.Endpoints().Bindings, scriptstore.New(p.DB())
	return func(ctx context.Context) ([]string, error) {
		list, _, err := bindings.List(ctx, epbinding.Filter{Limit: maxListedForms})
		if err != nil {
			return nil, fmt.Errorf("listing endpoints: %w", err)
		}
		names := []string{}
		for i := range list {
			sc, err := scripts.GetByID(ctx, list[i].ScriptID)
			if err == nil && epform.DefinesSource(sc.Source) {
				names = append(names, list[i].Name)
			}
		}
		return names, nil
	}
}

// BindExports gives a release's export (#3093) the download links it answers
// and the resource store's count of the sites serving the folder it filed the
// zip in. Where the deployment hands out no download links, links is a nil
// service, whose refusal the export's answer repeats.
func BindExports(p *platform.Platform, links sitetool.LinkMinter) {
	if p == nil || p.Endpoints() == nil || p.Endpoints().Sites == nil || p.Endpoints().Sites.Exports == nil {
		return
	}
	served, _ := p.ResourceStore().(sitetool.ServedCounter)
	p.Endpoints().Sites.Exports.Bind(links, served)
}

// ServedAt registers where a file answers on sites (#3568), read by whoever
// claims says may read the file. Nothing where the deployment has no sites.
func ServedAt(mux *http.ServeMux, p *platform.Platform, claims func(*http.Request) (*resource.Claims, error)) {
	if p == nil || p.Endpoints() == nil || p.Endpoints().Sites == nil || p.DB() == nil {
		return
	}
	servedat.Handler{
		Files: p.ResourceStore(), Finder: &servedat.Finder{DB: p.DB(), Sites: p.Endpoints().Sites.Service}, Claims: claims,
	}.Register(mux)
}

// siteReader is what finding the sites of a file asks of the site service.
type siteReader interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	OpenableEnvironments(ctx context.Context, actor sitesvc.Actor, st *site.Site) ([]site.Environment, error)
}

// contentSites is the ids of the sites that make pages from a folder.
type contentSites func(ctx context.Context, m site.Mount) ([]string, error)

// OnSites is the sites that make a page from a file (#3253), for its details:
// the ones the reader can open by name, and whether there are others. Nil
// where the deployment has no sites.
func OnSites(p *platform.Platform) func(ctx context.Context, claims *resource.Claims, res *resource.Resource) (names []string, others bool, err error) {
	if p == nil || p.Endpoints() == nil || p.Endpoints().Sites == nil {
		return nil
	}
	rt := p.Endpoints().Sites
	return sitesShowing(rt.Service, rt.Store.ContentSites)
}

func sitesShowing(sites siteReader, of contentSites) func(ctx context.Context, claims *resource.Claims, res *resource.Resource) (names []string, others bool, err error) {
	return func(ctx context.Context, claims *resource.Claims, res *resource.Resource) (names []string, others bool, err error) {
		folder, collection := path.Split(res.Path)
		folder = strings.TrimSuffix(folder, "/")
		if folder == "" || !siterender.IsContentRecord(collection+"/"+res.Filename) {
			return nil, false, nil // no page is made of it
		}
		ids, err := of(ctx, site.Mount{Scope: string(res.Scope), ScopeID: res.ScopeID, Folder: folder})
		if err != nil || len(ids) == 0 {
			return nil, false, err
		}
		who := servedat.ActorOf(claims)
		for _, id := range ids {
			name, open, err := opens(ctx, sites, who, id)
			switch {
			case err != nil:
				return nil, false, err
			case open:
				names = append(names, name)
			case name != "":
				others = true
			}
		}
		return names, others, nil
	}
}

// opens is a site's name and whether who opens any of it; no name is a site
// deleted since.
func opens(ctx context.Context, sites siteReader, who sitesvc.Actor, id string) (name string, open bool, err error) {
	st, err := sites.Find(ctx, id)
	if errors.Is(err, site.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading a site: %w", err)
	}
	envs, err := sites.OpenableEnvironments(ctx, who, st)
	if err != nil {
		return "", false, fmt.Errorf("reading who opens a site: %w", err)
	}
	return st.Name, len(envs) > 0, nil
}
