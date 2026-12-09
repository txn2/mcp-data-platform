package oauth

import (
	"context"
	"crypto/rand"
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

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/oauth/signkey"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// Token and crypto size constants.
const (
	// maxTokenRequestBytes caps the token-endpoint request body to prevent memory exhaustion.
	maxTokenRequestBytes = 65536 // 64 KB

	// tokenByteLength is the byte length for secure tokens (auth codes, access tokens, refresh tokens).
	tokenByteLength = 32

	// stateByteLength is the byte length for upstream IdP state parameters.
	stateByteLength = 16

	// jwtPartCount is the expected number of parts in a JWT (header.payload.signature).
	jwtPartCount = 3

	// defaultRefreshTokenDays is the default refresh token lifetime in days.
	defaultRefreshTokenDays = 30

	// defaultRefreshTokenHours is the hours-per-day factor for computing refresh token TTL.
	defaultRefreshTokenHours = 24

	// defaultAuthCodeMinutes is the default authorization code lifetime in minutes.
	defaultAuthCodeMinutes = 10

	// defaultHTTPTimeoutSeconds is the default HTTP client timeout in seconds.
	defaultHTTPTimeoutSeconds = 30
)

// OAuth error code constants.
const (
	errInvalidRequest   = "invalid_request"
	errMethodNotAllowed = "method_not_allowed"
	errServerError      = "server_error"

	// errUpstreamUnavailable is the generic client-facing description returned
	// when upstream IdP endpoint discovery or token exchange fails. The specific
	// cause (internal issuer URL, network error) is logged server-side rather
	// than disclosed to the unauthenticated caller.
	errUpstreamUnavailable = "upstream identity provider unavailable"
)

// OAuth wire-protocol form-parameter names. Used both when reading
// inbound request fields (r.FormValue) and when building outbound
// requests to the upstream IdP (url.Values.Set).
const (
	paramCode         = "code"
	paramState        = "state"
	paramScope        = "scope"
	paramRedirectURI  = "redirect_uri"
	paramClientID     = "client_id"
	paramGrantType    = "grant_type"
	paramRefreshToken = "refresh_token"
)

// Structured log field keys used by the token endpoint. Kept distinct
// from wire-protocol parameter names (paramGrantType) so that a future
// rename of one cannot silently change the meaning of the other.
const (
	logKeyGrantType = "grant_type"
	logKeyError     = "error"
)

// OAuth grant types, token type, and well-known JWT claim names.
// Distinct from paramGrantType / paramRefreshToken (which name the form
// fields) — these are the *values* those fields carry on the wire.
const (
	grantTypeAuthCode     = "authorization_code"
	grantTypeRefreshToken = "refresh_token"
	// grantTypeUnsupported is the grant_type label every grant the server does
	// not implement is counted under.
	grantTypeUnsupported = "unsupported"

	tokenTypeBearer = "Bearer"

	jwtClaimSub         = "sub"
	jwtClaimRealmAccess = "realm_access"
)

// Errors returned by the OAuth server.
var (
	ErrStateNotFound = errors.New("authorization state not found")

	// ErrNotFound indicates a stored OAuth record (authorization code,
	// refresh token) does not exist. Storage implementations return it
	// from Consume* so the grant handlers can distinguish a genuinely
	// invalid/replayed credential from a storage outage.
	ErrNotFound = errors.New("record not found")

	// ErrStorageFailure indicates the backing store failed while
	// processing a grant. The token endpoint maps it to a 500
	// server_error response so clients retry with the same credentials
	// instead of treating the failure as a terminal invalid_grant and
	// discarding a still-valid refresh token.
	ErrStorageFailure = errors.New("temporary storage failure")

	// ErrTokenIssuance marks a grant the platform could not complete for a
	// reason of its own: signing the access token or drawing the refresh
	// token failed. Like ErrStorageFailure it is the platform's fault, not
	// the client's, so the token endpoint answers server_error and the
	// metric records server_err rather than client_err (#1892).
	ErrTokenIssuance = errors.New("token issuance failed")
)

// ServerConfig configures the OAuth server.
type ServerConfig struct {
	// Issuer is the OAuth issuer URL.
	Issuer string

	// AccessTokenTTL is the access token lifetime.
	AccessTokenTTL time.Duration

	// RefreshTokenTTL is the refresh token lifetime.
	RefreshTokenTTL time.Duration

	// AuthCodeTTL is the authorization code lifetime.
	AuthCodeTTL time.Duration

	// SigningKey is the HMAC key used to sign JWT access tokens.
	// If not provided, tokens will be opaque (not recommended for production).
	// Generate with: openssl rand -base64 32
	SigningKey []byte

	// DCR configures Dynamic Client Registration.
	DCR DCRConfig

	// Upstream configures the upstream identity provider (e.g., Keycloak).
	Upstream *UpstreamConfig

	// RateLimit configures rate limiting for the unauthenticated /token and
	// /register endpoints. Limiting is on by default (see RateLimitConfig).
	RateLimit RateLimitConfig

	// Branding names the deployment on the consent page a dynamically
	// registered client's sign-in shows.
	Branding ConsentBranding
}

// UpstreamConfig configures the upstream identity provider.
type UpstreamConfig struct {
	// Issuer is the upstream IdP issuer URL (e.g., Keycloak realm URL).
	Issuer string

	// ClientID is the MCP server's client ID in the upstream IdP.
	ClientID string

	// ClientSecret is the MCP server's client secret.
	ClientSecret string // #nosec G117 -- required for upstream IdP token exchange

	// RedirectURI is the callback URL for the upstream IdP.
	RedirectURI string

	// AuthorizationEndpoint, when set, is used verbatim as the upstream IdP's
	// authorization endpoint, bypassing OIDC discovery. Empty (default) means
	// discover it from the issuer's well-known configuration document. Provide it
	// only for IdPs whose discovery document is broken or unreachable.
	AuthorizationEndpoint string

	// TokenEndpoint, when set, is used verbatim as the upstream IdP's token
	// endpoint, bypassing OIDC discovery. Empty (default) means discover it.
	// Discovery is skipped entirely only when BOTH endpoints are set.
	TokenEndpoint string
}

// Server is an OAuth 2.1 authorization server.
type Server struct {
	config     ServerConfig
	storage    Storage
	dcr        *DCRService
	stateStore StateStore
	httpClient *http.Client
	metrics    *observability.Metrics

	// upstreamResolver resolves the upstream IdP's authorization and token
	// endpoints via OIDC discovery (or explicit config). Nil when no upstream
	// IdP is configured.
	upstreamResolver *upstreamEndpointResolver

	// signingKID is the kid header stamped on newly minted access tokens,
	// derived once from the signing key at construction. Empty when no signing
	// key is configured (opaque-token mode).
	signingKID string

	// Rate-limiting state for the unauthenticated /token and /register
	// endpoints. Nil / false when limiting is disabled (see
	// configureRateLimiting).
	rlEnabled  bool
	tokenRL    *ratelimit.HTTPLimiter
	registerRL *ratelimit.HTTPLimiter
}

// SetMetrics attaches the observability recorder so token issuance and refresh
// outcomes are recorded. Nil-safe: the Record* calls no-op when metrics are
// disabled, so the token path behaves identically either way.
func (s *Server) SetMetrics(m *observability.Metrics) { s.metrics = m }

// SetStateStore replaces the in-memory authorization state store. Call it
// during setup, before the server handles requests: in multi-replica
// deployments the upstream IdP callback can land on a different replica
// than the one that started the flow, so the state must live in a shared
// (database-backed) store.
func (s *Server) SetStateStore(store StateStore) {
	if store != nil {
		s.stateStore = store
	}
}

// NewServer creates a new OAuth server.
func NewServer(config ServerConfig, storage Storage) (*Server, error) {
	if config.AccessTokenTTL == 0 {
		config.AccessTokenTTL = 1 * time.Hour
	}
	if config.RefreshTokenTTL == 0 {
		config.RefreshTokenTTL = defaultRefreshTokenHours * time.Hour * defaultRefreshTokenDays
	}
	if config.AuthCodeTTL == 0 {
		config.AuthCodeTTL = defaultAuthCodeMinutes * time.Minute
	}

	var dcr *DCRService
	if config.DCR.Enabled {
		var err error
		dcr, err = NewDCRService(storage, config.DCR)
		if err != nil {
			return nil, fmt.Errorf("creating DCR service: %w", err)
		}
	}

	srv := &Server{
		config:     config,
		storage:    storage,
		dcr:        dcr,
		stateStore: NewMemoryStateStore(),
		httpClient: outbound.NewClient(outbound.Options{Kind: outbound.KindOAuth, Timeout: defaultHTTPTimeoutSeconds * time.Second, CheckRedirect: outbound.FollowRedirects}),
	}
	if len(config.SigningKey) > 0 {
		srv.signingKID = signkey.KeyID(config.SigningKey)
	}
	if config.Upstream != nil {
		srv.upstreamResolver = newUpstreamEndpointResolver(config.Upstream, srv.httpClient)
	}
	if err := srv.configureRateLimiting(config.RateLimit); err != nil {
		return nil, err
	}
	return srv, nil
}

// Close releases the server's background resources. It stops the rate-limiter
// cleanup goroutines; it is nil-safe and idempotent. Storage and
// authorization-state cleanup are owned by their respective callers.
func (s *Server) Close() error {
	if s.tokenRL != nil {
		s.tokenRL.Close()
	}
	if s.registerRL != nil {
		s.registerRL.Close()
	}
	return nil
}

// AuthorizationRequest represents an authorization request.
type AuthorizationRequest struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
}

