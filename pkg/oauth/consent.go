package oauth

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/oauthconsent"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// A client that registered itself through /oauth/register is not one an
// operator vouched for: the person signing in is asked, on a page the
// platform serves, whether that client may act as them, before a code is sent
// to its redirect URI (the MCP authorization spec's consent requirement for a
// proxy that brokers a third-party identity provider). A client configured
// under oauth.clients is not asked.
const (
	// ConsentPath is where the consent page posts its answer.
	ConsentPath = "/oauth/consent"

	// consentMaxAge is how long a consent page can be answered.
	consentMaxAge = oauthconsent.Answerable

	// consentKeyPrefix keeps a pending consent apart from the IdP states
	// sharing the state store.
	consentKeyPrefix = "consent:"

	// consentCookie binds a consent page to the browser it was served to;
	// the secure name carries the __Host- prefix (no Domain, Path /, Secure).
	consentCookie       = "mcp_oauth_consent"
	consentCookieSecure = "__Host-mcp_oauth_consent"

	// maxConsentFormBytes bounds the consent form, which carries two fields.
	maxConsentFormBytes = 4096

	consentAllow = "allow"
	consentDeny  = "deny"
	// consentID is the form's and the address's name for the question, and
	// otherAccount the address's word for signing in with another account.
	consentID    = "consent_id"
	otherAccount = "account"
)

// ConsentBranding names the deployment on the consent page: the portal's
// title and logos, so the page reads as the deployment's own.
type ConsentBranding struct {
	// Title is the deployment's name; empty is "MCP Data Platform".
	Title string
	// LogoLight and LogoDark are logo URLs for each theme; either may be
	// empty, in which case the other (or the built-in mark) is shown.
	LogoLight string
	LogoDark  string
}

// needsConsent reports whether a code for this client waits on the person's
// answer: a dynamically registered client's does. A client the store cannot
// read is asked about too, so a failed read never skips the page; askConsent
// then refuses it.
func (s *Server) needsConsent(ctx context.Context, clientID string) bool {
	client, err := s.storage.GetClient(ctx, clientID)
	return err != nil || client.DynamicallyRegistered
}

// askConsent holds the signed-in request under a fresh key and serves the
// consent page. The pending state carries who signed in and what the client
// asked for, never an upstream token; it is answered once, by the browser that
// holds the cookie set here, within consentMaxAge.
func (s *Server) askConsent(w http.ResponseWriter, r *http.Request, authState *AuthorizationState, userID string, claims map[string]any) {
	client, err := s.storage.GetClient(r.Context(), authState.ClientID)
	if err != nil {
		s.refuseClient(w, r, authState.ClientID, errUnknownClient)
		return
	}
	id, err := generateSecureToken(tokenByteLength)
	if err != nil {
		s.fail(w, r, err, "failed to generate consent request")
		return
	}
	binding, err := generateSecureToken(tokenByteLength)
	if err != nil {
		s.fail(w, r, err, "failed to generate consent request")
		return
	}
	pending := *authState
	pending.UserID, pending.UserClaims = userID, claims
	pending.ConsentBinding = bindingDigest(binding)
	pending.CreatedAt = time.Now()
	if err := s.stateStore.SaveState(r.Context(), consentKeyPrefix+id, &pending); err != nil {
		s.fail(w, r, err, "failed to save state")
		return
	}
	secure := s.secureCookies(r)
	// HttpOnly and SameSite=Strict always; Secure whenever the issuer is
	// https or the request came over TLS, which an http issuer (a loopback
	// development server) cannot have.
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the issuer's scheme (see above)
		Name: consentCookieName(secure), Value: binding, Path: "/",
		MaxAge: int(consentMaxAge / time.Second), HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
	})
	s.showQuestion(w, r, client, id, &pending)
}

// showQuestion writes the consent page for a pending request.
func (s *Server) showQuestion(w http.ResponseWriter, r *http.Request, client *Client, id string, pending *AuthorizationState) {
	var reach oauthconsent.Reach
	if s.reach != nil {
		reach = s.reach(r.Context(), pending.UserClaims)
	}
	address := ConsentPath + "?" + consentID + "=" + url.QueryEscape(id)
	s.pages().Ask(w, oauthconsent.Question{
		Person: signedInAs(pending.UserID, pending.UserClaims), Client: client.Name, RedirectURI: pending.RedirectURI,
		ID: id, Post: ConsentPath, Other: address + "&" + otherAccount + "=other",
		Asked: pending.CreatedAt, Reach: reach, Lasts: s.config.RefreshTokenTTL,
	})
}

