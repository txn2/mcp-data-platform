package people

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Refusal codes, each a rule an administrator's change broke. The admin API
// answers each with its message, which names what to do instead.
const (
	RefusedLastAdmin       = "last_administrator"
	RefusedExternalPersona = "external_persona"
	RefusedUnknownPersona  = "unknown_persona"
	RefusedNoPersonas      = "no_personas"
	RefusedAddressSeen     = "address_seen"
	RefusedAddressSignedIn = "address_signed_in"
	RefusedAddressHeld     = "address_held"
	RefusedOwnAddress      = "own_address"
	RefusedRemovePrimary   = "remove_primary"
	RefusedNotAnAddress    = "not_an_address"
	RefusedReservedRole    = "reserved_role"
	RefusedRoleShape       = "role_shape"
	RefusedRoleNotHeld     = "role_not_held"
)

// ErrNoPerson is answered for an address the directory holds no person for.
var ErrNoPerson = errors.New("no such person")

// RefusalError is a change a rule refused.
type RefusalError struct {
	Code    string
	Message string
	// Seen is what the platform knows of an address refused as a new person.
	Seen *Seen
	// Alias is what the platform found for an address refused as an alias.
	Alias *AliasCheck
}

func (r *RefusalError) Error() string { return r.Message }

// Refusal is what the person is told.
func (r *RefusalError) Refusal() string { return r.Message }

// Backend is the storage the service and the admin API read and write; the
// Postgres Store implements it.
type Backend interface {
	People(ctx context.Context) ([]Person, error)
	Exists(ctx context.Context, email string) (bool, error)
	SetPersonas(ctx context.Context, email string, personas []string, by string) error
	ClearPersonas(ctx context.Context, email string) error
	SetNoAccess(ctx context.Context, email string, on bool, by string) (bool, error)
	AddAlias(ctx context.Context, alias, email, by string) (AliasCheck, error)
	CheckAlias(ctx context.Context, alias, email string) (AliasCheck, error)
	RemoveAlias(ctx context.Context, alias, email string) (bool, error)
	SetPrimary(ctx context.Context, email, address string) error
	AddPerson(ctx context.Context, p NewPerson) (Seen, error)
	AddPeople(ctx context.Context, all []NewPerson) (Adding, error)
	DropAdded(ctx context.Context, was []Access) ([]string, error)
	SetNotifyTo(ctx context.Context, email, address string) error
	Directory(ctx context.Context, email string) ([]Entry, error)
	Addresses(ctx context.Context, email string) ([]Address, error)
	AssignedRoles(ctx context.Context, email string) ([]AssignedRole, error)
	AssignedPersonas(ctx context.Context, email string) ([]AssignedPersona, error)
	AddRole(ctx context.Context, email, role, by string) (bool, error)
	RemoveRole(ctx context.Context, email, role string) (bool, error)
	Access(ctx context.Context, emails []string) ([]Access, error)
	PutAccess(ctx context.Context, before, next []Access) error
}

var _ Backend = (*Store)(nil)

// Service carries out an administrator's changes to people under the rules
// the approved design states, and reloads the resolver after each so the
// replica that made it answers with it at once (the others reload on the
// notification the tables' triggers send).
type Service struct {
	Store        Backend
	Resolver     *Resolver
	Registry     *persona.Registry
	AdminPersona string
	// Stored reads a persona from the store every replica shares, for a name
	// this replica's registry does not hold yet: one created on another
	// replica moments ago. Nil reads the registry alone.
	Stored func(ctx context.Context, name string) (*persona.Persona, bool)
	// Current brings a copy of the personas up to the store every replica
	// shares. Nil keeps what this replica holds.
	Current func(ctx context.Context, reg *persona.Registry)
	// Hold keeps other replicas from changing who may administer until it is
	// released. Nil is one replica.
	Hold func(ctx context.Context) (release func(), err error)
}

