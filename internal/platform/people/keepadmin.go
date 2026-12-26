package people

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Change is what a write is about to do to who may administer, made on copies
// of the personas and of what is assigned to people.
type Change struct {
	// Personas edits the personas: their roles, order, kind, or that one is
	// there at all.
	Personas func(*persona.Registry)
	// People edits what is assigned to people.
	People func(*Snapshot)
	// Gone is the address of a person who is about to be deleted.
	Gone string
	// Refusal is said when nobody would administer; empty is the sentence for
	// a change of one person.
	Refusal string
}

// saving keeps one replica to one of these writes at a time, so it holds one
// connection for the lock and no more.
var saving sync.Mutex

// KeepAnAdmin runs write, unless c would leave nobody who can administer: the
// one check behind every way to change personas or people. Changes made on two
// replicas at once wait for each other, and each is judged on what the one
// before it saved.
func (s *Service) KeepAnAdmin(ctx context.Context, c Change, write func(ctx context.Context) error) error {
	saving.Lock()
	defer saving.Unlock()
	if s.Hold != nil {
		release, err := s.Hold(ctx)
		if err != nil {
			return err
		}
		defer release()
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	if err := s.CheckAdmin(ctx, c); err != nil {
		return err
	}
	if err := write(ctx); err != nil {
		return err
	}
	return s.reload(ctx)
}

// CheckAdmin refuses a change that would leave nobody who can administer, and
// changes nothing. A platform nobody administers yet refuses none.
func (s *Service) CheckAdmin(ctx context.Context, c Change) error {
	if s.AdminPersona == "" {
		return nil
	}
	people, err := s.Store.People(ctx)
	if err != nil {
		return err
	}
	before, after := s.Draft(ctx, Change{}), s.Draft(ctx, c)
	stays := slices.ContainsFunc(people, after.wouldAdminister)
	switch {
	case slices.ContainsFunc(people, after.Administers):
		return nil
	case slices.ContainsFunc(people, before.Administers):
	case stays || !slices.ContainsFunc(people, before.wouldAdminister):
		// Before the first administrator has signed in, those who were added
		// are all there is, and the last of them stays.
		return nil
	}
	msg := s.lastAdminMessage(c)
	if stays {
		msg += " " + notSignedIn
	}
	return &RefusalError{Code: RefusedLastAdmin, Message: msg}
}

const notSignedIn = "People who have not signed in yet are not counted."

func (s *Service) lastAdminMessage(c Change) string {
	if c.Refusal != "" {
		return c.Refusal
	}
	name := s.AdminPersona
	if p, ok := s.Registry.Get(name); ok {
		name = displayName(p)
	}
	return fmt.Sprintf("At least one administrator is required. Assign the persona “%s” to another person first.", name)
}

// Draft is who holds what once a change is made.
type Draft struct {
	registry *persona.Registry
	snap     Snapshot
	gone     string
	admin    func(roles []string) bool
}

// Draft answers for the platform as c would leave it, by the rules a sign-in
// is resolved with.
func (s *Service) Draft(ctx context.Context, c Change) Draft {
	d := Draft{registry: s.Registry.Copy(), snap: s.Resolver.Snapshot(), gone: c.Gone}
	if s.Current != nil {
		// Another replica may have saved a persona this one has not heard of.
		s.Current(ctx, d.registry)
	}
	if c.Personas != nil {
		c.Personas(d.registry)
	}
	if c.People != nil {
		c.People(&d.snap)
	}
	d.admin = d.registry.AdminRule(s.AdminPersona)
	return d
}

// Roles is what the person would present.
func (d Draft) Roles(p Person) []string {
	if p.Email == d.gone || d.snap.NoAccess[p.Email] {
		return []string{}
	}
	return presented(p.Roles, !p.Unverified, d.snap.Assigned[p.Email], d.snap.Roles[p.Email])
}

// Holds is the personas the person would hold, the first one deciding.
func (d Draft) Holds(p Person) []*persona.Persona { return d.registry.HeldForRoles(d.Roles(p)) }

// HoldersOf are the addresses of those of everyone who would hold a persona,
// in order.
func (d Draft) HoldersOf(name string, everyone []Person) []string {
	out := []string{}
	for _, p := range everyone {
		if d.has(name, d.Roles(p)) {
			out = append(out, p.Email)
		}
	}
	slices.Sort(out)
	return out
}

func (d Draft) has(name string, roles []string) bool {
	return slices.ContainsFunc(d.registry.HeldForRoles(roles), func(p *persona.Persona) bool { return p.Name == name })
}

// KeysOf counts the API keys in use that would hold a persona: by their own
// roles, or by those of the person a key without any belongs to.
func (d Draft) KeysOf(name string, keys []auth.APIKeySummary, everyone []Person) int {
	owners := make(map[string]Person, len(everyone))
	for _, p := range everyone {
		owners[p.Email] = p
	}
	n := 0
	for _, k := range keys {
		if !k.Expired && d.has(name, d.keyRoles(k, owners)) {
			n++
		}
	}
	return n
}

func (d Draft) keyRoles(k auth.APIKeySummary, owners map[string]Person) []string {
	if k.UserEmail == "" {
		return k.Roles
	}
	email := normalize(k.UserEmail)
	if person, isAlias := d.snap.Aliases[email]; isAlias {
		email = person
	}
	owner, known := owners[email]
	switch {
	case !known || d.snap.NoAccess[email]:
		return []string{}
	case len(k.Roles) > 0:
		return k.Roles
	}
	return d.Roles(owner)
}

// With is the draft with one more change of the personas.
func (d Draft) With(adminPersona string, change func(*persona.Registry)) Draft {
	d.registry = d.registry.Copy()
	change(d.registry)
	d.admin = d.registry.AdminRule(adminPersona)
	return d
}

// Administers reports whether the person could administer now: not somebody
// who was added and has never signed in, since the address may be wrong.
func (d Draft) Administers(p Person) bool { return !p.NotYet && d.wouldAdminister(p) }

// wouldAdminister counts somebody who has never signed in too.
func (d Draft) wouldAdminister(p Person) bool { return d.admin(d.Roles(p)) }

// Registry is the personas as the change would leave them.
func (d Draft) Registry() *persona.Registry { return d.registry }

// adminLock is the advisory lock of a change to who may administer.
const adminLock = 4_713_348_001

// How long a change waits for another one, and how often it looks.
const (
	holdFor  = 10 * time.Second
	holdLook = 50 * time.Millisecond
)

// errBusy is answered when another change has not ended in that time.
var errBusy = errors.New("another change of access is still being saved")

// Hold takes the lock every replica takes before it changes who may
// administer, and returns its release.
func (s *Store) Hold(ctx context.Context) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, holdFor)
	defer cancel()
	for {
		release, held, err := advisorylock.Try(ctx, s.db, advisorylock.ID(adminLock))
		if err != nil {
			return nil, fmt.Errorf("waiting for another change of access: %w", err)
		}
		if held {
			return release, nil
		}
		if !bgloop.Sleep(ctx, holdLook) {
			return nil, errBusy
		}
	}
}

