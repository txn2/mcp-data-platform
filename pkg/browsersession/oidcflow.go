package browsersession

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// DefaultPortalPath is the default redirect path for the portal UI.
const DefaultPortalPath = "/portal/"

// OIDC/PKCE constants.
const (
	randomStringBytes   = 32 // size for random state/verifier strings
	jwtPartCount        = 3  // JWTs have exactly 3 dot-separated parts
	stateCookieName     = "mcp_auth_state"
	stateCookieMaxAge   = 300 // 5 minutes
	codeChallengeS256   = "S256"
	oidcDiscoverySuffix = "/.well-known/openid-configuration"
	logKeyError         = "error"
	logKeyState         = "state"
	maxResponseBytes    = 1 << 20 // 1 MB limit for OIDC HTTP responses

	// OAuth/OIDC HTTP query/form parameter names.
	paramCode     = "code"
	paramClientID = "client_id"
	paramPrompt   = "prompt"
	promptChoose  = "select_account"
)

// FlowConfig configures the OIDC authorization code flow.
type FlowConfig struct {
	// Issuer is the OIDC provider's issuer URL.
	Issuer string

	// ClientID is the OIDC client identifier.
	ClientID string

	// ClientSecret is the OIDC client secret for confidential clients.
	ClientSecret string // #nosec G117 -- OIDC client secret from admin config

	// RedirectURI is the callback URL (e.g., "https://example.com/portal/auth/callback").
	RedirectURI string

	// Scopes to request (default: [openid, profile, email]).
	Scopes []string

	// RoleClaim is the JSON path to roles in the id_token claims.
	RoleClaim string

	// RolePrefix filters roles to those with this prefix.
	RolePrefix string

	// Cookie configures the session cookie.
	Cookie CookieConfig

	// PostLoginRedirect is where to redirect after successful login (default: DefaultPortalPath).
	PostLoginRedirect string

	// PostLogoutRedirect is the absolute URL sent as post_logout_redirect_uri
	// to the OIDC provider. Must be an absolute URL (Keycloak rejects relative paths).
	// Falls back to PostLoginRedirect if empty.
	PostLogoutRedirect string

	// HTTPClient is used for OIDC discovery and token exchange. Nil builds
	// one on the platform's outbound chain with a timeout (#1895).
	HTTPClient *http.Client

	// OnLogin, if set, is called after a successful login with the person's
	// email, name, subject and roles derived from the id_token. It records
	// browser-session (portal/admin SPA) users in the known-users directory
	// (#614), and the subject and roles with them, since a credential issued
	// against a person's account authenticates as that subject and carries
	// those roles (#1759). Somebody who only ever signs in here is as much a
	// person as somebody who presents a token, so this path records the same
	// pair the token path does. emailVerified is the identity provider's
	// email_verified, nil when it sends none. It must be non-blocking and
	// best-effort — login must never depend on it.
	OnLogin func(email, firstName, lastName, subject string, roles []string, emailVerified *bool)
}

// oidcEndpoints holds discovered OIDC provider endpoints.
type oidcEndpoints struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
}

// Flow implements the OIDC authorization code flow with PKCE.
type Flow struct {
	cfg       FlowConfig
	endpoints oidcEndpoints
	// clientOnce builds the chain client the first time httpClient is
	// read with none configured.
	clientOnce sync.Once
	// signedIn are the hooks AfterSignIn added, run after OnLogin.
	signedInMu sync.RWMutex
	signedIn   []func(ctx context.Context, email string)
	// failed answers a sign-in that could not begin (OnFailure).
	failed func(w http.ResponseWriter, r *http.Request, message string, err error)
}

// OnFailure sets how a sign-in that could not begin is answered, in place of
// the message as text. It is set before the flow serves.
func (f *Flow) OnFailure(answer func(w http.ResponseWriter, r *http.Request, message string, err error)) {
	f.failed = answer
}

func (f *Flow) fail(w http.ResponseWriter, r *http.Request, message string, err error) {
	if f.failed != nil {
		f.failed(w, r, message, err)
		return
	}
	http.Error(w, message, http.StatusInternalServerError)
}

