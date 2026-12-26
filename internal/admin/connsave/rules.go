package connsave

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/connceiling"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// maxDescription is the longest description a save takes, in characters. A
// longer one that is stored can be saved again as it is.
const maxDescription = 4000

var newName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ErrTaken refuses adding a connection under the name of another.
var ErrTaken = &RefusedError{Status: http.StatusConflict, Text: "There is already a connection of this kind with this name. Choose another name, or change that connection."}

const logKeyError = "error"

// refuseWith is a refusal with a text as it is.
func refuseWith(status int, text string) *RefusedError {
	return &RefusedError{Status: status, Text: text}
}

// Name refuses a name a new connection cannot have, or one that is taken, by
// the configuration file or the platform itself too (#3470).
func (s Service) Name(ctx context.Context, kind, name string, all []connserved.Live) error {
	if !newName.MatchString(name) {
		return refuse(http.StatusBadRequest, "A name has 1 to 64 characters: small letters, numbers, dashes and underscores, and begins with a letter.")
	}
	if slices.ContainsFunc(all, func(l connserved.Live) bool { return l.Kind == kind && (l.Name == name || l.Connection == name) }) {
		return ErrTaken
	}
	if s.Exists(ctx, kind, name) {
		return ErrTaken // one whose secrets do not open is there too
	}
	return nil
}

// Exists reports whether the connection is saved.
func (s Service) Exists(ctx context.Context, kind, name string) bool {
	_, err := s.stored(ctx, kind, name)
	return !errors.Is(err, platform.ErrConnectionNotFound)
}

// Description refuses a new text that is too long.
func (s Service) Description(ctx context.Context, kind, name, text string) error {
	if utf8.RuneCountInString(text) <= maxDescription {
		return nil
	}
	if inst, err := s.stored(ctx, kind, name); err == nil && inst.Description == text {
		return nil
	}
	return refuse(http.StatusBadRequest, "A description has up to 4,000 characters.")
}

// withinLimits refuses a setting that is higher than a save takes. One that is
// stored already can be saved again as it is, so that the rest of the
// connection can be changed (#3476).
func withinLimits(kind string, config map[string]any, stored *platform.ConnectionInstance) error {
	var saved map[string]any
	if stored != nil {
		saved = stored.Config
	}
	over, found := connceiling.NewlyOver(kind, config, saved)
	if !found {
		return nil
	}
	return refuse(http.StatusBadRequest, "%s (%s) can be up to %s.", over.Label, over.Key, over.Most)
}

// SecretChanger changes which connections a stored secret may be sent by.
type SecretChanger interface {
	connsecretref.Scopes
	Change(ctx context.Context, name string, c secretstore.Change) (before, after secretstore.Secret, err error)
}

// Allowing is a save that also allows the connection to use stored secrets.
type Allowing struct {
	changer    SecretChanger
	connection string
	names      []string
	before     map[string][]string
}

// Allowing lets the connection use the stored secrets of names once Apply is
// called; the settings are judged as if it had been. Only an administrator
// saves a connection, who may change a secret's connections as well.
func (s *Service) Allowing(kind, name string, config map[string]any, names []string) (*Allowing, error) {
	if len(names) == 0 {
		return &Allowing{}, nil
	}
	changer, ok := s.Secrets.(SecretChanger)
	if !ok {
		return nil, refuse(http.StatusBadRequest, "Stored secrets are not available on this deployment.")
	}
	a := &Allowing{changer: changer, connection: connsecretref.FilledFor(kind, name, config), names: names, before: map[string][]string{}}
	s.Secrets = allowed{Scopes: changer, a: a}
	return a, nil
}

// allowed reads each named secret as if the connection were among those it may
// be sent by.
type allowed struct {
	connsecretref.Scopes
	a *Allowing
}

// Get implements connsecretref.Scopes.
func (s allowed) Get(ctx context.Context, name string) (secretstore.Secret, error) {
	sec, err := s.Scopes.Get(ctx, name)
	if err == nil && slices.Contains(s.a.names, name) && !slices.Contains(sec.AllowConnections, s.a.connection) {
		sec.AllowConnections = append(slices.Clone(sec.AllowConnections), s.a.connection)
	}
	return sec, err
}

// Apply allows the secrets, before the connection is saved: it reads them as
// it is put to use.
func (a *Allowing) Apply(ctx context.Context, by string) error {
	for _, name := range a.names {
		sec, err := a.changer.Get(ctx, name)
		if err != nil {
			return fmt.Errorf("reading secret %q: %w", name, err)
		}
		if slices.Contains(sec.AllowConnections, a.connection) {
			continue
		}
		next := append(slices.Clone(sec.AllowConnections), a.connection)
		if _, _, err := a.changer.Change(ctx, name, secretstore.Change{AllowConnections: &next, Actor: by}); err != nil {
			return fmt.Errorf("allowing secret %q: %w", name, err)
		}
		a.before[name] = sec.AllowConnections
	}
	return nil
}

// Allowed are the secrets Apply changed.
func (a *Allowing) Allowed() []string {
	out := []string{}
	for _, name := range a.names {
		if _, changed := a.before[name]; changed {
			out = append(out, name)
		}
	}
	return out
}

// Undo takes back what Apply allowed, for a connection that was not saved.
func (a *Allowing) Undo(ctx context.Context, by string) error {
	var errs []error
	for name, was := range a.before {
		if _, _, err := a.changer.Change(ctx, name, secretstore.Change{AllowConnections: &was, Actor: by}); err != nil {
			errs = append(errs, fmt.Errorf("secret %q: %w", name, err))
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("taking back what was allowed: %w", errors.Join(errs...))
}
