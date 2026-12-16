// Package siteportalwire assembles the portal's Sites routes from the platform
// (#2559): the site runtime, the persona and administrator rules, the forms a
// copied page may post to, the audit store and the share notifier.
package siteportalwire

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// maxListedForms bounds the endpoints read for the Copy a site form picker.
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
