// Package projecteventwire assembles what starts an automation for what happens in
// a project (#3740): who may have such a handler, what its runs read, the loops
// that start them, and the list on a project's Details.
package projecteventwire

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler/inproject"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	userdir "github.com/txn2/mcp-data-platform/pkg/user"
)

// Deps is projects as they are assembled.
type Deps struct {
	Wrap     func(http.Handler) http.Handler
	Projects *project.Service
	Items    project.Items
	Logs     *worklog.Service
	// Discusses is who reads comments, as on a timeline.
	Discusses func(actor project.Actor) (reads, sharedOnly bool)
	// Person is somebody by their address and roles, and IsAdmin whether roles
	// are an administrator's.
	Person  func(email string, roles []string) project.Actor
	IsAdmin func(roles []string) bool
	Actor   func(context.Context) (project.Actor, bool)
}

// Mount makes who may have a handler known to whoever sets one, and serves the
// list.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	names := userdir.NewPostgresStore(p.DB()).Names
	rules := &projectrun.Rules{
		Projects: d.Projects, Names: names,
		Person: func(email string, roles []string) project.Actor { return person(d, email, roles) },
		Known:  known(d, externalfiles.NewStore(p.DB()).RolesOf),
		Happened: &happened.Reader{
			DB: p.DB(), Projects: d.Projects, Items: d.Items, Discusses: d.Discusses, Logs: d.Logs.Logs.All, Names: names,
			Base: p.Config().Portal.PublicBaseURL,
		},
	}
	projectrun.Install(rules)
	store := &projectrun.Store{DB: p.DB()}
	scripthandler.HaveProjects(&inproject.Handlers{Store: store, Rules: rules})
	(&api{Deps: d, store: store, rules: rules}).register(mux)
}

// person is somebody as a project reads them. One of an external persona is on no
// team, administrator or not.
func person(d Deps, email string, roles []string) project.Actor {
	a := d.Person(email, roles)
	a.Admin = d.IsAdmin != nil && d.IsAdmin(roles)
	return a
}

// known is somebody by the roles the directory has for them.
func known(d Deps, rolesOf func(ctx context.Context, email string) ([][]string, error)) func(ctx context.Context, email string) ([]project.Actor, bool, error) {
	return func(ctx context.Context, email string) ([]project.Actor, bool, error) {
		sets, err := rolesOf(ctx, strings.ToLower(strings.TrimSpace(email)))
		if err != nil {
			return nil, false, err
		}
		out := make([]project.Actor, len(sets))
		for i, roles := range sets {
			out[i] = person(d, email, roles)
		}
		return slices.DeleteFunc(out, func(a project.Actor) bool { return a.External && !a.Admin }), len(sets) > 0, nil
	}
}

// Start starts the runs of what happens, until ctx ends or the function it
// answers is called. A server without projects starts none.
func Start(ctx context.Context, p *platform.Platform) (stop func()) {
	if p == nil || p.DB() == nil || projectrun.Installed() == nil {
		return func() {}
	}
	zone := outsidebrand.Zone(p)
	e := projectrun.New(p.DB(), scriptstore.New(p.DB()), appstore.New(p.DB()), projectrun.Installed(), func() time.Time { return time.Now().In(zone) })
	e.Start(ctx)
	return e.Stop
}
