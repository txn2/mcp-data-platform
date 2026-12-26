package appsecret

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// Panel is an application's secrets as its page shows them to its owner and
// administrators: the prefix its scripts store under, the connections it
// declares, and each secret with who set it and when. Never a value.
type Panel struct {
	Prefix      string   `json:"prefix" example:"app/support/"`
	Connections []string `json:"connections"`
	// Version goes with a save of the connections, in the If-Match header.
	Version string                  `json:"version" example:"2f7ce0b41d9a6583"`
	Secrets []secretstore.AppSecret `json:"secrets"`
}

// ErrNotAllowed is a caller who neither owns the application nor
// administers the platform.
var ErrNotAllowed = fmt.Errorf("only the application's owner and administrators manage its secrets: %w", application.ErrNotAllowed)

// editable reads the application ref names, by name or id, for a caller who
// may manage its secrets.
func (s *Service) editable(ctx context.Context, actor application.Actor, ref string) (*application.Application, error) {
	app, err := s.Apps.GetByName(ctx, ref)
	if errors.Is(err, application.ErrNotFound) {
		app, err = s.Apps.Get(ctx, ref)
	}
	if err != nil {
		return nil, err
	}
	if !app.MayEdit(actor) {
		return nil, ErrNotAllowed
	}
	return app, nil
}

// List is the application's panel.
func (s *Service) List(ctx context.Context, actor application.Actor, ref string) (Panel, error) {
	app, err := s.editable(ctx, actor, ref)
	if err != nil {
		return Panel{}, err
	}
	return s.panel(ctx, app)
}

func (s *Service) panel(ctx context.Context, app *application.Application) (Panel, error) {
	list, err := s.Secrets.ListApp(ctx, app.ID, app.Name)
	if err != nil {
		return Panel{}, err
	}
	conns := append(make([]string, 0, len(app.SecretConnections)), app.SecretConnections...)
	return Panel{Prefix: secretref.AppPrefix + app.Name + "/", Connections: conns, Secrets: list, Version: application.SecretConnectionsVersion(app.SecretConnections)}, nil
}

// Remove deletes one of the application's secrets, the one kept for person
// or, with person empty, the application's own. Runs that use it fail until
// it is stored again.
func (s *Service) Remove(ctx context.Context, actor application.Actor, ref, secret, person string) (Panel, error) {
	app, err := s.editable(ctx, actor, ref)
	if err != nil {
		return Panel{}, err
	}
	if err := s.Secrets.DeleteApp(ctx, app.ID, secret, person); err != nil {
		return Panel{}, err
	}
	return s.panel(ctx, app)
}

// SetConnections declares the connections the application's secrets may be
// sent through. A secret already stored is sent only through the
// declaration as it stands at each call.
func (s *Service) SetConnections(ctx context.Context, actor application.Actor, ref string, conns []string) (Panel, error) {
	app, err := s.editable(ctx, actor, ref)
	if err != nil {
		return Panel{}, err
	}
	clean, err := checkConnections(conns)
	if err != nil {
		return Panel{}, err
	}
	if err := s.Apps.SetSecretConnections(ctx, app.ID, clean, actor.Email); err != nil {
		return Panel{}, fmt.Errorf("declaring the application's secret connections: %w", err)
	}
	app.SecretConnections = clean
	return s.panel(ctx, app)
}

// Runs tells a placeholder's call which application run it is made in: the
// application holding the session's script, with the person an endpoint
// request came from. It satisfies secretstore.AppRuns.
type Runs struct {
	Apps Apps
}

var _ secretstore.AppRuns = Runs{}

// RunOf is the application run ctx is a call of: the application the run
// was stamped with, else the one holding its script.
func (r Runs) RunOf(ctx context.Context) (secretstore.AppRun, bool) {
	if r.Apps == nil {
		return secretstore.AppRun{}, false
	}
	var app *application.Application
	var err error
	if id := scriptsession.RunAsApplication(ctx); id != "" {
		app, err = r.Apps.Get(ctx, id)
	} else if script := scriptsession.ScriptOf(ctx); script != "" {
		app, err = r.Apps.Owning(ctx, application.KindScript, script)
	} else {
		return secretstore.AppRun{}, false
	}
	if err != nil {
		return secretstore.AppRun{}, false
	}
	run := secretstore.AppRun{ID: app.ID, Name: app.Name, Connections: app.SecretConnections}
	if ep, ok := scriptsession.EndpointOf(ctx); ok {
		run.Person = PersonOf(ep.Email)
	}
	return run, true
}