// TokenRequest represents a token request.
type TokenRequest struct {
	GrantType    string
	Code         string
	RedirectURI  string
	ClientID     string
	ClientSecret string // #nosec G117 -- required by OAuth 2.1 token request (RFC 6749 §4.1.3)
	CodeVerifier string
	RefreshToken string // #nosec G117 -- required by OAuth 2.1 refresh grant (RFC 6749 §6)
	Scope        string
}

// TokenResponse represents a token response.
type TokenResponse struct {
	AccessToken  string `json:"access_token"` // #nosec G117 -- required by OAuth 2.1 token response (RFC 6749 §5.1)
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"` // #nosec G117 -- required by OAuth 2.1 token response (RFC 6749 §5.1)
	Scope        string `json:"scope,omitempty"`
}

// ErrorResponse represents an OAuth error response.
type ErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

// validateAuthorizationRequest validates the authorization request and returns the client.
func (s *Server) validateAuthorizationRequest(ctx context.Context, req AuthorizationRequest) (*Client, error) {
	client, err := s.storage.GetClient(ctx, req.ClientID)
	if err != nil {
		return nil, errors.New("invalid client_id")
	}
	if !client.Active {
		return nil, errors.New("client is not active")
	}
	if !client.ValidRedirectURI(req.RedirectURI) {
		return nil, errors.New("invalid redirect_uri")
	}
	// A client that registered itself is held to the redirect policy in force
	// now, not the one it registered under; with registration off, none is.
	if client.DynamicallyRegistered && !s.dcr.AllowsRedirectURI(req.RedirectURI) {
		return nil, errors.New("invalid redirect_uri")
	}
	if req.ResponseType != paramCode {
		return nil, errors.New("unsupported response_type")
	}
	return client, nil
}

