package appidentity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

func TestProvider_NormalizeAndValidate(t *testing.T) {
	p := Provider{Issuer: " https://auth.example.com/realms/x/ ", ClientID: " c ", ClientSecret: "{{secret: oidc }}", Scopes: []string{"email profile", "email"}}
	p.Normalize()
	assert.Equal(t, "https://auth.example.com/realms/x", p.Issuer)
	assert.Equal(t, "oidc", p.ClientSecret, "a placeholder names the stored secret")
	assert.Equal(t, []string{"openid", "email", "profile"}, p.Scopes, "openid is always asked for, repeats dropped")
	assert.Equal(t, DefaultSessionSeconds, p.SessionSeconds)
	assert.Equal(t, "sub", p.ClaimSubject)
	require.NoError(t, p.Validate())

	bad := map[string]func(*Provider){
		"issuer":              func(q *Provider) { q.Issuer = "ftp://x" },
		"credentials":         func(q *Provider) { q.Issuer = "https://u:p@auth.example.com" },
		"client_id":           func(q *Provider) { q.ClientID = "" },
		"client_secret":       func(q *Provider) { q.ClientSecret = "" },
		"session_seconds":     func(q *Provider) { q.SessionSeconds = 5 },
		"idle_seconds":        func(q *Provider) { q.IdleSeconds = q.SessionSeconds + 1 },
		"signed_out_redirect": func(q *Provider) { q.SignedOutRedirect = "https://evil.example/" },
		"control character":   func(q *Provider) { q.ClaimEmail = "a\nb" },
		"scopes":              func(q *Provider) { q.Scopes = make([]string, maxScopes+1) },
	}
	for name, mutate := range bad {
		q := p
		mutate(&q)
		assert.Error(t, q.Validate(), name)
	}
}

func TestLocalPathAndStartURL(t *testing.T) {
	for v, want := range map[string]bool{"/": true, "/a?b=c": true, "//evil": false, "/\\evil": false, "https://x": false, "": false, "a": false} {
		assert.Equal(t, want, LocalPath(v), v)
	}
	assert.Equal(t, PathStart+"?return_to=%2F", StartURL("https://evil"))
}

func TestStamp_ChangesWithWhoSignsPeopleIn(t *testing.T) {
	p := Provider{Issuer: "https://a", ClientID: "c", ClientSecret: "s", Scopes: []string{"openid"}}
	q := p
	q.SessionSeconds, q.IdleSeconds = 10, 5
	assert.Equal(t, p.Stamp(), q.Stamp(), "lifetimes are not part of who signs people in")
	q.ClientID = "other"
	assert.NotEqual(t, p.Stamp(), q.Stamp())
}

type fakeApps struct{ app *application.Application }

func (f fakeApps) Find(_ context.Context, ref string) (*application.Application, error) {
	if f.app == nil || (ref != f.app.Name && ref != f.app.ID) {
		return nil, application.ErrNotFound
	}
	return f.app, nil
}

type fakeApprovals struct {
	approved  bool
	submitted []approval.SubmitApplicationIdentity
}

func (f *fakeApprovals) ApplicationIdentityApproved(context.Context, string, string, string) bool {
	return f.approved
}

func (f *fakeApprovals) SubmitApplicationIdentity(_ context.Context, _ approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error) {
	f.submitted = append(f.submitted, in)
	return &approval.Request{ID: "apr_1", Status: approval.StatusPending}, nil
}

func newManager(t *testing.T) (*Manager, *harness, *fakeApprovals) {
	t.Helper()
	h := newHarness(t)
	appr := &fakeApprovals{}
	app := &application.Application{ID: appID, Name: "partner", OwnerEmail: "owner@example.com", Environments: []application.Environment{
		{Name: "dev"}, {Name: "prod", WhoMayRelease: releasepolicy.People},
	}}
	return &Manager{Apps: fakeApps{app: app}, Service: h.svc, Approvals: appr, PersonaOf: func([]string) string { return "analyst" }}, h, appr
}

