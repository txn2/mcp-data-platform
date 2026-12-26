package appidentity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// The paths a sign-in answers on every address of an application.
const (
	PathStart    = "/_auth/app/start"
	PathCallback = "/_auth/app/callback"
	PathSignOut  = "/_auth/app/signout"
	pathPrefix   = "/_auth/app/"
)

// Cookie names: a session and the binder of a sign-in begun. Neither starts
// with the application's own cookie prefix (eprun.CookiePrefixPlain), so a
// handler is never handed them and cannot set them.
const (
	cookieSession = "mcp_app_session"
	cookieBinder  = "mcp_app_signin"
	securePrefix  = "__Host-"
)

const (
	signInTTL     = 10 * time.Minute
	touchInterval = time.Minute
	maxTokenBytes = 1 << 20
	randomBytes   = 32
	publicIDBytes = 12
)

// Secrets reads a stored secret for a reserved use (secretstore.UseValue).
type Secrets interface {
	UseValue(ctx context.Context, name, use, persona string, admin bool) (string, error)
}

// Service runs sign-in, sessions and bearer tokens for every application
// environment that names a provider.
type Service struct {
	Store   Store
	Secrets Secrets
	// Client reaches providers through the egress guard, which admits a
	// private address only when an operator listed its range.
	Client *http.Client
	// Secure says the application addresses answer over https: cookies are
	// then __Host- and Secure.
	Secure bool
	// Port is the port the application addresses answer on, "" for the
	// scheme's own; the callback address the provider is sent carries it.
	Port string
	// From is who the deployment is: the help address, the time zone and the
	// portal its pages name (#3536).
	From pageframe.Deployment
	Now  func() time.Time
	keys *keyCache
}

// New returns the service.
func New(store Store, secrets Secrets, client *http.Client, secure bool) *Service {
	s := &Service{Store: store, Secrets: secrets, Client: client, Secure: secure, Now: time.Now}
	s.keys = newKeyCache(client, s.now)
	return s
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Target is the application environment and address a request is for.
type Target struct {
	ApplicationID string
	Application   string
	Environment   string
	Host          string
	// SiteID is the site whose address this is, "" for the application's own.
	SiteID string
}

// Handles reports whether path is one of the sign-in's own paths.
func Handles(path string) bool { return strings.HasPrefix(path, pathPrefix) }

// Serve answers one of the sign-in's paths for t.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, t Target) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	switch r.URL.Path {
	case PathStart:
		s.start(w, r, t)
	case PathCallback:
		s.callback(w, r, t)
	case PathSignOut:
		s.signOut(w, r, t)
	default:
		s.notFound(w, r, t)
	}
}

// StartURL is where a browser with no session is sent to sign in, coming
// back to returnTo.
func StartURL(returnTo string) string {
	if !LocalPath(returnTo) {
		returnTo = "/"
	}
	return PathStart + "?return_to=" + url.QueryEscape(returnTo)
}

func (s *Service) cookieName(base string) string {
	if s.Secure {
		return securePrefix + base
	}
	return base
}

func (s *Service) scheme() string {
	if s.Secure {
		return schemeHTTPS
	}
	return schemeHTTP
}