// AfterSignIn adds a hook run after every completed identity-provider sign-in
// with the person's address, beside FlowConfig.OnLogin, for a feature
// assembled after the flow: closing the external account a person had before
// they were added to the identity provider (#2092). Like OnLogin it is best
// effort, and the sign-in does not depend on it.
func (f *Flow) AfterSignIn(fn func(ctx context.Context, email string)) {
	f.signedInMu.Lock()
	defer f.signedInMu.Unlock()
	f.signedIn = append(f.signedIn, fn)
}

// NewFlow creates a new OIDC flow by performing provider discovery.
func NewFlow(ctx context.Context, cfg FlowConfig) (*Flow, error) {
	if cfg.Issuer == "" {
		return nil, errors.New("issuer is required")
	}
	if cfg.ClientID == "" {
		return nil, errors.New("client_id is required")
	}
	if cfg.RedirectURI == "" {
		return nil, errors.New("redirect_uri is required")
	}
	if len(cfg.Cookie.Key) < minKeyLength {
		return nil, fmt.Errorf("cookie signing key must be at least %d bytes", minKeyLength)
	}

	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid", "profile", claimEmail}
	}
	if cfg.PostLoginRedirect == "" {
		cfg.PostLoginRedirect = DefaultPortalPath
	}
	if cfg.PostLogoutRedirect == "" {
		cfg.PostLogoutRedirect = cfg.PostLoginRedirect
	}

	f := &Flow{cfg: cfg}

	endpoints, err := f.discover(ctx)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	f.endpoints = endpoints

	return f, nil
}

// LoginHandler initiates the OIDC authorization code flow.
// It generates state + PKCE verifier, stores them in a temporary cookie,
// and redirects the user to the OIDC provider's authorization endpoint.
//
// An optional `return_to` query parameter is captured into the state
// cookie and used as the post-login redirect on callback. This lets the
// admin SPA send a 401-recovery flow back to the page the operator was
// on (e.g., a connection settings page where they clicked Connect)
// rather than dropping them at the portal root. The value must be a
// site-relative path; anything else is silently dropped so an attacker
// can't dangle an open redirect off the login endpoint.
//
// prompt=select_account asks the provider to offer a choice of accounts, for
// somebody who wants to go on as someone else (#3535).
func (f *Flow) LoginHandler(w http.ResponseWriter, r *http.Request) {
	state, err := randomString()
	if err != nil {
		f.fail(w, r, "failed to generate state", err)
		return
	}

	verifier, err := randomString()
	if err != nil {
		f.fail(w, r, "failed to generate PKCE verifier", err)
		return
	}

	// Store state + verifier in encrypted cookie
	stateData := url.Values{
		logKeyState: {state},
		"verifier":  {verifier},
	}
	if returnTo := sanitizeReturnTo(r.URL.Query().Get("return_to")); returnTo != "" {
		stateData.Set("return_to", returnTo)
	}
	stateToken, err := signStateData(stateData.Encode(), &f.cfg.Cookie)
	if err != nil {
		f.fail(w, r, "failed to create state cookie", err)
		return
	}

	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is cfg-driven (defaults true, opt-out for local dev without TLS)
		Name:     stateCookieName,
		Value:    stateToken,
		Path:     "/portal/auth/",
		MaxAge:   stateCookieMaxAge,
		HttpOnly: true,
		Secure:   f.cfg.Cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})

	// Build authorization URL
	challenge := pkceChallenge(verifier)
	params := url.Values{
		"response_type":         {paramCode},
		paramClientID:           {f.cfg.ClientID},
		"redirect_uri":          {f.cfg.RedirectURI},
		"scope":                 {strings.Join(f.cfg.Scopes, " ")},
		logKeyState:             {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {codeChallengeS256},
	}
	if r.URL.Query().Get(paramPrompt) == promptChoose {
		params.Set(paramPrompt, promptChoose)
		// A provider that offers no choice asks for the sign-in again instead.
		params.Set("max_age", "0")
	}

	authURL := f.endpoints.AuthorizationEndpoint + "?" + params.Encode()
	http.Redirect(w, r, authURL, http.StatusFound)
}

