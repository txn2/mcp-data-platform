package people

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func testRegistry(t *testing.T) *persona.Registry {
	t.Helper()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "admin", DisplayName: "Administrator", Roles: []string{"admin"}, Priority: 100},
		{Name: "sales", DisplayName: "Sales", Roles: []string{"dp_sales"}, Priority: 20},
		{Name: "finance", DisplayName: "Finance", Roles: []string{"dp_finance"}, Priority: 10},
		{Name: "partner", DisplayName: "Partner", Roles: []string{"partner"}, External: true},
	} {
		require.NoError(t, reg.Register(p))
	}
	return reg
}

func testService(t *testing.T, people ...Entry) (*Service, *memory) {
	t.Helper()
	m := newMemory(people...)
	for _, p := range m.people {
		p.Confirmed = true
	}
	svc := &Service{Store: m, Resolver: NewResolver(m), Registry: testRegistry(t), AdminPersona: "admin"}
	require.NoError(t, svc.Resolver.Reload(context.Background()))
	return svc, m
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var r *RefusalError
	require.True(t, errors.As(err, &r), "want a refusal, got %v", err)
	assert.NotEmpty(t, r.Error())
	return r.Code
}

var (
	ana  = Entry{Email: "ana@example.com", Roles: []string{"admin"}}
	dana = Entry{Email: "dana@example.com", Roles: []string{"dp_sales"}}
)

func TestAssignPersonas(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)

	require.NoError(t, svc.AssignPersonas(ctx, "Dana@Example.com", []string{"finance", "sales", "sales"}, "ana@example.com"))
	assert.Equal(t, []string{"finance", "sales"}, m.assigned["dana@example.com"], "sorted, without repeats")
	held, assigned := svc.Effective(dana.Person())
	assert.True(t, assigned)
	assert.ElementsMatch(t, []string{"sales", "finance"}, held, "applied on this replica at once")

	assert.Equal(t, RefusedNoPersonas, refusal(t, svc.AssignPersonas(ctx, dana.Email, nil, "")))
	assert.Equal(t, RefusedUnknownPersona, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"nobody"}, "")))
	assert.Equal(t, RefusedUnknownPersona, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"sales+finance"}, "")),
		"a combined name is not a persona")
	assert.Equal(t, RefusedExternalPersona, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"partner"}, "")))
	assert.ErrorIs(t, svc.AssignPersonas(ctx, "who@example.com", []string{"sales"}, ""), ErrNoPerson)
}

func TestLastAdministratorIsKept(t *testing.T) {
	ctx := context.Background()
	svc, _ := testService(t, ana, dana)

	require.NoError(t, svc.AssignPersonas(ctx, ana.Email, []string{"sales"}, ""), "an assignment takes nothing away (#3561)")
	held, _ := svc.Effective(ana.Person())
	assert.Equal(t, []string{"admin", "sales"}, held)
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.SetNoAccess(ctx, ana.Email, true, "")))

	// Assigning the administrator persona to someone else first allows it.
	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"admin"}, ""))
	require.NoError(t, svc.SetNoAccess(ctx, ana.Email, true, "dana@example.com"))
	assert.True(t, svc.Resolver.NoAccess(ana.Email))

	// dana now holds it only through the assignment, and is the last.
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.ReturnToIdentityProvider(ctx, dana.Email)))
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"sales"}, "")), "nor by assigning others in its place")
}

func TestReturnToIdentityProvider(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)
	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"finance"}, ""))
	require.NoError(t, svc.ReturnToIdentityProvider(ctx, dana.Email))
	assert.NotContains(t, m.assigned, dana.Email)
	held, assigned := svc.Effective(dana.Person())
	assert.False(t, assigned)
	assert.Equal(t, []string{"sales"}, held)
}

