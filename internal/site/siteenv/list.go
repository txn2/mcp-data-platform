package siteenv

import (
	"context"
	"fmt"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Listed is a site in one person's list of sites: what they may know of it,
// and the domains of the environments they can open.
type Listed struct {
	sitesvc.Seen
	Domains []site.Domain
}

// Sites are the sites the actor manages or can open some of, and no other, so
// that a search, a filter and a count over them tell of no other site.
func (o Ops) Sites(ctx context.Context, actor sitesvc.Actor) ([]Listed, error) {
	var (
		sites   []site.Site
		domains []site.Domain
		reaches map[string]*site.Reach
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		sites, err = o.Store.List(gctx)
		return err
	})
	g.Go(func() (err error) {
		domains, err = o.Store.Domains(gctx)
		return err
	})
	g.Go(func() (err error) {
		reaches, err = o.Store.Reaches(gctx, actor.Email, actor.Persona)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing sites: %w", err)
	}
	seen, err := o.Visible(ctx, actor, sites, reaches)
	if err != nil {
		return nil, err
	}
	bySite := map[string][]site.Domain{}
	for _, d := range domains {
		bySite[d.SiteID] = append(bySite[d.SiteID], d)
	}
	out := make([]Listed, 0, len(seen))
	for i := range seen {
		out = append(out, Listed{Seen: seen[i], Domains: DomainsOf(&seen[i].Site, bySite[seen[i].Site.ID])})
	}
	return out, nil
}

// DomainsOf are the domains of the environments st has, which is what someone
// may know of when st is the site as they see it.
func DomainsOf(st *site.Site, domains []site.Domain) []site.Domain {
	out := slices.DeleteFunc(slices.Clone(domains), func(d site.Domain) bool { return st.Environment(d.Environment) == nil })
	if out == nil {
		return []site.Domain{}
	}
	return out
}