var owner = application.Actor{Email: "owner@example.com"}

func TestManager_Set(t *testing.T) {
	m, h, appr := newManager(t)
	ctx := context.Background()
	p := Provider{Environment: "dev", Issuer: h.idp.srv.URL, ClientID: "partner-dev", ClientSecret: "partner-oidc"}

	_, err := m.Set(ctx, application.Actor{Email: "stranger@example.com"}, "partner", p, "")
	assert.ErrorIs(t, err, ErrNotAllowed)
	_, err = m.Set(ctx, owner, "partner", Provider{Environment: "qa", Issuer: "https://x", ClientID: "c", ClientSecret: "s"}, "")
	assert.ErrorContains(t, err, `no environment "qa"`)
	_, err = m.Set(ctx, owner, "partner", Provider{Environment: "dev", Issuer: "nope", ClientID: "c", ClientSecret: "s"}, "")
	assert.ErrorContains(t, err, "issuer")
	_, err = m.Set(ctx, owner, "partner", Provider{Environment: "dev", Issuer: "https://127.0.0.1:1", ClientID: "c", ClientSecret: "s"}, "")
	assert.ErrorContains(t, err, "issuer:")
	bad := p
	bad.ClientSecret = "billing-key"
	_, err = m.Set(ctx, owner, "partner", bad, "")
	assert.ErrorContains(t, err, "client_secret:")

	res, err := m.Set(ctx, owner, "partner", p, "")
	require.NoError(t, err)
	assert.Equal(t, StatusSaved, res.Status, "dev requires no approval")

	agent := application.Actor{Email: "owner@example.com", Agent: true}
	q := p
	q.ClientID = "partner-dev-2"
	res, err = m.Set(ctx, agent, "partner", q, "new client")
	require.NoError(t, err)
	assert.Equal(t, StatusSaved, res.Status, "an agent in dev goes ahead")

	prod := p
	prod.Environment = "prod"
	res, err = m.Set(ctx, owner, "partner", prod, "launch")
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingApproval, res.Status, "prod requires approval")
	require.Len(t, appr.submitted, 1)
	assert.Equal(t, "launch", appr.submitted[0].Reason)
	assert.Equal(t, h.idp.srv.URL+" as client partner-dev", appr.submitted[0].Rendering)
	_, err = h.store.Provider(ctx, appID, "prod")
	assert.ErrorIs(t, err, ErrNotFound, "nothing is stored until it is approved")

	appr.approved = true
	res, err = m.Set(ctx, owner, "partner", prod, "")
	require.NoError(t, err)
	assert.Equal(t, StatusSaved, res.Status, "approved for exactly this provider")

	appr.approved = false
	prod.SessionSeconds = 7200
	res, err = m.Set(ctx, owner, "partner", prod, "")
	require.NoError(t, err)
	assert.Equal(t, StatusSaved, res.Status, "a lifetime change is not a change of who signs people in")

	res, err = m.Set(ctx, application.Actor{Email: "admin@example.com", Admin: true}, "partner", func() Provider { x := prod; x.ClientID = "admin-client"; return x }(), "")
	require.NoError(t, err)
	assert.Equal(t, StatusSaved, res.Status, "an administrator acting themselves")
}