// validatePKCE validates PKCE parameters if required.
func (*Server) validatePKCE(client *Client, req AuthorizationRequest) error {
	if client.RequirePKCE && req.CodeChallenge == "" {
		return errors.New("code_challenge required")
	}
	// Enforce S256 whenever a challenge is supplied, even for clients that do
	// not require PKCE. A code_challenge stored with a non-S256 method would
	// otherwise pass /authorize and fail closed only at token exchange, since
	// verifyCodeChallenge hard-codes S256 (#892). OAuth 2.1 permits S256 only.
	if req.CodeChallenge != "" && req.CodeChallengeMethod != string(PKCEMethodS256) {
		return fmt.Errorf("code_challenge_method %q is not supported; use S256", req.CodeChallengeMethod)
	}
	return nil
}

// Authorize handles the authorization endpoint.
func (s *Server) Authorize(ctx context.Context, req AuthorizationRequest, userID string, userClaims map[string]any) (string, error) {
	client, err := s.validateAuthorizationRequest(ctx, req)
	if err != nil {
		return "", err
	}

	if err := s.validatePKCE(client, req); err != nil {
		return "", err
	}

	codeValue, err := generateSecureToken(tokenByteLength)
	if err != nil {
		return "", fmt.Errorf("generating authorization code: %w", err)
	}

	code := &AuthorizationCode{
		ID:            generateID(),
		Code:          codeValue,
		ClientID:      req.ClientID,
		UserID:        userID,
		UserClaims:    userClaims,
		CodeChallenge: req.CodeChallenge,
		RedirectURI:   req.RedirectURI,
		Scope:         req.Scope,
		ExpiresAt:     time.Now().Add(s.config.AuthCodeTTL),
		Used:          false,
		CreatedAt:     time.Now(),
	}

	if err := s.storage.SaveAuthorizationCode(ctx, code); err != nil {
		return "", fmt.Errorf("saving authorization code: %w", err)
	}

	return codeValue, nil
}

// Token handles the token endpoint.
func (s *Server) Token(ctx context.Context, req TokenRequest) (*TokenResponse, error) {
	start := time.Now()
	switch req.GrantType {
	case grantTypeAuthCode:
		resp, err := s.handleAuthorizationCodeGrant(ctx, req)
		s.metrics.RecordOAuthIssuance(ctx, grantTypeAuthCode, grantStatus(err))
		return resp, err
	case grantTypeRefreshToken:
		resp, err := s.handleRefreshTokenGrant(ctx, req)
		s.metrics.RecordOAuthRefresh(ctx, grantStatus(err), time.Since(start))
		return resp, err
	default:
		// Counted under one value, never the grant_type a client sent: that
		// is the client's to choose (#1898).
		s.metrics.RecordOAuthIssuance(ctx, grantTypeUnsupported, observability.StatusClientErr)
		return nil, errors.New("unsupported grant_type")
	}
}

// isServerFault reports whether a grant failed for a reason of the platform's
// (its token store or signer) rather than the client's. The token endpoint
// answers these with server_error so the client retries with the same
// credentials; every other grant error is a client mistake answered with
// invalid_request.
func isServerFault(err error) bool {
	return errors.Is(err, ErrStorageFailure) || errors.Is(err, ErrTokenIssuance)
}

// grantStatus is the status label a grant outcome records: ok, server_err for
// a platform fault, client_err for a grant the client got wrong (an expired
// code, a mismatched client_id, a bad verifier). Both were one upstream_err
// value before #1892, which hid a broken token store behind the ordinary
// stream of expired codes.
func grantStatus(err error) string {
	switch {
	case err == nil:
		return observability.StatusOK
	case isServerFault(err):
		return observability.StatusServerErr
	default:
		return observability.StatusClientErr
	}
}

// validateAuthorizationCode validates the authorization code state.
func (*Server) validateAuthorizationCode(code *AuthorizationCode, req TokenRequest) error {
	if code.Used {
		return errors.New("authorization code already used")
	}
	if code.IsExpired() {
		return errors.New("authorization code expired")
	}
	if code.ClientID != req.ClientID {
		return errors.New("client_id mismatch")
	}
	if !matchesRedirectURI(code.RedirectURI, req.RedirectURI) {
		return errors.New("redirect_uri mismatch")
	}
	return nil
}

// validateClientCredentials validates client credentials.
func (s *Server) validateClientCredentials(ctx context.Context, req TokenRequest) (*Client, error) {
	client, err := s.storage.GetClient(ctx, req.ClientID)
	if err != nil {
		return nil, errors.New("invalid client_id")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecret), []byte(req.ClientSecret)); err != nil {
		return nil, errors.New("invalid client credentials")
	}
	return client, nil
}

// verifyCodeChallenge verifies PKCE code challenge if used.
func (*Server) verifyCodeChallenge(code *AuthorizationCode, req TokenRequest) error {
	if code.CodeChallenge == "" {
		return nil
	}
	if req.CodeVerifier == "" {
		return errors.New("code_verifier required")
	}
	valid, err := VerifyCodeChallenge(req.CodeVerifier, code.CodeChallenge, PKCEMethodS256)
	if err != nil || !valid {
		return errors.New("invalid code_verifier")
	}
	return nil
}

// handleAuthorizationCodeGrant handles the authorization code grant.
func (s *Server) handleAuthorizationCodeGrant(ctx context.Context, req TokenRequest) (*TokenResponse, error) {
	code, err := s.storage.GetAuthorizationCode(ctx, req.Code)
	if err != nil {
		return nil, errors.New("invalid authorization code")
	}

	if err := s.validateAuthorizationCode(code, req); err != nil {
		return nil, err
	}

	client, err := s.validateClientCredentials(ctx, req)
	if err != nil {
		return nil, err
	}

	if err := s.verifyCodeChallenge(code, req); err != nil {
		return nil, err
	}

	// Atomically consume the code so single-use holds even when storage
	// misbehaves or two exchanges race: whichever request loses the
	// consume fails the grant instead of replaying the code. A storage
	// outage surfaces as server_error (retryable) rather than
	// invalid_grant: the code is still stored and single-use still holds.
	// Consume takes the raw request value: the scanned code.Code holds
	// the at-rest digest, which storage would hash again on lookup.
	if _, err := s.storage.ConsumeAuthorizationCode(ctx, req.Code); err != nil {
		slog.WarnContext(ctx, "oauth: authorization code consume failed",
			paramClientID, logsan.SanitizeForLog(req.ClientID), logKeyError, logsan.SanitizeForLog(err.Error()))
		if errors.Is(err, ErrNotFound) {
			return nil, errors.New("invalid authorization code")
		}
		return nil, fmt.Errorf("consuming authorization code: %w", ErrStorageFailure)
	}

	return s.generateTokens(ctx, client, code.UserID, code.UserClaims, code.Scope)
}

