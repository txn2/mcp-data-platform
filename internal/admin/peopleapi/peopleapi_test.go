package peopleapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// backend is a people.Backend and Loader over maps.
type backend struct {
	mu       sync.Mutex
	people   map[string]*people.Entry
	aliases  map[string]string
	assigned map[string][]string
	roles    map[string][]string
	fail     error
}

func newBackend(entries ...people.Entry) *backend {
	b := &backend{people: map[string]*people.Entry{}, aliases: map[string]string{}, assigned: map[string][]string{}, roles: map[string][]string{}}
	for i := range entries {
		e := entries[i]
		b.people[e.Email] = &e
	}
	return b
}

func (b *backend) Load(context.Context) (people.Snapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := people.Snapshot{Aliases: map[string]string{}, Primary: map[string]string{}, Assigned: map[string][]string{}, Roles: map[string][]string{}, NoAccess: map[string]bool{}}
	maps.Copy(s.Aliases, b.aliases)
	for e, r := range b.roles {
		s.Roles[e] = slices.Clone(r)
	}
	for e, n := range b.assigned {
		s.Assigned[e] = slices.Clone(n)
	}
	for _, p := range b.people {
		s.NoAccess[p.Email] = p.NoAccess
		if p.Primary != "" {
			s.Primary[p.Email] = p.Primary
		}
	}
	return s, nil
}

func (b *backend) People(ctx context.Context) ([]people.Person, error) {
	entries, err := b.Directory(ctx, "")
	out := make([]people.Person, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Person())
	}
	return out, err
}

func (b *backend) Exists(_ context.Context, email string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.people[email]
	return ok, nil
}

func (b *backend) SetPersonas(_ context.Context, email string, names []string, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.assigned[email] = names
	return b.fail
}

func (b *backend) ClearPersonas(_ context.Context, email string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.assigned, email)
	return b.fail
}

func (b *backend) Access(_ context.Context, emails []string) ([]people.Access, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []people.Access{}
	for _, email := range slices.Sorted(slices.Values(emails)) {
		p, ok := b.people[email]
		if !ok {
			continue
		}
		a := people.Access{Email: email, NoAccess: p.NoAccess, NoAccessBy: p.NoAccessBy}
		for _, name := range b.assigned[email] {
			a.Personas = append(a.Personas, people.AssignedPersona{Persona: name})
		}
		for _, role := range b.roles[email] {
			a.Roles = append(a.Roles, people.AssignedRole{Role: role})
		}
		out = append(out, a)
	}
	return out, b.fail
}

func (b *backend) PutAccess(_ context.Context, _, next []people.Access) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range next {
		b.assigned[a.Email], b.roles[a.Email] = []string{}, []string{}
		for _, p := range a.Personas {
			b.assigned[a.Email] = append(b.assigned[a.Email], p.Persona)
		}
		for _, r := range a.Roles {
			b.roles[a.Email] = append(b.roles[a.Email], r.Role)
		}
		b.people[a.Email].NoAccess, b.people[a.Email].NoAccessBy = a.NoAccess, a.NoAccessBy
	}
	return b.fail
}

func (b *backend) SetNoAccess(_ context.Context, email string, on bool, by string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.people[email]
	if ok {
		p.NoAccess, p.NoAccessBy = on, by
	}
	return ok, b.fail
}

