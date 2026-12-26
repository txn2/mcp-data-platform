package people

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"sync"
)

// memory is a Backend and Loader over maps, for the service's rules.
type memory struct {
	mu       sync.Mutex
	people   map[string]*Entry
	aliases  map[string]string
	assigned map[string][]string
	roles    map[string][]string
	seen     map[string]Seen
	// moves is what is addressed to an address, moved when it becomes an
	// alias.
	moves map[string]AliasMoves
	fail  error
}

func newMemory(people ...Entry) *memory {
	m := &memory{people: map[string]*Entry{}, aliases: map[string]string{}, assigned: map[string][]string{}, roles: map[string][]string{}, seen: map[string]Seen{}, moves: map[string]AliasMoves{}}
	for i := range people {
		e := people[i]
		m.people[e.Email] = &e
	}
	return m
}

func (m *memory) Load(context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return Snapshot{}, m.fail
	}
	snap := Snapshot{
		Aliases: map[string]string{}, Subjects: map[string]string{}, Primary: map[string]string{},
		Assigned: map[string][]string{}, Roles: map[string][]string{}, NoAccess: map[string]bool{},
	}
	maps.Copy(snap.Aliases, m.aliases)
	for e, roles := range m.roles {
		snap.Roles[e] = slices.Clone(roles)
	}
	for e, names := range m.assigned {
		snap.Assigned[e] = slices.Clone(names)
	}
	for _, p := range m.people {
		if p.NoAccess {
			snap.NoAccess[p.Email] = true
		}
		if p.Primary != "" {
			snap.Primary[p.Email] = p.Primary
		}
	}
	return snap, nil
}

func (m *memory) People(context.Context) ([]Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := []Person{}
	for _, p := range m.people {
		out = append(out, p.Person())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (m *memory) Exists(_ context.Context, email string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.people[email]
	return ok, m.fail
}

func (m *memory) SetPersonas(_ context.Context, email string, personas []string, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assigned[email] = slices.Clone(personas)
	return m.fail
}

func (m *memory) ClearPersonas(_ context.Context, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.assigned, email)
	return m.fail
}

func (m *memory) SetNoAccess(_ context.Context, email string, on bool, by string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.people[email]
	if !ok {
		return false, m.fail
	}
	p.NoAccess, p.NoAccessBy = on, by
	return true, m.fail
}

func (m *memory) AddAlias(_ context.Context, alias, email, _ string) (AliasCheck, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.checkLocked(alias)
	if c.Refused() {
		return c, nil
	}
	m.aliases[alias] = email
	for a, holder := range m.aliases {
		if holder == alias {
			m.aliases[a] = email
		}
	}
	if c.Moves.DirectoryEntry {
		delete(m.people, alias)
		delete(m.assigned, alias)
	}
	delete(m.moves, alias)
	return c, m.fail
}

func (m *memory) CheckAlias(_ context.Context, alias, _ string) (AliasCheck, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checkLocked(alias), m.fail
}

// checkLocked is the store's alias check over the maps.
func (m *memory) checkLocked(alias string) AliasCheck {
	c := AliasCheck{HeldBy: m.aliases[alias], Moves: m.moves[alias]}
	for _, p := range m.people {
		if p.Primary == alias {
			c.HeldBy = p.Email
		}
	}
	if p, ok := m.people[alias]; ok {
		c.SignedIn, c.LastSeenAt = p.LastSeenAt != nil, p.LastSeenAt
		c.Moves.DirectoryEntry = p.LastSeenAt == nil
	}
	for _, holder := range m.aliases {
		if holder == alias {
			c.Moves.Addresses++
		}
	}
	return c
}

func (m *memory) seenLocked(address string) Seen {
	s := m.seen[address]
	if _, ok := m.people[address]; ok {
		s.Person = true
	}
	if _, ok := m.aliases[address]; ok {
		s.Alias = true
	}
	return s
}

func (m *memory) RemoveAlias(_ context.Context, alias, email string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aliases[alias] != email {
		return false, m.fail
	}
	delete(m.aliases, alias)
	return true, m.fail
}

func (m *memory) SetPrimary(_ context.Context, email, address string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.people[email]; ok {
		p.Primary = address
	}
	return m.fail
}

func (m *memory) AddPerson(_ context.Context, p NewPerson) (Seen, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.seenLocked(p.Email); s.Person || s.Alias || s.Primary {
		return s, nil
	}
	m.people[p.Email] = &Entry{Email: p.Email, FirstName: p.FirstName, LastName: p.LastName}
	if len(p.Personas) > 0 {
		m.assigned[p.Email] = slices.Clone(p.Personas)
	}
	return Seen{}, m.fail
}

func (m *memory) AddPeople(ctx context.Context, all []NewPerson) (Adding, error) {
	out := Adding{Known: map[string]Seen{}}
	for _, p := range all {
		if seen, _ := m.AddPerson(ctx, p); seen.Here() {
			out.Known[p.Email] = seen
			continue
		}
		out.Added = append(out.Added, p.Email)
	}
	return out, m.fail
}

func (m *memory) DropAdded(_ context.Context, was []Access) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gone := make([]string, 0, len(was))
	for _, a := range was {
		delete(m.people, a.Email)
		gone = append(gone, a.Email)
	}
	return gone, m.fail
}