// handleRefreshTokenGrant handles the refresh token grant.
func (s *Server) handleRefreshTokenGrant(ctx context.Context, req TokenRequest) (*TokenResponse, error) {
	// Retrieve refresh token
	token, err := s.storage.GetRefreshToken(ctx, req.RefreshToken)
	if err != nil {
		return nil, errors.New("invalid refresh token")
	}

	if token.IsExpired() {
		// Delete takes the raw request value: the scanned token.Token
		// holds the at-rest digest, which storage would hash again.
		if delErr := s.storage.DeleteRefreshToken(ctx, req.RefreshToken); delErr != nil {
			slog.WarnContext(ctx, "oauth: expired refresh token delete failed",
				paramClientID, token.ClientID, logKeyError, delErr.Error())
		}
		return nil, errors.New("refresh token expired")
	}

	if token.ClientID != req.ClientID {
		return nil, errors.New("client_id mismatch")
	}

	// Validate client credentials
	client, err := s.storage.GetClient(ctx, req.ClientID)
	if err != nil {
		return nil, errors.New("invalid client_id")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecret), []byte(req.ClientSecret)); err != nil {
		return nil, errors.New("invalid client credentials")
	}

	// Rotate: atomically consume the old refresh token, failing the grant
	// when it cannot be invalidated so rotation never silently degrades
	// into two live tokens. A storage outage surfaces as server_error
	// (retryable) so a spec-compliant client does not discard its
	// still-valid refresh token over a transient infrastructure blip.
	// Consume takes the raw request value: the scanned token.Token holds
	// the at-rest digest, which storage would hash again on lookup.
	if _, err := s.storage.ConsumeRefreshToken(ctx, req.RefreshToken); err != nil {
		slog.WarnContext(ctx, "oauth: refresh token rotation consume failed",
			paramClientID, logsan.SanitizeForLog(req.ClientID), logKeyError, logsan.SanitizeForLog(err.Error()))
		if errors.Is(err, ErrNotFound) {
			return nil, errors.New("invalid refresh token")
		}
		return nil, fmt.Errorf("rotating refresh token: %w", ErrStorageFailure)
	}

	scope, err := resolveRefreshScope(req.Scope, token.Scope)
	if err != nil {
		return nil, err
	}

	return s.generateTokens(ctx, client, token.UserID, token.UserClaims, scope)
}

// resolveRefreshScope determines the scope for a refreshed token. RFC 6749
// section 6: a refresh request may narrow the granted scope but never exceed it.
// An empty requested scope inherits the originally granted scope.
func resolveRefreshScope(requested, granted string) (string, error) {
	if requested == "" {
		return granted, nil
	}
	if !isScopeSubset(requested, granted) {
		return "", errors.New("invalid scope: exceeds originally granted scope")
	}
	return requested, nil
}

// isScopeSubset reports whether every space-delimited scope in requested is
// present in granted (RFC 6749 section 3.3 scope syntax).
func isScopeSubset(requested, granted string) bool {
	grantedSet := make(map[string]bool)
	for s := range strings.FieldsSeq(granted) {
		grantedSet[s] = true
	}
	for s := range strings.FieldsSeq(requested) {
		if !grantedSet[s] {
			return false
		}
	}
	return true
}

// generateTokens generates access and refresh tokens.
func (s *Server) generateTokens(ctx context.Context, client *Client, userID string, userClaims map[string]any, scope string) (*TokenResponse, error) {
	// Generate access token
	accessToken, err := s.generateAccessToken(client.ClientID, userID, userClaims, scope)
	if err != nil {
		return nil, fmt.Errorf("generating access token: %w: %w", ErrTokenIssuance, err)
	}

	// Generate refresh token
	refreshTokenValue, err := generateSecureToken(tokenByteLength)
	if err != nil {
		return nil, fmt.Errorf("generating refresh token: %w: %w", ErrTokenIssuance, err)
	}

	// Save refresh token
	refreshToken := &RefreshToken{
		ID:         generateID(),
		Token:      refreshTokenValue,
		ClientID:   client.ClientID,
		UserID:     userID,
		UserClaims: userClaims,
		Scope:      scope,
		ExpiresAt:  time.Now().Add(s.config.RefreshTokenTTL),
		CreatedAt:  time.Now(),
	}

	if err := s.storage.SaveRefreshToken(ctx, refreshToken); err != nil {
		// A storage outage, like the ones consuming a code or rotating a
		// refresh token meet: retryable, so it surfaces as server_error and
		// the client keeps its credentials.
		return nil, fmt.Errorf("saving refresh token: %w", ErrStorageFailure)
	}

	return &TokenResponse{
		AccessToken:  accessToken,
		TokenType:    tokenTypeBearer,
		ExpiresIn:    int(s.config.AccessTokenTTL.Seconds()),
		RefreshToken: refreshTokenValue,
		Scope:        scope,
	}, nil
}

