// Package appsecret is an application's own secrets (#3116): what its
// scripts store with platform.secret_put, delete and ask after, the panel on
// the application's page that lists them for its owner and administrators,
// and which application run a placeholder's call is made in.
//
// A secret is named app/<application>/<name>. The application declares the
// connections its secrets may be sent through; a script can neither name
// another application's prefix nor widen that list. A secret stored for a
// person is filled only into runs on that person's behalf. Nobody reads a
// value back: not the script, the owner, nor an administrator.
package appsecret

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretset"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// MaxConnections bounds the connections an application declares.
const MaxConnections = 20

// Apps is what the service reads and writes of applications.
// *appstore.Store satisfies it.
type Apps interface {
	Get(ctx context.Context, id string) (*application.Application, error)
	GetByName(ctx context.Context, name string) (*application.Application, error)
	Owning(ctx context.Context, kind, id string) (*application.Application, error)
	SetSecretConnections(ctx context.Context, id string, conns []string) error
}

// Store keeps the secrets. *secretstore.Store satisfies it.
type Store interface {
	PutApp(ctx context.Context, w secretstore.AppWrite) (secretstore.AppSecret, error)
	AppSecretOf(ctx context.Context, appID, appName, secret, person string) (secretstore.AppSecret, error)
	ListApp(ctx context.Context, appID, appName string) ([]secretstore.AppSecret, error)
	DeleteApp(ctx context.Context, appID, secret, person string) error
}

// ErrRefused wraps every refusal a caller can act on; its text says what to
// change.
var ErrRefused = errors.New("refused")

// Service answers the secret members of a run and the application's panel.
type Service struct {
	Apps    Apps
	Secrets Store
	// Setter stores each value and records each write, never the value.
	Setter secretset.Setter
}

var _ scripttoken.AppSecrets = (*Service)(nil)

func refused(format string, args ...any) error {
	return refusal{err: fmt.Errorf(format, args...)}
}

// refusal is an error a caller can act on: its text is the reason alone, and
// it is ErrRefused as well as what it wraps.
type refusal struct{ err error }

func (r refusal) Error() string   { return r.err.Error() }
func (r refusal) Unwrap() []error { return []error{r.err, ErrRefused} }

// runTarget is the application a run's member acts for, the secret's own
// name in it and the person it is kept for.
type runTarget struct {
	app    *application.Application
	secret string
	person string
	actor  string
}

// full is the name a placeholder writes for the target's secret.
func (t runTarget) full() string { return secretstore.AppName(t.app.Name, t.secret) }

// resolve reads which application a run's member acts for and which secret
// it names. A whole name must carry the run's own application.
func (s *Service) resolve(ctx context.Context, at scripttoken.Binding, req scripttoken.SecretRequest) (runTarget, error) {
	app, err := s.appOf(ctx, at)
	if err != nil {
		return runTarget{}, err
	}
	secret := req.Name
	if strings.HasPrefix(req.Name, secretref.AppPrefix) {
		owner, name, ok := secretref.AppName(req.Name)
		if !ok || owner != app.Name {
			return runTarget{}, refused("a script of application %s names its secrets %s<name> or by <name> alone", app.Name, secretref.AppPrefix+app.Name+"/")
		}
		secret = name
	}
	if !secretref.ValidName(secret) {
		return runTarget{}, refused("secret name %q must be lower case letters, digits, '.', '_' and '-', starting with a letter or digit, at most 63 characters", secret)
	}
	t := runTarget{app: app, secret: secret, actor: at.Actor}
	if req.ForPerson {
		if at.Person == "" {
			return runTarget{}, refused("for_person stores a secret for the person a request came from, and this run is on nobody's behalf")
		}
		t.person = at.Person
	}
	if at.Person != "" {
		t.actor = at.Person
	}
	return t, nil
}

// appOf is the application a run belongs to: the one a draft names, else
// the one holding its script.
func (s *Service) appOf(ctx context.Context, at scripttoken.Binding) (*application.Application, error) {
	var app *application.Application
	var err error
	script := at.Script
	if script == "" {
		script = at.ScriptID
	}
	switch {
	case at.Application != "":
		app, err = s.Apps.Get(ctx, at.Application)
	case script != "":
		app, err = s.Apps.Owning(ctx, application.KindScript, script)
	default:
		err = application.ErrNotFound
	}
	if errors.Is(err, application.ErrNotFound) {
		return nil, refused("an application's secrets are stored by its own scripts, and this script is not a part of an application; " +
			"run_draft takes application, which drafts a script in an application before it is one of its parts")
	}
	if err != nil {
		return nil, fmt.Errorf("reading the run's application: %w", err)
	}
	return app, nil
}