func TestManager_ReadsAndEnds(t *testing.T) {
	m, h, _ := newManager(t)
	ctx := context.Background()
	h.signIn(person())
	list, err := m.Providers(ctx, owner, "partner")
	require.NoError(t, err)
	assert.Len(t, list, 1)
	counts, err := m.SessionCounts(ctx, owner, "partner")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"dev": 1, "prod": 0}, counts)
	sessions, err := m.Sessions(ctx, owner, "partner", "dev")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	_, err = m.EndSession(ctx, owner, "partner", "dev", "as_nope")
	assert.ErrorContains(t, err, "no live session")
	n, err := m.EndSession(ctx, owner, "partner", "dev", sessions[0].ID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	h.signIn(person())
	n, err = m.EndSession(ctx, owner, "partner", "dev", "")
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	require.NoError(t, m.Remove(ctx, owner, "partner", "dev"))
	_, err = h.store.Provider(ctx, appID, "dev")
	assert.ErrorIs(t, err, ErrNotFound)

	stranger := application.Actor{Email: "x@example.com"}
	_, err = m.Providers(ctx, stranger, "partner")
	assert.ErrorIs(t, err, ErrNotAllowed)
	_, err = m.SessionCounts(ctx, stranger, "partner")
	assert.ErrorIs(t, err, ErrNotAllowed)
	_, err = m.Sessions(ctx, stranger, "partner", "dev")
	assert.ErrorIs(t, err, ErrNotAllowed)
	_, err = m.Providers(ctx, owner, "nope")
	assert.ErrorIs(t, err, application.ErrNotFound)
}

func TestEndpointIdentity(t *testing.T) {
	h := newHarness(t)
	e := EndpointIdentity{Service: h.svc, AppName: func(context.Context, string) string { return "partner" }}
	ck := h.signIn(person())

	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/endpoints/grants", http.NoBody)
	r.AddCookie(ck)
	c, err := e.Caller(r, appID, envDev, nil)
	require.NoError(t, err)
	assert.Equal(t, "application:partner/dev", c.UserID)
	assert.Equal(t, eprun.AuthTypeApplication, c.AuthType)
	assert.Equal(t, "u-1", c.Subject)
	assert.False(t, c.Admin)
	assert.Empty(t, c.Persona, "never a persona")

	post := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "https://"+host+"/endpoints/grants", http.NoBody)
	post.AddCookie(ck)
	post.Header.Set("Sec-Fetch-Site", "same-site")
	_, err = e.Caller(post, appID, envDev, nil)
	assert.ErrorIs(t, err, ephttp.ErrForbidden, "a sibling site's page cannot act as this site's person")
	post.Header.Set("Sec-Fetch-Site", "same-origin")
	_, err = e.Caller(post, appID, envDev, nil)
	require.NoError(t, err)

	none := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/endpoints/grants", http.NoBody)
	c, err = e.Caller(none, appID, envDev, nil)
	require.NoError(t, err)
	assert.Nil(t, c)

	tok := h.idp.sign(t, jwt.MapClaims{"aud": "partner-api", "sub": "svc", "email": "a@b.c", "email_verified": true})
	b := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "https://platform.example.com/endpoints/grants", http.NoBody)
	b.Header.Set("Authorization", "Bearer "+tok)
	c, err = e.Caller(b, appID, envDev, []string{"partner-api"})
	require.NoError(t, err)
	assert.Equal(t, "svc", c.Subject, "a bearer token needs no origin")
	_, err = e.Caller(b, appID, envDev, []string{"other"})
	assert.Error(t, err)
	assert.Equal(t, StartURL("/x"), e.SignInURL("/x"))

	h.store.fail = errors.New("down")
	broken := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://"+host+"/", http.NoBody)
	broken.AddCookie(ck)
	c, err = EndpointIdentity{Service: h.svc}.Caller(broken, appID, envDev, nil)
	require.NoError(t, err)
	assert.NotNil(t, c, "a session read does not need the provider row")
}

func TestViewerJSONAndSameOrigin(t *testing.T) {
	v := ViewerJSON(&Person{Issuer: "i", Subject: "s", Email: "e"})
	assert.Equal(t, eprun.AuthTypeApplication, v["auth_type"])
	assert.Equal(t, map[string]any{}, v["claims"])
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "https://a.example/", http.NoBody)
	r.Header.Set("Origin", "https://a.example")
	assert.True(t, SameOrigin(r))
	r.Header.Set("Origin", "https://b.example")
	assert.False(t, SameOrigin(r))
}