// generateAccessToken creates a JWT access token with user claims.
// If no signing key is configured, falls back to an opaque token (not recommended).
func (s *Server) generateAccessToken(clientID, userID string, userClaims map[string]any, scope string) (string, error) {
	// If no signing key configured, fall back to opaque token
	if len(s.config.SigningKey) == 0 {
		return generateSecureToken(tokenByteLength)
	}

	now := time.Now()
	exp := now.Add(s.config.AccessTokenTTL)

	// Build JWT claims. aud identifies the resource server the token is
	// minted for (RFC 9068): this platform is both the authorization
	// server and the resource server, so the issuer URL is the audience.
	// The requesting client is carried in the client_id claim.
	claims := jwt.MapClaims{
		"iss":       s.config.Issuer,
		jwtClaimSub: userID,
		"aud":       s.config.Issuer,
		"client_id": clientID,
		"exp":       exp.Unix(),
		"iat":       now.Unix(),
		"nbf":       now.Unix(),
		"scope":     scope,
	}

	// Include upstream IdP claims (roles, email, etc.) under a nested key
	// to preserve the full user context for authorization
	if len(userClaims) > 0 {
		claims["claims"] = userClaims
	}

	// Sign the token. The kid header lets verifiers select the right key after
	// a rotation; tokens issued before this header existed verify via the
	// current-then-previous fallback path on the resource-server side.
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = s.signingKID
	signedToken, err := token.SignedString(s.config.SigningKey)
	if err != nil {
		return "", fmt.Errorf("signing token: %w", err)
	}

	return signedToken, nil
}

// SigningKey returns the OAuth server's signing key.
// This is needed by the OAuth JWT authenticator to validate tokens.
func (s *Server) SigningKey() []byte {
	return s.config.SigningKey
}

// Issuer returns the OAuth server's issuer URL.
func (s *Server) Issuer() string {
	return s.config.Issuer
}

// RegisterClient handles Dynamic Client Registration.
func (s *Server) RegisterClient(ctx context.Context, req DCRRequest) (*DCRResponse, error) {
	if s.dcr == nil {
		return nil, errors.New("dynamic client registration is disabled")
	}
	return s.dcr.Register(ctx, req)
}

// ServeHTTP implements http.Handler for the OAuth server.
// Handles both standard paths (with /oauth prefix) and Claude Desktop compatible paths (without prefix).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/oauth/authorize", "/authorize":
		s.handleAuthorizeEndpoint(w, r)
	case "/oauth/callback", "/callback":
		s.handleCallbackEndpoint(w, r)
	case "/oauth/token", "/token":
		s.handleTokenEndpoint(w, r)
	case "/oauth/register", "/register":
		s.handleRegisterEndpoint(w, r)
	case ConsentPath:
		s.handleConsentEndpoint(w, r)
	case "/.well-known/oauth-authorization-server":
		s.handleMetadata(w, r)
	default:
		http.NotFound(w, r)
	}
}

// handleTokenEndpoint handles POST /oauth/token.
//
// Emits structured logs at INFO (success) and WARN (failure) so operators
// can diagnose silent re-auth loops and refresh-grant rejections that
// otherwise leave no observable trace. Sensitive fields (secrets,
// tokens, code values) are NEVER logged — only grant_type, client_id,
// and the error reason. The presence/absence of the secret and refresh
// token are logged as booleans for diagnostics without leaking values.
func (s *Server) handleTokenEndpoint(w http.ResponseWriter, r *http.Request) {
	// Rate-limit before any work (including the bcrypt compare in the grant
	// path) so a flood is bounded regardless of method or payload validity.
	if !s.allowRequest(s.tokenRL, r) {
		s.writeRateLimited(w, r, s.tokenRL, httpobs.LimiterOAuthToken)
		return
	}

	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed, "POST required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxTokenRequestBytes)
	if err := r.ParseForm(); err != nil {
		slog.Warn("oauth: token endpoint parse form failed", logKeyError, err.Error())
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, "could not parse form")
		return
	}

	req := TokenRequest{
		GrantType:    r.FormValue("grant_type"),
		Code:         r.FormValue(paramCode),
		RedirectURI:  r.FormValue(paramRedirectURI),
		ClientID:     r.FormValue(paramClientID),
		ClientSecret: r.FormValue("client_secret"),
		CodeVerifier: r.FormValue("code_verifier"),
		RefreshToken: r.FormValue(paramRefreshToken),
		Scope:        r.FormValue(paramScope),
	}

	// Support Basic auth for client credentials
	credentialSource := "form"
	if req.ClientID == "" || req.ClientSecret == "" {
		if username, password, ok := r.BasicAuth(); ok {
			req.ClientID = username
			req.ClientSecret = password
			credentialSource = "basic"
		}
	}

	start := time.Now()
	resp, err := s.Token(r.Context(), req)
	if err != nil {
		// WARN level: every failure is operator-relevant. The error
		// message comes from the grant handler (e.g. "invalid refresh
		// token", "client_id mismatch", "invalid client credentials")
		// and is the SOLE place that distinguishes H1/H2/H3 in the
		// silent-re-auth-loop diagnosis path. Without this log,
		// rejected refresh tokens leave no trace and operators see
		// users repeatedly re-authenticating with no visible cause.
		slog.Warn("oauth: token grant rejected",
			logKeyGrantType, logsan.SanitizeForLog(req.GrantType),
			"client_id", logsan.SanitizeForLog(req.ClientID),
			"credential_source", credentialSource,
			"has_client_secret", req.ClientSecret != "",
			"has_refresh_token", req.RefreshToken != "",
			"has_code", req.Code != "",
			"has_code_verifier", req.CodeVerifier != "",
			"duration_ms", time.Since(start).Milliseconds(),
			logKeyError, err.Error())
		// Storage outages and the platform's own issuance failures are
		// retryable: surface them as 500 server_error so the client keeps
		// its credentials and retries, instead of treating the failure as
		// a terminal invalid grant.
		if isServerFault(err) {
			s.writeError(w, http.StatusInternalServerError, errServerError, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, err.Error())
		return
	}

	// INFO level: success path is logged once per token issuance so
	// operators can correlate Claude.ai client behavior (initial auth
	// vs. refresh) with platform observability. has_refresh_token on
	// the response confirms the platform IS issuing refresh tokens to
	// this client (rules out a hypothesis where refresh tokens are
	// silently filtered).
	slog.Info("oauth: token grant issued",
		logKeyGrantType, logsan.SanitizeForLog(req.GrantType),
		"client_id", logsan.SanitizeForLog(req.ClientID),
		"credential_source", credentialSource,
		"has_refresh_token", resp.RefreshToken != "",
		"expires_in", resp.ExpiresIn,
		"scope", logsan.SanitizeForLog(resp.Scope),
		"duration_ms", time.Since(start).Milliseconds())
	s.writeJSON(w, http.StatusOK, resp)
}

