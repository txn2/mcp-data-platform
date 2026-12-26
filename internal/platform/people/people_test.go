package people

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

type fakeLoader struct {
	snap Snapshot
	err  error
}

func (f *fakeLoader) Load(context.Context) (Snapshot, error) { return f.snap, f.err }

func testSnapshot() Snapshot {
	return Snapshot{
		Aliases:  map[string]string{"dana.reyes@example.com": "dana@example.com", "jo@other.org": "jo@example.com"},
		Subjects: map[string]string{"dana@example.com": "sub-dana"},
		Primary:  map[string]string{"jo@example.com": "jo@other.org"},
		Assigned: map[string][]string{"dana@example.com": {"sales", "csr"}},
		NoAccess: map[string]bool{"lee@example.com": true},
	}
}

func loaded(t *testing.T) *Resolver {
	t.Helper()
	r := NewResolver(&fakeLoader{snap: testSnapshot()})
	require.NoError(t, r.Reload(context.Background()))
	return r
}

func oidc(email, sub string, verified any, roles ...string) *middleware.UserInfo {
	info := &middleware.UserInfo{UserID: sub, Email: email, Roles: roles, AuthType: middleware.AuthTypeOIDC}
	if verified != nil {
		info.Claims = map[string]any{claimEmailVerified: verified}
	}
	return info
}

func TestCanonical_VerifiedAliasBecomesThePerson(t *testing.T) {
	r := loaded(t)
	got, record := r.Canonical(oidc("Dana.Reyes@Example.com", "sub-alias", true, "dp_sales"))
	assert.True(t, record)
	assert.Equal(t, "dana@example.com", got.Email)
	assert.Equal(t, "sub-dana", got.UserID, "the person's own subject")
	assert.Equal(t, "Dana.Reyes@Example.com", got.SignedInEmail)
	assert.Equal(t, "sub-alias", got.SignedInSubject)
	assert.Equal(t, []string{"dp_sales"}, got.Roles)

	got, _ = r.Canonical(oidc("jo@other.org", "sub-jo2", "true"))
	assert.Equal(t, "jo@example.com", got.Email)
	assert.Equal(t, "sub-jo2", got.UserID, "no recorded subject keeps the one presented")
}

func TestCanonical_UnverifiedAliasIsNobody(t *testing.T) {
	r := loaded(t)
	for _, v := range []any{nil, false, "false", "yes", 1} {
		got, record := r.Canonical(oidc("dana.reyes@example.com", "sub-x", v, "dp_admin"))
		assert.False(t, record, "%v", v)
		assert.Nil(t, got.Roles, "%v", v)
		assert.NotEqual(t, "dana@example.com", got.Email, "never becomes the person")
		assert.Equal(t, "sub-x", got.UserID)
	}
}

func TestCanonical_StripsReservedRolesAndWaitsForLoad(t *testing.T) {
	r := loaded(t)
	got, record := r.Canonical(oidc("pat@example.com", "s", nil, "dp_sales", persona.AssignedRole("admin")))
	assert.True(t, record)
	assert.Equal(t, []string{"dp_sales"}, got.Roles, "an identity provider can never claim an assigned persona")

	cold := NewResolver(&fakeLoader{err: errors.New("down")})
	require.Error(t, cold.Reload(context.Background()))
	got, record = cold.Canonical(oidc("pat@example.com", "s", true, "dp_sales"))
	assert.False(t, record, "nothing is recorded before the first load")
	assert.Equal(t, []string{"dp_sales"}, got.Roles)
	assert.Equal(t, []string{}, cold.Assign(got).Roles, "nobody reaches anything before the first load, and no roles is never nil (#2888)")
	assert.False(t, cold.Assign(got).NoAccess, "before the first load nobody is marked No access: the gate does not refuse a starting replica's callers")
	key := &middleware.UserInfo{UserID: auth.APIKeySubjectPrefix + "admin", AuthType: middleware.AuthTypeAPIKey, Roles: []string{"admin"}}
	assert.Equal(t, []string{"admin"}, cold.Assign(key).Roles, "a key bound to nobody depends on no person's settings, loaded or not")
	assert.True(t, cold.NoAccess("pat@example.com"))

	var nilR *Resolver
	info := oidc("a@b.c", "s", true)
	same, ok := nilR.Canonical(info)
	assert.Same(t, info, same)
	assert.True(t, ok)
	assert.Same(t, info, nilR.Assign(info))
	assert.NoError(t, nilR.Reload(context.Background()))
	assert.False(t, nilR.NoAccess("a@b.c"))
}