func (b *backend) AddAlias(ctx context.Context, alias, email, _ string) (people.AliasCheck, error) {
	c, err := b.CheckAlias(ctx, alias, email)
	if c.Refused() || err != nil {
		return c, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.aliases[alias] = email
	return c, b.fail
}

func (b *backend) CheckAlias(_ context.Context, alias, _ string) (people.AliasCheck, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if holder, ok := b.aliases[alias]; ok {
		return people.AliasCheck{HeldBy: holder}, nil
	}
	if _, ok := b.people[alias]; ok {
		at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
		return people.AliasCheck{SignedIn: true, LastSeenAt: &at}, nil
	}
	return people.AliasCheck{Moves: people.AliasMoves{Shares: 2, SiteGrants: 1}}, b.fail
}

func (b *backend) RemoveAlias(_ context.Context, alias, email string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ok := b.aliases[alias] == email
	delete(b.aliases, alias)
	return ok, b.fail
}

func (b *backend) SetPrimary(_ context.Context, email, address string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.people[email].Primary = address
	return b.fail
}

func (b *backend) AddPerson(_ context.Context, p people.NewPerson) (people.Seen, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.people[p.Email]; ok {
		return people.Seen{Person: true}, nil
	}
	b.people[p.Email] = &people.Entry{Email: p.Email, FirstName: p.FirstName, LastName: p.LastName}
	if len(p.Personas) > 0 {
		b.assigned[p.Email] = p.Personas
	}
	return people.Seen{}, b.fail
}

func (b *backend) AddPeople(context.Context, []people.NewPerson) (people.Adding, error) {
	return people.Adding{}, b.fail
}

func (b *backend) DropAdded(context.Context, []people.Access) ([]string, error) {
	return nil, b.fail
}

func (b *backend) SetNotifyTo(_ context.Context, email, address string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.people[email].NotifyTo = address
	return b.fail
}

func (b *backend) Directory(_ context.Context, email string) ([]people.Entry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail != nil {
		return nil, b.fail
	}
	out := []people.Entry{}
	for _, p := range b.people {
		if email == "" || p.Email == email {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (b *backend) Addresses(_ context.Context, email string) ([]people.Address, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []people.Address{}
	for a, e := range b.aliases {
		if e == email {
			out = append(out, people.Address{Address: a})
		}
	}
	return out, nil
}

type auditLog struct {
	mu     sync.Mutex
	events []middleware.AuditEvent
}

func (a *auditLog) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, ev)
	return nil
}

func (a *auditLog) tools() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.events))
	for _, e := range a.events {
		out = append(out, e.ToolName)
	}
	return out
}

type settingsStore struct {
	mode, by string
	fail     error
}

func (s *settingsStore) Get(context.Context) (PersonasSettings, error) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return PersonasSettings{Combine: s.mode, UpdatedBy: s.by, UpdatedAt: &at}, s.fail
}

func (s *settingsStore) Set(_ context.Context, mode, by string) error {
	s.mode, s.by = mode, by
	return s.fail
}

func registry(t *testing.T) *persona.Registry {
	t.Helper()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{
			Name: "admin", DisplayName: "Administrator", Roles: []string{"admin"}, Priority: 100,
			Tools: persona.ToolRules{Allow: []string{"*"}}, Connections: persona.ConnectionRules{Allow: []string{"*"}},
		},
		{
			Name: "sales", DisplayName: "Sales", Roles: []string{"dp_sales"}, Priority: 20,
			Tools: persona.ToolRules{Allow: []string{"trino_*", "search"}}, Connections: persona.ConnectionRules{Allow: []string{"crm"}},
		},
		{
			Name: "finance", DisplayName: "Finance", Roles: []string{"dp_finance"}, Priority: 10,
			Tools: persona.ToolRules{Allow: []string{"api_*", "search"}, Deny: []string{"trino_execute"}}, Connections: persona.ConnectionRules{Allow: []string{"ledger"}},
		},
		{Name: "partner", Roles: []string{"partner"}, External: true},
	} {
		require.NoError(t, reg.Register(p))
	}
	return reg
}

