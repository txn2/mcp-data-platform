// Package secretwire mounts the administrators' pages of stored secrets
// (#2051, #3488, #3489).
package secretwire

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/secretapi"
	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/connserved/connread"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Mount mounts the pages behind wrap, the admin API's authentication. A secret
// is a row of the database, so without one there are none.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform,
	author func(*http.Request) string, trail adminchange.Trail,
) {
	db := p.DB()
	if db == nil {
		return
	}
	service := connectionService{
		connections: p.ConnectionStore(), toolkits: p.ToolkitRegistry(), served: p.Config().ServedConfig, announce: p.PublishConnectionReload,
	}
	store := secretstore.NewStore(db, p.RestEncryptor())
	all := connections(p)
	secretapi.Register(mux, wrap, secretapi.Config{
		Store: store, Author: author, Changed: service.secretChanged, Trail: trail,
		Pages: &secretapi.Pages{
			Store: store, DB: db, Connections: all, Projects: projects,
			Needs: finder(p, all),
			Rules: secretneeds.Rules{Personas: p.PersonaRegistry(), AdminPersona: p.Config().Admin.Persona},
		},
	})
	slog.Info("Stored secret admin API enabled on /api/v1/admin/secrets")
}

func finder(p *platform.Platform, all func(context.Context) ([]connserved.Connection, error)) secretneeds.Finder {
	return secretneeds.Finder{DB: p.DB(), Connections: naming(all), Personas: p.PersonaRegistry()}
}

// ReadAhead reads the automations the page of secrets lists the uses of, so
// that its first request does not have to (#3633).
func ReadAhead(ctx context.Context, p *platform.Platform) error {
	if err := finder(p, connections(p)).ReadAhead(ctx); err != nil {
		return fmt.Errorf("the page of secrets: %w", err)
	}
	return nil
}

// connections are all of the deployment, each with what it runs on.
func connections(p *platform.Platform) func(context.Context) ([]connserved.Connection, error) {
	stored := connread.NewStore(p.ConnectionStore(), p.Config().ServedConfig)
	return func(ctx context.Context) ([]connserved.Connection, error) {
		rows, err := stored.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("reading the connections: %w", err)
		}
		return connserved.Merge(connserved.Serving(p.ToolkitRegistry().All(), p.Config().Toolkits), rows), nil
	}
}

// naming keeps of each connection only the names of the secrets it uses.
func naming(all func(context.Context) ([]connserved.Connection, error)) func(context.Context) ([]secretneeds.Connection, error) {
	return func(ctx context.Context) ([]secretneeds.Connection, error) {
		conns, err := all(ctx)
		if err != nil {
			return nil, err
		}
		var out []secretneeds.Connection
		for _, c := range conns {
			if names := connsecretref.Names(c.Config); len(names) > 0 {
				out = append(out, secretneeds.Connection{Kind: c.Kind, Name: c.Name, FilledFor: connsecretref.FilledFor(c.Kind, c.Name, c.Config), Names: names})
			}
		}
		return out, nil
	}
}

// projects are the projects each secret relates to. The projects are mounted
// after this, so they are asked for with the request.
func projects(ctx context.Context, by string) (map[string][]projectsecret.In, error) {
	finder := projectsecret.Installed()
	if finder == nil {
		return map[string][]projectsecret.In{}, nil
	}
	out, err := finder.Everywhere(ctx, project.Actor{Email: by, Admin: true})
	if err != nil {
		return nil, fmt.Errorf("reading the projects of secrets: %w", err)
	}
	return out, nil
}
