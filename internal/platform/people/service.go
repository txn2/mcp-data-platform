package people

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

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
	SetNotifyTo(ctx context.Context, email, address string) error
	Directory(ctx context.Context, email string) ([]Entry, error)
	Addresses(ctx context.Context, email string) ([]Address, error)
	AssignedRoles(ctx context.Context, email string) ([]AssignedRole, error)
	AddRole(ctx context.Context, email, role, by string) (bool, error)
	RemoveRole(ctx context.Context, email, role string) (bool, error)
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
}

// AssignPersonas makes email a managed person holding personas.
func (s *Service) AssignPersonas(ctx context.Context, email string, personas []string, by string) error {
	email = normalize(email)
	if len(personas) == 0 {
		return &RefusalError{
			Code:    RefusedNoPersonas,
			Message: "choose at least one persona; to remove assigned personas, return to identity provider roles",
		}
	}
	names, err := s.checkPersonas(ctx, personas)
	if err != nil {
		return err
	}
	if err := s.keepsAnAdmin(ctx, email, func(Person) []string { return names }); err != nil {
		return err
	}
	if err := s.Store.SetPersonas(ctx, email, names, by); err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	return s.reload(ctx)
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
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	if seen.Person || seen.Alias || seen.Primary {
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
	return s.Store.SetNotifyTo(ctx, email, address) //nolint:wrapcheck // the store's error names what it was reading
}

// ReturnToIdentityProvider removes every persona assigned to email.
func (s *Service) ReturnToIdentityProvider(ctx context.Context, email string) error {
	email = normalize(email)
	if err := s.keepsAnAdmin(ctx, email, func(p Person) []string { return s.idpPersonas(p.Roles) }); err != nil {
		return err
	}
	if err := s.Store.ClearPersonas(ctx, email); err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	return s.reload(ctx)
}

// SetNoAccess sets or clears No access on email.
func (s *Service) SetNoAccess(ctx context.Context, email string, on bool, by string) error {
	email = normalize(email)
	if on {
		if err := s.keepsAnAdmin(ctx, email, func(Person) []string { return nil }); err != nil {
			return err
		}
	}
	found, err := s.Store.SetNoAccess(ctx, email, on, by)
	if err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	if !found {
		return ErrNoPerson
	}
	return s.reload(ctx)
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
	check, err := s.Store.AddAlias(ctx, address, email, by)
	if err != nil {
		return AliasMoves{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	if refusal := aliasRefusal(check, email); refusal != nil {
		return AliasMoves{}, refusal
	}
	return check.Moves, s.reload(ctx)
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
		return AliasMoves{}, err //nolint:wrapcheck // the store's error names what it was reading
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
		return err //nolint:wrapcheck // the store's error names what it was reading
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
		return err //nolint:wrapcheck // the store's error names what it was reading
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
// first, and whether they were assigned in the platform.
func (s *Service) Effective(p Person) (held []string, assigned bool) {
	if s.Resolver.NoAccess(p.Email) {
		return []string{}, false
	}
	if names := s.Resolver.Assigned(p.Email); len(names) > 0 {
		roles := make([]string, len(names))
		for i, n := range names {
			roles[i] = persona.AssignedRole(n)
		}
		return personaNames(s.Registry.HeldForRoles(roles)), true
	}
	return s.idpPersonas(append(slices.Clone(p.Roles), s.Resolver.Roles(p.Email)...)), false
}

func (s *Service) idpPersonas(roles []string) []string {
	return personaNames(s.Registry.HeldForRoles(withoutAssigned(roles)))
}

// keepsAnAdmin refuses a change that leaves no person reaching the
// administrator persona. after is what the person at email would hold.
func (s *Service) keepsAnAdmin(ctx context.Context, email string, after func(Person) []string) error {
	if s.AdminPersona == "" {
		return nil
	}
	people, err := s.Store.People(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	target, others := s.splitAdmins(people, email)
	if target == nil {
		return ErrNoPerson
	}
	if others {
		return nil
	}
	now, _ := s.Effective(*target)
	if slices.Contains(now, s.AdminPersona) && !slices.Contains(after(*target), s.AdminPersona) {
		name := s.AdminPersona
		if p, ok := s.Registry.Get(name); ok {
			name = displayName(p)
		}
		return &RefusalError{
			Code:    RefusedLastAdmin,
			Message: fmt.Sprintf("this is the only person who can reach %s; give %s to someone else first", name, name),
		}
	}
	return nil
}

// splitAdmins finds email among people and reports whether anyone else
// holds the administrator persona.
func (s *Service) splitAdmins(people []Person, email string) (target *Person, others bool) {
	for i := range people {
		if people[i].Email == email {
			target = &people[i]
			continue
		}
		if held, _ := s.Effective(people[i]); slices.Contains(held, s.AdminPersona) {
			others = true
		}
	}
	return target, others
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
	if !s.exists(ctx, email) {
		return ErrNoPerson
	}
	if _, err := s.Store.AddRole(ctx, email, role, by); err != nil {
		return err //nolint:wrapcheck // the store's error names what it was writing
	}
	return s.reload(ctx)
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
	if err := s.keepsAnAdmin(ctx, email, func(p Person) []string { return s.heldWithout(p, role) }); err != nil {
		return err
	}
	if _, err := s.Store.RemoveRole(ctx, email, role); err != nil {
		return err //nolint:wrapcheck // the store's error names what it was writing
	}
	return s.reload(ctx)
}

// heldWithout is the personas the person would hold without the assigned
// role. Assigned personas do not depend on roles, so a managed person keeps
// theirs.
func (s *Service) heldWithout(p Person, role string) []string {
	if held, assigned := s.Effective(p); assigned || s.Resolver.NoAccess(p.Email) {
		return held
	}
	rest := slices.DeleteFunc(s.Resolver.Roles(p.Email), func(r string) bool { return r == role })
	return s.idpPersonas(append(slices.Clone(p.Roles), rest...))
}

// RoleReach is what assigning a role to a person would change in the
// personas they hold (#2902): the personas it adds, for a person whose
// personas come from roles; none for a person whose personas are assigned.
type RoleReach struct {
	Role     string   `json:"role" example:"dp_analyst"`
	Personas []string `json:"personas"`
	// Assigned reports that the person's personas are assigned in the
	// platform, so no role changes them.
	Assigned bool `json:"personas_assigned"`
	// Folders are the personas whose folder and prompts the role opens: a
	// persona listing a role makes its holder a member whatever persona they
	// hold, an assigned person included.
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
		return RoleReach{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	i := slices.IndexFunc(people, func(p Person) bool { return p.Email == email })
	if i < 0 {
		return RoleReach{}, ErrNoPerson
	}
	reach := RoleReach{Role: role, Personas: []string{}, Folders: s.roleFolders(role)}
	now, assigned := s.Effective(people[i])
	if assigned || s.Resolver.NoAccess(email) {
		reach.Assigned = assigned
		return reach, nil
	}
	after := s.idpPersonas(append(append(slices.Clone(people[i].Roles), s.Resolver.Roles(email)...), role))
	for _, name := range after {
		if !slices.Contains(now, name) {
			reach.Personas = append(reach.Personas, name)
		}
	}
	return reach, nil
}
