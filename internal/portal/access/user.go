package access

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// contextKey is a private type for portal context keys.
type contextKey string

const portalUserKey contextKey = "portal_user"

// User holds information about the authenticated portal user.
type User struct {
	UserID string
	Email  string
	Roles  []string
	// FromCookie is true for browser-session (cookie) auth; only such requests
	// are CSRF-enforced (API-key / Bearer auth is exempt).
	FromCookie bool
	// AuthType is HOW this caller was authenticated, as the authenticator that
	// admitted them reported it. It is carried rather than re-derived because a
	// surface that opens a session ON THIS CALLER'S BEHALF — the portal's
	// script dry run (#1364) — must present the authentication the request
	// actually arrived with, and FromCookie alone cannot tell an API key from a
	// bearer token.
	AuthType string
	// UnverifiedEmail is the address the identity provider stated and has not
	// verified. It stands for nobody: Email is then one the platform made for
	// this person alone, and only a sentence to them shows this one.
	UnverifiedEmail string
	// Claims are the claims the authenticator reported, an API key's
	// attributes among them (#1846). A browser session carries none.
	Claims map[string]any
	// APIKeyName is the name of the API key the request carried, empty for a
	// browser session and every other credential (#2259).
	APIKeyName string
	// APIKeyID is that key's id, empty for one of the configuration file.
	APIKeyID string
	// EndpointEmail is the address an endpoint is told for a key that is not a
	// person's (middleware.UserInfo.EndpointEmail).
	EndpointEmail string
}

// Wrote reports whether u is who wrote something: by the id they signed in with,
// or by their address, which stays when a person is given another id.
func (u *User) Wrote(authorID, authorEmail string) bool {
	return u.UserID != "" && authorID == u.UserID || u.Email != "" && strings.EqualFold(authorEmail, u.Email)
}

// GetUser returns the User from context, or nil if not set.
func GetUser(ctx context.Context) *User {
	u, _ := ctx.Value(portalUserKey).(*User)
	return u
}

// SignedIn reports whether u signed in with their account, in a browser or an app,
// and not by a key.
func (u *User) SignedIn() bool {
	return u.FromCookie || u.AuthType == middleware.AuthTypeOIDC || u.AuthType == middleware.AuthTypeOAuth
}

// InPerson is the address, in lower case, of somebody who signed in with their
// account and asks themselves, "" for a key, a tool and an automation.
func InPerson(ctx context.Context) string {
	if u := GetUser(ctx); u != nil && u.SignedIn() && !selfcall.ByTool(ctx) {
		return strings.ToLower(strings.TrimSpace(u.Email))
	}
	return ""
}

// ByAssistant reports whether what is done now is done for the user by an
// assistant or an automation, and not by them in the portal.
func ByAssistant(ctx context.Context) bool { return producedby.ByAgent(ctx) }

// ContextWithUser returns a copy of ctx carrying the authenticated user, the
// value GetUser reads. The key is unexported and lives here with the subject of
// every permission check, so the parent package and every handler seam read the
// identity the portal authenticator wrote rather than each keying its own copy.
func ContextWithUser(ctx context.Context, user *User) context.Context {
	if user != nil {
		ctx = savedat.ActingAs(ctx, user.Email) // who changed what the request writes
	}
	return context.WithValue(ctx, portalUserKey, user)
}
