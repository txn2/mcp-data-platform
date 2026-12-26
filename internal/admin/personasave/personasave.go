// Package personasave is the one way a persona is stored, changed and deleted
// (#3480): its rules are checked, somebody must still be able to administer
// afterward, it is stored and then served, and the other replicas are told.
package personasave

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/admin/personarules"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// Where a persona is set.
const (
	SourceFile     = "file"
	SourceDatabase = "database"
	SourceBoth     = "both"
)

// ErrFileOnly is answered when a persona that only the configuration file
// defines is to be deleted: it would be back at the next start.
var ErrFileOnly = errors.New("this persona is defined in the config file and cannot be deleted via the admin API")

// ErrAdminPersona is answered when the administrator persona is to be deleted.
var ErrAdminPersona = errors.New("cannot delete the admin persona")

// InvalidError is a persona the platform cannot serve.
type InvalidError struct{ Err error }

func (e *InvalidError) Error() string { return e.Err.Error() }
func (e *InvalidError) Unwrap() error { return e.Err }

// noAdministrator is what a refused change says, in the words of the page.
const noAdministrator = "At least one administrator is required. Keep a role that someone has, or add a person manually first."

// Registry is the personas this replica serves.
type Registry interface {
	Get(name string) (*persona.Persona, bool)
	Register(p *persona.Persona) error
	Unregister(name string) error
}

// Saver stores personas.
type Saver struct {
	Registry Registry
	// Store is nil without a database: a change then lasts until a restart.
	Store personastore.Store
	// File is the persona the configuration file defines under a name, nil for
	// none.
	File func(name string) *persona.Persona
	// AdminPersona is the administrator persona's name.
	AdminPersona string
	// Keep runs a write unless it would leave nobody who can administer
	// (people.Service.KeepAnAdmin). Nil, with no directory of people, runs it.
	Keep func(ctx context.Context, c people.Change, write func(ctx context.Context) error) error
	// Versions are the newest entries of the Change Log for one persona. A
	// change of several is compared with them before the first is stored; nil
	// compares each only as it is stored.
	Versions func(ctx context.Context, name string) ([]configlog.Latest, error)
	// Announce tells the other replicas; nil tells none.
	Announce func()
	// Serves is told of every persona that now serves in place of another.
	Serves func(p *persona.Persona)
}

// Source says where a persona saved under name is set.
func (s *Saver) Source(name string) string {
	if s.FromFile(name) != nil {
		return SourceBoth
	}
	return SourceDatabase
}

// FromFile is the persona the configuration file defines, nil for none.
func (s *Saver) FromFile(name string) *persona.Persona {
	if s.File == nil {
		return nil
	}
	return s.File(name)
}

// Load reads a persona as it is stored, which another replica may have changed
// a moment ago, else as it is served.
func (s *Saver) Load(ctx context.Context, name string) (*persona.Persona, bool) {
	if s.Store != nil {
		if def, err := s.Store.Get(ctx, name); err == nil && def != nil {
			p := def.ToPersona()
			p.Source = s.Source(name)
			return p, true
		}
	}
	return s.Registry.Get(name)
}

// Item is one persona of a change.
type Item struct {
	// Persona is stored whole. One with ToFile set is not: the stored one goes
	// and the configuration file's, this one, serves again.
	Persona *persona.Persona
	ToFile  bool
	// Version is what the change of this one is based on, empty for no check.
	Version string
}

// Save stores p, whole, and serves it.
func (s *Saver) Save(ctx context.Context, p *persona.Persona, by string) error {
	version, _ := basedon.Version(ctx)
	return s.Apply(ctx, by, "", Item{Persona: p, Version: version})
}

// Apply makes one change of several personas, one after the other, unless it
// would leave nobody who can administer: refused is what is said then, empty
// for the usual sentence.
func (s *Saver) Apply(ctx context.Context, by, refused string, items ...Item) error {
	for _, it := range items {
		// The registry checks these rules too, but after the store: a rule it
		// refuses would already be stored.
		if err := personarules.Validate(it.Persona, s.AdminPersona); err != nil {
			return &InvalidError{Err: err}
		}
		if it.ToFile {
			it.Persona.Source = SourceFile
		} else {
			it.Persona.Source = s.Source(it.Persona.Name)
		}
	}
	change := people.Change{Refusal: cmp.Or(refused, noAdministrator), Personas: func(reg *persona.Registry) {
		for _, it := range items {
			_ = reg.Register(it.Persona)
		}
	}}
	return s.keeping(ctx, change, func(ctx context.Context) error {
		if err := s.compare(ctx, items); err != nil {
			return err
		}
		for _, it := range items {
			if err := s.applyOne(ctx, by, it); err != nil {
				return err
			}
			s.done(it.Persona)
		}
		return nil
	})
}