func TestAssign(t *testing.T) {
	r := loaded(t)
	got := r.Resolve(oidc("dana.reyes@example.com", "sub-alias", true, "dp_admin"))
	assert.Equal(t, []string{"dp_admin", persona.AssignedRole("sales"), persona.AssignedRole("csr")}, got.Roles,
		"assigned personas are added to the identity provider's roles (#3561)")

	for _, v := range []any{nil, false, "false"} {
		got = r.Assign(oidc("dana@example.com", "sub-dana", v, "dp_admin"))
		assert.Equal(t, []string{"dp_admin"}, got.Roles, "an unverified address keeps its roles and gains nothing assigned")
		assert.False(t, got.NoAccess)
	}
	got = r.Assign(oidc("dana@example.com", "sub-dana", false))
	assert.Equal(t, []string{}, got.Roles, "and with no roles reaches nothing")

	got = r.Assign(oidc("lee@example.com", "sub-lee", true, "dp_admin"))
	assert.Equal(t, []string{}, got.Roles, "No access refuses everything")
	assert.True(t, got.NoAccess, "No access marks the identity so the MCP gate refuses it (#2888)")

	got = r.Assign(oidc("pat@example.com", "sub-pat", nil, "dp_sales"))
	assert.Equal(t, []string{"dp_sales"}, got.Roles, "a person nobody manages keeps their roles, verified or not")

	key := &middleware.UserInfo{
		UserID: "sub-dana", Email: "dana@example.com", AuthType: middleware.AuthTypeAPIKey,
		Roles: []string{"dp_viewer"},
	}
	assert.Equal(t, []string{"dp_viewer", persona.AssignedRole("sales"), persona.AssignedRole("csr")}, r.Assign(key).Roles,
		"a key following its person follows their roles and their assigned personas")
	key.UnverifiedAddress = true
	assert.Equal(t, []string{"dp_viewer"}, r.Assign(key).Roles, "a key an unverified sign-in issued gains nothing assigned")
	key.UnverifiedAddress = false
	key.RolesFromKey = true
	assert.Equal(t, []string{"dp_viewer"}, r.Assign(key).Roles, "a key an administrator gave roles keeps them")
	noAccessKey := &middleware.UserInfo{
		UserID: "sub-lee", Email: "lee@example.com", AuthType: middleware.AuthTypeAPIKey,
		Roles: []string{"dp_admin"}, RolesFromKey: true,
	}
	assert.Equal(t, []string{}, r.Assign(noAccessKey).Roles, "No access stops keys bound to the person")
	assert.True(t, r.Assign(noAccessKey).NoAccess)

	service := &middleware.UserInfo{
		UserID: "apikey:ingest", Email: "lee@example.com", AuthType: middleware.AuthTypeAPIKey,
		Roles: []string{"dp_ingest"},
	}
	assert.Equal(t, []string{"dp_ingest"}, r.Assign(service).Roles, "a key bound to nobody is nobody's")
	assert.False(t, r.Assign(service).NoAccess, "a service key carrying a No-access person's address is not that person")
	anon := &middleware.UserInfo{UserID: "anonymous", AuthType: middleware.AuthTypeAnonymous, Roles: []string{"guest"}}
	assert.Equal(t, []string{"guest"}, r.Assign(anon).Roles)
}

