package connoauthapi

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
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/secretref"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/mcpregister"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// oauthErrorPage is what a browser tab left behind by a failed sign-in shows.
// It is drawn with html/template, which escapes the text an upstream sent.
var oauthErrorPage = pageframe.New(`<h1>OAuth flow failed</h1>
<p>{{.Msg}}</p>
<div class="actions"><a class="btn" href="/portal/admin/connections">Return to admin</a></div>
`)

// oauthErrorPolicy lets the page draw itself and nothing else: its message
// can hold text an upstream, or a link someone else made, put in the address.
const oauthErrorPolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"

// schemeHTTP is the URL scheme used when the request is not TLS-terminated
// and no X-Forwarded-Proto header is present.
const schemeHTTP = "http"

// pkceStoreFor returns the handler's injected PKCE store. The store is
// required: oauth-start fails 503 with "OAuth not available" when nil
// (e.g. when a Handler is built without wiring a store). main.go and
// the test helpers always inject one — this guard catches misuse.
func (h *handler) pkceStoreFor() pkcestore.Store {
	return h.cfg.PKCEStore
}

// registerGatewayOAuthRoutes adds the OAuth-flow endpoints. The callback
// is registered on the public mux so the OAuth provider's redirect can
// hit it without an admin auth header — the state token + PKCE verifier
// authenticate the callback instead.
func (h *handler) registerGatewayOAuthRoutes(mux, publicMux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/gateway/connections/{name}/oauth-start", h.startGatewayOAuth)
	publicMux.HandleFunc("GET /api/v1/admin/oauth/callback", h.gatewayOAuthCallback)
}

// startGatewayOAuthRequest is the optional body for the start endpoint.
type startGatewayOAuthRequest struct {
	ReturnURL string `json:"return_url,omitempty"`
}

// startGatewayOAuthResponse hands the admin UI the URL it should open in
// a new browser tab to begin the upstream's OAuth dance.
type startGatewayOAuthResponse struct {
	AuthorizationURL string `json:"authorization_url"`
	State            string `json:"state"`
	RedirectURI      string `json:"redirect_uri"`
	ExpiresAt        string `json:"expires_at"`
}

// startGatewayOAuth handles POST .../oauth-start.
//
// @Summary      Begin OAuth authorization-code flow for a gateway connection
// @Description  Generates a PKCE verifier, derives the SHA256 challenge, registers a state token, and returns the authorization URL the operator should open in their browser. The platform expects the upstream to redirect to /api/v1/admin/oauth/callback after the user authenticates.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string                       true  "Gateway connection name"
// @Param        body  body  startGatewayOAuthRequest     false  "Optional return URL"
// @Success      200   {object}  startGatewayOAuthResponse
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/oauth-start [post]
func (h *handler) startGatewayOAuth(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	cfg, ok := h.loadAuthCodeOAuthConfig(w, r, name)
	if !ok {
		return
	}

	var body startGatewayOAuthRequest
	if err := h.cfg.DecodeOptional(w, r, &body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	verifier, state, ok := generatePKCEPair(w)
	if !ok {
		return
	}
	redirectURI := h.callbackURL(r, oauthCallbackPath)
	authURL := buildAuthorizationURL(cfg.OAuth, state, verifier, redirectURI)

	store := h.pkceStoreFor()
	if store == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "OAuth not available: PKCE store not configured")
		return
	}
	startedBy := h.cfg.Author(r.Context())
	if err := store.Put(r.Context(), state, &pkcestore.State{
		Connection:   name,
		CodeVerifier: verifier,
		StartedBy:    startedBy,
		CreatedAt:    time.Now(),
		ReturnURL:    body.ReturnURL,
		RedirectURI:  redirectURI,
	}); err != nil {
		slog.Error("oauth-start: failed to persist pkce state",
			logKeyName, logsan.SanitizeForLog(name),
			logKeyStartedBy, logsan.SanitizeForLog(startedBy),
			logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to record OAuth state")
		return
	}

	// Log every oauth-start with enough context to correlate against
	// the matching callback without leaking secrets. The state token
	// is truncated (first 8 chars) — full state is what authenticates
	// the callback, so it must not appear in logs.
	slog.Info("oauth-start: PKCE state issued",
		logKeyName, logsan.SanitizeForLog(name),
		logKeyStartedBy, logsan.SanitizeForLog(startedBy),
		logKeyStatePrefix, truncateForLog(state),
		logKeyRedirectURI, logsan.SanitizeForLog(redirectURI),
		"authorization_url_host", logsan.SanitizeForLog(gatewaykit.URLHost(cfg.OAuth.AuthorizationURL)),
		"return_url", logsan.SanitizeForLog(body.ReturnURL),
		"ttl", pkcestore.TTL)

	httpjson.WriteJSON(w, http.StatusOK, startGatewayOAuthResponse{
		AuthorizationURL: authURL,
		State:            state,
		RedirectURI:      redirectURI,
		ExpiresAt:        time.Now().Add(pkcestore.TTL).UTC().Format(time.RFC3339),
	})
}