// CallbackHandler processes the OIDC provider's callback after authentication.
// It validates the state, exchanges the authorization code for tokens,
// creates a session cookie, and redirects to the portal.
func (f *Flow) CallbackHandler(w http.ResponseWriter, r *http.Request) {
	// Check for errors from the OIDC provider
	if errParam := r.URL.Query().Get(logKeyError); errParam != "" {
		desc := r.URL.Query().Get("error_description")
		safeErr := logsan.SanitizeForLog(errParam)
		safeDesc := logsan.SanitizeForLog(desc)
		slog.Warn("OIDC callback error", // #nosec G706 -- values are sanitized above
			logKeyError, safeErr,
			"description", safeDesc)
		signInRefused(r.Context(), opsobs.AuthReasonInvalidClaims)
		f.redirectWithError(w, r, "access_denied")
		return
	}

	code := r.URL.Query().Get(paramCode)
	state := r.URL.Query().Get(logKeyState)
	if code == "" || state == "" {
		signInRefused(r.Context(), opsobs.AuthReasonMalformed)
		f.redirectWithError(w, r, "invalid_request")
		return
	}

	// Validate state and extract PKCE verifier + return_to.
	verifier, returnTo, err := f.validateCallbackState(r, state)
	if err != nil {
		signInRefused(r.Context(), opsobs.AuthReasonMalformed)
		f.redirectWithError(w, r, "invalid_state")
		return
	}

	// Clear state cookie
	f.clearStateCookie(w)

	// Exchange code for tokens, parse identity, create session.
	if reason, err := f.completeLogin(r.Context(), w, code, verifier); err != nil {
		signInRefused(r.Context(), reason)
		f.redirectWithError(w, r, "auth_failed")
		return
	}
	opsobs.Metrics().RecordAuthAttempt(r.Context(), opsobs.AuthMethodBrowser,
		opsobs.AuthResultSuccess, opsobs.AuthReasonNone)

	// dest is either the trusted config value or returnTo, which was
	// passed through sanitizeReturnTo at both write (login) and read
	// (validateCallbackState) — any value with a scheme, host, or
	// scheme-relative prefix has already been dropped, so dest is
	// guaranteed to be a site-relative path on this origin.
	dest := f.cfg.PostLoginRedirect
	if returnTo != "" {
		dest = returnTo
	}
	// #nosec G710 -- dest is sanitizeReturnTo-validated to a site-relative path
	// (scheme, host, and scheme-relative prefixes are dropped at write and read).
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
	http.Redirect(w, r, dest, http.StatusFound)
}

// redirectWithError redirects the user to the portal with an error query parameter
// so the SPA can display a friendly error message.
func (f *Flow) redirectWithError(w http.ResponseWriter, r *http.Request, errCode string) {
	dest := f.cfg.PostLoginRedirect + "?error=" + url.QueryEscape(errCode)
	http.Redirect(w, r, dest, http.StatusFound)
}

// validateCallbackState verifies the state cookie matches the callback state
// parameter and returns the PKCE code verifier and the (already-sanitized)
// return_to path that was captured at login. return_to is empty when the
// login request didn't carry one or it failed validation at that time.
func (f *Flow) validateCallbackState(r *http.Request, state string) (verifier, returnTo string, err error) {
	stateCookie, err := r.Cookie(stateCookieName)
	if err != nil {
		return "", "", errors.New("missing state cookie")
	}

	stateData, err := verifyStateData(stateCookie.Value, f.cfg.Cookie.Key)
	if err != nil {
		return "", "", errors.New("invalid state cookie")
	}

	parsed, err := url.ParseQuery(stateData)
	if err != nil || parsed.Get(logKeyState) != state {
		return "", "", errors.New("state mismatch")
	}

	// Re-sanitize on read: signed cookies prove integrity but the
	// sanitizer is the security boundary, so running it on both ends
	// guarantees an upgrade that tightens validation can't be bypassed
	// by a state cookie that was minted before the upgrade.
	return parsed.Get("verifier"), sanitizeReturnTo(parsed.Get("return_to")), nil
}