// handleRegisterEndpoint handles POST /oauth/register.
func (s *Server) handleRegisterEndpoint(w http.ResponseWriter, r *http.Request) {
	// Rate-limit before any work (bcrypt hash + DB insert on the success
	// path) so registration spam is bounded and unused-client growth is
	// throttled at the front door.
	if !s.allowRequest(s.registerRL, r) {
		s.writeRateLimited(w, r, s.registerRL, httpobs.LimiterOAuthRegister)
		return
	}

	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed, "POST required")
		return
	}

	var req DCRRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxTokenRequestBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, "could not parse JSON")
		return
	}

	resp, err := s.RegisterClient(r.Context(), req)
	s.metrics.RecordOAuthRegistration(r.Context(), err)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, err.Error())
		return
	}

	s.writeJSON(w, http.StatusCreated, resp)
}

// handleAuthorizeEndpoint handles GET /oauth/authorize.
// It validates the client request and redirects to the upstream IdP for authentication.
func (s *Server) handleAuthorizeEndpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed, "GET required")
		return
	}

	req := AuthorizationRequest{
		ResponseType:        r.URL.Query().Get("response_type"),
		ClientID:            r.URL.Query().Get(paramClientID),
		RedirectURI:         r.URL.Query().Get(paramRedirectURI),
		Scope:               r.URL.Query().Get(paramScope),
		State:               r.URL.Query().Get(paramState),
		CodeChallenge:       r.URL.Query().Get("code_challenge"),
		CodeChallengeMethod: r.URL.Query().Get("code_challenge_method"),
	}

	// Validate client request
	client, err := s.validateAuthorizationRequest(r.Context(), req)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, err.Error())
		return
	}

	// Validate PKCE if required
	if err := s.validatePKCE(client, req); err != nil {
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, err.Error())
		return
	}

	// Check if upstream IdP is configured
	if s.config.Upstream == nil {
		s.writeError(w, http.StatusInternalServerError, errServerError, "upstream IdP not configured")
		return
	}

	// Generate state for upstream IdP
	upstreamState, err := generateSecureToken(stateByteLength)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, errServerError, "failed to generate state")
		return
	}

	// Save authorization state to link callback to original request
	authState := &AuthorizationState{
		ClientID:            req.ClientID,
		RedirectURI:         req.RedirectURI,
		State:               req.State,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		Scope:               req.Scope,
		UpstreamState:       upstreamState,
		CreatedAt:           time.Now(),
	}
	if err := s.stateStore.SaveState(r.Context(), upstreamState, authState); err != nil {
		s.writeError(w, http.StatusInternalServerError, errServerError, "failed to save state")
		return
	}

	// Build upstream IdP authorization URL. A discovery failure here is
	// retryable, so surface it as a 500 server_error (mirroring the storage-outage
	// path above) rather than a hardcoded-path fallback.
	upstreamURL, err := s.buildUpstreamAuthURL(r.Context(), upstreamState)
	if err != nil {
		s.writeUpstreamError(w, errServerError, err)
		return
	}
	http.Redirect(w, r, upstreamURL, http.StatusFound)
}

// handleLoginRequiredError handles the OIDC login_required error from prompt=none.
// Per OpenID Connect Core Section 3.1.2.6, when prompt=none is sent and the user
// has no active session, the IdP returns error=login_required. This method retries
// the authorization without prompt=none so the IdP shows its login form.
// Returns true if the error was handled (retry redirect issued), false otherwise.
func (s *Server) handleLoginRequiredError(w http.ResponseWriter, r *http.Request) bool {
	errParam := r.URL.Query().Get("error")
	if errParam != "login_required" {
		return false
	}

	stateParam := r.URL.Query().Get(paramState)
	if stateParam == "" {
		return false
	}

	authState, err := s.stateStore.GetState(r.Context(), stateParam)
	if err != nil {
		return false
	}

	// Prevent infinite loop: only retry once
	if authState.PromptNoneAttempted {
		return false
	}

	// Mark that we tried prompt=none and re-save the state
	authState.PromptNoneAttempted = true
	if err := s.stateStore.SaveState(r.Context(), stateParam, authState); err != nil {
		slog.Warn("oauth: authorization state re-save failed", logKeyError, err.Error())
	}

	// Redirect to upstream IdP without prompt=none. A discovery failure here is
	// retryable; surface it as a 500 server_error (the response is consumed, so
	// still return true).
	upstreamURL, err := s.buildUpstreamAuthURLWithPrompt(r.Context(), stateParam, false)
	if err != nil {
		s.writeUpstreamError(w, errServerError, err)
		return true
	}
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect -- URL built from server OIDC config, not user input
	http.Redirect(w, r, upstreamURL, http.StatusFound)
	return true
}