// Structured-log field names used across oauth-start / oauth-callback /
// oauth-exchange so revive's add-constant rule is satisfied AND log
// fields stay consistent for grep / dashboard alignment.
//
// `LogKeyTokenURLHost` is intentionally re-exported from the gateway
// package so admin and gateway packages emit the SAME field name on
// IdP host logs — one operator dashboard query covers the full
// oauth-start → exchange → refresh lifecycle.
const (
	logKeyStatePrefix = "state_prefix"
	logKeyStartedBy   = "started_by"
	logKeyDuration    = "duration"
	logKeyRedirectURI = "redirect_uri"
)

// truncateForLog returns the first 8 chars of s with "…" suffix when
// truncated. Used so the platform can log a state-token prefix for
// correlation across oauth-start / oauth-callback without exposing
// the full secret in log files.
func truncateForLog(s string) string {
	const truncateLen = 8
	// Strip control characters before truncating so a forged state value
	// cannot inject log lines through the correlation prefix.
	s = logsan.SanitizeForLog(s)
	if len(s) <= truncateLen {
		return s
	}
	return s[:truncateLen] + "…"
}

// loadAuthCodeOAuthConfig looks up the named connection, parses its
// config, and verifies it's configured for authorization_code OAuth.
// Writes the appropriate HTTP error and returns ok=false on any
// failure path.
func (h *handler) loadAuthCodeOAuthConfig(w http.ResponseWriter, r *http.Request, name string) (gatewaykit.Config, bool) {
	inst, err := h.cfg.Connections.Get(r.Context(), gatewaykit.Kind, name)
	if err != nil {
		if errors.Is(err, platform.ErrConnectionNotFound) {
			httpjson.WriteError(w, http.StatusNotFound, "gateway connection not found")
		} else {
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to load connection")
		}
		return gatewaykit.Config{}, false
	}
	cfg, err := gatewaykit.ParseConfig(inst.Config)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return gatewaykit.Config{}, false
	}
	if cfg.AuthMode != gatewaykit.AuthModeOAuth ||
		cfg.OAuth.Grant != gatewaykit.OAuthGrantAuthorizationCode {
		httpjson.WriteError(w, http.StatusConflict, "connection is not configured for authorization_code OAuth")
		return gatewaykit.Config{}, false
	}
	if cfg.OAuth.Registration != nil {
		httpjson.WriteError(w, http.StatusConflict, "a connection that registers itself is signed in to only on a deployment with a connection token store")
		return gatewaykit.Config{}, false
	}
	if !legacyClientFillable(w, cfg.OAuth.ClientID, cfg.OAuth.ClientSecret) {
		return gatewaykit.Config{}, false
	}
	return cfg, true
}

// legacyClientFillable refuses a sign-in through a per-kind route when the
// OAuth client id or secret names a stored secret (#3016). Those routes
// serve only a deployment with no connection token store, where an
// authorization_code token cannot be kept, and they do not fill a stored
// secret, so the placeholder would be sent as written; the unified route
// fills it.
func legacyClientFillable(w http.ResponseWriter, id, secret string) bool {
	if !secretref.HasPlaceholder(id) && !secretref.HasPlaceholder(secret) {
		return true
	}
	httpjson.WriteError(w, http.StatusConflict, "the OAuth client names a stored secret, which sign-in fills only on a deployment with a connection token store")
	return false
}