// sanitizeReturnTo accepts a candidate post-login redirect path and
// returns it only when it's a site-relative, single-slash path. Anything
// else — absolute URLs, scheme-relative URLs (`//evil.com/...`),
// backslash variants, or non-path inputs — is dropped. The portal
// itself only ever needs to land back on a path on its own origin, so
// rejecting everything else closes the open-redirect class entirely.
func sanitizeReturnTo(s string) string {
	if s == "" {
		return ""
	}
	// Reject scheme-relative URLs (`//host`, `/\host`) which most
	// browsers resolve against the current origin's scheme. Anchor on
	// a single `/` first, then explicitly reject the second character
	// being `/` or `\`.
	if !strings.HasPrefix(s, "/") {
		return ""
	}
	if len(s) > 1 && (s[1] == '/' || s[1] == '\\') {
		return ""
	}
	// Parse to guarantee no host/scheme survived (a URL like
	// `/foo` parses with empty Host/Scheme; anything else is suspect).
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if u.Scheme != "" || u.Host != "" {
		return ""
	}
	return s
}

// clearStateCookie removes the temporary OIDC state cookie.
func (f *Flow) clearStateCookie(w http.ResponseWriter) {
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is cfg-driven (defaults true, opt-out for local dev without TLS)
		Name:     stateCookieName,
		Value:    "",
		Path:     "/portal/auth/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   f.cfg.Cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// completeLogin exchanges the authorization code for tokens, parses the
// id_token, and sets the session cookie. It writes HTTP errors directly
// on failure and returns a non-nil error to signal the caller to stop, with
// the auth_attempts_total reason class the failure is counted under.
func (f *Flow) completeLogin(ctx context.Context, w http.ResponseWriter, code, verifier string) (string, error) {
	tokenResp, err := f.exchangeCode(ctx, code, verifier)
	if err != nil {
		slog.Error("OIDC token exchange failed", logKeyError, err)
		return exchangeFailureReason(err), err
	}

	claims, err := f.parseIDToken(tokenResp.IDToken)
	if err != nil {
		slog.Error("failed to parse id_token", logKeyError, err)
		return opsobs.AuthReasonMalformed, err
	}

	// Store raw id_token for logout id_token_hint.
	claims.IDToken = tokenResp.IDToken

	sessionToken, err := SignSession(*claims, &f.cfg.Cookie)
	if err != nil {
		slog.Error("failed to create session", logKeyError, err)
		return opsobs.AuthReasonMalformed, err
	}

	SetCookie(w, &f.cfg.Cookie, sessionToken)

	// Record the person in the known-users directory (#614). This is the only
	// hook that sees browser-session (portal/admin SPA) logins, since those
	// authenticate via the cookie on later requests and never pass through the
	// token authenticator. Best-effort: the observer is non-blocking and must
	// not affect login.
	if f.cfg.OnLogin != nil {
		f.cfg.OnLogin(claims.Email, claims.FirstName, claims.LastName, claims.UserID, claims.Roles,
			claims.EmailVerified)
	}
	f.signedInMu.RLock()
	hooks := slices.Clone(f.signedIn)
	f.signedInMu.RUnlock()
	for _, fn := range hooks {
		fn(ctx, claims.Email)
	}
	return opsobs.AuthReasonNone, nil
}

// signInRefused counts one browser sign-in that did not complete (#1898).
func signInRefused(ctx context.Context, reason string) {
	opsobs.Metrics().RecordAuthAttempt(ctx, opsobs.AuthMethodBrowser, opsobs.AuthResultFailure, reason)
}

// LogoutHandler clears the session cookie and redirects to the OIDC end_session endpoint.
func (f *Flow) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	// Extract id_token_hint from session cookie before clearing it.
	var idTokenHint string
	if claims, _ := ParseFromRequest(r, &f.cfg.Cookie); claims != nil {
		idTokenHint = claims.IDToken
	}

	ClearCookie(w, &f.cfg.Cookie)

	if f.endpoints.EndSessionEndpoint != "" {
		// Build the post-logout redirect dynamically from the request so a
		// session that started on a non-default origin (e.g., Vite dev server
		// on :5173, an alternate ingress host) returns the operator to that same
		// origin. Safe here because the OIDC provider validates
		// post_logout_redirect_uri against the client's registered
		// post.logout.redirect.uris before honoring it.
		postLogout := requestPostLogoutRedirect(r, f.cfg.PostLogoutRedirect)
		params := url.Values{
			paramClientID:              {f.cfg.ClientID},
			"post_logout_redirect_uri": {postLogout},
		}
		if idTokenHint != "" {
			params.Set("id_token_hint", idTokenHint)
		}
		http.Redirect(w, r, f.endpoints.EndSessionEndpoint+"?"+params.Encode(), http.StatusFound)
		return
	}

	// No end_session endpoint: return to the trusted configured post-logout URL.
	// We deliberately do NOT use the request-derived origin here, because nothing
	// downstream validates an attacker-supplied X-Forwarded-Host, which would make
	// this an open redirect (G710).
	http.Redirect(w, r, f.cfg.PostLogoutRedirect, http.StatusFound)
}

