package people

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

func namesOf(held []*persona.Persona) []string {
	out := make([]string, 0, len(held))
	for _, p := range held {
		out = append(out, p.Name)
	}
	return out
}

// What a change of access would do is shown before it is saved, and showing it
// changes nothing.
func TestDraftEdit(t *testing.T) {
	ctx := context.Background()
	svc, m := testService(t, ana, dana, Entry{Email: "lee@example.com", Roles: []string{"dp_finance"}})
	svc.Registry.SetCombine(persona.CombineAll)
	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"finance"}, ana.Email))
	require.NoError(t, svc.AddRole(ctx, dana.Email, "night", ana.Email))
	require.NoError(t, svc.SetNoAccess(ctx, "lee@example.com", true, ana.Email))
	m.aliases["d@example.com"] = dana.Email
	require.NoError(t, svc.Resolver.Reload(ctx))

	back := false
	next, change, err := svc.DraftEdit(ctx, Edit{
		People: []string{"D@example.com", "lee@example.com"}, Add: []string{"admin"}, Remove: []string{"finance"},
		AddRoles: []string{"day"}, RemoveRoles: []string{"night"}, NoAccess: &back,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"admin"}, next.Assigned(dana.Email), "her other address names the same person")
	assert.Equal(t, []string{"day"}, next.AddedRoles(dana.Email))
	assert.Equal(t, []string{"admin", "sales"}, namesOf(next.Holds(Person{Email: dana.Email, Roles: dana.Roles})))
	assert.False(t, next.NoAccess("lee@example.com"))
	assert.True(t, next.Administers(Person{Email: "lee@example.com"}))
	require.NoError(t, svc.CheckAdmin(ctx, change))

	now := svc.Draft(ctx, Change{})
	assert.Equal(t, []string{"finance"}, now.Assigned(dana.Email))
	assert.Equal(t, []string{"night"}, now.AddedRoles(dana.Email))
	assert.True(t, now.NoAccess("lee@example.com"))
	assert.Empty(t, now.Holds(Person{Email: "lee@example.com", Roles: []string{"dp_finance"}}))
	assert.Equal(t, []string{"finance"}, namesOf(now.Clear("lee@example.com").Holds(Person{Email: "lee@example.com", Roles: []string{"dp_finance"}})),
		"what somebody would have with access again")
	assert.True(t, now.NoAccess("lee@example.com"))

	for want, e := range map[string]Edit{
		RefusedUnknownPersona:  {People: []string{dana.Email}, Add: []string{"gone"}},
		RefusedExternalPersona: {People: []string{dana.Email}, Add: []string{"partner"}},
		RefusedReservedRole:    {People: []string{dana.Email}, AddRoles: []string{persona.AssignedRole("admin")}},
	} {
		_, _, err := svc.DraftEdit(ctx, e)
		assert.Equal(t, want, refusal(t, err))
	}
}

// A persona's page says who has it, by which of their roles, and how many keys.
func TestWhoHasAPersonaAndWhy(t *testing.T) {
	ctx := context.Background()
	left := Entry{Email: "lee@example.com", Roles: []string{"dp_sales"}}
	svc, m := testService(t, ana, dana, left)
	svc.Registry.SetCombine(persona.CombineAll)
	require.NoError(t, svc.AssignPersonas(ctx, ana.Email, []string{"sales"}, ana.Email))
	require.NoError(t, svc.AssignPersonas(ctx, dana.Email, []string{"sales", "finance"}, ana.Email))
	require.NoError(t, svc.SetNoAccess(ctx, left.Email, true, ana.Email))
	m.aliases["d@example.com"] = dana.Email
	require.NoError(t, svc.Resolver.Reload(ctx))
	d := svc.Draft(ctx, Change{})
	everyone := []Person{left.Person(), dana.Person(), ana.Person()}

	assert.Equal(t, []string{ana.Email, dana.Email}, d.HoldersOf("sales", everyone), "nobody without access has it")
	assert.Equal(t, []string{"dp_sales"}, d.GivenBy(dana.Person(), "sales"))
	assert.Empty(t, d.GivenBy(ana.Person(), "sales"), "she has it by hand only")
	assert.Empty(t, d.GivenBy(dana.Person(), "finance"))
	assert.Equal(t, []string{dana.Email}, d.HoldersOf("finance", everyone))
	assert.Equal(t, []string{"finance"}, d.Without(dana.Email, "sales").Assigned(dana.Email))

	keys := []auth.APIKeySummary{
		{Name: "of the role", Roles: []string{"dp_sales"}},
		{Name: "of dana", UserEmail: "D@example.com"},
		{Name: "of dana, for finance only", UserEmail: dana.Email, Roles: []string{"dp_finance"}},
		{Name: "of somebody without access", UserEmail: left.Email, Roles: []string{"dp_sales"}},
		{Name: "of a stranger", UserEmail: "stranger@example.com", Roles: []string{"dp_sales"}},
		{Name: "ended", Roles: []string{"dp_sales"}, Expired: true},
	}
	assert.Equal(t, 2, d.KeysOf("sales", keys, everyone))
	assert.Equal(t, 2, d.KeysOf("finance", keys, everyone))

	more := d.With("sales", func(r *persona.Registry) {
		assert.NoError(t, r.Register(&persona.Persona{Name: "sales", Roles: []string{"dp_other"}}))
	})
	assert.Equal(t, 0, more.KeysOf("sales", keys[:1], everyone), "with another role the key has it no more")
	assert.False(t, more.Gives("dp_sales", "sales"))
	assert.True(t, d.Gives("dp_sales", "sales"), "the draft it was made from stays")
	signedIn := dana
	signedIn.Confirmed = true
	assert.True(t, more.Administers(signedIn.Person()), "what administers is what was named")
	assert.False(t, more.Administers(dana.Person()), "and somebody who has not signed in does not")
}

func (r rows) Get(_ context.Context, email string) (*user.User, error) {
	for i := range r.all {
		if r.all[i].Email == email {
			return &r.all[i], r.err
		}
	}
	return nil, r.err
}

type holder struct{ r *Resolver }

func (h holder) People() *Resolver { return h.r }

func TestDirectory(t *testing.T) {
	ctx := context.Background()
	r := NewResolver(nil)
	assert.False(t, Left(holder{r})("lee@example.com"), "before the first load nobody has left")
	r.Set(Snapshot{
		Aliases: map[string]string{"l@example.com": "lee@example.com"}, Roles: map[string][]string{"ana@example.com": {"night"}},
		NoAccess: map[string]bool{"lee@example.com": true},
	})
	stored := rows{all: []user.User{{Email: "ana@example.com", Roles: []string{"fin"}}, {Email: "lee@example.com", Roles: []string{"op"}}}}
	d := Directory(stored, holder{r})

	got, err := d.Get(ctx, "ana@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"fin", "night"}, got.Roles)
	assert.Equal(t, []string{"fin"}, stored.all[0].Roles)
	got, err = d.Get(ctx, "lee@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"op"}, got.Roles, "what is recorded still says whether they are external")
	got, err = d.Get(ctx, "nobody@example.com")
	require.NoError(t, err)
	assert.Nil(t, got)
	_, err = Directory(rows{err: assert.AnError}, holder{r}).Get(ctx, "ana@example.com")
	require.ErrorIs(t, err, assert.AnError)

	assert.True(t, Left(holder{r})("L@example.com"))
	assert.False(t, Left(holder{r})("ana@example.com"))
	assert.Nil(t, Left(nil))
	assert.Nil(t, Left(holder{}))
	assert.Equal(t, user.Store(stored), Directory(stored, nil), "without a resolver it is the directory itself")
}