// compare refuses a change of several personas when somebody changed one of
// them since, so that none is stored without the others. No other change comes
// between: keeping lets one in at a time.
func (s *Saver) compare(ctx context.Context, items []Item) error {
	if s.Versions == nil || len(items) < 2 {
		return nil
	}
	for _, it := range items {
		if it.Version == "" {
			continue
		}
		found, err := s.Versions(ctx, it.Persona.Name)
		if err != nil {
			return fmt.Errorf("comparing the persona %q: %w", it.Persona.Name, err)
		}
		now := configlog.Latest{Version: configlog.NeverChanged}
		if len(found) > 0 {
			now = found[0]
		}
		if err := basedon.Check(basedon.With(ctx, it.Version), now.Version, now.ChangedBy, now.ChangedAt); err != nil {
			return fmt.Errorf("saving the persona %q: %w", it.Persona.Name, err)
		}
	}
	return nil
}

func (s *Saver) applyOne(ctx context.Context, by string, it Item) error {
	ctx = basedon.Without(ctx)
	if it.Version != "" {
		ctx = basedon.With(ctx, it.Version)
	}
	if it.ToFile {
		return s.remove(ctx, it.Persona.Name, by, it.Persona)
	}
	return s.store(ctx, it.Persona, by)
}

func (s *Saver) keeping(ctx context.Context, c people.Change, write func(ctx context.Context) error) error {
	if s.Keep == nil {
		return write(ctx)
	}
	return s.Keep(ctx, c, write)
}

func (s *Saver) done(p *persona.Persona) {
	if p != nil && s.Serves != nil {
		s.Serves(p)
	}
	if s.Announce != nil {
		s.Announce()
	}
}

// hold keeps a reload of the personas from running between the write to the
// store and the change of the registry (persona.Registry.HoldStore).
func (s *Saver) hold() (release func()) {
	if reg, ok := s.Registry.(interface{ HoldStore() func() }); ok {
		return reg.HoldStore()
	}
	return func() {}
}

// store stores p and then serves it: one that cannot be stored is not served.
func (s *Saver) store(ctx context.Context, p *persona.Persona, by string) error {
	release := s.hold()
	defer release()
	if s.Store != nil {
		if err := s.Store.Set(ctx, personastore.DefinitionFromPersona(p, by)); err != nil {
			return fmt.Errorf("storing the persona: %w", err)
		}
	}
	if err := s.Registry.Register(p); err != nil {
		return fmt.Errorf("registering the persona: %w", err)
	}
	return nil
}

// CanDelete refuses the persona every portal needs, and one that is only in
// the file.
func (s *Saver) CanDelete(name string) error {
	if name != "" && name == s.AdminPersona && s.FromFile(name) == nil {
		return ErrAdminPersona
	}
	if s.FromFile(name) != nil {
		if p, ok := s.Registry.Get(name); ok && p.Source == SourceFile {
			return ErrFileOnly
		}
	}
	return nil
}

// Delete removes the stored persona; the one of the configuration file, if
// there is one, serves again. It returns personastore.ErrNotFound when there
// was none to delete, and what CanDelete refuses is not deleted.
func (s *Saver) Delete(ctx context.Context, name, by string) error {
	if err := s.CanDelete(name); err != nil {
		return err
	}
	file := s.FromFile(name)
	change := people.Change{Refusal: noAdministrator, Personas: func(reg *persona.Registry) {
		_ = reg.Unregister(name)
		if file != nil {
			_ = reg.Register(file)
		}
	}}
	if err := s.keeping(ctx, change, func(ctx context.Context) error { return s.remove(ctx, name, by, file) }); err != nil {
		return err
	}
	s.done(file)
	return nil
}

// remove deletes from the store and then from the registry. The stored row
// decides whether there was one, not what this replica has loaded: another
// may have created it a moment ago, or deleted it and not been heard yet.
func (s *Saver) remove(ctx context.Context, name, by string, file *persona.Persona) error {
	release := s.hold()
	defer release()
	var err error
	if s.Store != nil {
		err = s.Store.Delete(configlog.WithAuthor(ctx, by), name)
	}
	gone := errors.Is(err, personastore.ErrNotFound)
	if err != nil && !gone {
		return fmt.Errorf("deleting persona %q: %w", name, err)
	}
	unregistered := s.Registry.Unregister(name)
	if file != nil {
		if err := s.Registry.Register(file); err != nil {
			// The stored persona is gone, and the next start serves the file's.
			slog.WarnContext(ctx, "the persona of the configuration file could not be served after the stored one was deleted",
				"persona", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
		}
		return nil
	}
	if gone || (s.Store == nil && unregistered != nil) {
		return personastore.ErrNotFound
	}
	return nil
}
