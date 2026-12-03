package browsersession

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Authenticator checks for a valid session cookie and returns user info.
// It is designed to be used as the first step in an HTTP auth chain —
// if no cookie is present or the cookie is invalid, it returns nil
// (allowing fallback to token-based authentication).
type Authenticator struct {
	cfg     CookieConfig
	resolve atomic.Pointer[ResolveFunc]
}

// ResolveFunc judges a valid cookie's session on every request: it returns
// the identity the request carries, or nil to refuse it. The platform
// resolves who the person is through it (#2269, #2883): an alias address
// becomes the person it belongs to, a person's assigned personas replace the
// roles in the cookie, and a person set to No access presents none, on their
// next request although their cookie is still validly signed.
type ResolveFunc func(ctx context.Context, info *middleware.UserInfo) *middleware.UserInfo

// SetResolve installs the session judge. Without one every validly signed
// cookie is admitted as it reads.
func (a *Authenticator) SetResolve(fn ResolveFunc) {
	a.resolve.Store(&fn)
}

// NewAuthenticator creates a cookie-based authenticator.
func NewAuthenticator(cfg CookieConfig) *Authenticator {
	return &Authenticator{cfg: cfg}
}

// ExtractIDToken extracts the OIDC id_token from the session cookie.
// Returns empty string if no valid session exists or no id_token is stored.
func (a *Authenticator) ExtractIDToken(r *http.Request) string {
	claims, _ := ParseFromRequest(r, &a.cfg)
	if claims == nil {
		return ""
	}
	return claims.IDToken
}

// AuthenticateHTTP checks the HTTP request for a valid session cookie.
// Returns nil, nil when no valid cookie is found (no error, just unauthenticated).
func (a *Authenticator) AuthenticateHTTP(r *http.Request) (*middleware.UserInfo, error) {
	claims, _ := ParseFromRequest(r, &a.cfg)
	if claims == nil {
		return nil, nil //nolint:nilnil // no valid cookie → unauthenticated, not an error
	}
	info := &middleware.UserInfo{
		UserID:   claims.UserID,
		Email:    claims.Email,
		Roles:    claims.Roles,
		AuthType: "browser_session",
	}
	if claims.EmailVerified != nil {
		info.Claims = map[string]any{ClaimEmailVerified: *claims.EmailVerified}
	}
	if fn := a.resolve.Load(); fn != nil && *fn != nil {
		info = (*fn)(r.Context(), info)
		if info == nil {
			return nil, nil //nolint:nilnil // a refused session is unauthenticated, not an error
		}
	}
	return info, nil
}
