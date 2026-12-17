package sitecert

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Managed reads a domain for someone who may check its certificate: a site's
// for whoever may edit the site, an application's for an administrator.
func Managed(ctx context.Context, svc *sitesvc.Service, actor sitesvc.Actor, hostname string) (*site.Domain, error) {
	d, err := svc.Store.Domain(ctx, site.NormalizeHost(hostname))
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if d.SiteID == "" {
		if !actor.Admin {
			return nil, &sitesvc.RefusedError{Msg: d.Hostname + " maps to an application; only an administrator checks it"}
		}
		return d, nil
	}
	st, err := svc.Store.Get(ctx, d.SiteID)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if err := svc.MayEdit(ctx, actor, st); err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return d, nil
}

// DecorateFor is Decorate for a site's page: someone who may see the site but
// not edit it reads each certificate without what its name resolves to or the
// platform's own addresses, which can be addresses inside the network.
func (s *Service) DecorateFor(ctx context.Context, domains []site.Domain, manage bool) []site.Domain {
	out := s.Decorate(ctx, domains)
	if manage {
		return out
	}
	for i := range out {
		if c := out[i].Certificate; c != nil {
			cp := *c
			cp.Addresses, cp.Expected = []string{}, nil
			out[i].Certificate = &cp
		}
	}
	return out
}

// Checking is inv, and a check of the certificate of each domain whose route
// it is told changed: a domain added is checked at once.
func (s *Service) Checking(inv func(hostOrSite string)) func(hostOrSite string) {
	if s == nil {
		return inv
	}
	return func(host string) {
		if inv != nil {
			inv(host)
		}
		s.CheckSoon(host)
	}
}
