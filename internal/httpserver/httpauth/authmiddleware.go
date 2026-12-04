// Package httpauth is the HTTP-level authentication gate for the MCP transports:
// it extracts a bearer token or API key from the request, authenticates it, and
// refuses an unauthenticated caller with the challenge the transport expects
// before any MCP framing is parsed. It sits outside the MCP protocol middleware
// chain because an SSE or streamable-HTTP request must be rejected at the HTTP
// layer, not after a session is established.
package httpauth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// extractHTTPToken pulls a credential from the request: a Bearer token from the
// Authorization header, falling back to the X-API-Key header. Returns "" when
// neither is present.
func extractHTTPToken(r *http.Request) string {
	if after, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && after != "" {
		return after
	}
	return r.Header.Get("X-API-Key")
}

// quoteEscape escapes a value for embedding in an RFC 7235 quoted-string:
// backslash and double-quote become quoted-pairs. resourceMetadataURL is
// operator config, not attacker-controlled, but escaping keeps a stray quote in
// an issuer URL from truncating the WWW-Authenticate parameter a client parses.
func quoteEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}

// bearerChallenge builds the WWW-Authenticate header value that drives the MCP
// OAuth discovery/re-auth flow.
//
// Per the MCP authorization spec and RFC 9728, resourceMetadataURL points MCP
// clients at the /.well-known/oauth-protected-resource endpoint. Per RFC 6750
// section 3, errCode (when non-empty, e.g. "invalid_token") is emitted so a
// client can distinguish an absent credential from a present-but-rejected one.
// Pass errCode "" for the absent-credential case.
func bearerChallenge(resourceMetadataURL, errCode string) string {
	var params []string
	if resourceMetadataURL != "" {
		params = append(params, `resource_metadata="`+quoteEscape(resourceMetadataURL)+`"`)
	}
	if errCode != "" {
		params = append(params, `error="`+errCode+`"`)
	}
	if len(params) == 0 {
		return "Bearer"
	}
	return "Bearer " + strings.Join(params, ", ")
}

// AuthMiddleware extracts authentication tokens from HTTP headers and adds them to the request context.
// This middleware should be applied to SSE handlers to enable HTTP-level authentication.
func AuthMiddleware(requireAuth bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			token := extractHTTPToken(r)

			// If auth is required and no token found, return 401
			if requireAuth && token == "" {
				http.Error(w, "Unauthorized: missing authentication token", http.StatusUnauthorized)
				return
			}

			// Add token to context for downstream authenticators
			if token != "" {
				ctx = auth.WithToken(ctx, token)
				r = r.WithContext(ctx)
			}

			next.ServeHTTP(w, r)
		})
	}
}

// MCPAuthGateway creates HTTP middleware that gates access for MCP endpoints.
//
// When no credentials (Bearer token or API key) are present, it returns
// HTTP 401 with a WWW-Authenticate header that triggers the OAuth discovery
// flow in MCP clients (Claude.ai, Claude Desktop).
//
// Per the MCP authorization spec and RFC 9728, the header includes:
//
//	WWW-Authenticate: Bearer resource_metadata="<url>"
//
// The resourceMetadataURL should point to the server's
// /.well-known/oauth-protected-resource endpoint.
//
// When authenticator is non-nil, a present credential is validated at the HTTP
// layer: an expired/revoked/unknown token is rejected with the same HTTP 401 +
// WWW-Authenticate, adding RFC 6750's error="invalid_token" (issue #926). This
// is the conformance surface MCP clients key their re-auth flow off — a client
// holding an expired token must see a 401, not an in-band protocol error on a
// 200 response. The gate calls the same authenticator the protocol middleware
// uses, so a valid API key still passes (it is authenticated here) while an
// invalid credential is rejected. MCPToolCallMiddleware re-validates as defense
// in depth and is what builds the PlatformContext identity; this HTTP check does
// not replace it.
//
// When authenticator is nil the gate is presence-only (the platform is nil in
// transport-level tests).
func MCPAuthGateway(authenticator middleware.Authenticator, resourceMetadataURL string) func(http.Handler) http.Handler {
	return oauthGate(authenticator, resourceMetadataURL, "Unauthorized", "Unauthorized")
}

// RequireAuth returns middleware that requires authentication.
func RequireAuth() func(http.Handler) http.Handler {
	return AuthMiddleware(true)
}

// RequireAuthWithOAuth returns middleware that requires authentication and
// includes the WWW-Authenticate header with resource metadata URL in 401
// responses, enabling OAuth discovery for MCP clients. It is the SSE
// counterpart to MCPAuthGateway and shares its validation semantics: when
// authenticator is non-nil, a present-but-invalid token receives HTTP 401 +
// WWW-Authenticate with error="invalid_token" (issue #926) rather than passing
// the HTTP layer to fail in-band. When authenticator is nil the gate is
// presence-only.
func RequireAuthWithOAuth(authenticator middleware.Authenticator, resourceMetadataURL string) func(http.Handler) http.Handler {
	return oauthGate(authenticator, resourceMetadataURL,
		"Unauthorized: missing authentication token",
		"Unauthorized: invalid authentication token")
}