// requestPostLogoutRedirect derives the absolute post-logout redirect
// URL from the incoming request's scheme + host, falling back to the
// statically configured value when headers are absent. Honors
// X-Forwarded-Proto / X-Forwarded-Host so reverse-proxied deployments
// (Vite dev server, ingress controllers) point operators back at the
// host their browser is actually using — not the host the Go server
// sees on its loopback bind.
func requestPostLogoutRedirect(r *http.Request, fallback string) string {
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	if host == "" {
		return fallback
	}
	scheme := r.Header.Get("X-Forwarded-Proto")
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + host + DefaultPortalPath
}

// tokenResponse holds the token endpoint response.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`  // #nosec G117 -- token from OIDC provider
	IDToken      string `json:"id_token"`      // OIDC standard field name
	TokenType    string `json:"token_type"`    // OIDC standard field name
	ExpiresIn    int    `json:"expires_in"`    // OIDC standard field name
	RefreshToken string `json:"refresh_token"` // #nosec G117 -- token from OIDC provider
}

// exchangeCode exchanges an authorization code for tokens.
// tokenEndpointError is the token endpoint answering the code exchange with a
// status other than 200.
type tokenEndpointError struct{ status int }

func (e *tokenEndpointError) Error() string {
	return fmt.Sprintf("token endpoint returned %d", e.status)
}

// exchangeFailureReason is the auth_attempts_total reason a failed code
// exchange is counted under: a 4xx is the provider refusing the code
// (code_rejected), anything else -- a 5xx, no answer, an unreadable one -- is
// the provider being unavailable.
func exchangeFailureReason(err error) string {
	var te *tokenEndpointError
	if errors.As(err, &te) && te.status >= http.StatusBadRequest && te.status < http.StatusInternalServerError {
		return opsobs.AuthReasonCodeRejected
	}
	return opsobs.AuthReasonIDPUnavailable
}

