// Package projectsecretwire reads what a project's related secrets are worked
// out from (#3158): the linked applications' secrets, variables and sign-ins,
// the connections' configurations and the secrets administrators stored.
//
// The secret store here has no key, so nothing it reads can be opened, and a
// connection's configuration leaves this package as the secrets it names.
package projectsecretwire

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// New is the finder of projects' secrets over p's stores, and the store of
// secrets administrators keep, without a key.
func New(p *platform.Platform, projects *project.Service) (*projectsecret.Finder, *secretstore.Store) {
	secrets := secretstore.NewStore(p.DB(), nil)
	return &projectsecret.Finder{Projects: projects, Source: &source{
		apps: appstore.New(p.DB()), signIns: appidentity.NewPostgresStore(p.DB()), secrets: secrets,
		conns: func(ctx context.Context) ([]platform.ConnectionInstance, error) { return p.ConnectionStore().List(ctx) },
		file:  declared(p.Config()),
	}}, secrets
}

// source reads the platform's stores.
type source struct {
	apps interface {
		GetByName(ctx context.Context, name string) (*application.Application, error)
		Variables(ctx context.Context, applicationID string) ([]application.Variable, error)
	}
	signIns interface {
		Providers(ctx context.Context, appID string) ([]appidentity.Provider, error)
	}
	secrets interface {
		List(ctx context.Context) ([]secretstore.Secret, error)
		ListApp(ctx context.Context, appID, appName string) ([]secretstore.AppSecret, error)
	}
	conns func(ctx context.Context) ([]platform.ConnectionInstance, error)
	// file is the connections the configuration file declares. The store's row
	// of one holds no credential field, so what it names is read from the file.
	file []projectsecret.Connection
}

// appReads is how many applications are read at once.
const appReads = 4

// Applications is what each named application stores and names.
func (s *source) Applications(ctx context.Context, actor project.Actor, names []string) (map[string]projectsecret.Application, error) {
	read := make([]*projectsecret.Application, len(names))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(appReads)
	for i, name := range names {
		g.Go(func() (err error) {
			read[i], err = s.application(gctx, actor, name)
			if errors.Is(err, application.ErrNotFound) {
				return nil // an application that is gone names nothing
			}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("read the applications' secrets: %w", err)
	}
	out := make(map[string]projectsecret.Application, len(names))
	for _, app := range read {
		if app != nil {
			out[app.Name] = *app
		}
	}
	return out, nil
}

// application is one application's secrets and the ones its settings name.
func (s *source) application(ctx context.Context, actor project.Actor, name string) (*projectsecret.Application, error) {
	app, err := s.apps.GetByName(ctx, name)
	if err != nil {
		return nil, err
	}
	out := &projectsecret.Application{
		Name: app.Name, Editable: app.MayEdit(application.Actor{Email: actor.Email, Admin: actor.Admin}), Connections: app.SecretConnections,
	}
	if out.Stored, err = s.secrets.ListApp(ctx, app.ID, app.Name); err != nil {
		return nil, err
	}
	variables, err := s.apps.Variables(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	for _, v := range variables {
		out.Names = append(out.Names, projectsecret.Names(v.Name, v.Environment, v.Value)...)
	}
	providers, err := s.signIns.Providers(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		out.Names = append(out.Names, projectsecret.Named{Secret: appidentity.SecretName(p.ClientSecret), Environment: p.Environment})
	}
	return out, nil
}

// Connections is every connection with the secrets its configuration names.
func (s *source) Connections(ctx context.Context) ([]projectsecret.Connection, error) {
	stored, err := s.conns(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(s.file)
	for _, c := range stored {
		if !slices.ContainsFunc(s.file, func(f projectsecret.Connection) bool { return f.Kind == c.Kind && f.Name == c.Name }) {
			out = append(out, connection(c.Kind, c.Name, c.Config))
		}
	}
	return out, nil
}

// Secrets is every secret an administrator stored, without values.
func (s *source) Secrets(ctx context.Context) ([]secretstore.Secret, error) {
	return s.secrets.List(ctx)
}

// connection is what a project's secrets need of a connection: never its
// configuration.
func connection(kind, name string, cfg map[string]any) projectsecret.Connection {
	return projectsecret.Connection{Kind: kind, Name: name, FilledFor: connsecretref.FilledFor(kind, name, cfg), Names: connsecretref.Names(cfg)}
}

// declared is the connections the configuration file declares. They change
// only with a restart.
func declared(cfg *platform.Config) []projectsecret.Connection {
	out := []projectsecret.Connection{}
	if cfg == nil {
		return out
	}
	for kind, raw := range cfg.Toolkits {
		toolkit, _ := raw.(map[string]any)
		instances, _ := toolkit["instances"].(map[string]any)
		for name, instance := range instances {
			if settings, ok := instance.(map[string]any); ok && cfg.DeclaresConnection(kind, name) {
				out = append(out, connection(kind, name, settings))
			}
		}
	}
	slices.SortFunc(out, func(a, b projectsecret.Connection) int { return strings.Compare(a.Kind+"/"+a.Name, b.Kind+"/"+b.Name) })
	return out
}
