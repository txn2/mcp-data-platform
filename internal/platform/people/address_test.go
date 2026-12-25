package people

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

func signedInAs(email, sub, authType string, claims map[string]any) *middleware.UserInfo {
	return &middleware.UserInfo{UserID: sub, Email: email, AuthType: authType, Claims: claims, Roles: []string{"dp_sales"}}
}

// An address that a provider states as not verified stands for nobody, on every
// path and in every form of the claim.
func TestAnAddressStatedAsNotVerifiedStandsForNobody(t *testing.T) {
	r := loaded(t)
	for _, by := range []string{middleware.AuthTypeOIDC, middleware.AuthTypeOAuth, "browser_session", "a later one"} {
		for _, stated := range []any{false, "false", "False", ""} {
			in := signedInAs("Pat@Example.com", "sub-2", by, map[string]any{claimEmailVerified: stated, "tenant": "t"})
			out := r.Resolve(in)
			assert.True(t, strings.HasPrefix(out.Email, "pat.example.com-"), out.Email)
			assert.True(t, strings.HasSuffix(out.Email, "@"+auth.UnverifiedEmailDomain), out.Email)
			assert.Equal(t, []any{"sub-2", "Pat@Example.com", "Pat@Example.com", false, "t"},
				[]any{out.UserID, out.UnverifiedEmail, out.SignedInEmail, out.Claims[claimEmailVerified], out.Claims["tenant"]})
			assert.Equal(t, []string{"dp_sales"}, out.Roles, "what the provider's roles give stays")
			assert.Equal(t, stated, in.Claims[claimEmailVerified], "the token's own claims are not changed")
		}
	}

	one, other := standIn("pat@example.com", "sub-1"), standIn("pat@example.com", "sub-2")
	assert.NotEqual(t, one, other, "two accounts that state one address are two people")
	assert.Equal(t, one, standIn("PAT@example.com", "sub-1"), "the same at every sign-in")
	assert.True(t, strings.HasPrefix(standIn("a.z09@example.com", "sub-1"), "a.z09.example.com-"), "what was stated can be read in it")
	for _, odd := range []string{"", "@", strings.Repeat("a", 300) + "@example.com", `"a b"@例.jp`, "x@y@z"} {
		_, err := user.NormalizeEmail(standIn(odd, "s"))
		require.NoError(t, err, odd)
	}
}

func TestAnAddressIsKeptWhereNothingIsSaidAgainstIt(t *testing.T) {
	r := loaded(t)
	for name, in := range map[string]*middleware.UserInfo{
		"no claim":        signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, nil),
		"verified":        signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, map[string]any{claimEmailVerified: true}),
		"verified, text":  signedInAs("pat@example.com", "s", middleware.AuthTypeOAuth, map[string]any{claimEmailVerified: "true"}),
		"a program's key": signedInAs("ci@apikey.local", "apikey:ci", middleware.AuthTypeAPIKey, map[string]any{claimEmailVerified: "false"}),
		"no address":      signedInAs("", "s", middleware.AuthTypeOIDC, map[string]any{claimEmailVerified: false}),
	} {
		out := r.Resolve(in)
		assert.Equal(t, []string{in.Email, ""}, []string{out.Email, out.UnverifiedEmail}, name)
	}
}

// The domains the platform makes addresses in are nobody's to state.
func TestAProviderCannotStateAnAddressOfThePlatform(t *testing.T) {
	var none *Resolver
	for _, email := range []string{"ci@apikey.local", "CI@APIKEY.LOCAL", "x@y@apikey.local", standIn("pat@example.com", "sub-1")} {
		out, _ := none.Canonical(signedInAs(email, "sub-9", middleware.AuthTypeOIDC, map[string]any{claimEmailVerified: true}))
		assert.NotEqual(t, normalize(email), out.Email)
		assert.Equal(t, email, out.UnverifiedEmail)
		assert.False(t, Verified(out))
	}
}

// Someone set to No access stays out when their address is stated as not
// verified, and so does one of their aliases.
func TestNoAccessHoldsForAStatedAddress(t *testing.T) {
	r := NewResolver(nil)
	r.Set(Snapshot{NoAccess: map[string]bool{"lee@example.com": true}, Aliases: map[string]string{"lee.b@example.com": "lee@example.com"}})
	for _, email := range []string{"lee@example.com", "lee.b@example.com"} {
		out := r.Resolve(signedInAs(email, "s", middleware.AuthTypeOIDC, map[string]any{claimEmailVerified: false}))
		assert.True(t, out.NoAccess, email)
		assert.Empty(t, out.Roles, email)
	}
	assert.False(t, r.Resolve(signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, map[string]any{claimEmailVerified: false})).NoAccess)
}