// handleCallbackEndpoint handles GET /oauth/callback.
// It receives the callback from the upstream IdP and exchanges the code for tokens.
func (s *Server) handleCallbackEndpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, errMethodNotAllowed, "GET required")
		return
	}

	// Check for login_required error from prompt=none (silent SSO fallback)
	if s.handleLoginRequiredError(w, r) {
		return
	}

	// Check for error from upstream IdP
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		errDesc := r.URL.Query().Get("error_description")
		s.writeError(w, http.StatusBadRequest, errParam, errDesc)
		return
	}

	upstreamCode := r.URL.Query().Get(paramCode)
	upstreamState := r.URL.Query().Get(paramState)

	if upstreamCode == "" || upstreamState == "" {
		s.writeError(w, http.StatusBadRequest, errInvalidRequest, "missing code or state")
		return
	}

	// Retrieve original authorization state
	authState, err := s.stateStore.GetState(r.Context(), upstreamState)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_state", "authorization state not found")
		return
	}

	// Delete state to prevent replay
	if err := s.stateStore.DeleteState(r.Context(), upstreamState); err != nil {
		slog.Warn("oauth: authorization state delete failed", logKeyError, err.Error())
	}

	// Exchange code with upstream IdP. The underlying error can carry the
	// internal issuer URL or the upstream response body, so it is logged
	// server-side and the client gets a generic description.
	upstreamToken, err := s.exchangeUpstreamCode(r.Context(), upstreamCode)
	if err != nil {
		s.writeUpstreamError(w, "token_exchange_failed", err)
		return
	}

	// Extract user info from upstream token
	userID, userClaims := s.extractUserFromUpstreamToken(upstreamToken)

	// A client that registered itself gets a code only once the person
	// allows it on the consent page.
	if s.needsConsent(r.Context(), authState.ClientID) {
		s.askConsent(w, r, authState, userID, userClaims)
		return
	}
	s.issueCode(w, r, authState, userID, userClaims)
}

// issueCode mints the client's authorization code for the signed-in person and
// redirects the browser to the client's redirect URI with it.
func (s *Server) issueCode(w http.ResponseWriter, r *http.Request, authState *AuthorizationState, userID string, userClaims map[string]any) {
	// Generate MCP authorization code for the original client
	mcpCode, err := s.Authorize(r.Context(), AuthorizationRequest{
		ResponseType:        paramCode,
		ClientID:            authState.ClientID,
		RedirectURI:         authState.RedirectURI,
		Scope:               authState.Scope,
		CodeChallenge:       authState.CodeChallenge,
		CodeChallengeMethod: authState.CodeChallengeMethod,
	}, userID, userClaims)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, errServerError, err.Error())
		return
	}

	// Redirect back to the original client with the MCP authorization code
	redirectURL := s.buildClientRedirectURL(authState.RedirectURI, mcpCode, authState.State)
	// #nosec G710 -- authState.RedirectURI was validated against the
	// client's registered RedirectURIs during the /authorize step.
	// nosemgrep: go.lang.security.injection.open-redirect.open-redirect -- redirect URI validated during client registration
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// buildUpstreamAuthURL builds the authorization URL for the upstream IdP.
// Uses prompt=none by default to attempt silent SSO per OpenID Connect Core
// Section 3.1.2.1. If the user has an active IdP session, the IdP silently
// issues an authorization code. If not, the IdP returns error=login_required,
// which handleLoginRequiredError catches and retries without prompt=none.
func (s *Server) buildUpstreamAuthURL(ctx context.Context, state string) (string, error) {
	return s.buildUpstreamAuthURLWithPrompt(ctx, state, true)
}

// buildUpstreamAuthURLWithPrompt builds the upstream IdP authorization URL.
// When usePromptNone is true, adds prompt=none for silent SSO.
// When false, omits prompt so the IdP shows its login form.
//
// The authorization endpoint is resolved via OIDC discovery (or explicit
// config), so a discovery failure surfaces as an error the caller maps to a
// retryable server_error rather than a hardcoded-path fallback.
func (s *Server) buildUpstreamAuthURLWithPrompt(ctx context.Context, state string, usePromptNone bool) (string, error) {
	if s.upstreamResolver == nil {
		return "", errors.New("upstream IdP not configured")
	}
	authEndpoint, err := s.upstreamResolver.authorizationEndpoint(ctx)
	if err != nil {
		return "", fmt.Errorf("resolving upstream authorization endpoint: %w", err)
	}

	// Parse and merge into any existing query so a discovered endpoint that
	// already carries query parameters (permitted by RFC 6749 Section 3.1) is not
	// corrupted by naive concatenation.
	u, err := url.Parse(authEndpoint)
	if err != nil {
		return "", fmt.Errorf("parsing upstream authorization endpoint: %w", err)
	}
	params := u.Query()
	params.Set("response_type", paramCode)
	params.Set(paramClientID, s.config.Upstream.ClientID)
	params.Set(paramRedirectURI, s.config.Upstream.RedirectURI)
	params.Set(paramState, state)
	params.Set(paramScope, "openid email profile")
	if usePromptNone {
		params.Set("prompt", "none")
	}
	u.RawQuery = params.Encode()

	return u.String(), nil
}

// upstreamTokenResponse represents the token response from the upstream IdP.
type upstreamTokenResponse struct {
	AccessToken  string `json:"access_token"` // #nosec G117 -- upstream IdP token exchange response
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"` // #nosec G117 -- upstream IdP token exchange response
	IDToken      string `json:"id_token,omitempty"`
}