// signInSecrets returns the state a sign-in is tied to and, unless PKCE is off
// for the connection, its verifier. With PKCE off no verifier exists to store
// or send.
func signInSecrets(w http.ResponseWriter, pkceOff bool) (verifier, state string, ok bool) {
	if !pkceOff {
		return generatePKCEPair(w)
	}
	state, err := generatePKCEState()
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to generate state")
		return "", "", false
	}
	return "", state, true
}

// generatePKCEPair returns (verifier, state) or writes a 500 and
// returns ok=false on entropy-source failure.
func generatePKCEPair(w http.ResponseWriter) (verifier, state string, ok bool) {
	verifier, err := generatePKCEVerifier()
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to generate PKCE verifier")
		return "", "", false
	}
	state, err = generatePKCEState()
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to generate state")
		return "", "", false
	}
	return verifier, state, true
}

// gatewayOAuthCallback handles GET /api/v1/admin/oauth/callback.
//
// The OAuth provider redirects the operator's browser here with `code`
// and `state` query parameters. We look up the PKCE state, exchange the
// code for tokens at the upstream's token endpoint, and persist the
// tokens via the gateway toolkit. On success the user is redirected to
// the original return URL (or /portal/admin/connections by default) so
// the admin UI can immediately reflect the connected status.
//
// @Summary      OAuth authorization-code callback
// @Description  Public endpoint hit by the upstream OAuth provider after the operator authenticates. Exchanges the code for tokens and stores them. Renders an HTML page on error so a stranded browser tab still gives a useful message.
// @Tags         Connections
// @Produce      html
// @Param        code   query  string  false  "OAuth authorization code"
// @Param        state  query  string  true   "PKCE state token from oauth-start"
// @Param        error  query  string  false  "OAuth error code from upstream"
// @Param        error_description  query  string  false  "Human-readable error from upstream"
// @Success      302
// @Failure      400  {object}  httpjson.ProblemDetail
// @Router       /admin/oauth/callback [get]
func (h *handler) gatewayOAuthCallback(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	state := q.Get("state")
	statePrefix := truncateForLog(state)
	// Defer the state-prefix log until we've actually retrieved a
	// pending PKCE state — drive-by callback probes (bots, scanners,
	// state-fixation attempts) shouldn't pollute INFO with their
	// chosen state values. The receipt itself logs at DEBUG instead.
	slog.Debug("oauth-callback: received",
		logKeyStatePrefix, statePrefix,
		"has_code", q.Get("code") != "",
		"has_error", q.Get("error") != "",
		"client_ip", logsan.SanitizeForLog(h.cfg.ClientIPs.ClientIP(r)))
	if state == "" {
		slog.Warn("oauth-callback: missing state parameter")
		writeOAuthError(w, "missing state parameter")
		return
	}
	store := h.pkceStoreFor()
	if store == nil {
		slog.Error("oauth-callback: PKCE store not configured")
		writeOAuthError(w, "OAuth not available: PKCE store not configured")
		return
	}
	pending, err := store.Take(r.Context(), state)
	if err != nil {
		if errors.Is(err, pkcestore.ErrStateNotFound) {
			slog.Warn("oauth-callback: PKCE state not found (expired or unknown)",
				logKeyStatePrefix, statePrefix)
			writeOAuthError(w, "OAuth state expired or unknown — please retry from the admin UI")
			return
		}
		slog.Error("oauth-callback: pkce store lookup failed",
			logKeyStatePrefix, statePrefix, logKeyError, logsan.SanitizeForLog(err.Error()))
		writeOAuthError(w, "OAuth state lookup failed")
		return
	}
	slog.Info("oauth-callback: PKCE state retrieved",
		logKeyName, logsan.SanitizeForLog(pending.Connection),
		logKeyStartedBy, logsan.SanitizeForLog(pending.StartedBy),
		logKeyStatePrefix, statePrefix,
		"age", time.Since(pending.CreatedAt))

	if errCode := q.Get("error"); errCode != "" {
		errDesc := q.Get("error_description")
		slog.Warn("oauth-callback: IdP returned error",
			logKeyName, logsan.SanitizeForLog(pending.Connection),
			"idp_error", logsan.SanitizeForLog(errCode),
			"idp_error_description", logsan.SanitizeForLog(errDesc))
		writeOAuthError(w, fmt.Sprintf("upstream returned %s: %s", errCode, errDesc))
		return
	}
	code := q.Get("code")
	if code == "" {
		slog.Warn("oauth-callback: missing code parameter",
			logKeyName, logsan.SanitizeForLog(pending.Connection))
		writeOAuthError(w, "missing code parameter")
		return
	}

	if err := h.completeOAuthExchange(r.Context(), pending, code); err != nil {
		slog.Error("oauth-callback: token exchange failed",
			logKeyName, logsan.SanitizeForLog(pending.Connection),
			logKeyStartedBy, logsan.SanitizeForLog(pending.StartedBy),
			logKeyDuration, time.Since(start),
			logKeyError, logsan.SanitizeForLog(err.Error()))
		writeOAuthError(w, "token exchange failed: "+err.Error())
		return
	}

	// safeReturnURL only ever returns either the constant fallback
	// "/portal/admin/connections" or a same-origin relative path that
	// begins with "/" and contains no ":" or backslash-protocol-relative
	// form (covered by TestSafeReturnURL). http.Redirect is fine here
	// because the destination cannot reach an external host; we use it
	// for the small "<a href>Found</a>" body it writes, which gives
	// non-browser HTTP clients (curl, scripts) a useful response body.
	dest := safeReturnURL(pending.ReturnURL)
	if pending.ReturnURL != "" && dest != pending.ReturnURL {
		// Log the rewrite explicitly so security forensics can spot
		// open-redirect probes that came in via the OAuth flow. Without
		// this, the rewrite is invisible — operators can't tell whether
		// the user provided a strange returnURL or whether the platform
		// reset it for safety.
		slog.Warn("oauth-callback: returnURL rewritten by safeReturnURL guard",
			logKeyName, logsan.SanitizeForLog(pending.Connection),
			logKeyStartedBy, logsan.SanitizeForLog(pending.StartedBy),
			"requested_return_url", logsan.SanitizeForLog(pending.ReturnURL),
			"rewritten_to", dest)
	}
	slog.Info("oauth-callback: success — tokens persisted, redirecting",
		logKeyName, logsan.SanitizeForLog(pending.Connection),
		logKeyStartedBy, logsan.SanitizeForLog(pending.StartedBy),
		logKeyDuration, time.Since(start),
		"dest", dest)
	// #nosec G710 -- safeReturnURL has already constrained dest to a
	// same-origin relative path or the constant fallback; see contract
	// above and TestSafeReturnURL.
	http.Redirect(w, r, dest, http.StatusFound) // nosemgrep: go.lang.security.injection.open-redirect.open-redirect
}

