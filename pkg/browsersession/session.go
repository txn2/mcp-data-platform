// Package browsersession provides browser-based OIDC authentication
// and cookie-managed sessions for the portal UI. It implements:
//   - HMAC-SHA256 signed JWT session cookies (stateless)
//   - OIDC authorization code flow with PKCE
//   - Cookie-based authenticator for the HTTP auth chain
package browsersession

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Default configuration values.
const (
	// ClaimEmailVerified is the identity provider's claim, carried on a
	// session's user only when it says false.
	ClaimEmailVerified = "email_verified"
	hostPrefix         = "__Host-"
	// claimEmailVerifiedJWT is where the session cookie carries the claim.
	claimEmailVerifiedJWT = "ev"
	DefaultCookieName     = "mcp_session"
	DefaultCookiePath     = "/"
	DefaultTTL            = 8 * time.Hour
)

// SessionClaims holds the claims stored in the session JWT cookie.
type SessionClaims struct {
	UserID  string   `json:"sub"`
	Email   string   `json:"email,omitempty"`
	Roles   []string `json:"roles"`
	IDToken string   `json:"idt,omitempty"` // raw id_token for logout id_token_hint
	// EmailVerified is the identity provider's email_verified claim, nil when
	// it does not send one (#2559).
	EmailVerified *bool `json:"ev,omitempty"`
	// Device is the desktop app's sign-in this session belongs to, and
	// DeviceName its computer (#3720). Both are empty in a browser.
	Device     string `json:"dev,omitempty"`
	DeviceName string `json:"dvn,omitempty"`

	// FirstName and LastName are derived from the id_token at login and used to
	// record the person in the known-users directory (#614). They are NOT
	// persisted in the session cookie (json:"-"); they exist only in-memory for
	// the duration of the callback, so the cookie stays small and these are
	// absent on subsequent cookie-authenticated requests.
	FirstName string `json:"-"`
	LastName  string `json:"-"`
}

// CookieConfig controls session cookie behavior.
type CookieConfig struct {
	// Name is the cookie name (default: "mcp_session").
	Name string

	// Domain restricts the cookie to a specific domain.
	Domain string

	// Path restricts the cookie to a specific path (default: "/").
	Path string

	// Secure marks the cookie as HTTPS-only (default: true).
	Secure bool

	// SameSite controls cross-site cookie behavior (default: Lax).
	SameSite http.SameSite

	// TTL is the session lifetime (default: 8h).
	TTL time.Duration

	// Key is the HMAC-SHA256 signing key. Must be at least 32 bytes.
	Key []byte
}

// hostOnly reports whether the cookie can carry the __Host- prefix, which is
// what stops a script on a sibling hostname from setting it (#2559): served
// over https, with no Domain and on the root path.
func (c *CookieConfig) hostOnly() bool {
	return c.Secure && c.Domain == "" && (c.Path == "" || c.Path == DefaultCookiePath)
}

// effectiveName returns the cookie name, applying the default if empty and
// the __Host- prefix where the cookie can carry it. The bare name is never read
// on such a deployment, or a planted cookie of that name would still arrive.
func (c *CookieConfig) effectiveName() string {
	name := c.Name
	if name == "" {
		name = DefaultCookieName
	}
	if c.hostOnly() && !strings.HasPrefix(name, hostPrefix) {
		return hostPrefix + name
	}
	return name
}

// effectivePath returns the cookie path, applying the default if empty.
func (c *CookieConfig) effectivePath() string {
	if c.Path == "" {
		return DefaultCookiePath
	}
	return c.Path
}

// effectiveTTL returns the session TTL, applying the default if zero.
func (c *CookieConfig) effectiveTTL() time.Duration {
	if c.TTL == 0 {
		return DefaultTTL
	}
	return c.TTL
}

// effectiveSameSite returns the SameSite mode, defaulting to Lax.
func (c *CookieConfig) effectiveSameSite() http.SameSite {
	if c.SameSite == 0 {
		return http.SameSiteLaxMode
	}
	return c.SameSite
}

// ParseSameSite maps a configuration string ("lax", "strict", "none") to an
// http.SameSite mode. An empty or unrecognized value yields the zero value,
// which effectiveSameSite treats as Lax, the safe default. The match is
// case-insensitive.
func ParseSameSite(s string) http.SameSite {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "strict":
		return http.SameSiteStrictMode
	case "none":
		return http.SameSiteNoneMode
	case "lax":
		return http.SameSiteLaxMode
	default:
		return 0 // unset resolves to the Lax default via effectiveSameSite
	}
}

// IsValidSameSite reports whether s is a recognized same_site config value
// (case-insensitive): "" (defaults to Lax), "lax", "strict", or "none".
// Config validation uses this to reject a typo at startup rather than let
// ParseSameSite silently downgrade an unrecognized value to Lax.
func IsValidSameSite(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "lax", "strict", "none":
		return true
	default:
		return false
	}
}

// CheckSettings is what is wrong with a browser session configuration, empty
// for nothing: enabled needs OIDC and a signing key, same_site must be one of
// lax, strict or none (ParseSameSite maps a typo to Lax, which would silently
// weaken a misspelled "strict"), and none needs secure, since a browser drops
// a SameSite=None cookie that is not Secure and every portal login would fail.
func CheckSettings(enabled, oidc, hasSigningKey bool, sameSite string, secure bool) []string {
	if !enabled {
		return nil
	}
	var errs []string
	if !oidc {
		errs = append(errs, "auth.oidc must be enabled when browser_session is enabled")
	}
	if !hasSigningKey {
		errs = append(errs, "auth.browser_session.signing_key is required")
	}
	if !IsValidSameSite(sameSite) {
		errs = append(errs, fmt.Sprintf("auth.browser_session.same_site=%q is invalid (want \"lax\", \"strict\", or \"none\")", sameSite))
	}
	if ParseSameSite(sameSite) == http.SameSiteNoneMode && !secure {
		errs = append(errs, "auth.browser_session.same_site=none requires auth.browser_session.secure=true")
	}
	return errs
}