type fixture struct {
	mux      *http.ServeMux
	backend  *backend
	audit    *auditLog
	settings *settingsStore
	notified []string
	svc      *people.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	b := newBackend(
		people.Entry{Email: "ana@example.com", FirstName: "Ana", LastName: "Lima", Roles: []string{"admin"}, Confirmed: true},
		people.Entry{Email: "dana@example.com", FirstName: "Dana", LastName: "Reyes", Roles: []string{"dp_sales", "dp_finance"}, Confirmed: true},
		people.Entry{Email: "lee@example.com", FirstName: "Lee", LastName: "Park", Roles: []string{"dp_sales"}, NoAccess: true, NoAccessBy: "ana@example.com"},
	)
	f := &fixture{mux: http.NewServeMux(), backend: b, audit: &auditLog{}, settings: &settingsStore{}}
	f.svc = &people.Service{Store: b, Resolver: people.NewResolver(b), Registry: registry(t), AdminPersona: "admin"}
	require.NoError(t, f.svc.Resolver.Reload(context.Background()))
	Register(f.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: f.svc, Author: func(*http.Request) string { return "ana@example.com" }, Audit: f.audit,
		Notify: func(_ *http.Request, primary, address, by string) {
			f.notified = append(f.notified, primary+"<"+address+"<"+by)
		},
		Access: Inventory{
			Tools:       func() []string { return []string{"api_invoke_endpoint", "search", "trino_execute", "trino_query"} },
			Connections: func(context.Context) []string { return []string{"crm", "ledger"} },
		},
		Settings: f.settings,
		RoleAutomations: func(_ context.Context, role string) ([]string, error) {
			if role == "broken" {
				return nil, errors.New("reading grants failed")
			}
			if role == "dp_finance" {
				return []string{"Quarter close"}, nil
			}
			return []string{}, nil
		},
	})
	return f
}

func (f *fixture) do(t *testing.T, method, path, body string, out any) int {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
	} else {
		r = httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if out != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
	}
	return w.Code
}

func TestRegister_NilServiceMountsNothing(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, peoplePath, http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestList(t *testing.T) {
	f := newFixture(t)
	var got PeopleList
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath, "", &got))
	assert.Equal(t, 3, got.Total)
	assert.Equal(t, Counts{All: 3, IDP: 2, NoAccess: 1, NotSignedIn: 1}, got.Counts)
	assert.Equal(t, persona.CombinePriority, got.Combine)
	dana := got.People[1]
	assert.Equal(t, "dana@example.com", dana.Email)
	assert.Equal(t, SourceIDP, dana.Source)
	assert.Equal(t, []PersonaRef{{Name: "sales", DisplayName: "Sales"}}, dana.Personas, "priority mode: the highest")
	assert.Equal(t, SourceNoAccess, got.People[2].Source)
	assert.Equal(t, "ana@example.com", got.People[2].NoAccess.By)
	assert.Empty(t, got.People[2].Personas)

	for filter, want := range map[string]int{FilterNoAccess: 1, FilterIDP: 2, FilterAssigned: 0, FilterNotSignedIn: 1, FilterAll: 3} {
		require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"?filter="+filter, "", &got))
		assert.Equal(t, want, got.Total, filter)
	}
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"?q=REYES", "", &got))
	assert.Equal(t, 1, got.Total)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"?limit=1&offset=1", "", &got))
	assert.Equal(t, 3, got.Total)
	require.Len(t, got.People, 1)
	assert.Equal(t, "dana@example.com", got.People[0].Email)

	f.backend.fail = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, f.do(t, http.MethodGet, peoplePath, "", nil))
}