func TestSetNoAccess(t *testing.T) {
	ctx := context.Background()
	svc, _ := testService(t, ana, dana)
	require.NoError(t, svc.SetNoAccess(ctx, dana.Email, true, ana.Email))
	held, _ := svc.Effective(dana.Person())
	assert.Empty(t, held)
	assert.Equal(t, []string{}, svc.RolesOf(dana.Person()), "nor any role")
	require.NoError(t, svc.SetNoAccess(ctx, dana.Email, false, ana.Email))
	assert.Contains(t, svc.RolesOf(dana.Person()), "dp_sales")
	assert.False(t, svc.Resolver.NoAccess(dana.Email))
	assert.ErrorIs(t, svc.SetNoAccess(ctx, "who@example.com", false, ""), ErrNoPerson)
}

func TestAddresses(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)

	assert.Equal(t, RefusedNotAnAddress, refusal(t, addAlias(svc, dana.Email, "not an address")))
	assert.Equal(t, RefusedOwnAddress, refusal(t, addAlias(svc, dana.Email, "DANA@example.com")))
	assert.ErrorIs(t, addAlias(svc, "who@example.com", "x@example.com"), ErrNoPerson)
	signedIn := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	m.people[ana.Email].LastSeenAt = &signedIn
	assert.Equal(t, RefusedAddressSignedIn, refusal(t, addAlias(svc, dana.Email, ana.Email)), "a person who signed in is never combined")

	// What was sent to the address follows the person (#2894).
	m.moves["shared@example.com"] = AliasMoves{Shares: 2, ViewShares: 1, SiteGrants: 1}
	checked, err := svc.CheckAlias(ctx, dana.Email, "shared@example.com")
	require.NoError(t, err)
	assert.Equal(t, AliasMoves{Shares: 2, ViewShares: 1, SiteGrants: 1}, checked)
	assert.Equal(t, "shared@example.com", svc.Resolver.RecordOf("shared@example.com"), "a check adds nothing")
	moved, err := svc.AddAlias(ctx, dana.Email, "shared@example.com", ana.Email)
	require.NoError(t, err)
	assert.Equal(t, 2, moved.Shares)
	assert.Equal(t, dana.Email, svc.Resolver.RecordOf("shared@example.com"))

	assert.Equal(t, RefusedOwnAddress, refusal(t, addAlias(svc, dana.Email, "shared@example.com")), "already one of hers")
	err = addAlias(svc, ana.Email, "shared@example.com")
	var r *RefusalError
	require.ErrorAs(t, err, &r)
	assert.Equal(t, RefusedAddressHeld, r.Code)
	assert.Contains(t, r.Message, dana.Email, "the refusal names whose address it is")
	require.NotNil(t, r.Alias)
	_, err = svc.CheckAlias(ctx, ana.Email, "shared@example.com")
	require.ErrorAs(t, err, &r, "a check meets the same refusal")
	assert.Equal(t, RefusedAddressHeld, r.Code)

	require.NoError(t, addAlias(svc, dana.Email, "Dana.Reyes@Example.com"))
	assert.Equal(t, dana.Email, svc.Resolver.RecordOf("dana.reyes@example.com"))

	// Make primary: the address shown and emailed; records keep the first.
	assert.Equal(t, RefusedNotAnAddress, refusal(t, svc.MakePrimary(ctx, dana.Email, ana.Email)))
	assert.ErrorIs(t, svc.MakePrimary(ctx, "who@example.com", ana.Email), ErrNoPerson)
	require.NoError(t, svc.MakePrimary(ctx, dana.Email, "dana.reyes@example.com"))
	assert.Equal(t, "dana.reyes@example.com", svc.Resolver.PrimaryOf(dana.Email))
	assert.Equal(t, []string{"dana@example.com", "shared@example.com"}, svc.Resolver.AliasesOf(dana.Email))
	assert.Equal(t, RefusedRemovePrimary, refusal(t, svc.RemoveAlias(ctx, dana.Email, "dana.reyes@example.com")))

	require.NoError(t, svc.MakePrimary(ctx, dana.Email, dana.Email))
	assert.Equal(t, dana.Email, svc.Resolver.PrimaryOf(dana.Email))
	require.NoError(t, svc.RemoveAlias(ctx, dana.Email, "dana.reyes@example.com"))
	assert.Equal(t, "dana.reyes@example.com", svc.Resolver.RecordOf("dana.reyes@example.com"))
	assert.ErrorIs(t, svc.RemoveAlias(ctx, dana.Email, "dana.reyes@example.com"), ErrNoPerson)
}