// What the automations read of their caller never holds an address that is not
// verified.
func TestTheClaimsHoldTheAddressAPersonActsUnder(t *testing.T) {
	out := loaded(t).Resolve(signedInAs("Pat@example.com", "s", middleware.AuthTypeOIDC, map[string]any{
		claimEmailVerified: false, claimEmail: "Pat@example.com", "preferred_username": "pat@example.com", "upn": "pat", "name": "Pat",
	}))
	assert.Equal(t, map[string]any{claimEmailVerified: false, claimEmail: out.Email, "upn": "pat", "name": "Pat"}, out.Claims)
}

// A provider that states it in one kind of token only is taken at its last
// word in the others.
func TestASilentSignInKeepsTheLastWord(t *testing.T) {
	r := NewResolver(nil)
	r.Set(Snapshot{Doubted: map[string]bool{"s": true}})
	for verified, want := range map[any]string{nil: "pat@example.com", false: "pat@example.com", true: ""} {
		claims := map[string]any{}
		if verified != nil {
			claims[claimEmailVerified] = verified
		}
		assert.Equal(t, want, r.Resolve(signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, claims)).UnverifiedEmail, "%v", verified)
	}
	assert.Equal(t, "pat@example.com", r.Resolve(signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, nil)).UnverifiedEmail)
	assert.Empty(t, r.Resolve(signedInAs("pat@example.com", "s2", middleware.AuthTypeOIDC, nil)).UnverifiedEmail)
}

// No access given to somebody whose address was not verified stays when it is
// verified, and says nothing of who else has the address.
func TestNoAccessStaysWithTheUserID(t *testing.T) {
	r := NewResolver(nil)
	r.Set(Snapshot{NoAccessSubjects: map[string]bool{"s": true}})
	verified := map[string]any{claimEmailVerified: true}
	assert.True(t, r.Resolve(signedInAs("pat@example.com", "s", middleware.AuthTypeOIDC, verified)).NoAccess)
	assert.False(t, r.Resolve(signedInAs("pat@example.com", "other", middleware.AuthTypeOIDC, verified)).NoAccess)
}

// Somebody refused is not recorded a second time under the address they get.
func TestARefusedPersonIsNotRecordedAgain(t *testing.T) {
	r := NewResolver(nil)
	r.Set(Snapshot{NoAccess: map[string]bool{"lee@example.com": true}})
	var seen []string
	unverified := false
	login := r.ObserveLogin(func(info *middleware.UserInfo, _, _ string) { seen = append(seen, info.Email) })
	login("lee@example.com", "", "", "s", nil, &unverified)
	login("lee@example.com", "", "", "s", nil, nil)
	assert.Equal(t, []string{"lee@example.com"}, seen)
}

// TestTheMadeAddressIsKnownByItsDomain: what is written for a reader never
// holds one, wherever it is written.
func TestTheMadeAddressIsKnownByItsDomain(t *testing.T) {
	if user.UnconfirmedDomain != auth.UnverifiedEmailDomain {
		t.Errorf("user.UnconfirmedDomain = %q; want %q", user.UnconfirmedDomain, auth.UnverifiedEmailDomain)
	}
	if made := standIn("dana@example.com", "u1"); !user.Unconfirmed(made) || user.Unconfirmed("dana@example.com") {
		t.Errorf("%q is not told from an address of a person", made)
	}
}

// With the provider's addresses trusted, only an address of the platform's own
// domain is not taken as stated, and what is no sign-in is left alone.
func TestTrustedAddressesCountAsVerified(t *testing.T) {
	r := NewResolver(nil)
	r.TrustAddresses()
	r.Set(Snapshot{Doubted: map[string]bool{"s": true}, Aliases: map[string]string{"p@example.com": "pat@example.com"}})
	for _, said := range []any{nil, false, "false", true} {
		claims := map[string]any{}
		if said != nil {
			claims[claimEmailVerified] = said
		}
		for _, kind := range []string{middleware.AuthTypeOIDC, middleware.AuthTypeOAuth} {
			got := r.Resolve(signedInAs("p@example.com", "s", kind, claims))
			assert.Equal(t, "pat@example.com", got.Email, "%v by %s", said, kind)
			assert.Empty(t, got.UnverifiedEmail, "%v by %s", said, kind)
		}
		assert.Equal(t, said, claims[claimEmailVerified], "what was given is not changed")
	}
	made := r.Resolve(signedInAs("pat@unverified.local", "s", middleware.AuthTypeOIDC, nil))
	assert.Equal(t, "pat@unverified.local", made.UnverifiedEmail)
	assert.Nil(t, r.Resolve(signedInAs("pat@example.com", "s", middleware.AuthTypeScript, nil)).Claims[claimEmailVerified])
}