func TestAssignAndReturn(t *testing.T) {
	f := newFixture(t)
	var got PersonDetail
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/Dana@Example.com/personas", `{"personas":["finance","sales"]}`, &got))
	assert.Equal(t, SourceAssigned, got.Source)
	assert.ElementsMatch(t, []string{"sales", "finance"}, []string{got.Personas[0].Name, got.Personas[1].Name})
	assert.Equal(t, []RoleGrant{{Role: "dp_sales", Persona: "sales"}, {Role: "dp_finance", Persona: "finance"}}, got.RoleGrants)
	assert.Equal(t, []people.AssignedPersona{{Persona: "finance", By: "ana@example.com"}, {Persona: "sales", By: "ana@example.com"}}, got.PersonaAssignments)
	assert.ElementsMatch(t, []PersonaRef{{Name: "sales", DisplayName: "Sales"}, {Name: "finance", DisplayName: "Finance"}}, got.AssignedPersonas)
	assert.Equal(t, []PersonaRef{{Name: "sales", DisplayName: "Sales"}}, got.FromIDP)

	var refused Refused
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/personas", `{"personas":["partner"]}`, &refused))
	assert.Equal(t, people.RefusedExternalPersona, refused.Code)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/ana@example.com/personas", `{"personas":["sales"]}`, &got),
		"assigning a persona takes nothing away, so the last administrator can be given one (#3561)")
	assert.Equal(t, []string{"admin", "sales"}, []string{got.Personas[0].Name, got.Personas[1].Name})
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/personas", `{"persona":["sales"]}`, nil),
		"an unknown field is refused")
	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodPut, peoplePath+"/who@example.com/personas", `{"personas":["sales"]}`, nil))

	require.Equal(t, http.StatusOK, f.do(t, http.MethodDelete, peoplePath+"/dana@example.com/personas", "", &got))
	assert.Equal(t, SourceIDP, got.Source)
	assert.Equal(t, []string{"people.assign_personas", "people.assign_personas", "people.assign_personas", "people.assign_personas", "people.return_to_identity_provider"},
		f.audit.tools()[:5], "every change, refused or made, is audited")
	assert.False(t, f.audit.events[1].Success)
	assert.Equal(t, "dana@example.com", f.audit.events[0].Parameters["person"])
}

func TestNoAccessRoutes(t *testing.T) {
	f := newFixture(t)
	var got PersonDetail
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/no-access", "", &got))
	assert.Equal(t, SourceNoAccess, got.Source)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodDelete, peoplePath+"/dana@example.com/no-access", "", &got))
	assert.Equal(t, SourceIDP, got.Source)
	var refused Refused
	assert.Equal(t, http.StatusConflict, f.do(t, http.MethodPut, peoplePath+"/ana@example.com/no-access", "", &refused))
	assert.Equal(t, people.RefusedLastAdmin, refused.Code)
}

func TestAddressRoutes(t *testing.T) {
	f := newFixture(t)
	var got PersonDetail
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPost, peoplePath+"/dana@example.com/addresses", `{"address":"dr@example.com"}`, &got))
	assert.Equal(t, []string{"dr@example.com"}, got.Aliases)
	assert.Equal(t, []string{"dana@example.com<dr@example.com<ana@example.com"}, f.notified, "the primary is told")

	added := f.audit.events[len(f.audit.events)-1]
	assert.Equal(t, "people.add_address", added.ToolName)
	assert.Equal(t, people.AliasMoves{Shares: 2, SiteGrants: 1}, added.Parameters["moved"], "the audit row records what moved")

	var refused Refused
	assert.Equal(t, http.StatusConflict, f.do(t, http.MethodPost, peoplePath+"/dana@example.com/addresses", `{"address":"lee@example.com"}`, &refused))
	assert.Equal(t, people.RefusedAddressSignedIn, refused.Code)
	require.NotNil(t, refused.Alias)
	assert.True(t, refused.Alias.SignedIn)
	assert.Len(t, f.notified, 1, "a refused address tells nobody")

	// The check says what an add would do and changes nothing (#2894).
	var check AddressCheck
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"/ana@example.com/addresses/check?address=Shared@Example.com", "", &check))
	assert.Equal(t, "shared@example.com", check.Address)
	assert.Equal(t, people.AliasMoves{Shares: 2, SiteGrants: 1}, check.Moves)
	assert.Nil(t, check.Refused)
	check = AddressCheck{}
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"/ana@example.com/addresses/check?address=dr@example.com", "", &check))
	require.NotNil(t, check.Refused, "the check carries the refusal an add would meet")
	assert.Equal(t, people.RefusedAddressHeld, check.Refused.Code)
	assert.Contains(t, check.Refused.Detail, "dana@example.com")
	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodGet, peoplePath+"/who@example.com/addresses/check?address=x@example.com", "", nil))

	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/primary", `{"address":"dr@example.com"}`, &got))
	assert.Equal(t, "dr@example.com", got.Primary)
	assert.Equal(t, http.StatusConflict, f.do(t, http.MethodDelete, peoplePath+"/dana@example.com/addresses/dr@example.com", "", &refused))
	assert.Equal(t, people.RefusedRemovePrimary, refused.Code)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"/dr@example.com", "", &got), "an alias opens the person")
	assert.Equal(t, "dana@example.com", got.Email)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/primary", `{"address":"dana@example.com"}`, &got))
	require.Equal(t, http.StatusOK, f.do(t, http.MethodDelete, peoplePath+"/dana@example.com/addresses/dr@example.com", "", &got))
	assert.Empty(t, got.Aliases)
}

