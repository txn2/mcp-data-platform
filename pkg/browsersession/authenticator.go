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
	devices atomic.Pointer[DeviceFunc]
}

// DeviceFunc reports whether a device of the desktop app is still signed in
// (#3720). It is asked for a session that names a device, so never for a
// browser's.
type DeviceFunc func(ctx context.Context, device string) bool

// SetDevices installs what a session of the desktop app is asked about. The
// session of a device that is signed out is refused.
func (a *Authenticator) SetDevices(fn DeviceFunc) {
	a.devices.Store(&fn)
}

// Session is the session in the request's cookie, nil for none. It is not
// judged: AuthenticateHTTP does that.
func (a *Authenticator) Session(r *http.Request) *SessionClaims {
	if a == nil {
		return nil
	}
	claims, _ := ParseFromRequest(r, &a.cfg)
	return claims
}

// DeviceName is the name of the computer when the desktop app's session signed
// the request in, and empty for every other request.
func (a *Authenticator) DeviceName(r *http.Request) string {
	if claims := a.Session(r); claims != nil {
		return claims.DeviceName
	}
	return ""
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
	if claims := a.Session(r); claims != nil {
		return claims.IDToken
	}
	return ""
}

// AuthenticateHTTP checks the HTTP request for a valid session cookie.
// Returns nil, nil when no valid cookie is found (no error, just unauthenticated).
func (a *Authenticator) AuthenticateHTTP(r *http.Request) (*middleware.UserInfo, error) {
	claims := a.Session(r)
	if claims == nil || a.signedOut(r.Context(), claims.Device) {
		return nil, nil //nolint:nilnil // no valid cookie → unauthenticated, not an error
	}
	return a.Identify(r.Context(), claims), nil
}

// signedOut reports whether a session's device has been signed out. A browser
// session has no device.
func (a *Authenticator) signedOut(ctx context.Context, device string) bool {
	if device == "" {
		return false
	}
	fn := a.devices.Load()
	return fn != nil && *fn != nil && !(*fn)(ctx, device)
}

// Identify is the person of a session as the platform knows them (SetResolve),
// and nil for one it refuses.
func (a *Authenticator) Identify(ctx context.Context, claims *SessionClaims) *middleware.UserInfo {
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
		return (*fn)(ctx, info)
	}
	return info
}