// Put stores the value under the run's application.
func (s *Service) Put(ctx context.Context, at scripttoken.Binding, req scripttoken.SecretRequest) (map[string]any, error) {
	t, err := s.resolve(ctx, at, req)
	if err != nil {
		return nil, err
	}
	if len(t.app.SecretConnections) == 0 {
		return nil, refused("application %s declares no connection its secrets may be sent through; its owner sets them under Secrets on the application's page", t.app.Name)
	}
	target := &writeTarget{store: s.Secrets, w: secretstore.AppWrite{
		Application: t.app.ID, AppName: t.app.Name, Secret: t.secret, Person: t.person, Kind: req.Kind,
		Connections: t.app.SecretConnections,
	}, full: t.full()}
	// What the run sends or answers from here on never repeats the value.
	secretref.FromContext(ctx).Add(t.full(), req.Value)
	receipt, err := s.Setter.Set(ctx, target, req.Value, t.actor)
	if err != nil {
		if errors.Is(err, secretstore.ErrInvalid) || errors.Is(err, secretset.ErrInvalid) {
			return nil, refusal{err: err}
		}
		return nil, fmt.Errorf("storing secret %s: %w", t.full(), err)
	}
	return map[string]any{
		keyName: t.full(), "set": receipt.Set, "set_by": receipt.SetBy, "set_at": receipt.SetAt.Format(time.RFC3339),
		keyForPerson: t.person != "",
	}, nil
}

// Delete removes the run's application's secret, answering whether one was
// there.
func (s *Service) Delete(ctx context.Context, at scripttoken.Binding, req scripttoken.SecretRequest) (map[string]any, error) {
	t, err := s.resolve(ctx, at, req)
	if err != nil {
		return nil, err
	}
	err = s.Secrets.DeleteApp(ctx, t.app.ID, t.secret, t.person)
	if errors.Is(err, secretstore.ErrNotFound) {
		return map[string]any{keyName: t.full(), "deleted": false, keyForPerson: t.person != ""}, nil
	}
	s.Setter.Removed(ctx, &writeTarget{full: t.full()}, t.actor, err)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store names the secret
	}
	return map[string]any{keyName: t.full(), "deleted": true, keyForPerson: t.person != ""}, nil
}

// Exists says whether the run's application holds the secret, who set it
// and when; never its value.
func (s *Service) Exists(ctx context.Context, at scripttoken.Binding, req scripttoken.SecretRequest) (map[string]any, error) {
	t, err := s.resolve(ctx, at, req)
	if err != nil {
		return nil, err
	}
	sec, err := s.Secrets.AppSecretOf(ctx, t.app.ID, t.app.Name, t.secret, t.person)
	if errors.Is(err, secretstore.ErrNotFound) {
		return map[string]any{keyName: t.full(), "exists": false, keyForPerson: t.person != ""}, nil
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the store names the secret
	}
	return map[string]any{
		keyName: t.full(), "exists": true, "set_by": sec.SetBy, "set_at": sec.SetAt.UTC().Format(time.RFC3339),
		keyForPerson: t.person != "",
	}, nil
}

// The keys of what Put, Delete and Exists answer.
const (
	keyName      = "name"
	keyForPerson = "for_person"
)

// writeTarget is one application secret as the setter stores it.
type writeTarget struct {
	store Store
	w     secretstore.AppWrite
	full  string
}

// Store writes the value as the application secret, keeping it only for the
// call.
func (w *writeTarget) Store(ctx context.Context, value, actor string, _ time.Time) error {
	w.w.Value, w.w.Actor = value, actor
	_, err := w.store.PutApp(ctx, w.w)
	w.w.Value = ""
	return err //nolint:wrapcheck // the store's refusal names the secret, never the value
}

// Kind is what the audit row calls an application secret.
func (*writeTarget) Kind() string { return "application_secret" }

// Name is the secret's full name, app/<application>/<name>.
func (w *writeTarget) Name() string { return w.full }

// checkConnections refuses a declaration the platform cannot hold.
func checkConnections(conns []string) ([]string, error) {
	out := make([]string, 0, len(conns))
	for _, c := range conns {
		c = strings.TrimSpace(c)
		switch {
		case c == "":
			return nil, refused("a connection name is empty")
		case slices.Contains(out, c):
			continue
		}
		out = append(out, c)
	}
	if len(out) > MaxConnections {
		return nil, refused("an application declares at most %d connections for its secrets", MaxConnections)
	}
	return out, nil
}

// PersonOf is whom a secret stored for a person is kept for: their address,
// as the endpoint request carried it, in lower case.
func PersonOf(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