// safeReturnURL constrains post-OAuth redirects to same-origin relative
// paths so a tampered or maliciously authored returnURL cannot bounce
// the browser to an attacker-controlled host.
//
// Must reject:
//   - Absolute URLs ("https://evil.example.com/x")
//   - Protocol-relative URLs ("//evil.example.com/x")
//   - Backslash-protocol-relative URLs ("/\evil.example.com/x") — some
//     browsers normalise the backslash to a forward slash before
//     parsing, turning the path into a host
//   - Anything that doesn't start with "/"
//   - Anything holding a control character
//   - Anything containing ":" (URL scheme indicator like
//     "javascript:alert(1)") even after the leading slash
func safeReturnURL(raw string) string {
	const fallback = "/portal/admin/connections"
	if raw == "" || !strings.HasPrefix(raw, "/") {
		return fallback
	}
	// Second character must not be "/" or "\\" — those forms can be
	// interpreted by browsers as protocol-relative URLs.
	if len(raw) > 1 && (raw[1] == '/' || raw[1] == '\\') {
		return fallback
	}
	// Block any URL-scheme-like content (covers "javascript:" and
	// stray colons in the redirect target). Same-origin relative
	// paths reach the admin shell without needing a colon.
	if strings.Contains(raw, ":") {
		return fallback
	}
	if _, err := url.Parse(raw); err != nil {
		return fallback
	}
	return raw
}