func TestAddPerson(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)

	require.NoError(t, svc.AddPerson(ctx, NewPerson{Email: "New@Example.com", FirstName: "Nia\x00", LastName: "Obi", Personas: []string{"sales"}, By: ana.Email}))
	assert.Equal(t, "Nia", m.people["new@example.com"].FirstName, "names are sanitized")
	assert.Equal(t, []string{"sales"}, m.assigned["new@example.com"])

	require.NoError(t, svc.AddPerson(ctx, NewPerson{Email: "plain@example.com", By: ana.Email}))
	assert.NotContains(t, m.assigned, "plain@example.com", "added only so people can share with them")

	assert.Equal(t, RefusedNotAnAddress, refusal(t, svc.AddPerson(ctx, NewPerson{Email: "nope"})))
	assert.Equal(t, RefusedExternalPersona, refusal(t, svc.AddPerson(ctx, NewPerson{Email: "x@example.com", Personas: []string{"partner"}})))
	assert.Equal(t, RefusedAddressSeen, refusal(t, svc.AddPerson(ctx, NewPerson{Email: dana.Email})))
	require.NoError(t, addAlias(svc, dana.Email, "dr@example.com"))
	assert.Equal(t, RefusedAddressSeen, refusal(t, svc.AddPerson(ctx, NewPerson{Email: "dr@example.com"})),
		"an alias is never a person of its own")
}

func TestChooseNotifyTo(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)
	require.NoError(t, addAlias(svc, dana.Email, "dr@example.com"))

	require.NoError(t, svc.ChooseNotifyTo(ctx, dana.Email, "DR@example.com"))
	assert.Equal(t, "dr@example.com", m.people[dana.Email].NotifyTo)
	require.NoError(t, svc.ChooseNotifyTo(ctx, dana.Email, dana.Email))
	assert.Empty(t, m.people[dana.Email].NotifyTo, "the primary is stored as the default")
	assert.Equal(t, RefusedNotAnAddress, refusal(t, svc.ChooseNotifyTo(ctx, dana.Email, ana.Email)))
}

func TestServiceStoreFailures(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)
	m.fail = errDown
	assert.ErrorIs(t, svc.AssignPersonas(ctx, dana.Email, []string{"sales"}, ""), errDown)
	assert.ErrorIs(t, svc.ReturnToIdentityProvider(ctx, dana.Email), errDown)
	assert.ErrorIs(t, svc.SetNoAccess(ctx, dana.Email, true, ""), errDown)
	assert.ErrorIs(t, svc.SetNoAccess(ctx, dana.Email, false, ""), errDown)
	assert.ErrorIs(t, svc.AddPerson(ctx, NewPerson{Email: "z@example.com"}), errDown)
	assert.ErrorIs(t, svc.ChooseNotifyTo(ctx, dana.Email, dana.Email), errDown)
}

func TestRunRefusal(t *testing.T) {
	var nilResolver *Resolver
	assert.Empty(t, nilResolver.RunRefusal("a@example.com"))

	unloaded := NewResolver(&fakeLoader{})
	assert.Contains(t, unloaded.RunRefusal("a@example.com"), "could not be read yet")

	r := loaded(t)
	assert.Empty(t, r.RunRefusal("dana@example.com"))
	assert.Equal(t, "lee@example.com is set to No access", r.RunRefusal("Lee@Example.com"))
}

