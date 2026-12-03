package apiknowledgewire

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// callerRoles is the roles of the caller on ctx: a tool call's or a portal
// request's. ok is false for the platform's own work (indexing, a startup
// reconcile), which no person makes.
func callerRoles(ctx context.Context) (roles []string, ok bool) {
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		return pc.Roles, true
	}
	if u := access.GetUser(ctx); u != nil {
		return u.Roles, true
	}
	return nil, false
}

// scope is which catalogs' vendor pages the caller on ctx reads: those with
// a trusted connection a persona they hold reaches. The platform's own work
// reads every page; administrators are held to the same rule as everyone.
func (f *Feature) scope(ctx context.Context) knowledgepage.VendorAccess {
	roles, ok := callerRoles(ctx)
	if !ok {
		return knowledgepage.VendorAccess{All: true}
	}
	return knowledgepage.VendorAccess{Catalogs: f.visible(roles)}
}

// visible is the catalogs with a trusted connection a persona roles hold
// reaches, sorted.
func (f *Feature) visible(roles []string) []string {
	out := []string{}
	for catalog := range f.trusted(context.Background()) {
		if len(f.reach(roles, catalog)) > 0 {
			out = append(out, catalog)
		}
	}
	sort.Strings(out)
	return out
}

// reach is the catalog's trusted connections a persona roles hold allows.
func (f *Feature) reach(roles []string, catalog string) []string {
	reg := f.personas
	held := reg.HeldForRoles(roles)
	filter := persona.NewToolFilter(reg)
	out := []string{}
	for _, conn := range f.trusted(context.Background())[catalog] {
		if slices.ContainsFunc(held, func(p *persona.Persona) bool { return filter.IsConnectionAllowed(p, conn) }) {
			out = append(out, conn)
		}
	}
	sort.Strings(out)
	return out
}

// knowledgeLinks is the catalog's vendor pages api_discover lists: entry page
// first, none hidden, none when the caller does not see the catalog.
func (f *Feature) knowledgeLinks(ctx context.Context, catalog string) []vendorlinks.Link {
	if a := f.scope(ctx); !a.All && !slices.Contains(a.Catalogs, catalog) {
		return nil
	}
	states, err := f.pages.VendorPages(ctx, catalog)
	if err != nil {
		slog.WarnContext(ctx, "api knowledge: listing a catalog's vendor pages failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	entry := ""
	if src, err := f.store.Get(ctx, catalog); err == nil {
		entry = knowledgepage.VendorSlug(catalog, src.Entry)
	}
	out := []vendorlinks.Link{}
	for _, s := range states {
		if s.Hidden {
			continue
		}
		slug := knowledgepage.VendorSlug(catalog, s.Slug)
		link := vendorlinks.Link{Reference: knowledgepage.PageReference(slug), Title: s.Title, Summary: s.Summary, Entry: slug == entry, ID: s.ID, Slug: slug}
		if link.Entry {
			out = append([]vendorlinks.Link{link}, out...)
		} else {
			out = append(out, link)
		}
	}
	return out
}

// vendors is the templates manage_script help lists and get reads: the
// catalogs the caller sees.
type vendors struct{ f *Feature }

// Templates is the vendor templates of the catalogs the caller sees.
func (v vendors) Templates(ctx context.Context) []scriptexamples.Example {
	roles, ok := callerRoles(ctx)
	if !ok {
		return nil
	}
	catalogs := v.f.visible(roles)
	if len(catalogs) == 0 {
		return nil
	}
	autos, err := v.f.store.CurrentAutomations(ctx, catalogs)
	if err != nil {
		slog.WarnContext(ctx, "api knowledge: listing vendor templates failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	out := []scriptexamples.Example{}
	for _, a := range autos {
		if a.Kind == apiknowledge.KindTemplate {
			out = append(out, v.example(ctx, a))
		}
	}
	return out
}

// Template is the vendor template named <catalog>/<name>, when the caller
// sees its catalog.
func (v vendors) Template(ctx context.Context, name string) (scriptexamples.Example, bool) {
	catalog, tmpl, ok := strings.Cut(name, "/")
	roles, known := callerRoles(ctx)
	if !ok || !known || !slices.Contains(v.f.visible(roles), catalog) {
		return scriptexamples.Example{}, false
	}
	a, err := v.f.store.Automation(ctx, catalog, tmpl, 0)
	if err != nil || a.Kind != apiknowledge.KindTemplate {
		return scriptexamples.Example{}, false
	}
	return v.example(ctx, *a), true
}

func (v vendors) example(ctx context.Context, a apiknowledge.VendorAutomation) scriptexamples.Example {
	return scriptexamples.Example{
		Name: a.Catalog + "/" + a.Name, Description: a.Description, Source: a.Source, Params: a.Params,
		Vendor: v.f.vendorName(ctx, a.Catalog),
	}
}

// vendorName is the vendor the catalog's archive names, else the catalog.
func (f *Feature) vendorName(ctx context.Context, catalog string) string {
	if src, err := f.store.Get(ctx, catalog); err == nil && src.Vendor != "" {
		return src.Vendor
	}
	return catalog
}