func TestLookups(t *testing.T) {
	r := loaded(t)
	assert.Equal(t, []string{"csr", "sales"}, r.Assigned("DANA@example.com"))
	assert.Equal(t, []string{}, r.Assigned("pat@example.com"))
	assert.Equal(t, "dana@example.com", r.RecordOf("dana.reyes@example.com"))
	assert.Equal(t, "pat@example.com", r.RecordOf("Pat@example.com"))
	assert.Equal(t, "jo@other.org", r.PrimaryOf("jo@example.com"))
	assert.Equal(t, "dana@example.com", r.PrimaryOf("dana@example.com"))
	assert.Equal(t, []string{"dana.reyes@example.com"}, r.AliasesOf("dana@example.com"))
	assert.Equal(t, []string{"jo@example.com"}, r.AliasesOf("jo@example.com"),
		"the record address is listed once another is primary, and the primary is not")
	assert.Equal(t, []string{}, r.AliasesOf("pat@example.com"))
	snap := r.Snapshot()
	snap.Aliases["x@y.z"] = "q"
	assert.Equal(t, "x@y.z", r.RecordOf("x@y.z"), "a snapshot is a copy")

	var nilR *Resolver
	assert.Equal(t, []string{}, nilR.Assigned("a@b.c"))
	assert.Equal(t, "a@b.c", nilR.RecordOf("A@b.c"))
	assert.Equal(t, "a@b.c", nilR.PrimaryOf("a@b.c"))
	assert.Equal(t, []string{}, nilR.AliasesOf("a@b.c"))

	r2 := NewResolver(nil)
	r2.Set(Snapshot{NoAccess: map[string]bool{"a@b.c": true}})
	assert.True(t, r2.NoAccess("a@b.c"))
}

type chain struct {
	info *middleware.UserInfo
	err  error
}

func (c chain) Authenticate(context.Context) (*middleware.UserInfo, error) { return c.info, c.err }

func TestAuthenticator_RecordsThePersonThenAssigns(t *testing.T) {
	r := loaded(t)
	var observed []*middleware.UserInfo
	observe := func(i *middleware.UserInfo) { observed = append(observed, i) }

	a := r.Authenticator(chain{info: oidc("dana.reyes@example.com", "sub-alias", true, "dp_admin")}, observe)
	got, err := a.Authenticate(context.Background())
	require.NoError(t, err)
	require.Len(t, observed, 1)
	assert.Equal(t, "dana@example.com", observed[0].Email, "the directory records the person, never the alias")
	assert.Equal(t, []string{"dp_admin"}, observed[0].Roles, "with the roles their identity provider stated")
	assert.Equal(t, []string{"dp_admin", persona.AssignedRole("sales"), persona.AssignedRole("csr")}, got.Roles)

	observed = nil
	a = r.Authenticator(chain{info: oidc("dana.reyes@example.com", "sub-alias", false)}, observe)
	got, err = a.Authenticate(context.Background())
	require.NoError(t, err)
	assert.Empty(t, observed, "an alias refused is not recorded")
	assert.Equal(t, []string{}, got.Roles)

	boom := errors.New("bad token")
	a = r.Authenticator(chain{err: boom}, observe)
	_, err = a.Authenticate(context.Background())
	assert.ErrorIs(t, err, boom)
	a = r.Authenticator(chain{}, nil)
	got, err = a.Authenticate(context.Background())
	assert.NoError(t, err)
	assert.Nil(t, got)
}

func TestObserveLogin(t *testing.T) {
	r := loaded(t)
	type call struct {
		email, sub string
		verified   bool
	}
	var calls []call
	login := r.ObserveLogin(func(info *middleware.UserInfo, _, _ string) {
		calls = append(calls, call{info.Email, info.UserID, Verified(info)})
	})
	login("dana.reyes@example.com", "Dana", "Reyes", "sub-alias", nil, new(true))
	login("dana.reyes@example.com", "Dana", "Reyes", "sub-alias", nil, new(false))
	login("pat@example.com", "Pat", "", "sub-pat", nil, nil)
	assert.Equal(t, []call{{"dana@example.com", "sub-dana", true}, {"pat@example.com", "sub-pat", false}}, calls)
}

