// Package connectionwire assembles the administrators' pages of connections
// (#3461 to #3478): their list and state, and what tells whether each works.
package connectionwire

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"os"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/connlistapi"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/httpserver/adminportaluser"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/serverlist"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Mount adds the routes, each behind the administrators' sign-in, and begins
// keeping what calls find of each connection. stop writes what is left.
func Mount(ctx context.Context, mux *http.ServeMux, p *platform.Platform, auth func(*platform.Platform) func(http.Handler) http.Handler,
	author func(*http.Request) string,
) (stop func()) {
	if p == nil {
		return func() {}
	}
	if p.Config().Admin.IsEnabled() {
		kinds := OAuthKinds(p)
		connlistapi.Register(mux, adminportaluser.Behind(auth(p)), connlistapi.Config{
			All: func(ctx context.Context) ([]connserved.Connection, error) { return all(ctx, p) },
			SignsIn: func(c connserved.Connection) (time.Duration, bool) {
				return readMaxLifetime(c.Kind, c.Name, c.Config), signsIn(kinds, c)
			},
			Databases: func(ctx context.Context) (map[string]connhealth.Database, error) {
				return appdbwatch.Standings(ctx, p.DB())
			},
			DB: p.DB(), Changes: p.ConnectionStore() != nil && p.DB() != nil, Author: author,
		})
		mountCalls(mux, p, auth(p))
	}
	if p.DB() == nil {
		return func() {}
	}
	tellCallers(p)
	keeper := connhealth.NewKeeper(connhealth.Store{DB: p.DB()})
	connstate.SetSink(keeper.Note)
	keeper.Start(ctx)
	host, _ := os.Hostname()
	left := serverlist.Start(ctx, p.DB(), host+"-"+rand.Text()[:8])
	return func() {
		connstate.SetSink(nil)
		keeper.Stop()
		left()
	}
}

// all is every connection with what it runs on and what it waits for.
func all(ctx context.Context, p *platform.Platform) ([]connserved.Connection, error) {
	var stored []platform.ConnectionInstance
	var waits connsecretref.Waits
	g, gctx := errgroup.WithContext(ctx)
	if store := p.ConnectionStore(); store != nil {
		g.Go(func() (err error) {
			if stored, err = store.List(gctx); err != nil {
				return fmt.Errorf("reading the stored connections: %w", err)
			}
			return nil
		})
	}
	var scopes connsecretref.Scopes
	if p.DB() != nil {
		scopes = secretstore.NewStore(p.DB(), p.RestEncryptor())
	}
	g.Go(func() (err error) {
		if waits, err = connsecretref.ReadWaits(gctx, scopes); err != nil {
			return fmt.Errorf("reading which stored secrets have no value: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the connections: %w", err)
	}
	conns := connserved.Merge(connserved.Serving(p.ToolkitRegistry().All(), p.Config().Toolkits), stored)
	for i := range conns {
		conns[i].WaitingFor = waits.For(conns[i].Config)
		conns[i].FileDeclared = p.Config().DeclaresConnection(conns[i].Kind, conns[i].Name)
	}
	return conns, nil
}

// signsIn reports whether a person signs in to the connection: its settings
// name an OAuth service that sends a person back with a code.
func signsIn(kinds admin.OAuthKindHandlers, c connserved.Connection) bool {
	kind, ok := kinds[c.Kind]
	if !ok {
		return false
	}
	cfg, err := kind.ParseOAuthConfig(c.Config)
	return err == nil && cfg.Grant == connoauth.GrantAuthorizationCode
}