// completeOAuthExchange swaps the authorization code for tokens and
// hands them to the gateway toolkit. The toolkit re-adds the connection
// so the previously "needs reauth" entry becomes live with its
// discovered tools registered on the MCP server.
func (h *handler) completeOAuthExchange(ctx context.Context, pending *pkcestore.State, code string) error {
	inst, err := h.cfg.Connections.Get(ctx, gatewaykit.Kind, pending.Connection)
	if err != nil {
		return fmt.Errorf("load connection: %w", err)
	}
	cfg, err := gatewaykit.ParseConfig(inst.Config)
	if err != nil {
		return fmt.Errorf("parse connection: %w", err)
	}
	tr, err := exchangeAuthorizationCode(ctx, cfg.OAuth, pending, code)
	if err != nil {
		return err
	}
	return h.persistOAuthTokens(ctx, pending, inst.Config, tr)
}

// authCodeTokenResponse is the parsed token-endpoint response.
//
// RefreshExpiresIn is the Keycloak-style hint for the refresh token's
// own lifetime (seconds). Optional in the OAuth 2.1 spec — zero means
// the IdP did not disclose it; do NOT default to a non-zero value.
type authCodeTokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token,omitempty"`
	ExpiresIn        int    `json:"expires_in,omitempty"`
	RefreshExpiresIn int    `json:"refresh_expires_in,omitempty"`
	Scope            string `json:"scope,omitempty"`
	Error            string `json:"error,omitempty"`
	ErrorDesc        string `json:"error_description,omitempty"`
}

// codeExchangeTimeout bounds the admin's authorization_code POST to the
// upstream's token endpoint. Without this, http.DefaultClient (Timeout: 0)
// plus an IdP that accepts the connection then hangs would keep the
// OAuth callback handler open until the platform's outer HTTP server
// timeout — minutes at worst — making the Connect button spin
// indefinitely. 30s is generous for any healthy IdP.
const codeExchangeTimeout = 30 * time.Second

// maxCodeExchangeBodyBytes caps the response read from the token
// endpoint to prevent a misbehaving IdP from OOMing the platform
// with an unbounded stream. OAuth token responses are KB at most;
// 1 MiB is a generous ceiling.
const maxCodeExchangeBodyBytes = 1 << 20

// codeExchangeClient is the HTTP client used for admin-side
// authorization_code exchanges. Distinct from http.DefaultClient so
// any package-level mutation of DefaultClient cannot affect token
// exchanges, and CheckRedirect refuses to follow 3xx so a
// misconfigured or compromised IdP cannot redirect the
// credential-bearing POST (client_secret, authorization_code,
// code_verifier) to an attacker URL.
//
// One client for the package's exchanges, built on the outbound chain (#1895).
var codeExchangeClient = outbound.NewClient(outbound.Options{Kind: outbound.KindOAuth, Timeout: codeExchangeTimeout})