// A role assigned in the platform is presented beside a person's identity
// provider roles and the personas assigned to them,
// to a verified address only, never under No access, never to a key that
// carries its own roles, and never with the reserved prefix (#2902).
func TestAssign_AddsTheRolesAssignedInThePlatform(t *testing.T) {
	snap := testSnapshot()
	snap.Roles = map[string][]string{
		"dana@example.com": {"finance-reports"},
		"kim@example.com":  {"quarter-close", "dp_sales", persona.AssignedRole("admin")},
		"lee@example.com":  {"finance-reports"},
	}
	r := NewResolver(&fakeLoader{snap: snap})
	require.NoError(t, r.Reload(context.Background()))

	got := r.Assign(oidc("dana@example.com", "sub-dana", true, "dp_sales"))
	assert.Equal(t, []string{"dp_sales", persona.AssignedRole("sales"), persona.AssignedRole("csr"), "finance-reports"}, got.Roles,
		"identity provider roles, then assigned personas, then assigned roles")

	got = r.Assign(oidc("kim@example.com", "sub-kim", true, "dp_sales"))
	assert.Equal(t, []string{"dp_sales", "quarter-close"}, got.Roles,
		"no persona assigned: identity provider roles, then assigned roles not already held, never the reserved prefix")

	got = r.Assign(oidc("kim@example.com", "sub-kim", false, "dp_sales"))
	assert.Equal(t, []string{"dp_sales"}, got.Roles, "an unverified address picks up no assigned role")

	got = r.Assign(oidc("lee@example.com", "sub-lee", true, "dp_sales"))
	assert.Equal(t, []string{}, got.Roles, "No access presents nothing")

	key := &middleware.UserInfo{UserID: "apikey:k", Email: "kim@example.com", Roles: []string{"reader"}, RolesFromKey: true, AuthType: middleware.AuthTypeAPIKey}
	got = r.Assign(key)
	assert.Equal(t, []string{"reader"}, got.Roles, "a key with its own roles keeps them")

	assert.Equal(t, []string{"finance-reports"}, r.Roles("Dana@Example.com"))
	assert.Equal(t, []string{}, r.Roles("nobody@example.com"))
	var none *Resolver
	assert.Equal(t, []string{}, none.Roles("dana@example.com"))
	assert.Equal(t, snap.Roles, r.Snapshot().Roles)
}

// Before the first load a draft of a change is judged on nothing, and a page
// that asks for one is answered.
func TestADraftBeforeTheFirstLoad(t *testing.T) {
	svc := &Service{Resolver: NewResolver(nil), Registry: persona.NewRegistry(), AdminPersona: "admin"}
	draft := svc.Draft(context.Background(), Change{People: func(s *Snapshot) { s.NoAccess["a@example.com"] = true }})
	assert.Empty(t, draft.Without("a@example.com", "admin").GivenBy(Person{Email: "a@example.com"}, "admin"))
}

// An endpoint knows a program's key by the contact it was given, as before
// v1.200.0, unless the contact is a person's or one the platform makes. The key
// itself acts under its own address either way (#3421).
func TestCanonical_AnEndpointIsToldTheContactOfAProgram(t *testing.T) {
	key := func(contact string) *middleware.UserInfo {
		return &middleware.UserInfo{UserID: "apikey:till", Email: "till@apikey.local", AuthType: middleware.AuthTypeAPIKey, KeyContact: contact}
	}
	r := NewResolver(&fakeLoader{snap: Snapshot{People: map[string]bool{"dana@example.com": true}}})
	before, _ := r.Canonical(key("till@keys.example.com"))
	assert.Empty(t, before.EndpointEmail, "nothing is told before the people are known")
	require.NoError(t, r.Reload(context.Background()))
	r.Set(r.Snapshot()) // a change of one setting puts back what it read
	for _, contact := range []string{"till@keys.example.com", "Till@Keys.example.com"} {
		got := r.Resolve(key(contact))
		assert.Equal(t, contact, got.EndpointEmail)
		assert.Equal(t, "till@apikey.local", got.Email)
	}
	for _, contact := range []string{"", "dana@example.com", " Dana@Example.com", "other@apikey.local", "x@unverified.local"} {
		got := r.Resolve(key(contact))
		assert.Empty(t, got.EndpointEmail, "%q", contact)
		assert.Equal(t, "till@apikey.local", got.Email, "%q", contact)
	}
	person := key("till@keys.example.com")
	person.UserID = "sub-dana"
	assert.Empty(t, r.Resolve(person).EndpointEmail, "a person's key has no contact to tell")
}
