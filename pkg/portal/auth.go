package portal

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Authenticator wraps the platform's middleware.Authenticator chain
// for HTTP portal requests. Unlike the admin authenticator, it does not
// require a specific persona — any authenticated user can access the portal.
type Authenticator struct {
	authenticator middleware.Authenticator
	browserAuth   *browsersession.Authenticator
}

// NewAuthenticator creates a Authenticator.
func NewAuthenticator(auth middleware.Authenticator, opts ...AuthenticatorOption) *Authenticator {
	a := &Authenticator{authenticator: auth}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// AuthenticatorOption configures the portal authenticator.
type AuthenticatorOption func(*Authenticator)

// WithBrowserAuth adds cookie-based authentication.
func WithBrowserAuth(ba *browsersession.Authenticator) AuthenticatorOption {
	return func(a *Authenticator) {
		a.browserAuth = ba
	}
}

// Authenticate resolves the caller via session cookie (CSRF-enforced on
// state-changing methods) first, then falls back to token auth. A CSRF failure
// on a valid cookie is deferred, not fatal: a CSRF-exempt token (which a
// cross-site attacker cannot supply) may still authenticate the request, and
// only when none does is the rejection surfaced (→ 403). A token that could not
// be checked is middleware.ErrValidationUnavailable (→ 503), never "not signed
// in": a client told that drops a credential that is still good.
func (pa *Authenticator) Authenticate(r *http.Request) (*User, error) {
	// A request served inside this process for a caller the tool-call
	// middleware authenticated: a managed script's call on the
	// platform-admin connection (#2086).
	if c, ok := selfcall.From(r.Context()); ok {
		return &User{UserID: c.UserID, Email: c.Email, Roles: c.Roles, AuthType: c.AuthType, Claims: c.Claims}, nil
	}
	var csrfErr error
	if pa.browserAuth != nil {
		if info, err := pa.browserAuth.AuthenticateHTTP(r); err == nil && info != nil {
			verr := pa.browserAuth.ValidateCSRFRequest(r, info.UserID)
			if verr == nil {
				return &User{
					UserID: info.UserID, Email: info.Email, Roles: info.Roles,
					FromCookie: true, AuthType: info.AuthType, Claims: info.Claims, UnverifiedEmail: info.UnverifiedEmail,
				}, nil
			}
			csrfErr = fmt.Errorf("portal cookie csrf: %w", verr)
		}
	}

	// Fall back to token-based auth (API key or Bearer token).
	token := extractPortalToken(r)
	if token == "" {
		return nil, csrfErr
	}
	info, err := pa.authenticator.Authenticate(middleware.WithToken(r.Context(), token))
	if err != nil {
		slog.Warn("portal auth failed", "error", logsan.SanitizeForLog(err.Error()))
		if csrfErr == nil && errors.Is(err, middleware.ErrValidationUnavailable) {
			return nil, fmt.Errorf("portal sign-in: %w", err)
		}
		return nil, csrfErr
	}
	if info == nil {
		return nil, csrfErr
	}
	return &User{
		UserID: info.UserID, Email: info.Email, Roles: info.Roles, AuthType: info.AuthType, Claims: info.Claims,
		APIKeyName: info.APIKeyName, APIKeyID: info.APIKeyID, EndpointEmail: info.EndpointEmail, UnverifiedEmail: info.UnverifiedEmail,
	}, nil
}

// extractPortalToken extracts an authentication token from X-API-Key or Authorization headers.
func extractPortalToken(r *http.Request) string {
	if key := r.Header.Get("X-API-Key"); key != "" {
		return key
	}
	auth := r.Header.Get("Authorization")
	if token, ok := strings.CutPrefix(auth, "Bearer "); ok {
		return token
	}
	return ""
}

// IssueCSRF returns a CSRF token bound to subject, or "" when cookie auth is
// not configured.
func (pa *Authenticator) IssueCSRF(subject string) string {
	if pa.browserAuth == nil {
		return ""
	}
	return pa.browserAuth.IssueCSRFToken(subject)
}

// RequirePortalAuth creates middleware that enforces portal authentication.
func RequirePortalAuth(auth *Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, err := auth.Authenticate(r)
			if err != nil {
				if errors.Is(err, browsersession.ErrCSRFInvalid) {
					writeError(w, http.StatusForbidden, "invalid or missing CSRF token")
					return
				}
				if errors.Is(err, middleware.ErrValidationUnavailable) {
					writeError(w, http.StatusServiceUnavailable, httpjson.ErrSignInUnavailable.Error())
					return
				}
				writeError(w, http.StatusInternalServerError, "authentication error")
				return
			}
			if user == nil {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}

			ctx := ContextWithUser(r.Context(), user)
			// A write made through the portal's own HTTP surface is made by
			// this person at a keyboard, and is recorded against them rather
			// than against a session (#1569). Every portal write funnel reads
			// the producer off the context, so it is stamped here, where the
			// caller is resolved, rather than at each of them.
			ctx = producedby.With(ctx, producedby.Producer{
				Kind:  producedby.KindPerson,
				ID:    user.UserID,
				Label: user.Email,
			})
			ctx = producedby.InSomeCall(ctx)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