func (m *memory) SetNotifyTo(_ context.Context, email, address string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.people[email]; ok {
		p.NotifyTo = address
	}
	return m.fail
}

func (m *memory) Directory(_ context.Context, email string) ([]Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Entry{}
	for _, p := range m.people {
		if email == "" || p.Email == email {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, m.fail
}

func (m *memory) Addresses(_ context.Context, email string) ([]Address, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Address{}
	for a, e := range m.aliases {
		if e == email {
			out = append(out, Address{Address: a})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out, m.fail
}

var errDown = errors.New("database down")

func (m *memory) AssignedPersonas(_ context.Context, email string) ([]AssignedPersona, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AssignedPersona, 0, len(m.assigned[email]))
	for _, p := range m.assigned[email] {
		out = append(out, AssignedPersona{Persona: p, By: "ana@example.com"})
	}
	return out, m.fail
}

func (m *memory) AssignedRoles(_ context.Context, email string) ([]AssignedRole, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AssignedRole, 0, len(m.roles[email]))
	for _, r := range m.roles[email] {
		out = append(out, AssignedRole{Role: r, By: "admin@example.com"})
	}
	return out, m.fail
}

func (m *memory) AddRole(_ context.Context, email, role, _ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	if slices.Contains(m.roles[email], role) {
		return false, nil
	}
	m.roles[email] = append(m.roles[email], role)
	return true, nil
}

func (m *memory) RemoveRole(_ context.Context, email, role string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	before := len(m.roles[email])
	m.roles[email] = slices.DeleteFunc(m.roles[email], func(r string) bool { return r == role })
	return len(m.roles[email]) < before, nil
}

func (m *memory) Access(_ context.Context, emails []string) ([]Access, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Access{}
	for _, email := range slices.Sorted(slices.Values(emails)) {
		p, ok := m.people[email]
		if !ok {
			continue
		}
		a := Access{Email: email, NoAccess: p.NoAccess, NoAccessBy: p.NoAccessBy}
		for _, name := range m.assigned[email] {
			a.Personas = append(a.Personas, AssignedPersona{Persona: name})
		}
		for _, role := range m.roles[email] {
			a.Roles = append(a.Roles, AssignedRole{Role: role})
		}
		out = append(out, a)
	}
	return out, m.fail
}

func (m *memory) PutAccess(_ context.Context, _, next []Access) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range next {
		m.assigned[a.Email], m.roles[a.Email] = a.personas(), a.roles()
		m.people[a.Email].NoAccess, m.people[a.Email].NoAccessBy = a.NoAccess, a.NoAccessBy
	}
	return m.fail
}