// exchangeUpstreamCode exchanges an authorization code with the upstream IdP.
func (s *Server) exchangeUpstreamCode(ctx context.Context, code string) (*upstreamTokenResponse, error) {
	if s.upstreamResolver == nil {
		return nil, errors.New("upstream IdP not configured")
	}
	tokenURL, err := s.upstreamResolver.tokenEndpoint(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolving upstream token endpoint: %w", err)
	}

	data := url.Values{}
	data.Set(paramGrantType, grantTypeAuthCode)
	data.Set(paramCode, code)
	data.Set(paramRedirectURI, s.config.Upstream.RedirectURI)
	data.Set(paramClientID, s.config.Upstream.ClientID)
	data.Set("client_secret", s.config.Upstream.ClientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("creating token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req) // #nosec G704 -- URL from admin-controlled upstream IdP config
	if err != nil {
		return nil, fmt.Errorf("sending token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("token exchange failed: %s", string(body))
	}

	var tokenResp upstreamTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("decoding token response: %w", err)
	}

	return &tokenResp, nil
}

// extractUserFromUpstreamToken extracts user information from the upstream token.
func (*Server) extractUserFromUpstreamToken(token *upstreamTokenResponse) (string, map[string]any) { //nolint:gocritic // unnamedResult: names would shadow local variables
	claims := extractTokenClaims(token)

	userID := "unknown"
	if sub, ok := claims[jwtClaimSub].(string); ok {
		userID = sub
	}

	return userID, claims
}

// extractTokenClaims merges claims from ID and access tokens.
func extractTokenClaims(token *upstreamTokenResponse) map[string]any {
	claims := make(map[string]any)

	if token.IDToken != "" {
		if idClaims := decodeJWTClaims(token.IDToken); idClaims != nil {
			claims = idClaims
		}
	}

	if token.AccessToken == "" {
		return claims
	}

	accessClaims := decodeJWTClaims(token.AccessToken)
	if accessClaims == nil {
		return claims
	}

	mergeAccessClaims(claims, accessClaims)
	return claims
}

// mergeAccessClaims merges access token claims into existing claims.
// Role-related claims (realm_access, resource_access) always overwrite;
// other claims only fill gaps.
func mergeAccessClaims(claims, accessClaims map[string]any) {
	for key, value := range accessClaims {
		if key == jwtClaimRealmAccess || key == "resource_access" {
			claims[key] = value
		} else if _, exists := claims[key]; !exists {
			claims[key] = value
		}
	}
}

// decodeJWTClaims decodes the claims from a JWT without verification.
// This is safe because we received the token directly from the trusted upstream IdP.
func decodeJWTClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != jwtPartCount {
		return nil
	}

	// Decode the payload (second part)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}

	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil
	}

	return claims
}

// buildClientRedirectURL builds the redirect URL back to the client.
func (*Server) buildClientRedirectURL(redirectURI, code, state string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return redirectURI
	}

	q := u.Query()
	q.Set(paramCode, code)
	if state != "" {
		q.Set(paramState, state)
	}
	u.RawQuery = q.Encode()

	return u.String()
}

// handleMetadata handles GET /.well-known/oauth-authorization-server.
// Returns metadata with paths without /oauth prefix for Claude Desktop compatibility.
func (s *Server) handleMetadata(w http.ResponseWriter, _ *http.Request) {
	metadata := map[string]any{
		"issuer":                                s.config.Issuer,
		"authorization_endpoint":                s.config.Issuer + "/authorize",
		"token_endpoint":                        s.config.Issuer + "/token",
		"response_types_supported":              []string{paramCode},
		"grant_types_supported":                 []string{grantTypeAuthCode, grantTypeRefreshToken},
		"code_challenge_methods_supported":      []string{string(PKCEMethodS256)},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
	}
	// A client that reads of a registration endpoint registers itself there
	// rather than use the ID it was given, so it is named only while it works.
	if s.dcr != nil {
		metadata["registration_endpoint"] = s.config.Issuer + "/register"
	}

	s.writeJSON(w, http.StatusOK, metadata)
}

// writeJSON writes a JSON response.
func (*Server) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, data)
}

// writeError writes an OAuth error response.
func (s *Server) writeError(w http.ResponseWriter, status int, err, desc string) {
	s.writeJSON(w, status, ErrorResponse{Error: err, ErrorDescription: desc})
}

// writeUpstreamError logs an upstream-IdP interaction failure server-side (the
// underlying error can carry the internal issuer URL or the upstream response
// body) and returns a disclosure-safe HTTP 500 to the client under the given
// OAuth error code with a generic description.
func (s *Server) writeUpstreamError(w http.ResponseWriter, code string, err error) {
	slog.Error("oauth: upstream idp interaction failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	s.writeError(w, http.StatusInternalServerError, code, errUpstreamUnavailable)
}

// StartCleanupRoutine starts a background routine to clean up expired codes,
// tokens, and in-flight authorization states.
func (s *Server) StartCleanupRoutine(ctx context.Context, interval time.Duration) {
	go bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameOAuthCleanup, Every: interval,
		Body: func(ctx context.Context) error { s.runCleanup(ctx); return nil },
	})
}

// runCleanup purges expired authorization codes, tokens, and authorization
// states once. Each store is best-effort: a failure is logged and the others
// still run.
func (s *Server) runCleanup(ctx context.Context) {
	if err := s.storage.CleanupExpiredCodes(ctx); err != nil {
		slog.WarnContext(ctx, "oauth cleanup: expired codes", logKeyError, err)
	}
	if err := s.storage.CleanupExpiredTokens(ctx); err != nil {
		slog.WarnContext(ctx, "oauth cleanup: expired tokens", logKeyError, err)
	}
	if err := s.stateStore.CleanupExpiredStates(ctx, StateMaxAge); err != nil {
		slog.WarnContext(ctx, "oauth cleanup: expired states", logKeyError, err)
	}
}

// BuildAuthorizationURL builds an authorization URL.
// Uses paths without /oauth prefix for Claude Desktop compatibility.
func BuildAuthorizationURL(baseURL, clientID, redirectURI, scope, state string) string {
	// Generate PKCE
	verifier := make([]byte, tokenByteLength)
	_, _ = rand.Read(verifier)
	codeVerifier := base64.RawURLEncoding.EncodeToString(verifier)
	challenge, _ := GenerateCodeChallenge(codeVerifier, PKCEMethodS256)

	return fmt.Sprintf(
		"%s/authorize?response_type=code&client_id=%s&redirect_uri=%s&scope=%s&state=%s&code_challenge=%s&code_challenge_method=S256",
		strings.TrimSuffix(baseURL, "/"),
		clientID,
		redirectURI,
		scope,
		state,
		challenge,
	)
}