func TestAddPersonRoute(t *testing.T) {
	f := newFixture(t)
	var got PersonDetail
	require.Equal(t, http.StatusCreated, f.do(t, http.MethodPost, peoplePath, `{"email":"nia@example.com","first_name":"Nia","personas":["sales"]}`, &got))
	assert.Equal(t, SourceAssigned, got.Source)
	assert.False(t, got.SignedIn)
	var refused Refused
	assert.Equal(t, http.StatusConflict, f.do(t, http.MethodPost, peoplePath, `{"email":"dana@example.com"}`, &refused))
	assert.Equal(t, people.RefusedAddressSeen, refused.Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, peoplePath, `{`, nil))
}

func TestAccessReport(t *testing.T) {
	f := newFixture(t)
	f.svc.Registry.SetCombine(persona.CombineAll)
	var got AccessReport
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"/dana@example.com/access", "", &got))
	assert.True(t, got.Combined)
	byName := map[string]AccessRow{}
	for _, r := range append(got.Tools, got.Connections...) {
		byName[r.Name] = r
	}
	assert.Equal(t, []string{"sales", "finance"}, byName["search"].GrantedBy)
	assert.Equal(t, []string{"sales"}, byName["trino_execute"].GrantedBy)
	assert.Equal(t, []NotGranted{{Persona: "finance", Why: WhyDenies, Rule: "trino_execute"}}, byName["trino_execute"].Not)
	assert.Equal(t, []NotGranted{{Persona: "sales", Why: WhyNotAllowed}}, byName["api_invoke_endpoint"].Not)
	assert.Equal(t, []string{"finance"}, byName["ledger"].GrantedBy)
	require.NotNil(t, got.Split, "a tool from one persona and a connection from another")
	assert.NotEqual(t, got.Split.ToolFrom, got.Split.ConnectionFrom)

	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodGet, peoplePath+"/who@example.com/access", "", nil))
}

func TestPersonaPeople(t *testing.T) {
	f := newFixture(t)
	f.svc.Registry.SetCombine(persona.CombineAll)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/ana@example.com/personas", `{"personas":["admin","finance"]}`, nil))
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/personas", `{"personas":["finance"]}`, nil))
	var got PersonaPeople
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, "/api/v1/admin/personas/finance/people", "", &got))
	assert.Equal(t, []string{"ana@example.com", "dana@example.com"}, got.Assigned)
	assert.Equal(t, 1, got.SignedInWith, "dana's roles give it too: both sources are counted")
	assert.Equal(t, []string{"dp_finance"}, got.Roles)
	assert.Len(t, got.HeldWith, 2)
	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodGet, "/api/v1/admin/personas/nobody/people", "", nil))
}