func TestReachRefusal(t *testing.T) {
	assert.True(t, strings.Contains(reachRefusal(errors.New("blocked: loopback")), "Private provider addresses"))
	assert.Equal(t, "x", reachRefusal(errors.New("x")))
}

func TestKeys_ECAndUnknown(t *testing.T) {
	_, err := (jwk{Kty: "EC", Crv: "P-999"}).public()
	assert.Error(t, err)
	_, err = (jwk{Kty: "OKP"}).public()
	assert.Error(t, err)
	_, err = (jwk{Kty: "RSA", N: "!!", E: "AQAB"}).public()
	assert.Error(t, err)
	_, err = (jwk{Kty: "EC", Crv: "P-256", X: "AQ", Y: "Ag"}).public()
	assert.ErrorContains(t, err, "not on curve", "a point off its curve is refused")
	_, err = (jwk{Kty: "EC", Crv: "P-256", X: "!!", Y: "Ag"}).public()
	assert.ErrorContains(t, err, "coordinate")
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	raw, err := priv.PublicKey.Bytes()
	require.NoError(t, err)
	pub, err := (jwk{Kty: "EC", Crv: "P-256", X: base64.RawURLEncoding.EncodeToString(raw[1:33]), Y: base64.RawURLEncoding.EncodeToString(raw[33:])}).public()
	require.NoError(t, err)
	assert.True(t, priv.PublicKey.Equal(pub))
	assert.ErrorContains(t, tokenRefusal(errors.New("x")), "refused")
}

func TestPages(t *testing.T) {
	v := viewUnreachable("https://auth.example.com/realms/x")
	assert.Contains(t, v.Message, "auth.example.com could not be reached")
	assert.Contains(t, viewUnreachable("").Message, "could not be reached")
	w := httptest.NewRecorder()
	page(w, http.StatusOK, viewRefused("<script>x</script>", Target{Host: "h"}))
	assert.NotContains(t, w.Body.String(), "<script>x", "a message is escaped")
}

func TestEndpointIdentity_NoApplicationEnvironment(t *testing.T) {
	h := newHarness(t)
	_, err := EndpointIdentity{Service: h.svc}.Caller(httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody), "", "", nil)
	assert.ErrorIs(t, err, ephttp.ErrNoApplicationIdentity)
}

func TestValidIssuer_RefusesAnEmptyOrUnreadableAddress(t *testing.T) {
	for _, issuer := range []string{"", "http://[::1", "%zz"} {
		p := Provider{Issuer: issuer}
		assert.ErrorContains(t, p.validIssuer(), "issuer: an https address", issuer)
	}
	ok := Provider{Issuer: "https://idp.example/realms/x"}
	assert.NoError(t, ok.validIssuer())
}

// TestPages_EscapeEveryValue puts markup in the host, the application, the
// person and the sign-in server of each of these pages.
func TestPages_EscapeEveryValue(t *testing.T) {
	const bad = `"><script>alert(1)</script>`
	tg := Target{Host: bad, Application: bad}
	check := func(name string, w *httptest.ResponseRecorder) {
		assert.NotContains(t, w.Body.String(), "<script", name)
		assert.Contains(t, w.Body.String(), "&lt;script&gt;", name)
	}
	for name, v := range map[string]view{
		"refused": viewRefused(bad, tg), "link": viewInvalidLink(tg), "signed out": viewSignedOut(tg), "no provider": viewNoProvider(tg),
	} {
		w := httptest.NewRecorder()
		page(w, http.StatusOK, v)
		check(name, w)
	}
	for _, confirmed := range []bool{false, true} {
		w := httptest.NewRecorder()
		capturePage(w, http.StatusOK, captureView{Host: bad, Application: bad, Person: bad, Issuer: bad, User: bad, Account: bad, Confirmed: confirmed})
		check("captures", w)
	}
}