// TestAssignPersonas_APersonaAnotherReplicaCreated: a persona created on
// another replica is in the shared store before this replica's registry
// reloads, and assigning it is not refused; the store's word on an external
// persona still refuses, and a name in neither is unknown.
func TestAssignPersonas_APersonaAnotherReplicaCreated(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)
	stored := map[string]*persona.Persona{
		"support":  {Name: "support", DisplayName: "Support", Roles: []string{"dp_support"}},
		"reseller": {Name: "reseller", DisplayName: "Reseller", Roles: []string{"reseller"}, External: true},
	}
	svc.Stored = func(_ context.Context, name string) (*persona.Persona, bool) {
		p, ok := stored[name]
		return p, ok
	}

	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"support", "sales"}, "ana@example.com"))
	assert.Equal(t, []string{"sales", "support"}, m.assigned["dana@example.com"])
	assert.Equal(t, RefusedExternalPersona, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"reseller"}, "")))
	assert.Equal(t, RefusedUnknownPersona, refusal(t, svc.AssignPersonas(ctx, dana.Email, []string{"nobody"}, "")))
}

// addAlias adds alias to the person at email, keeping only the error.
func addAlias(svc *Service, email, alias string) error {
	_, err := svc.AddAlias(context.Background(), email, alias, "")
	return err
}

// TestAddAlias_DirectoryEntry pins #2894: an address an administrator added
// to Users that never signed in becomes the person's alias, the entry is
// removed with its assigned personas, and the addresses it held follow.
func TestAddAlias_DirectoryEntry(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana)
	require.NoError(t, svc.AddPerson(ctx, NewPerson{Email: "added@example.com", Personas: []string{"sales"}, By: ana.Email}))
	require.NoError(t, addAlias(svc, "added@example.com", "added.other@example.com"))
	moved, err := svc.AddAlias(ctx, dana.Email, "added@example.com", ana.Email)
	require.NoError(t, err)
	assert.True(t, moved.DirectoryEntry)
	assert.Equal(t, 1, moved.Addresses)
	assert.NotContains(t, m.people, "added@example.com", "Users no longer lists it as a person of its own")
	assert.NotContains(t, m.assigned, "added@example.com", "its assigned personas are not carried over")
	assert.Equal(t, dana.Email, svc.Resolver.RecordOf("added.other@example.com"))
}