func (s *Service) start(w http.ResponseWriter, r *http.Request, t Target) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "sign-in starts with GET", http.StatusMethodNotAllowed)
		return
	}
	returnTo := local(r.URL.Query().Get("return_to"))
	p, err := s.Store.Provider(r.Context(), t.ApplicationID, t.Environment)
	if err != nil {
		s.notSignedIn(w, r, t, noProvider(err).at("", returnTo))
		return
	}
	doc, err := s.keys.document(r.Context(), p.Issuer)
	if err != nil {
		s.notSignedIn(w, r, t, (&trouble{kind: unreachable}).at(p.Issuer, returnTo))
		return
	}
	state, nonce, verifier, binder := token(), token(), token(), token()
	err = s.Store.beginSignIn(r.Context(), pending{
		StateHash: digest(state), BinderHash: digest(binder), ApplicationID: t.ApplicationID, Environment: t.Environment,
		Host: t.Host, Nonce: nonce, Verifier: verifier, ReturnTo: returnTo, ExpiresAt: s.now().Add(signInTTL),
	})
	if err != nil {
		s.oursOr(w, r, t, (&trouble{kind: ours, said: "the sign-in could not be started"}).at(p.Issuer, returnTo), err)
		return
	}
	s.setCookie(w, cookieBinder, binder, int(signInTTL.Seconds()))
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type": {"code"}, paramClientID: {p.ClientID}, "redirect_uri": {s.callbackURL(t.Host)},
		"scope": {strings.Join(p.Scopes, " ")}, "state": {state}, "nonce": {nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	if r.URL.Query().Get(queryAccount) == accountOther {
		// The session at the provider is not enough: it asks who signs in.
		q.Set("prompt", "select_account")
		q.Set("max_age", "0")
	}
	sep := "?"
	if strings.Contains(doc.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	http.Redirect(w, r, doc.AuthorizationEndpoint+sep+q.Encode(), http.StatusFound)
}

func (s *Service) callbackURL(host string) string {
	if s.Port != "" {
		host = net.JoinHostPort(host, s.Port)
	}
	return s.scheme() + "://" + host + PathCallback
}

func (s *Service) callback(w http.ResponseWriter, r *http.Request, t Target) {
	pend, ok := s.takeChecked(w, r, t)
	if !ok {
		return
	}
	returnTo := local(pend.ReturnTo)
	p, err := s.Store.Provider(r.Context(), t.ApplicationID, t.Environment)
	if err != nil {
		s.notSignedIn(w, r, t, noProvider(err).at("", returnTo))
		return
	}
	id, why := s.signedIn(r.Context(), t, p, pend, r.URL.Query().Get("code"))
	if why != nil {
		s.notSignedIn(w, r, t, why.at(p.Issuer, returnTo))
		return
	}
	s.setCookie(w, cookieSession, id, p.SessionSeconds)
	http.Redirect(w, r, returnTo, http.StatusFound) // #nosec G710 -- local admits only a path on this address
}

// takeChecked takes the sign-in a callback finishes, used once, and checks it
// was begun in this browser for this address; false has answered.
func (s *Service) takeChecked(w http.ResponseWriter, r *http.Request, t Target) (*pending, bool) {
	q := r.URL.Query()
	if q.Get("error") != "" {
		s.notSignedIn(w, r, t, (&trouble{kind: refusedThere}).at(s.issuerOf(r.Context(), t), rootPath))
		return nil, false
	}
	pend, err := s.Store.takeSignIn(r.Context(), digest(q.Get("state")), s.now())
	switch {
	case err != nil:
		s.oursOr(w, r, t, &trouble{kind: ours, said: "the sign-in could not be read", returnTo: rootPath}, err)
		return nil, false
	case pend == nil || q.Get("state") == "":
		s.notSignedIn(w, r, t, &trouble{kind: tooOld, returnTo: rootPath})
		return nil, false
	}
	binder, _ := r.Cookie(s.cookieName(cookieBinder))
	s.clearCookie(w, cookieBinder)
	if binder == nil || subtle.ConstantTimeCompare([]byte(digest(binder.Value)), []byte(pend.BinderHash)) != 1 {
		s.notSignedIn(w, r, t, &trouble{kind: elsewhere, returnTo: rootPath})
		return nil, false
	}
	if pend.Host != t.Host || pend.ApplicationID != t.ApplicationID || pend.Environment != t.Environment {
		s.notSignedIn(w, r, t, &trouble{kind: elsewhere, returnTo: rootPath})
		return nil, false
	}
	return pend, true
}

// local is a path on this address, the first page for anything else.
func local(p string) string {
	if !LocalPath(p) {
		return rootPath
	}
	return p
}

// noProvider is an environment whose provider could not be had: it names
// none, or the record could not be read.
func noProvider(err error) *trouble {
	if errors.Is(err, ErrNotFound) {
		return &trouble{kind: noSignIn, said: "the application environment names no identity provider"}
	}
	return &trouble{kind: ours, said: err.Error()}
}

// issuerOf is the provider's address for a page that names it, "" when it
// cannot be read.
func (s *Service) issuerOf(ctx context.Context, t Target) string {
	p, err := s.Store.Provider(ctx, t.ApplicationID, t.Environment)
	if err != nil {
		return ""
	}
	return p.Issuer
}

// oursOr answers a fault of the platform's, err: what why says to a program, a
// page to a browser's window.
func (s *Service) oursOr(w http.ResponseWriter, r *http.Request, t Target, why *trouble, err error) {
	if !pageframe.WantsPage(r) {
		reqlog.Failed(r, "application sign-in: "+why.said, err)
		http.Error(w, why.said, http.StatusServiceUnavailable)
		return
	}
	why.said += ": " + err.Error()
	s.notSignedIn(w, r, t, why)
}

// signedIn exchanges the code, checks the ID token and stores the session,
// returning its cookie's value, or why there is none.
func (s *Service) signedIn(ctx context.Context, t Target, p *Provider, pend *pending, code string) (string, *trouble) {
	doc, err := s.keys.document(ctx, p.Issuer)
	if err != nil {
		return "", &trouble{kind: unreachable}
	}
	secret, err := s.Secrets.UseValue(ctx, p.ClientSecret, SecretUse, "", true)
	if err != nil {
		return "", &trouble{kind: setUpWrong, said: "the client secret cannot be read"}
	}
	idToken, why := s.exchange(ctx, grant{
		endpoint: doc.TokenEndpoint, clientID: p.ClientID, secret: secret, code: code,
		verifier: pend.Verifier, redirect: s.callbackURL(t.Host),
	})
	if why != nil {
		return "", why
	}
	person, why := s.personIn(ctx, p, idToken, pend.Nonce)
	if why != nil {
		return "", why
	}
	id := token()
	if err := s.newSession(ctx, t, p, person, id); err != nil {
		return "", &trouble{kind: ours, said: "the new session could not be stored: " + err.Error()}
	}
	return id, nil
}

// personIn checks an ID token for p (signature, issuer, audience, authorized
// party, nonce) and maps who it names.
func (s *Service) personIn(ctx context.Context, p *Provider, idToken, nonce string) (Person, *trouble) {
	claims, err := s.keys.verify(ctx, p.Issuer, idToken, []string{p.ClientID})
	if err != nil {
		return Person{}, &trouble{kind: unusable, said: "the ID token was refused: " + err.Error()}
	}
	if azp, ok := claims["azp"].(string); ok && azp != "" && azp != p.ClientID {
		return Person{}, &trouble{kind: unusable, said: "the ID token was issued to another client"}
	}
	if n, _ := claims["nonce"].(string); subtle.ConstantTimeCompare([]byte(n), []byte(nonce)) != 1 {
		return Person{}, &trouble{kind: unusable, said: "the ID token does not belong to this sign-in"}
	}
	return personOf(p, claims)
}

// grant is one authorization code exchange.
type grant struct {
	endpoint, clientID, secret, code, verifier, redirect string
}

// exchange trades the code for an ID token at the token endpoint. The
// provider's answer is never repeated to the person.
func (s *Service) exchange(ctx context.Context, g grant) (string, *trouble) {
	req, err := tokenRequest(ctx, g)
	if err != nil {
		return "", &trouble{kind: setUpWrong, said: "the provider's token address is not valid"}
	}
	got, err := s.tokenAnswer(req)
	switch {
	case err != nil:
		return "", &trouble{kind: unreachable}
	case got.status != http.StatusOK && got.Error == errGrant:
		return "", &trouble{kind: tooOld}
	case got.status != http.StatusOK:
		return "", &trouble{kind: unusable, said: fmt.Sprintf("the token endpoint answered %d", got.status)}
	case got.IDToken == "":
		return "", &trouble{kind: unusable, said: "the token endpoint's answer carried no ID token"}
	}
	return got.IDToken, nil
}

// errGrant is how a token endpoint names a code it does not take.
const errGrant = "invalid_grant"

// tokenRequest is one code exchange.
func tokenRequest(ctx context.Context, g grant) (*http.Request, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {g.code}, "redirect_uri": {g.redirect},
		paramClientID: {g.clientID}, "code_verifier": {g.verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("the token address: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(url.QueryEscape(g.clientID), url.QueryEscape(g.secret))
	return req, nil
}

// tokenAnswer is what a token endpoint answered: its status, and of its body
// only the ID token and the code of an error.
type tokenAnswer struct {
	status  int
	IDToken string `json:"id_token"`
	Error   string `json:"error"`
}

func (s *Service) tokenAnswer(req *http.Request) (tokenAnswer, error) {
	var got tokenAnswer
	resp, err := s.Client.Do(req) // #nosec G704 -- the token address the provider's own description names, through the egress guard
	if err != nil {
		return got, fmt.Errorf("asking the token endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxTokenBytes)).Decode(&got)
	got.status = resp.StatusCode
	return got, nil
}

// Person is who a session or a bearer token names, as the environment maps
// the provider's claims.
type Person struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Claims        map[string]any
}

// personOf maps claims, refusing a token with no subject or, where the
// environment requires it, an unverified email.
func personOf(p *Provider, claims jwt.MapClaims) (Person, *trouble) {
	out := Person{Issuer: p.Issuer, Claims: map[string]any{}}
	out.Subject, _ = claims[p.ClaimSubject].(string)
	out.Email, _ = claims[p.ClaimEmail].(string)
	out.Name, _ = claims[p.ClaimName].(string)
	out.EmailVerified, _ = claims["email_verified"].(bool)
	if p.ClaimRoles != "" {
		if roles := claimPath(map[string]any(claims), p.ClaimRoles); roles != nil {
			out.Claims["roles"] = roles
		}
	}
	switch {
	case out.Subject == "":
		return Person{}, &trouble{kind: unusable, said: "The identity provider's answer names no person (claim " + p.ClaimSubject + ")."}
	case p.RequireVerifiedEmail && (out.Email == "" || !out.EmailVerified):
		why := &trouble{kind: unconfirmed, email: out.Email}
		who := out.Email
		if who == "" {
			why.kind, who = noEmail, "your account"
		}
		why.said = fmt.Sprintf("The identity provider says %s is not verified, and this site requires a verified email. Verify it with your organization, then try again.", who)
		return Person{}, why
	}
	return out, nil
}

// claimPath reads a dotted path through nested claims.
func claimPath(claims map[string]any, path string) any {
	var cur any = claims
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

// newSession stores a session whose cookie's value is id.
func (s *Service) newSession(ctx context.Context, t Target, p *Provider, person Person, id string) error {
	now := s.now()
	se := &Session{
		ID: "as_" + hexToken(publicIDBytes), ApplicationID: t.ApplicationID, Environment: t.Environment,
		Issuer: person.Issuer, Subject: person.Subject, Email: person.Email, EmailVerified: person.EmailVerified,
		Name: person.Name, Claims: person.Claims, CreatedAt: now, LastSeenAt: now,
		ExpiresAt: now.Add(time.Duration(p.SessionSeconds) * time.Second), IdleSeconds: p.IdleSeconds,
	}
	return s.Store.createSession(ctx, digest(id), se)
}

// Session is who is signed in on r for the application environment,
// ErrNoSession for nobody. A session of another environment, ended, expired
// or idle past its bound is nobody. A page being captured (#3006) is answered
// with the person its capture names, and reads no cookie.
func (s *Service) Session(r *http.Request, appID, env string) (*Person, error) {
	if p := Captured(r.Context(), appID, env); p != nil {
		return p, nil
	}
	c, err := r.Cookie(s.cookieName(cookieSession))
	if err != nil || c.Value == "" {
		return nil, ErrNoSession
	}
	hash := digest(c.Value)
	se, err := s.Store.session(r.Context(), hash)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if se.ApplicationID != appID || se.Environment != env || !now.Before(se.EndsAt()) {
		return nil, ErrNoSession
	}
	if now.Sub(se.LastSeenAt) > touchInterval {
		_ = s.Store.touch(r.Context(), hash, now)
	}
	return se.person(), nil
}

// Bearer is who a bearer access token on r names, for an endpoint admitting
// audiences: signed by the environment's provider, issued by it, for one of
// audiences and unexpired. ErrNoSession when r carries no bearer token; a
// refused token's error says why and never repeats it.
func (s *Service) Bearer(r *http.Request, appID, env string, audiences []string) (*Person, error) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil, ErrNoSession
	}
	if len(audiences) == 0 {
		return nil, errors.New("this endpoint accepts no bearer token: it names no allowed audience")
	}
	p, err := s.Store.Provider(r.Context(), appID, env)
	if err != nil {
		return nil, errors.New("this application environment names no identity provider")
	}
	claims, err := s.keys.verify(r.Context(), p.Issuer, strings.TrimSpace(raw), audiences)
	if err != nil {
		return nil, err
	}
	person, why := personOf(p, claims)
	if why != nil {
		return nil, errors.New(why.said)
	}
	return &person, nil
}

func (s *Service) signOut(w http.ResponseWriter, r *http.Request, t Target) {
	if c, err := r.Cookie(s.cookieName(cookieSession)); err == nil && c.Value != "" {
		_ = s.Store.endByHash(r.Context(), digest(c.Value), s.now())
	}
	s.clearCookie(w, cookieSession)
	p, err := s.Store.Provider(r.Context(), t.ApplicationID, t.Environment)
	if err != nil {
		p = nil
	}
	if p != nil && p.SignedOutRedirect != "" {
		http.Redirect(w, r, p.SignedOutRedirect, http.StatusFound)
		return
	}
	s.signedOut(w, r, t, p)
}

func (s *Service) setCookie(w http.ResponseWriter, base, value string, maxAge int) {
	// Secure follows the application addresses' scheme: a __Host- cookie
	// over https, and plain http only on a deployment with no TLS, where a
	// Secure cookie would never come back.
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the application addresses' scheme; __Host- over https
		Name: s.cookieName(base), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearCookie(w http.ResponseWriter, base string) {
	s.setCookie(w, base, "", -1)
}

// token is 32 random bytes as base64url.
func token() string {
	var b [randomBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("appidentity: no randomness: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func hexToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("appidentity: no randomness: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// digest is what a secret value is stored and looked up as.
func digest(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}