// SetConsentPages gives the pages the deployment they are from, and what
// tells a person what an application could do as them: reach reads the claims
// they signed in with.
func (s *Server) SetConsentPages(of pageframe.Deployment, reach func(ctx context.Context, claims map[string]any) oauthconsent.Reach) {
	s.deployment, s.reach = &of, reach
}

// pages draws in the deployment's frame, or with the configured branding
// alone.
func (s *Server) pages() oauthconsent.Pages {
	if s.deployment != nil {
		return oauthconsent.Pages{Of: *s.deployment}
	}
	b := s.config.Branding
	light, dark := cmp.Or(b.LogoLight, b.LogoDark), cmp.Or(b.LogoDark, b.LogoLight)
	images := []string{"'self'"}
	for _, logo := range []string{light, dark} {
		if o := redirectOrigin(logo); o != "" && !slices.Contains(images, o) {
			images = append(images, o)
		}
	}
	return oauthconsent.Pages{Of: pageframe.Deployment{Brand: pageframe.Brand{Name: strings.TrimSpace(b.Title), LogoLight: light, LogoDark: dark}, Images: images}}
}

// handleConsentEndpoint is the consent page's address: the page loads itself
// again here before its question ends, signs in with another account, and
// posts its answer.
func (s *Server) handleConsentEndpoint(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.answerConsent(w, r)
	case http.MethodGet:
		s.askAgain(w, r)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed, "POST required")
	}
}

// askAgain shows a question that is still open, in the browser it was asked
// in, or gives it up for a sign-in with another account.
func (s *Server) askAgain(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(consentID)
	if r.URL.Query().Has(otherAccount) {
		pending, ok := s.takeConsent(r, id)
		if !ok {
			s.pages().Over(w)
			return
		}
		s.useOtherAccount(w, r, pending)
		return
	}
	pending, ok := s.openConsent(r, id)
	if !ok {
		s.pages().Over(w)
		return
	}
	client, err := s.storage.GetClient(r.Context(), pending.ClientID)
	if err != nil {
		s.refuseClient(w, r, pending.ClientID, errUnknownClient)
		return
	}
	s.showQuestion(w, r, client, id, pending)
}

// useOtherAccount starts the same request again at the identity provider,
// which is told to ask who is there. A provider that knows no choice of
// accounts asks for the sign-in again, because none is recent enough for it.
func (s *Server) useOtherAccount(w http.ResponseWriter, r *http.Request, pending *AuthorizationState) {
	state, err := generateSecureToken(stateByteLength)
	if err != nil {
		s.fail(w, r, err, "failed to generate state")
		return
	}
	again := &AuthorizationState{
		ClientID: pending.ClientID, RedirectURI: pending.RedirectURI, State: pending.State,
		CodeChallenge: pending.CodeChallenge, CodeChallengeMethod: pending.CodeChallengeMethod, Scope: pending.Scope,
		UpstreamState: state, PromptNoneAttempted: true, CreatedAt: time.Now(),
	}
	if err := s.stateStore.SaveState(r.Context(), state, again); err != nil {
		s.fail(w, r, err, "failed to save state")
		return
	}
	upstream, err := s.buildUpstreamAuthURLWithPrompt(r.Context(), state, false)
	if err != nil {
		s.writeUpstreamError(w, r, errServerError, err)
		return
	}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect -- URL built from server OIDC config, not user input
	http.Redirect(w, r, upstream+"&prompt=select_account&max_age=0", http.StatusFound)
}

// answerConsent takes the person's answer. The pending request is deleted before
// anything else, so each page is answered at most once, and it is honored only
// from the browser it was served to and only within consentMaxAge. Allow sends
// the code to the redirect URI; deny sends error=access_denied there (RFC 6749
// section 4.1.2.1). A browser is shown the answer on the way (#3532); a
// program that posts it is redirected.
func (s *Server) answerConsent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxConsentFormBytes)
	if err := r.ParseForm(); err != nil {
		s.pages().Over(w)
		return
	}
	secure := s.secureCookies(r)
	// Clears the binding cookie, with the attributes it was set with (see
	// askConsent).
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows the issuer's scheme (see askConsent)
		Name: consentCookieName(secure), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
	})
	pending, ok := s.takeConsent(r, r.PostFormValue(consentID))
	if !ok {
		s.pages().Over(w)
		return
	}
	switch r.PostFormValue("decision") {
	case consentAllow:
		s.issueCode(w, r, pending, pending.UserID, pending.UserClaims)
	case consentDeny:
		s.redirectDenied(w, r, pending)
	default:
		s.pages().Over(w)
	}
}

