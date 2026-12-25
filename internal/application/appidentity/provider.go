// Package appidentity is an application environment's own identity provider
// (#2878): an OpenID Connect provider the application names, which the
// platform signs people in through on the application's own addresses and
// hands to the application's handlers. The people it signs in never become
// platform users: nothing here writes the known-users directory, resolves a
// persona or issues a platform credential.
//
// What it keeps, and where each secret goes:
//
//   - the client secret is a stored secret named by reference, read only at
//     the token exchange through the reserved use SecretUse;
//   - a sign-in begun is a row holding the state's digest, the nonce and the
//     PKCE verifier, used once and expired after minutes, bound to the host
//     and to a cookie set in the browser that began it;
//   - a session is a row holding the digest of its cookie's value and the
//     claims the environment maps; no token is ever stored, logged or handed
//     to a handler.
package appidentity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// SecretUse is the reserved name a stored secret's allow_connections must
// list for an application environment to use it as its client secret.
const SecretUse = "application_identity"

// Defaults an environment that sets none takes.
const (
	DefaultSessionSeconds = 8 * 60 * 60
	DefaultIdleSeconds    = 60 * 60
	maxSessionSeconds     = 30 * 24 * 60 * 60
	minSessionSeconds     = 60
	maxField              = 512
	maxScopes             = 20
)

// DefaultScopes are the scopes asked for when an environment names none.
var DefaultScopes = []string{"openid", "email", "profile"}

// Errors read by identity.
var (
	ErrNotFound  = errors.New("appidentity: the environment names no identity provider")
	ErrNoSession = errors.New("appidentity: nobody is signed in")
)

// RefusedError is a setting refused for a reason the caller can act on.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Provider is one application environment's identity provider.
type Provider struct {
	ApplicationID string `json:"-"`
	Environment   string `json:"environment" example:"prod"`
	Issuer        string `json:"issuer" example:"https://auth.example.com/realms/staff"`
	ClientID      string `json:"client_id" example:"partner-portal"`
	// ClientSecret is the name of the stored secret holding the client
	// secret, never its value.
	ClientSecret string   `json:"client_secret" example:"partner-portal-oidc"`
	Scopes       []string `json:"scopes" example:"openid,email,profile"`
	// The claim each value is read from; Roles is a dotted path, "" for none.
	ClaimSubject string `json:"claim_subject" example:"sub"`
	ClaimEmail   string `json:"claim_email" example:"email"`
	ClaimName    string `json:"claim_name" example:"name"`
	ClaimRoles   string `json:"claim_roles,omitempty" example:"realm_access.roles"`
	// RequireVerifiedEmail refuses a person whose provider has not verified
	// their email.
	RequireVerifiedEmail bool `json:"require_verified_email"`
	// SessionSeconds is how long a sign-in lasts and IdleSeconds how long it
	// lasts with no request.
	SessionSeconds int `json:"session_seconds" example:"28800"`
	IdleSeconds    int `json:"idle_seconds" example:"3600"`
	// SignedOutRedirect is the path a person is sent to after signing out,
	// "" for the platform's signed-out page.
	SignedOutRedirect string    `json:"signed_out_redirect,omitempty" example:"/"`
	UpdatedBy         string    `json:"updated_by,omitempty"`
	UpdatedAt         time.Time `json:"updated_at,omitzero"`
	// Version goes with a change of it, in the If-Match header.
	Version string `json:"version" example:"4b1c0f2e99a7d035"`
}

