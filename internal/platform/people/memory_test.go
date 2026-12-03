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
	seen     map[string]Seen
	fail     error
}

func newMemory(people ...Entry) *memory {
	m := &memory{people: map[string]*Entry{}, aliases: map[string]string{}, assigned: map[string][]string{}, seen: map[string]Seen{}}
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
		Assigned: map[string][]string{}, NoAccess: map[string]bool{},
	}
	maps.Copy(snap.Aliases, m.aliases)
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

func (m *memory) AddAlias(_ context.Context, alias, email, _ string) (Seen, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.seenLocked(alias); s.Any() {
		return s, nil
	}
	m.aliases[alias] = email
	return Seen{}, m.fail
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