// exchangeAuthorizationCode POSTs the code + PKCE verifier to the
// upstream's token endpoint and returns the parsed response.
func exchangeAuthorizationCode(ctx context.Context, oc gatewaykit.OAuthConfig,
	pending *pkcestore.State, code string,
) (*authCodeTokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", gatewaykit.OAuthGrantAuthorizationCode)
	form.Set("code", code)
	form.Set("client_id", oc.ClientID)
	form.Set("client_secret", oc.ClientSecret)
	form.Set("redirect_uri", pending.RedirectURI)
	form.Set("code_verifier", pending.CodeVerifier)

	// #nosec G107 G704 -- TokenURL is operator-authored connection config.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, oc.TokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	exchangeStart := time.Now()
	tokenHost := logsan.SanitizeForLog(gatewaykit.URLHost(oc.TokenURL))
	// Emit grant_type on every admin-side exchange log so operators can
	// grep one connection's full lifecycle (admin code-exchange +
	// gateway refresh) by `grant_type=*` regardless of which package
	// emitted the line.
	slog.DebugContext(ctx, "oauth-exchange: posting authorization_code grant",
		gatewaykit.LogKeyTokenURLHost, tokenHost,
		gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
		logKeyRedirectURI, pending.RedirectURI)
	resp, err := codeExchangeClient.Do(req)
	if err != nil {
		slog.ErrorContext(ctx, "oauth-exchange: token request transport error",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			logKeyDuration, time.Since(exchangeStart),
			logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil, fmt.Errorf("token request: %w", err)
	}
	// Drain remaining bytes before close so net/http can pool the
	// underlying TCP connection. With LimitReader capping the read,
	// any oversize body would otherwise leave bytes on the wire and
	// drop the connection — every refresh would then re-handshake.
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
	// Read up to maxCodeExchangeBodyBytes+1 so we can DETECT
	// truncation rather than silently parse a truncated JSON document
	// (which a malicious IdP could exploit to feed attacker-controlled
	// fields into the token row).
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxCodeExchangeBodyBytes+1))
	if readErr != nil {
		slog.ErrorContext(ctx, "oauth-exchange: read response body failed",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			logKeyError, logsan.SanitizeForLog(readErr.Error()))
		return nil, fmt.Errorf("read token response: %w", readErr)
	}
	if int64(len(bodyBytes)) > maxCodeExchangeBodyBytes {
		slog.WarnContext(ctx, "oauth-exchange: token response exceeds size cap",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			"limit_bytes", maxCodeExchangeBodyBytes)
		return nil, fmt.Errorf("token response exceeds %d-byte cap (likely misbehaving IdP)", maxCodeExchangeBodyBytes)
	}
	if resp.StatusCode != http.StatusOK {
		// The provider may echo what the request carried.
		sent := &secretref.Redactor{}
		sent.AddCredential("oauth_client_secret", oc.ClientSecret)
		sent.AddCredential("code", code)
		sent.AddCredential("code_verifier", pending.CodeVerifier)
		bodyBytes = sent.Bytes(bodyBytes)
		slog.WarnContext(ctx, "oauth-exchange: non-200 from token endpoint",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			"status", resp.StatusCode,
			logKeyDuration, time.Since(exchangeStart),
			"body_excerpt", trimOAuthBody(bodyBytes))
		return nil, fmt.Errorf("token endpoint returned %d: %s", resp.StatusCode, trimOAuthBody(bodyBytes))
	}
	var tr authCodeTokenResponse
	if jerr := json.Unmarshal(bodyBytes, &tr); jerr != nil {
		slog.ErrorContext(ctx, "oauth-exchange: decode response failed",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			logKeyError, logsan.SanitizeForLog(jerr.Error()))
		return nil, fmt.Errorf("decode token response: %w", jerr)
	}
	if tr.Error != "" {
		slog.WarnContext(ctx, "oauth-exchange: structured error in token response",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
			"idp_error", logsan.SanitizeForLog(tr.Error),
			"idp_error_description", logsan.SanitizeForLog(tr.ErrorDesc))
		return nil, fmt.Errorf("upstream %s: %s", tr.Error, tr.ErrorDesc)
	}
	if tr.AccessToken == "" {
		slog.WarnContext(ctx, "oauth-exchange: token response missing access_token",
			gatewaykit.LogKeyTokenURLHost, tokenHost,
			gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode)
		return nil, errors.New("token response missing access_token")
	}
	slog.InfoContext(ctx, "oauth-exchange: success",
		gatewaykit.LogKeyTokenURLHost, tokenHost,
		gatewaykit.LogKeyGrantType, gatewaykit.OAuthGrantAuthorizationCode,
		logKeyDuration, time.Since(exchangeStart),
		"access_token_len", len(tr.AccessToken),
		"refresh_token_present", tr.RefreshToken != "",
		"expires_in", tr.ExpiresIn,
		"refresh_expires_in", tr.RefreshExpiresIn,
		"scope", tr.Scope)
	return &tr, nil
}

// persistOAuthTokens hands the freshly-exchanged tokens to the live
// gateway toolkit. Re-creates the connection placeholder when missing
// (e.g. after a platform restart between oauth-start and callback).
func (h *handler) persistOAuthTokens(ctx context.Context, pending *pkcestore.State,
	connConfig map[string]any, tr *authCodeTokenResponse,
) error {
	tk := h.cfg.GatewayToolkit()
	if tk == nil {
		return errors.New("gateway toolkit is not registered")
	}
	if !tk.HasConnection(pending.Connection) {
		if addErr := tk.AddConnection(pending.Connection, connConfig); addErr != nil {
			return fmt.Errorf("seed connection placeholder: %w", addErr)
		}
	}
	if err := tk.IngestOAuthToken(ctx, gatewaykit.IngestOAuthTokenInput{
		Name:             pending.Connection,
		AccessToken:      tr.AccessToken,
		RefreshToken:     tr.RefreshToken,
		ExpiresIn:        tr.ExpiresIn,
		RefreshExpiresIn: tr.RefreshExpiresIn,
		Scope:            tr.Scope,
		AuthenticatedBy:  pending.StartedBy,
	}); err != nil {
		return fmt.Errorf("ingest oauth token: %w", err)
	}
	return nil
}