func TestSettings(t *testing.T) {
	f := newFixture(t)
	var got PersonasSettings
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, settingsPath, "", &got))
	assert.Equal(t, persona.CombinePriority, got.Combine)

	var preview Preview
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, settingsPath+"/preview?combine=all", "", &preview))
	require.Len(t, preview.Changes, 1, "dana's roles grant two personas; lee is set to No access")
	c := preview.Changes[0]
	assert.Equal(t, "Dana Reyes", c.Name)
	assert.Equal(t, []string{"sales", "finance"}, c.Personas)
	assert.Equal(t, []string{"ledger"}, c.GainsConnections)
	assert.Equal(t, 1, c.GainsTools)
	assert.Len(t, c.GainsToolNames, 1, "the tools are named (#3526)")
	require.Len(t, c.Now, 1)
	require.Len(t, c.Then, 2)
	assert.Equal(t, "sales", c.Now[0].Name)
	assert.NotEmpty(t, c.Then[1].DisplayName)
	assert.Equal(t, 1, preview.More)
	assert.Zero(t, preview.Less)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodGet, settingsPath+"/preview?combine=some", "", nil))

	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, settingsPath, `{"combine":"all"}`, &got))
	assert.Equal(t, "all", f.settings.mode)
	assert.Equal(t, "ana@example.com", f.settings.by)
	assert.Equal(t, "ana@example.com", got.UpdatedBy)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPut, settingsPath, `{"combine":"most"}`, nil))
	f.settings.fail = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, f.do(t, http.MethodPut, settingsPath, `{"combine":"all"}`, nil))
	assert.Contains(t, f.audit.tools(), "personas.set_combine")
}

// While the identity provider has not verified somebody's address nothing
// assigned to them applies, and the list, the person and the preview say so
// (#3561).
func TestUnverifiedAddress(t *testing.T) {
	f := newFixture(t)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/personas", `{"personas":["admin"]}`, nil))
	f.backend.people["dana@example.com"].EmailVerified = new(false)

	var list PeopleList
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"?q=dana", "", &list))
	dana := list.People[0]
	assert.Equal(t, []PersonaRef{{Name: "sales", DisplayName: "Sales"}}, dana.Personas)
	assert.Equal(t, []PersonaRef{{Name: "admin", DisplayName: "Administrator"}}, dana.AssignedPersonas)
	assert.Equal(t, []PersonaRef{{Name: "sales", DisplayName: "Sales"}}, dana.FromIDP)
	assert.Equal(t, SourceAssigned, dana.Source)
	require.NotNil(t, dana.EmailVerified)
	assert.False(t, *dana.EmailVerified)

	assert.Equal(t, http.StatusConflict, f.do(t, http.MethodPut, peoplePath+"/ana@example.com/no-access", "", nil),
		"an assignment that does not apply leaves nobody else an administrator")

	f.backend.people["dana@example.com"].EmailVerified = new(true)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, peoplePath+"?q=dana", "", &list))
	assert.Len(t, list.People[0].Personas, 2, "verified, they hold both")
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPut, peoplePath+"/dana@example.com/personas", `{"personas":["finance"]}`, nil))
	var preview Preview
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, settingsPath+"/preview?combine=all", "", &preview))
	assert.Empty(t, preview.Changes, "what is assigned stays in both modes")
}

func TestFullName(t *testing.T) {
	assert.Equal(t, "Ana", fullName("Ana", ""))
	assert.Equal(t, "Lima", fullName("", "Lima"))
}

func (b *backend) AssignedPersonas(_ context.Context, email string) ([]people.AssignedPersona, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]people.AssignedPersona, 0, len(b.assigned[email]))
	for _, p := range b.assigned[email] {
		out = append(out, people.AssignedPersona{Persona: p, By: "ana@example.com"})
	}
	return out, b.fail
}

func (b *backend) AssignedRoles(_ context.Context, email string) ([]people.AssignedRole, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]people.AssignedRole, 0, len(b.roles[email]))
	for _, r := range b.roles[email] {
		out = append(out, people.AssignedRole{Role: r, By: "ana@example.com"})
	}
	return out, b.fail
}

func (b *backend) AddRole(_ context.Context, email, role, _ string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Contains(b.roles[email], role) {
		return false, b.fail
	}
	b.roles[email] = append(b.roles[email], role)
	return true, b.fail
}

func (b *backend) RemoveRole(_ context.Context, email, role string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	before := len(b.roles[email])
	b.roles[email] = slices.DeleteFunc(b.roles[email], func(r string) bool { return r == role })
	return len(b.roles[email]) < before, b.fail
}