// AssignPersonas makes personas the ones assigned to email, added to what
// their identity provider roles grant (#3561).
func (s *Service) AssignPersonas(ctx context.Context, email string, personas []string, by string) error {
	email = normalize(email)
	if len(personas) == 0 {
		return &RefusalError{
			Code:    RefusedNoPersonas,
			Message: "choose at least one persona; to take every assigned persona away, remove the assigned personas",
		}
	}
	names, err := s.checkPersonas(ctx, personas)
	if err != nil {
		return err
	}
	return s.ofPerson(ctx, email, func(snap *Snapshot) { snap.Assigned[email] = names }, func(ctx context.Context) error {
		return s.Store.SetPersonas(ctx, email, names, by)
	})
}

// NewPerson is someone added before their first sign-in: their address and
// name, the personas assigned to them, and the administrator adding them.
type NewPerson struct {
	Email     string
	FirstName string
	LastName  string
	Personas  []string
	By        string
}

// AddPerson adds someone who has not signed in yet, with personas assigned
// to them; none adds them only so people can share with them.
func (s *Service) AddPerson(ctx context.Context, p NewPerson) error {
	address, ok := validAddress(p.Email)
	if !ok {
		return &RefusalError{Code: RefusedNotAnAddress, Message: "enter an email address"}
	}
	names, err := s.checkPersonas(ctx, p.Personas)
	if err != nil {
		return err
	}
	seen, err := s.Store.AddPerson(ctx, NewPerson{
		Email: address, FirstName: user.SanitizeName(p.FirstName), LastName: user.SanitizeName(p.LastName),
		Personas: names, By: p.By,
	})
	if err != nil {
		return err
	}
	if seen.Here() {
		return &RefusalError{
			Code: RefusedAddressSeen, Seen: &seen,
			Message: "this address already signs in as someone; open their page instead",
		}
	}
	return s.reload(ctx)
}

// ChooseNotifyTo records which of their addresses a person's notifications
// go to; the primary when address is their primary.
func (s *Service) ChooseNotifyTo(ctx context.Context, email, address string) error {
	email = s.Resolver.RecordOf(email)
	address = normalize(address)
	if s.Resolver.RecordOf(address) != email {
		return &RefusalError{Code: RefusedNotAnAddress, Message: "this is not one of your addresses"}
	}
	if address == s.Resolver.PrimaryOf(email) {
		address = ""
	}
	return s.Store.SetNotifyTo(ctx, email, address)
}

// ReturnToIdentityProvider removes every persona assigned to email; they
// keep what their identity provider roles grant.
func (s *Service) ReturnToIdentityProvider(ctx context.Context, email string) error {
	email = normalize(email)
	return s.ofPerson(ctx, email, func(snap *Snapshot) { delete(snap.Assigned, email) }, func(ctx context.Context) error {
		return s.Store.ClearPersonas(ctx, email)
	})
}

// SetNoAccess sets or clears No access on email.
func (s *Service) SetNoAccess(ctx context.Context, email string, on bool, by string) error {
	email = normalize(email)
	return s.ofPerson(ctx, email, func(snap *Snapshot) { snap.NoAccess[email] = on }, func(ctx context.Context) error {
		found, err := s.Store.SetNoAccess(ctx, email, on, by)
		if err == nil && !found {
			err = ErrNoPerson
		}
		return err
	})
}

// Delete removes a person with remove, unless nobody could administer after.
func (s *Service) Delete(ctx context.Context, email string, remove func(ctx context.Context) error) error {
	return s.KeepAnAdmin(ctx, Change{Gone: normalize(email)}, remove)
}

// ofPerson makes a change to the person at email that is there and can be
// made without leaving nobody to administer.
func (s *Service) ofPerson(ctx context.Context, email string, change func(*Snapshot), write func(ctx context.Context) error) error {
	found, err := s.Store.Exists(ctx, email)
	if err != nil {
		return err
	}
	if !found {
		return ErrNoPerson
	}
	return s.KeepAnAdmin(ctx, Change{People: change}, func(ctx context.Context) error {
		if err := s.checkVersion(ctx, email); err != nil {
			return err
		}
		return write(ctx)
	})
}