// takeConsent removes and returns the pending request id names, when the
// browser holds its binding and it is still answerable.
func (s *Server) takeConsent(r *http.Request, id string) (*AuthorizationState, bool) {
	if id == "" {
		return nil, false
	}
	key := consentKeyPrefix + id
	pending, err := s.stateStore.GetState(r.Context(), key)
	if err != nil {
		return nil, false
	}
	if err := s.stateStore.DeleteState(r.Context(), key); err != nil {
		// Not answering a request that might be answered again.
		slog.Warn("oauth: consent request delete failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil, false
	}
	return pending, s.holds(r, pending)
}

// openConsent reads the pending request id names and leaves it to be answered.
func (s *Server) openConsent(r *http.Request, id string) (*AuthorizationState, bool) {
	if id == "" {
		return nil, false
	}
	pending, err := s.stateStore.GetState(r.Context(), consentKeyPrefix+id)
	if err != nil {
		return nil, false
	}
	return pending, s.holds(r, pending)
}

// holds reports whether the browser holds the request's binding and the
// request is still answerable.
func (s *Server) holds(r *http.Request, pending *AuthorizationState) bool {
	cookie, err := r.Cookie(consentCookieName(s.secureCookies(r)))
	return err == nil && pending.ConsentBinding != "" &&
		subtle.ConstantTimeCompare([]byte(bindingDigest(cookie.Value)), []byte(pending.ConsentBinding)) == 1 &&
		!consentExpired(pending.CreatedAt, time.Now())
}

// consentExpired reports whether a request created at created is past
// consentMaxAge at now; one exactly consentMaxAge old is still answerable.
func consentExpired(created, now time.Time) bool {
	return now.Sub(created) > consentMaxAge
}

// redirectDenied sends the client its access_denied answer.
func (s *Server) redirectDenied(w http.ResponseWriter, r *http.Request, pending *AuthorizationState) {
	u, err := url.Parse(pending.RedirectURI)
	if err != nil {
		s.refuse(w, r, errInvalidRequest, errRedirectURI)
		return
	}
	q := u.Query()
	q.Set("error", "access_denied")
	q.Set("error_description", "the user denied the request")
	if pending.State != "" {
		q.Set(paramState, pending.State)
	}
	u.RawQuery = q.Encode()
	s.goBack(w, r, u.String(), false)
}

// goBack sends the browser to the client's redirect URI with the answer in
// it. A person who answered the consent page reads first what their answer
// did.
func (s *Server) goBack(w http.ResponseWriter, r *http.Request, to string, allowed bool) {
	if r.URL.Path == ConsentPath && pageframe.WantsPage(r) {
		s.pages().Answered(w, allowed, to)
		return
	}
	// #nosec G710 -- the redirect URI was validated against the client's
	// registered redirect URIs and the DCR policy at /authorize.
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect -- redirect URI validated at /authorize
	http.Redirect(w, r, to, http.StatusFound)
}

// secureCookies reports whether the consent cookie is sent over TLS only: when
// the issuer is https or the request arrived over TLS.
func (s *Server) secureCookies(r *http.Request) bool {
	return strings.HasPrefix(s.config.Issuer, "https://") || r.TLS != nil
}

// consentCookieName is the binding cookie's name for the transport.
func consentCookieName(secure bool) string {
	if secure {
		return consentCookieSecure
	}
	return consentCookie
}

// bindingDigest is what the state store keeps of a browser binding: its
// SHA-256, so a reader of the store cannot answer a consent page.
func bindingDigest(binding string) string {
	sum := sha256.Sum256([]byte(binding))
	return hex.EncodeToString(sum[:])
}

// signedInAs is how the page names the person: their email, else their name,
// else their subject.
func signedInAs(userID string, claims map[string]any) string {
	for _, key := range []string{"email", "preferred_username", "name"} {
		if v, ok := claims[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return userID
}

// redirectOrigin is the CSP source for a URI's origin ("https://host:port"),
// or its scheme ("com.example.app:") when it has no host, or empty when it
// cannot be read or is relative.
func redirectOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || strings.ContainsAny(raw, " ;,'\"") {
		return ""
	}
	if u.Host == "" {
		return u.Scheme + ":"
	}
	return u.Scheme + "://" + u.Host
}