// oauthGate is the shared implementation behind MCPAuthGateway (streamable HTTP)
// and RequireAuthWithOAuth (SSE): the two MCP transports gate identically, so
// the logic lives in one place. It extracts a credential, and on failure returns
// HTTP 401 with the OAuth-discovery WWW-Authenticate header — with RFC 6750's
// error="invalid_token" when a token was present but rejected, and without it
// when none was supplied. absentMsg and invalidMsg are the respective 401 body
// strings, which differ only in wording between the two transports.
//
// authenticator, when non-nil, validates a present credential so an expired or
// otherwise invalid token is rejected at the HTTP layer (issue #926) — the
// signal MCP clients key their OAuth re-auth flow off. It is the same entry
// point the protocol middleware uses (a valid token — JWT or API key — passes;
// an invalid one is rejected). The protocol layer re-validates as defense in
// depth, so validation runs at both layers by design.
func oauthGate(authenticator middleware.Authenticator, resourceMetadataURL, absentMsg, invalidMsg string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractHTTPToken(r)
			if token == "" {
				w.Header().Set("WWW-Authenticate", bearerChallenge(resourceMetadataURL, ""))
				http.Error(w, absentMsg, http.StatusUnauthorized)
				return
			}

			// Bridge the token to context so the MCP connection inherits it.
			// For Streamable HTTP the SDK creates a long-lived connection from
			// the initialize request's context; placing the token here ensures
			// it is available for all subsequent requests on that connection.
			ctx := auth.WithToken(r.Context(), token)

			if authenticator != nil {
				info, err := authenticator.Authenticate(ctx)
				if refusedPerson(info, err) {
					// A person an administrator set to No access is refused
					// every request, initialize included (#2888). 403 with no
					// challenge: the credential is good, so a client must not
					// be sent into a re-auth flow that would end here again.
					http.Error(w, noAccessMsg, http.StatusForbidden)
					return
				}
				if errors.Is(err, middleware.ErrValidationUnavailable) {
					// The fail-open half of the pair described below: counted
					// and logged, since it is otherwise silent (#1898).
					failOpen(ctx, err)
				}
				if err != nil && !errors.Is(err, middleware.ErrValidationUnavailable) {
					// Fail closed on a definitive rejection (expired/invalid/unknown
					// token). Fail OPEN on ErrValidationUnavailable — a transient
					// dependency failure (e.g. OIDC JWKS unreachable) means validity
					// is undetermined, so pass through to the protocol layer rather
					// than drop a possibly-valid client. A 401 here would tell the
					// client its credential is bad and send every valid user into a
					// re-auth flow that cannot succeed while the IdP is down.
					//
					// The control that makes passing through safe is the protocol
					// layer: MCPToolCallMiddleware re-validates every tool call and
					// answers ErrValidationUnavailable with CodeFeatureUnavailable
					// (pkg/middleware/mcp.go, authenticateAndAuthorize), so no tool runs
					// during the outage. This is a deliberate, coupled pair — see
					// docs/security/threat-model.md ("Identity-provider outage").
					// Both halves are pinned end to end in internal/httpserver by
					// TestStreamableHTTP_ValidationUnavailable_EdgePassesThroughProtocolRefuses;
					// do not change either half without changing that test.
					w.Header().Set("WWW-Authenticate", bearerChallenge(resourceMetadataURL, "invalid_token"))
					http.Error(w, invalidMsg, http.StatusUnauthorized)
					return
				}
			}

			if authenticator != nil {
				// This request is counted; the protocol layer's re-validation
				// of the same credential is not counted again (#1898).
				ctx = auth.WithAttemptCounted(ctx)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// refusedPerson reports an authenticated person set to No access.
func refusedPerson(info *middleware.UserInfo, err error) bool {
	return err == nil && info != nil && info.NoAccess
}

// noAccessMsg is the body the MCP gate refuses a person set to No access with.
const noAccessMsg = "Forbidden: an administrator set this person to No access"

// OptionalAuth returns middleware that allows anonymous requests.
func OptionalAuth() func(http.Handler) http.Handler {
	return AuthMiddleware(false)
}

// failOpen records one request the gate passes through because its credential
// could not be validated: auth_fail_open_total and a warning naming why.
func failOpen(ctx context.Context, err error) {
	opsobs.Metrics().RecordAuthFailOpen(ctx)
	slog.WarnContext(ctx, "auth gate: identity provider unavailable; passing the request to the protocol layer, which refuses its tool calls until it recovers",
		"error", logsan.SanitizeForLog(err.Error()))
}