// AddAlias adds an address to the person at email, and what is addressed to
// it follows them: its shares, view shares and site grants, and a directory
// entry an administrator made for it that never signed in (#2894). It is
// refused only for an address someone signed in with, which is a person of
// its own, and for one that is already another person's.
func (s *Service) AddAlias(ctx context.Context, email, alias, by string) (AliasMoves, error) {
	email, address, err := s.aliasArgs(ctx, email, alias)
	if err != nil {
		return AliasMoves{}, err
	}
	if _, err := s.CheckAlias(ctx, email, address); err != nil {
		return AliasMoves{}, err
	}
	var moves AliasMoves
	// An entry made for the address goes, with the personas assigned to it.
	err = s.KeepAnAdmin(ctx, Change{Gone: address}, func(ctx context.Context) error {
		check, err := s.Store.AddAlias(ctx, address, email, by)
		if err != nil {
			return err
		}
		if refusal := aliasRefusal(check, email); refusal != nil {
			return refusal
		}
		moves = check.Moves
		return nil
	})
	return moves, err
}

// CheckAlias is what adding alias to the person at email would do: the
// refusal it would meet, or what would move. It changes nothing.
func (s *Service) CheckAlias(ctx context.Context, email, alias string) (AliasMoves, error) {
	email, address, err := s.aliasArgs(ctx, email, alias)
	if err != nil {
		return AliasMoves{}, err
	}
	check, err := s.Store.CheckAlias(ctx, address, email)
	if err != nil {
		return AliasMoves{}, err
	}
	if refusal := aliasRefusal(check, email); refusal != nil {
		return AliasMoves{}, refusal
	}
	return check.Moves, nil
}

// aliasArgs normalizes an alias request and refuses one that is not an
// address, is the person's own, or names nobody.
func (s *Service) aliasArgs(ctx context.Context, email, alias string) (person, address string, err error) {
	email = normalize(email)
	address, ok := validAddress(alias)
	if !ok {
		return "", "", &RefusalError{Code: RefusedNotAnAddress, Message: "enter an email address"}
	}
	if address == email {
		return "", "", &RefusalError{Code: RefusedOwnAddress, Message: "this is already the person's own address"}
	}
	if !s.exists(ctx, email) {
		return "", "", ErrNoPerson
	}
	return email, address, nil
}

// aliasRefusal is the refusal check meets, nil when it meets none.
func aliasRefusal(check AliasCheck, email string) *RefusalError {
	switch {
	case check.HeldBy == email:
		return &RefusalError{Code: RefusedOwnAddress, Alias: &check, Message: "this is already one of the person's addresses"}
	case check.HeldBy != "":
		return &RefusalError{
			Code: RefusedAddressHeld, Alias: &check,
			Message: "this address belongs to " + check.HeldBy + "; remove it from them first",
		}
	case check.SignedIn:
		return &RefusalError{
			Code: RefusedAddressSignedIn, Alias: &check,
			Message: "someone has signed in with this address, so it is a person of its own and can't become another person's address",
		}
	}
	return nil
}

// RemoveAlias removes an address from the person at email. The address shown
// as primary cannot be removed: another is made primary first.
func (s *Service) RemoveAlias(ctx context.Context, email, alias string) error {
	email = normalize(email)
	address := normalize(alias)
	if s.Resolver.PrimaryOf(email) == address {
		return &RefusalError{Code: RefusedRemovePrimary, Message: "make another address primary before removing this one"}
	}
	found, err := s.Store.RemoveAlias(ctx, address, email)
	if err != nil {
		return err
	}
	if !found {
		return ErrNoPerson
	}
	return s.reload(ctx)
}

// MakePrimary makes one of the person's addresses the one the platform shows
// and emails. Records stay keyed by the address the person started with.
func (s *Service) MakePrimary(ctx context.Context, email, address string) error {
	email = normalize(email)
	address = normalize(address)
	if !s.exists(ctx, email) {
		return ErrNoPerson
	}
	switch {
	case address == email:
		address = ""
	case s.Resolver.RecordOf(address) != email:
		return &RefusalError{Code: RefusedNotAnAddress, Message: "this is not one of the person's addresses"}
	}
	if err := s.Store.SetPrimary(ctx, email, address); err != nil {
		return err
	}
	return s.reload(ctx)
}