func (f *Flow) exchangeCode(ctx context.Context, code, verifier string) (*tokenResponse, error) {
	data := url.Values{
		"grant_type":    {"authorization_code"},
		paramCode:       {code},
		"redirect_uri":  {f.cfg.RedirectURI},
		paramClientID:   {f.cfg.ClientID},
		"code_verifier": {verifier},
	}

	if f.cfg.ClientSecret != "" {
		data.Set("client_secret", f.cfg.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoints.TokenEndpoint,
		strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("creating token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := f.httpClient()
	resp, err := client.Do(req) // #nosec G107 G704 -- URL from admin-controlled OIDC issuer config
	if err != nil {
		return nil, fmt.Errorf("token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, &tokenEndpointError{status: resp.StatusCode}
	}

	var tokenResp tokenResponse
	limited := io.LimitReader(resp.Body, maxResponseBytes)
	if err := json.NewDecoder(limited).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("parsing token response: %w", err)
	}

	if tokenResp.IDToken == "" {
		return nil, errors.New("no id_token in response")
	}

	return &tokenResp, nil
}

// parseIDToken extracts and validates session claims from the id_token JWT.
// NOTE: We trust the id_token because it came directly from the token endpoint
// over TLS (server-side confidential client flow). Signature verification is
// not needed for this use case per OpenID Connect Core §3.1.3.7.
// However, iss, aud, and exp claims are still validated per the spec.
func (f *Flow) parseIDToken(idToken string) (*SessionClaims, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != jwtPartCount {
		return nil, errors.New("invalid JWT format")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decoding payload: %w", err)
	}

	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("parsing claims: %w", err)
	}

	// Validate issuer (OIDC Core §3.1.3.7 #2).
	if err := f.validateIssuer(claims); err != nil {
		return nil, err
	}

	// Validate audience (OIDC Core §3.1.3.7 #3).
	if err := f.validateAudience(claims); err != nil {
		return nil, err
	}

	// Validate expiration (OIDC Core §3.1.3.7 #9).
	if err := validateExpiration(claims); err != nil {
		return nil, err
	}

	sub, _ := claims[claimSub].(string)
	if sub == "" {
		return nil, errors.New("missing sub claim in id_token")
	}

	email, _ := claims[claimEmail].(string)

	roles := f.extractRoles(claims)

	first, last := extractName(claims)

	return &SessionClaims{
		UserID:    sub,
		Email:     email,
		Roles:     roles,
		FirstName: first,
		LastName:  last,

		EmailVerified: emailVerified(claims),
	}, nil
}

// emailVerified reads the email_verified claim, which some providers send as a
// string; nil when there is none.
func emailVerified(claims map[string]any) *bool {
	switch v := claims[ClaimEmailVerified].(type) {
	case bool:
		return &v
	case string:
		b := strings.EqualFold(v, "true")
		return &b
	}
	return nil
}

// extractName pulls a first and last name from id_token claims, delegating to
// the shared pkg/user derivation so the browser-session login path and the
// token auth path agree on how a name is split.
func extractName(claims map[string]any) (first, last string) {
	return user.NameFromClaims(claims, "")
}

// validateIssuer checks that the id_token iss claim matches the configured issuer.
func (f *Flow) validateIssuer(claims map[string]any) error {
	iss, _ := claims["iss"].(string)
	if iss == "" {
		return errors.New("missing iss claim in id_token")
	}
	if iss != f.cfg.Issuer {
		return fmt.Errorf("id_token issuer %q does not match configured issuer %q", iss, f.cfg.Issuer)
	}
	return nil
}

// validateAudience checks that the id_token aud claim contains the configured client_id.
// Per OIDC Core, aud can be a string or an array of strings.
func (f *Flow) validateAudience(claims map[string]any) error {
	switch aud := claims["aud"].(type) {
	case string:
		if aud != f.cfg.ClientID {
			return fmt.Errorf("id_token audience %q does not match client_id %q", aud, f.cfg.ClientID)
		}
	case []any:
		found := false
		for _, a := range aud {
			if s, ok := a.(string); ok && s == f.cfg.ClientID {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("id_token audience does not contain client_id %q", f.cfg.ClientID)
		}
	default:
		return errors.New("missing or invalid aud claim in id_token")
	}
	return nil
}

// validateExpiration checks that the id_token has not expired.
func validateExpiration(claims map[string]any) error {
	exp, ok := claims[claimExp].(float64)
	if !ok {
		return errors.New("missing exp claim in id_token")
	}
	if time.Now().Unix() > int64(exp) {
		return errors.New("id_token has expired")
	}
	return nil
}

// extractRoles extracts roles from claims using the configured claim path and prefix.
func (f *Flow) extractRoles(claims map[string]any) []string {
	if f.cfg.RoleClaim == "" {
		return nil
	}

	// Walk the claim path (e.g., "realm_access.roles")
	parts := strings.Split(f.cfg.RoleClaim, ".")
	var current any = claims
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = m[part]
	}

	rawRoles, ok := current.([]any)
	if !ok {
		return nil
	}

	var roles []string
	for _, r := range rawRoles {
		s, ok := r.(string)
		if !ok {
			continue
		}
		if f.cfg.RolePrefix == "" {
			roles = append(roles, s)
			continue
		}
		// Filter to roles with the prefix but keep the full role name.
		// This matches the MCP auth path (pkg/auth/claims.go filterByPrefix)
		// so that persona role matching works consistently across both
		// browser sessions and MCP OAuth/OIDC flows.
		if strings.HasPrefix(s, f.cfg.RolePrefix) {
			roles = append(roles, s)
		}
	}

	return roles
}

// discover fetches the OIDC discovery document.
func (f *Flow) discover(ctx context.Context) (oidcEndpoints, error) {
	discoveryURL := strings.TrimSuffix(f.cfg.Issuer, "/") + oidcDiscoverySuffix

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, http.NoBody)
	if err != nil {
		return oidcEndpoints{}, fmt.Errorf("creating discovery request: %w", err)
	}

	client := f.httpClient()
	resp, err := client.Do(req) // #nosec G107 G704 -- URL from admin-controlled OIDC issuer config
	if err != nil {
		return oidcEndpoints{}, fmt.Errorf("fetching discovery: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return oidcEndpoints{}, fmt.Errorf("discovery returned %d", resp.StatusCode)
	}

	var ep oidcEndpoints
	limited := io.LimitReader(resp.Body, maxResponseBytes)
	if err := json.NewDecoder(limited).Decode(&ep); err != nil {
		return oidcEndpoints{}, fmt.Errorf("parsing discovery: %w", err)
	}

	if ep.AuthorizationEndpoint == "" || ep.TokenEndpoint == "" {
		return oidcEndpoints{}, errors.New("discovery missing required endpoints")
	}

	return ep, nil
}

// httpClient returns the flow's HTTP client, built on the outbound chain
// when the config named none: discovery and the code exchange carry the
// platform's User-Agent and a span, and a hung identity provider cannot
// hold a request past oidcHTTPTimeout.
func (f *Flow) httpClient() *http.Client {
	f.clientOnce.Do(func() {
		if f.cfg.HTTPClient == nil {
			f.cfg.HTTPClient = outbound.NewClient(outbound.Options{Kind: outbound.KindOIDC, Timeout: oidcHTTPTimeout, Redirects: outbound.CredentialSameOrigin})
		}
	})
	return f.cfg.HTTPClient
}

// oidcHTTPTimeout bounds one request to the identity provider.
const oidcHTTPTimeout = 30 * time.Second

// --- State cookie helpers ---

// signStateData creates a short-lived signed JWT containing the state data.
func signStateData(data string, cfg *CookieConfig) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"data":   data,
		claimExp: now.Add(time.Duration(stateCookieMaxAge) * time.Second).Unix(),
		"iat":    now.Unix(),
	})

	signed, err := token.SignedString(cfg.Key)
	if err != nil {
		return "", fmt.Errorf("signing state data: %w", err)
	}
	return signed, nil
}

// verifyStateData validates the signed state JWT and returns the data payload.
func verifyStateData(tokenString string, key []byte) (string, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return key, nil
	})
	if err != nil {
		return "", fmt.Errorf("parsing state token: %w", err)
	}

	mc, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", errors.New("unexpected claims type")
	}

	data, ok := mc["data"].(string)
	if !ok {
		return "", errors.New("missing data claim")
	}

	return data, nil
}

// --- PKCE helpers ---

// pkceChallenge computes the S256 code challenge from a verifier.
func pkceChallenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// randomString generates a URL-safe random string.
func randomString() (string, error) {
	b := make([]byte, randomStringBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("reading random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