// Roles assigned in the platform (#2902): added and removed on the person,
// refused with the reserved prefix or a shape no identity provider sends,
// matching personas only for a person whose personas come from roles, and
// never taken from the last person reaching the administrator persona.
func TestAssignedRoles(t *testing.T) {
	ctx := context.Background()
	kim := Entry{Email: "kim@example.com", Roles: []string{"staff"}}
	svc, m := testService(t, dana, kim, Entry{Email: "sam@example.com", Roles: []string{"staff"}})

	reach, err := svc.CheckRole(ctx, "Kim@Example.com", " dp_finance ")
	require.NoError(t, err)
	assert.Equal(t, RoleReach{Role: "dp_finance", Personas: []string{"finance"}, Folders: []string{"finance"}}, reach, "a role a persona lists gives it")
	assert.Empty(t, m.roles["kim@example.com"], "a check changes nothing")

	require.NoError(t, svc.AddRole(ctx, "Kim@Example.com", " dp_finance ", "ana@example.com"))
	assert.Equal(t, []string{"dp_finance"}, m.roles["kim@example.com"])
	held, assigned := svc.Effective(kim.Person())
	assert.False(t, assigned)
	assert.Equal(t, []string{"finance"}, held, "applied on this replica at once")
	require.NoError(t, svc.AddRole(ctx, kim.Email, "dp_finance", ""), "adding a held role again changes nothing")
	assert.Equal(t, []string{"dp_finance"}, m.roles["kim@example.com"])

	assert.Equal(t, RefusedReservedRole, refusal(t, svc.AddRole(ctx, kim.Email, persona.AssignedRole("admin"), "")))
	_, err = svc.CheckRole(ctx, kim.Email, persona.AssignedRole("admin"))
	assert.Equal(t, RefusedReservedRole, refusal(t, err))
	assert.Equal(t, RefusedRoleShape, refusal(t, svc.AddRole(ctx, kim.Email, "has space", "")))
	assert.Equal(t, RefusedRoleShape, refusal(t, svc.AddRole(ctx, kim.Email, "", "")))
	assert.ErrorIs(t, svc.AddRole(ctx, "who@example.com", "reports", ""), ErrNoPerson)
	_, err = svc.CheckRole(ctx, "who@example.com", "reports")
	assert.ErrorIs(t, err, ErrNoPerson)

	// A role is one more the person presents beside the assigned personas
	// (#3561): by priority the persona their roles choose stays sales, and
	// combined they gain finance.
	svc.Registry.SetCombine(persona.CombineAll)
	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"admin"}, "ana@example.com"))
	reach, err = svc.CheckRole(ctx, dana.Email, "dp_finance")
	require.NoError(t, err)
	assert.Equal(t, RoleReach{Role: "dp_finance", Personas: []string{"finance"}, Assigned: true, Folders: []string{"finance"}}, reach)
	require.NoError(t, svc.AddRole(ctx, dana.Email, "dp_finance", ""))
	held, _ = svc.Effective(dana.Person())
	assert.Equal(t, []string{"admin", "sales", "finance"}, held)
	svc.Registry.SetCombine(persona.CombinePriority)
	held, _ = svc.Effective(dana.Person())
	assert.Equal(t, []string{"admin", "sales"}, held)

	require.NoError(t, svc.RemoveRole(ctx, kim.Email, "dp_finance"))
	assert.Empty(t, m.roles["kim@example.com"])
	held, _ = svc.Effective(kim.Person())
	assert.Empty(t, held)
	assert.Equal(t, RefusedRoleNotHeld, refusal(t, svc.RemoveRole(ctx, kim.Email, "dp_finance")))
	assert.ErrorIs(t, svc.RemoveRole(ctx, "who@example.com", "dp_finance"), ErrNoPerson)

	// The only person reaching the administrator persona through an assigned
	// role keeps it.
	require.NoError(t, svc.AddRole(ctx, "sam@example.com", "admin", ""))
	require.NoError(t, svc.ReturnToIdentityProvider(ctx, dana.Email))
	held, _ = svc.Effective(Person{Email: "sam@example.com", Roles: []string{"staff"}})
	assert.Equal(t, []string{"admin"}, held)
	m.people["sam@example.com"].Confirmed = true
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.RemoveRole(ctx, "sam@example.com", "admin")))
}

func TestSomebodyWhoNeverSignedInIsNotTheAdministratorThatIsLeft(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana)
	require.NoError(t, svc.AddPerson(ctx, NewPerson{Email: "nw@example.com", Personas: []string{"admin"}}))
	err := svc.SetNoAccess(ctx, ana.Email, true, "")
	assert.Equal(t, RefusedLastAdmin, refusal(t, err))
	assert.Contains(t, err.Error(), "have not signed in yet are not counted")
	m.people["nw@example.com"].Confirmed = true
	require.NoError(t, svc.SetNoAccess(ctx, ana.Email, true, ""))
}

// Before anybody has signed in as an administrator, the last of those who were
// added to be one stays.
func TestTheLastAdministratorAddedStaysBeforeTheFirstSignIn(t *testing.T) {
	ctx := context.Background()
	svc, _ := testService(t, dana)
	add := func(email string) {
		require.NoError(t, svc.AddPerson(ctx, NewPerson{Email: email, Personas: []string{"admin"}}))
	}
	add("nw@example.com")
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.AssignPersonas(ctx, "nw@example.com", []string{"sales"}, "")))
	assert.Equal(t, RefusedLastAdmin, refusal(t, svc.SetNoAccess(ctx, "nw@example.com", true, "")))
	add("ib@example.com")
	require.NoError(t, svc.AssignPersonas(ctx, "nw@example.com", []string{"sales"}, ""))
}
