// Package sitepart is the sites as the applications that hold them as parts
// use them (#2527): which there are to add, whether a release is there to point
// one at, and whether somebody may.
package sitepart

import (
	"cmp"
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Sites is the site service for applications.
type Sites struct{ *sitesvc.Service }

// SiteEnvironments is every environment of every site, for an application's
// search for parts to add, which chooses among them by its own rule (#2613).
func (s Sites) SiteEnvironments(ctx context.Context) ([]application.SiteEnvironment, error) {
	sites, err := s.Store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing sites: %w", err)
	}
	out := []application.SiteEnvironment{}
	for _, st := range sites {
		for _, e := range st.Environments {
			out = append(out, application.SiteEnvironment{Site: st.Name, Environment: e.Name, Owner: st.OwnerEmail, UpdatedAt: cmp.Or(e.UpdatedAt, st.UpdatedAt)})
		}
	}
	return out, nil
}

// ReleaseExists reports whether a site has the numbered release.
func (s Sites) ReleaseExists(ctx context.Context, ref string, number int) bool {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return false
	}
	_, err = s.Store.Release(ctx, st.ID, number)
	return err == nil
}

// MayPin refuses a move of an environment to release number that who could not
// make on the site itself (#3753): the owner of an application moves the sites
// that call its first environment only where they manage the site and its
// environment waits for no approval. It says yes to a release that is served
// there already.
func (s Sites) MayPin(ctx context.Context, who application.Actor, siteRef, environment string, number int) error {
	st, err := s.Find(ctx, siteRef)
	if err != nil {
		return err
	}
	env := st.Environment(environment)
	if env == nil {
		return fmt.Errorf("environment %q: %w", environment, site.ErrNoEnvironment)
	}
	if env.Release == number {
		return nil
	}
	actor := sitesvc.Actor{Email: who.Email, Admin: who.Admin, Agent: who.Agent}
	if err := s.MayEdit(ctx, actor, st); err != nil {
		return err
	}
	if env.RequiresApproval && !actor.Admin {
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("environment %q of site %q takes a release only once it is approved; promote the site itself first", environment, st.Name)}
	}
	return sitesvc.Undecided(actor, environment)
}