// generatePKCEVerifier creates a cryptographically random URL-safe
// string suitable as an RFC 7636 code_verifier (43-128 chars).
func generatePKCEVerifier() (string, error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("rand: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// generatePKCEState creates a random URL-safe state token.
func generatePKCEState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("rand: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// pkceChallenge derives the S256 challenge from a verifier per RFC 7636.
func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// buildAuthorizationURL composes the upstream's authorization URL with
// the PKCE challenge. The redirect_uri must exactly match what's
// registered with the OAuth provider (Salesforce External Client App,
// etc.).
//
// Emits the OIDC `prompt` parameter (§3.1.2.1) only when the operator
// configured one on the connection (`oauth_prompt` / `oauth.prompt`).
// Common values are documented on OAuthConfig.Prompt — operators of
// strict OIDC realms typically want "login" so each Reconnect click
// defeats stale-Keycloak-form bugs; operators of pure-OAuth providers
// that don't recognize `prompt` should leave it empty (default) so
// the IdP doesn't reject the request with invalid_request.
func buildAuthorizationURL(cfg gatewaykit.OAuthConfig, state, verifier, redirectURI string) string {
	q := url.Values{}
	// Required RFC 6749 §4.1.1 + RFC 7636 §4.3 parameters first.
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", pkceChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	// Optional parameters last, co-located so the conditional block
	// reads as one section rather than scattered throughout the URL.
	if cfg.Scope != "" {
		q.Set("scope", cfg.Scope)
	}
	if cfg.Prompt != "" {
		q.Set("prompt", cfg.Prompt)
	}

	sep := "?"
	if strings.Contains(cfg.AuthorizationURL, "?") {
		sep = "&"
	}
	return cfg.AuthorizationURL + sep + q.Encode()
}

// The paths an upstream redirects the operator's browser back to.
const (
	oauthCallbackPath           = mcpregister.CallbackPath
	apiGatewayOAuthCallbackPath = "/api/v1/admin/api-gateway/oauth/callback"
)

// callbackURL is the address an upstream redirects the operator's browser to
// after consent: the deployment's portal.public_base_url when it is set, else
// the request's scheme and host as a proxy forwarded them (#2466). A request
// that reached the admin API from inside the deployment (the platform-admin
// connection, a script, a sidecar) carries the listen address as its host,
// which a browser outside cannot reach, so the configured base URL is the
// answer whenever there is one.
func (h *handler) callbackURL(r *http.Request, path string) string {
	return publicURL(r, h.cfg.PublicBaseURL, path)
}

// CallbackURL is callbackURL for the unified callback: the redirect address a
// client is registered with (#3249).
func CallbackURL(r *http.Request, publicBaseURL string) string {
	return publicURL(r, publicBaseURL, oauthCallbackPath)
}

func publicURL(r *http.Request, publicBaseURL, path string) string {
	if base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"); base != "" {
		return base + path
	}
	return requestBaseURL(r) + path
}

// requestBaseURL is the scheme and host the request reached the platform at,
// as X-Forwarded-Proto and X-Forwarded-Host report them when a proxy set
// them.
func requestBaseURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "" {
		scheme = schemeHTTP
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = proto
	}
	host := r.Host
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		host = fwd
	}
	return scheme + "://" + host
}

// writeOAuthError renders a minimal HTML page for stranded browser tabs.
// Uses html/template auto-escaping so upstream-controlled strings
// (e.g. an OAuth provider's error_description) cannot inject markup.
func writeOAuthError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", oauthErrorPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusBadRequest)
	_ = oauthErrorPage.Execute(w, pageframe.Page{Title: "OAuth error", Body: struct{ Msg string }{Msg: msg}})
}

// trimOAuthBody bounds and sanitizes a token-endpoint response body
// before it reaches a log field and the error message that carries it
// upstack. A noisy upstream would otherwise fill an audit log, and one
// answering with CR/LF would forge records in it.
func trimOAuthBody(body []byte) string {
	const maxBytes = 256
	return logsan.Excerpt(string(body), maxBytes)
}
