// Package siteaccess decides who signs in at a site environment's private
// addresses (#2878): the platform's people, or the people its application
// environment's own identity provider signs in, and whether changing that
// waits on a person in Approvals.
package siteaccess

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// RefusedError is a change the caller can correct; its message says how.
type RefusedError struct{ Msg string }

func (r *RefusedError) Error() string { return r.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Routes reads what application environment a site environment calls.
type Routes interface {
	RouteEnv(ctx context.Context, siteName, env string) (*site.Route, error)
}

// Approvals is the queue an access change waits in.
type Approvals interface {
	EnvironmentApproved(ctx context.Context, siteID, target, stamp string) bool
	SubmitEnvironment(ctx context.Context, actor approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error)
}

// Checker decides an access change.
type Checker struct {
	Routes    Routes
	Approvals Approvals
	// IdentityOf is the identity provider an application environment names:
	// its issuer and client, false for none. Nil names none.
	IdentityOf func(ctx context.Context, appID, env string) (issuer, client string, ok bool)
}

// Change is the access asked for environment Name of Site; Env is nil when
// it does not exist yet.
type Change struct {
	Site   *site.Site
	Name   string
	Env    *site.Environment
	Access *string
}

// Decide checks ch and returns the request it waits on, nil
// when it may go ahead. Opening an environment to its application's people
// needs the environment to be a part of an application whose environment of
// its name names an identity provider; it waits on Approvals where the
// environment requires approval and the actor is not an administrator acting
// themselves, or an agent acts outside dev. Going back to platform sign-in
// narrows who gets in and waits on no one. A *RefusedError is the caller's to
// correct.
func (c Checker) Decide(ctx context.Context, actor approval.Actor, ch Change) (*approval.Request, error) {
	st, name, env, access := ch.Site, ch.Name, ch.Env, ch.Access
	if access == nil || *access == site.AccessPlatform {
		return nil, nil //nolint:nilnil // no change, or narrowing, waits on no one
	}
	if *access != site.AccessApplication {
		return nil, refused("access: %s or %s", site.AccessPlatform, site.AccessApplication)
	}
	if env == nil {
		return nil, refused("access: create environment %s first, then open it to its application's people", name)
	}
	idp, err := c.provider(ctx, st, name)
	if err != nil {
		return nil, err
	}
	if !held(actor, name, env) {
		return nil, nil //nolint:nilnil // a nil request means the change goes ahead
	}
	return c.request(ctx, actor, st, name, idp)
}

// held reports whether opening env waits on a person: it is not open to the
// application's people already, and it requires approval and the actor is
// not an administrator acting themselves, or an agent acts outside dev.
func held(actor approval.Actor, name string, env *site.Environment) bool {
	if env.Access == site.AccessApplication {
		return false
	}
	return (env.RequiresApproval && (!actor.Admin || actor.Agent)) || (actor.Agent && name != site.EnvDev)
}

// opening is the application environment a site environment calls and the
// identity provider it names.
type opening struct {
	route          *site.Route
	issuer, client string
}

// provider is what environment name of st opens to.
func (c Checker) provider(ctx context.Context, st *site.Site, name string) (opening, error) {
	route, err := c.Routes.RouteEnv(ctx, st.Name, name)
	if err != nil || route.PartOfID == "" || route.PartOfEnvironment == "" {
		return opening{}, refused("access application: %s/%s is not a part of an application with an environment named %s; "+
			"add it as a site part of one (manage_application add_part kind site)", st.Name, name, name)
	}
	o := opening{route: route}
	ok := false
	if c.IdentityOf != nil {
		o.issuer, o.client, ok = c.IdentityOf(ctx, route.PartOfID, route.PartOfEnvironment)
	}
	if !ok {
		return opening{}, refused("access application: environment %s of application %s names no identity provider; "+
			"set one first (manage_application set_identity_provider)", route.PartOfEnvironment, route.PartOf)
	}
	return o, nil
}

// request is the approval the change waits on, nil when this provider is
// already approved for the environment.
func (c Checker) request(ctx context.Context, actor approval.Actor, st *site.Site, name string, o opening) (*approval.Request, error) {
	if c.Approvals == nil {
		return nil, refused("this deployment has no approvals queue, so %s cannot be opened to its application's people", name)
	}
	stamp := approval.PurposeSiteApplication + ":" + o.issuer + "|" + o.client
	if c.Approvals.EnvironmentApproved(ctx, st.ID, name, stamp) {
		return nil, nil //nolint:nilnil // approved for this provider
	}
	req, err := c.Approvals.SubmitEnvironment(ctx, actor, approval.SubmitEnvironment{
		SiteID: st.ID, Site: st.Name, Target: name, Stamp: stamp, Purpose: approval.PurposeSiteApplication,
		ApplicationID: o.route.PartOfID, Rendering: o.issuer + " as client " + o.client,
	})
	if err != nil {
		return nil, fmt.Errorf("requesting approval: %w", err)
	}
	return req, nil
}