// Normalize fills the defaults and trims what a paste brings.
func (p *Provider) Normalize() {
	p.Issuer = strings.TrimSuffix(strings.TrimSpace(p.Issuer), "/")
	p.ClientID = strings.TrimSpace(p.ClientID)
	p.ClientSecret = SecretName(p.ClientSecret)
	scopes := make([]string, 0, len(p.Scopes))
	for _, s := range p.Scopes {
		for f := range strings.FieldsSeq(s) {
			if !slices.Contains(scopes, f) {
				scopes = append(scopes, f)
			}
		}
	}
	if len(scopes) == 0 {
		scopes = slices.Clone(DefaultScopes)
	}
	if !slices.Contains(scopes, "openid") {
		scopes = append([]string{"openid"}, scopes...)
	}
	p.Scopes = scopes
	p.ClaimSubject = orDefault(p.ClaimSubject, "sub")
	p.ClaimEmail = orDefault(p.ClaimEmail, "email")
	p.ClaimName = orDefault(p.ClaimName, "name")
	p.ClaimRoles = strings.TrimSpace(p.ClaimRoles)
	if p.SessionSeconds == 0 {
		p.SessionSeconds = DefaultSessionSeconds
	}
	if p.IdleSeconds == 0 {
		p.IdleSeconds = DefaultIdleSeconds
	}
	p.SignedOutRedirect = strings.TrimSpace(p.SignedOutRedirect)
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

// SecretName is the stored secret a client_secret value names: a
// {{secret:<name>}} placeholder or the bare name.
func SecretName(v string) string {
	v = strings.TrimSpace(v)
	if inner, ok := strings.CutPrefix(v, "{{secret:"); ok {
		v = strings.TrimSpace(strings.TrimSuffix(inner, "}}"))
	}
	return v
}

// Validate refuses a provider that cannot sign anyone in or that would send
// a person somewhere other than the application's own address. It checks
// the shape only; whether the issuer answers and the secret may be used is
// the service's.
func (p *Provider) Validate() error {
	for _, check := range []func() error{p.validIssuer, p.validClient, p.validSession, p.validFields} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// The schemes a web address has.
const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// web reports whether u is an address of the web.
func web(u *url.URL) bool { return u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP }

// paramClientID names the client at the provider, in a request and in the
// settings.
const paramClientID = "client_id"

func (p *Provider) validIssuer() error {
	u, err := url.Parse(p.Issuer)
	if err != nil || p.Issuer == "" {
		return refused("issuer: an https address of an OpenID Connect provider")
	}
	switch {
	case u.Host == "" || !web(u):
		return refused("issuer: an https address of an OpenID Connect provider")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return refused("issuer: an address with no credentials, query or fragment")
	}
	return nil
}

func (p *Provider) validClient() error {
	switch {
	case p.ClientID == "":
		return refused("client_id: the client the provider registered for this environment")
	case p.ClientSecret == "":
		return refused("client_secret: the stored secret holding the client secret (Admin > Secrets); the secret itself is never typed here")
	case len(p.Scopes) > maxScopes:
		return refused("scopes: at most %d", maxScopes)
	}
	return nil
}

func (p *Provider) validSession() error {
	switch {
	case p.SessionSeconds < minSessionSeconds || p.SessionSeconds > maxSessionSeconds:
		return refused("session_seconds: between %d and %d", minSessionSeconds, maxSessionSeconds)
	case p.IdleSeconds < minSessionSeconds || p.IdleSeconds > p.SessionSeconds:
		return refused("idle_seconds: at least %d and at most session_seconds", minSessionSeconds)
	case !LocalPath(p.SignedOutRedirect) && p.SignedOutRedirect != "":
		return refused("signed_out_redirect: a path on the application's own address, such as /")
	}
	return nil
}

func (p *Provider) validFields() error {
	for _, f := range [][2]string{
		{"issuer", p.Issuer},
		{paramClientID, p.ClientID},
		{"client_secret", p.ClientSecret},
		{"claim_subject", p.ClaimSubject},
		{"claim_email", p.ClaimEmail},
		{"claim_name", p.ClaimName},
		{"claim_roles", p.ClaimRoles},
		{"signed_out_redirect", p.SignedOutRedirect},
	} {
		if n := utf8.RuneCountInString(f[1]); n > maxField {
			return refused("%s: has %d characters; up to %d are allowed", f[0], n, maxField)
		}
		if strings.ContainsAny(f[1], "\r\n\x00") {
			return refused("%s: holds a line break or another control character", f[0])
		}
	}
	return nil
}

// LocalPath reports whether v is a path on the host it is followed on: it
// starts with one slash and names no other host.
func LocalPath(v string) bool {
	if !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/\\") || strings.ContainsAny(v, "\r\n\x00\\") {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "" && u.Host == ""
}

// Stamp is what an approval of the provider holds for: who signs people in
// and as which client. A change of either is approved again; the session
// lifetimes are not part of it.
func (p *Provider) Stamp() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{p.Issuer, p.ClientID, p.ClientSecret, strings.Join(p.Scopes, " "), fmt.Sprint(p.RequireVerifiedEmail)}, "\n")))
	return hex.EncodeToString(sum[:])
}

// VersionOf is the version of an environment's provider, p nil for none.
func VersionOf(p *Provider) string {
	if p == nil {
		return application.VersionOf("no provider")
	}
	return application.VersionOf([]any{p.Stamp(), p.ClaimSubject, p.ClaimEmail, p.ClaimName, p.ClaimRoles, p.SessionSeconds, p.IdleSeconds, p.SignedOutRedirect, p.UpdatedAt.UnixMicro()})
}

// checkBase refuses a change that began from another provider than cur.
func checkBase(ctx context.Context, cur *Provider) error {
	by, at := "", time.Time{}
	if cur != nil {
		by, at = cur.UpdatedBy, cur.UpdatedAt
	}
	if err := basedon.Check(ctx, VersionOf(cur), by, at); err != nil {
		return fmt.Errorf("changing the sign-in service: %w", err)
	}
	return nil
}