// Assigned is what an administrator gave a person by hand, as the change
// would leave it, whether it applies to them now or not.
func (d Draft) Assigned(email string) []string { return d.snap.Assigned[email] }

// NoAccess reports whether the person is set to No access.
func (d Draft) NoAccess(email string) bool { return d.snap.NoAccess[email] }

// Without is the draft without one persona given to one person by hand.
func (d Draft) Without(email, name string) Draft {
	d.snap.Assigned = maps.Clone(d.snap.Assigned)
	d.snap.Assigned[email] = slices.DeleteFunc(slices.Clone(d.snap.Assigned[email]), func(have string) bool { return have == name })
	return d
}

// GivenBy are the roles of the person that give them a persona: none when
// they have it only because it was given by hand, though a role of theirs
// would give it if another persona did not come first.
func (d Draft) GivenBy(p Person, name string) []string {
	out := []string{}
	if !d.Without(p.Email, name).has(name, d.Without(p.Email, name).Roles(p)) {
		return out
	}
	for _, role := range d.Roles(p) {
		if !persona.IsAssignedRole(role) && !slices.Contains(out, role) && d.Gives(role, name) {
			out = append(out, role)
		}
	}
	return out
}

// Gives reports whether a role on its own gives a persona.
func (d Draft) Gives(role, name string) bool {
	return slices.ContainsFunc(d.registry.HeldForRolesIf([]string{role}, persona.CombineAll), func(p *persona.Persona) bool { return p.Name == name })
}

// AddedRoles are the roles an administrator gave a person.
func (d Draft) AddedRoles(email string) []string { return d.snap.Roles[email] }

// Clear is the draft with No access cleared for one person: what they would
// have then.
func (d Draft) Clear(email string) Draft {
	d.snap.NoAccess = maps.Clone(d.snap.NoAccess)
	delete(d.snap.NoAccess, email)
	return d
}