// checkPersonas returns personas sorted without repeats, refusing a name no
// persona has and an external persona.
func (s *Service) checkPersonas(ctx context.Context, personas []string) ([]string, error) {
	names := slices.Compact(slices.Sorted(slices.Values(personas)))
	for _, name := range names {
		p, ok := s.persona(ctx, name)
		if !ok || p.Combined() {
			return nil, &RefusalError{Code: RefusedUnknownPersona, Message: fmt.Sprintf("there is no persona named %q", name)}
		}
		if p.External {
			return nil, &RefusalError{
				Code:    RefusedExternalPersona,
				Message: fmt.Sprintf("%s is an external persona; external personas come only from identity provider roles", displayName(p)),
			}
		}
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

// persona is the persona named name: this replica's registry, else the
// shared store, which holds one another replica created before this one
// reloaded.
func (s *Service) persona(ctx context.Context, name string) (*persona.Persona, bool) {
	if p, ok := s.Registry.Get(name); ok {
		return p, true
	}
	if s.Stored == nil {
		return nil, false
	}
	return s.Stored(ctx, name)
}

// Effective returns the personas the person at email holds now, primary
// first, and whether any is assigned to them in the platform.
func (s *Service) Effective(p Person) (held []string, assigned bool) {
	if s.Resolver.NoAccess(p.Email) {
		return []string{}, false
	}
	names := s.Resolver.Assigned(p.Email)
	return s.holding(p, names, s.Resolver.Roles(p.Email)), len(names) > 0
}

// RolesOf is what the person would present on their next request, by the
// rule a sign-in is resolved with: none under No access.
func (s *Service) RolesOf(p Person) []string {
	if s.Resolver.NoAccess(p.Email) {
		return []string{}
	}
	return presented(p.Roles, !p.Unverified, s.Resolver.Assigned(p.Email), s.Resolver.Roles(p.Email))
}

// holding is the personas the person would hold with these personas and
// roles assigned to them in the platform.
func (s *Service) holding(p Person, assigned, roles []string) []string {
	return personaNames(s.Registry.HeldForRoles(presented(p.Roles, !p.Unverified, assigned, roles)))
}

// Version is what an administrator's change of the person at email is based
// on: what is assigned to them.
func (s *Service) Version(email string) string {
	snap := s.Resolver.Snapshot()
	email = normalize(email)
	sum := sha256.New()
	for _, list := range [][]string{snap.Assigned[email], snap.Roles[email]} {
		_, _ = fmt.Fprintf(sum, "%q", slices.Sorted(slices.Values(list)))
	}
	_, _ = fmt.Fprint(sum, snap.NoAccess[email], snap.Primary[email])
	return hex.EncodeToString(sum.Sum(nil))[:versionLength]
}

// versionLength is how much of the sum tells two states of a person apart.
const versionLength = 16

// checkVersion refuses a change based on what was assigned before somebody
// else changed it.
func (s *Service) checkVersion(ctx context.Context, email string) error {
	if err := basedon.Check(ctx, s.Version(email), "", time.Time{}); err != nil {
		return fmt.Errorf("changing a person's access: %w", err)
	}
	return nil
}

func (s *Service) exists(ctx context.Context, email string) bool {
	found, err := s.Store.Exists(ctx, email)
	return err == nil && found
}

func (s *Service) reload(ctx context.Context) error {
	return s.Resolver.Reload(ctx)
}

func personaNames(held []*persona.Persona) []string {
	out := make([]string, 0, len(held))
	for _, p := range held {
		out = append(out, p.Name)
	}
	return out
}

func displayName(p *persona.Persona) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Name
}

func validAddress(raw string) (string, bool) {
	n, err := user.NormalizeEmail(raw)
	return n, err == nil
}

// roleShape is what a role assigned in the platform may be (#2902): the
// characters an identity provider's role carries, and no longer than the
// table's CHECK allows.
var roleShape = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// checkRole returns role trimmed, refusing the reserved persona prefix and a
// role an identity provider would not send.
func checkRole(raw string) (string, error) {
	role := strings.TrimSpace(raw)
	if persona.IsAssignedRole(role) {
		return "", &RefusalError{
			Code: RefusedReservedRole,
			Message: fmt.Sprintf("roles starting with %s are how the platform marks assigned personas; assign the persona instead",
				persona.AssignedRolePrefix),
		}
	}
	if !roleShape.MatchString(role) {
		return "", &RefusalError{
			Code:    RefusedRoleShape,
			Message: "a role is 1 to 128 letters, digits and . _ - : as an identity provider would send it",
		}
	}
	return role, nil
}

// AddRole assigns role to the person at email in the platform (#2902): they
// present it on their next request, beside their personas' roles.
func (s *Service) AddRole(ctx context.Context, email, role, by string) error {
	email = normalize(email)
	role, err := checkRole(role)
	if err != nil {
		return err
	}
	return s.ofPerson(ctx, email, func(snap *Snapshot) { snap.Roles[email] = append(slices.Clone(snap.Roles[email]), role) },
		func(ctx context.Context) error {
			_, err := s.Store.AddRole(ctx, email, role, by)
			return err
		})
}

// RemoveRole takes an assigned role from the person at email. It is refused
// when it would leave nobody able to reach the administrator persona.
func (s *Service) RemoveRole(ctx context.Context, email, role string) error {
	email = normalize(email)
	role = strings.TrimSpace(role)
	if !slices.Contains(s.Resolver.Roles(email), role) {
		if !s.exists(ctx, email) {
			return ErrNoPerson
		}
		return &RefusalError{Code: RefusedRoleNotHeld, Message: fmt.Sprintf("%s was not assigned %q in the platform", email, role)}
	}
	return s.ofPerson(ctx, email, func(snap *Snapshot) {
		snap.Roles[email] = slices.DeleteFunc(slices.Clone(snap.Roles[email]), func(r string) bool { return r == role })
	}, func(ctx context.Context) error {
		_, err := s.Store.RemoveRole(ctx, email, role)
		return err
	})
}

// RoleReach is what assigning a role to a person would change in the
// personas they hold (#2902).
type RoleReach struct {
	Role     string   `json:"role" example:"dp_analyst"`
	Personas []string `json:"personas"`
	// Assigned reports that personas are assigned to the person in the
	// platform; they keep those whatever roles they hold.
	Assigned bool `json:"personas_assigned"`
	// Unverified reports that the person's address was not verified at their
	// last sign-in, so no role assigned here applies to them yet.
	Unverified bool `json:"unverified_address"`
	// Folders are the personas whose folder and prompts the role opens: a
	// persona listing a role makes its holder a member whatever persona they
	// hold.
	Folders []string `json:"persona_folders"`
}

// roleFolders is the personas listing role, by name.
func (s *Service) roleFolders(role string) []string {
	out := []string{}
	for _, p := range s.Registry.All() {
		if !p.Combined() && slices.Contains(p.Roles, role) {
			out = append(out, p.Name)
		}
	}
	slices.Sort(out)
	return out
}

// CheckRole says what assigning role to the person at email would change,
// changing nothing; it is refused as AddRole would refuse it.
func (s *Service) CheckRole(ctx context.Context, email, role string) (RoleReach, error) {
	email = normalize(email)
	role, err := checkRole(role)
	if err != nil {
		return RoleReach{Folders: []string{}}, err
	}
	people, err := s.Store.People(ctx)
	if err != nil {
		return RoleReach{}, err
	}
	i := slices.IndexFunc(people, func(p Person) bool { return p.Email == email })
	if i < 0 {
		return RoleReach{}, ErrNoPerson
	}
	reach := RoleReach{Role: role, Personas: []string{}, Folders: s.roleFolders(role), Unverified: people[i].Unverified}
	now, assigned := s.Effective(people[i])
	reach.Assigned = assigned
	if s.Resolver.NoAccess(email) {
		return reach, nil
	}
	after := s.holding(people[i], s.Resolver.Assigned(email), append(s.Resolver.Roles(email), role))
	for _, name := range after {
		if !slices.Contains(now, name) {
			reach.Personas = append(reach.Personas, name)
		}
	}
	return reach, nil
}
