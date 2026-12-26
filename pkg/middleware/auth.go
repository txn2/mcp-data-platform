package middleware

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// Authenticator validates authentication credentials.
type Authenticator interface {
	// Authenticate validates credentials and returns user info.
	Authenticate(ctx context.Context) (*UserInfo, error)
}

// ErrValidationUnavailable is the sentinel an authenticator wraps when it could
// not COMPLETE validation because a dependency was transiently unavailable (e.g.
// the OIDC JWKS endpoint was unreachable and the key cache had expired, or the
// database that says whether an API key is still held did not answer) — as
// opposed to a definitive rejection (bad signature, expired token, unknown key
// in a fresh cache). It lets a caller distinguish "this token is invalid" from
// "I could not tell right now": the HTTP auth gate fails OPEN on it, passing the
// request to the protocol layer rather than dropping a possibly-valid client
// during an IdP blip, and the protocol layer reports a retryable outage rather
// than an identity failure. This never grants access — during the same outage
// the protocol layer cannot validate the token either, so a tool call is still
// rejected in-band; only auth-independent requests (initialize/list) proceed.
//
// It lives here (not in pkg/auth) so the protocol middleware can branch on it
// without importing pkg/auth, which would cycle.
var ErrValidationUnavailable = errors.New("token validation temporarily unavailable")

// errNoCaller is the reason a request has no caller when none was looked for,
// or when the authenticator named none without an error.
var errNoCaller = errors.New("no authenticated caller")

// unchecked is the answer to a list, a read or a prompt whose caller could not
// be checked, given why there is no caller: a tool call at that moment is
// refused the same way. It is nil for every other reason. An error rather than
// a shorter answer, because a client may keep the list it was given.
func unchecked(why error) error {
	if !errors.Is(why, ErrValidationUnavailable) {
		return nil
	}
	return &jsonrpc.Error{
		Code:    jsonrpc.CodeInternalError,
		Message: "authentication temporarily unavailable: what validates your credentials could not be reached; nothing is wrong with them, try again shortly",
	}
}

// ToolkitLookup provides toolkit metadata for a given tool name.
type ToolkitLookup interface {
	// GetToolkitForTool returns toolkit info (kind, name, connection) for a tool.
	// Returns Found=false if the tool is not found in any registered toolkit.
	GetToolkitForTool(toolName string) registry.ToolkitMatch
}

// UserInfo holds authenticated user information.
type UserInfo struct {
	UserID   string
	Email    string
	Name     string // display name from claims (empty for API keys); may be a full name
	Claims   map[string]any
	Roles    []string
	AuthType string // one of the AuthType* constants below
	// APIKeyName is the name of the API key the caller authenticated with,
	// empty for every other kind of credential. A key bound to a person
	// authenticates as that person, so its name is not in UserID (#2259).
	APIKeyName string
	// APIKeyID is the id of that key, empty for a key of the configuration
	// file. Two keys can have one name, so access is decided by the id (#3421).
	APIKeyID string
	// KeyContact is the contact of a key that is not a person's. It is whom to
	// ask about the key and never who the key is.
	KeyContact string
	// EndpointEmail is the address an endpoint is told for such a key: its
	// contact, once the people directory has said that it is no person's (#3421).
	// Empty for everybody else, and an endpoint is then told Email.
	EndpointEmail string
	// OnBehalfOf is the address of the PERSON an unattended caller acts for,
	// set only where the authenticated principal is not itself a person: a
	// managed-script run authenticates as script:<name> and presents the roles
	// its version author held, and this is that same author. Empty for every
	// human caller, who is matched on UserID and needs no second identity.
	//
	// It is authorization input, so it is only ever captured from an
	// authenticated context and never accepted as an argument — the same rule
	// Roles follows, and for the same reason.
	OnBehalfOf string
	// OnBehalfOfSub is the subject the person named by OnBehalfOf
	// authenticates as, when the platform has seen them do so. A user library
	// of managed resources is keyed by subject, so a run that presented only
	// the address filed the same path in a second library (#1677). Empty
	// leaves the address keying the run's library, and it is read only
	// alongside OnBehalfOf.
	OnBehalfOfSub string
	// SignedInEmail and SignedInSubject are the address and subject that
	// actually signed in when they were an alias of the person (#2883). Email
	// and UserID then hold the person's own; the audit row records both.
	SignedInEmail   string
	SignedInSubject string
	// UnverifiedEmail is the address the identity provider stated and has not
	// verified. Email is then one the platform made for this person alone, so
	// nothing matches them by an address that may be somebody else's.
	UnverifiedEmail string
	// RolesFromKey marks roles an administrator put on a key bound to a
	// person: the key keeps them rather than following the personas
	// assigned to the person (#2269).
	RolesFromKey bool
	// UnverifiedAddress marks a key a person issued for themselves from a
	// sign-in whose address the identity provider had not verified. It gains
	// nothing assigned to that address, as the sign-in did not (#3561).
	UnverifiedAddress bool
	// NoAccess marks a person an administrator set to No access: they
	// present no roles, and the MCP endpoint refuses their requests,
	// initialize included (#2888).
	NoAccess bool
	// Purpose is recorded as the purpose of a call that states none: a call an
	// administrator makes with the rights of another persona says so (#3443).
	Purpose string
}

// AuthType values set by the authenticators, identifying HOW a caller was
// authenticated. They are defined here (rather than as scattered string
// literals) so producers in pkg/auth and the distinct-identity guard in
// DiscoveryScopeKey (nonDistinctAuthTypes) reference one source of truth.
//
// IMPORTANT: any new AuthType that assigns every caller the SAME shared UserID
// (a guest / shared-token identity, like anonymous and noop) MUST be added to
// nonDistinctAuthTypes, or one such caller's search would open the search-first
// gate for all of them.
const (
	AuthTypeOIDC      = "oidc"
	AuthTypeOAuth     = "oauth"
	AuthTypeAPIKey    = "apikey"
	AuthTypeAnonymous = "anonymous" // shared fallback identity when auth is allowed-anonymous
	AuthTypeNoop      = "noop"      // shared identity from NoopAuthenticator (auth disabled)
	// AuthTypeScript is a managed script executing a saved version. Its
	// UserID is script:<name>, distinct per script, and its roles are the ones
	// the version's author held when they saved it — captured at authoring time
	// because a scheduled run has no live identity to resolve. It is a distinct
	// principal, so it stays out of nonDistinctAuthTypes.
	AuthTypeScript = mcpcontext.AuthTypeScript
)

// NewToolResultError creates an error result using the SDK's SetError method.
// The underlying error is retrievable via CallToolResult.GetError().
func NewToolResultError(errMsg string) *mcp.CallToolResult {
	result := &mcp.CallToolResult{}
	result.SetError(errors.New(errMsg))
	return result
}

// NewToolResultText creates a text result.
func NewToolResultText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

// NoopAuthenticator always succeeds authentication.
type NoopAuthenticator struct {
	DefaultUserID string
	DefaultRoles  []string
}

// Authenticate always returns a default user.
func (n *NoopAuthenticator) Authenticate(_ context.Context) (*UserInfo, error) {
	userID := n.DefaultUserID
	if userID == "" {
		userID = "anonymous"
	}
	return &UserInfo{
		UserID:   userID,
		Email:    userID + "@localhost",
		Claims:   make(map[string]any),
		Roles:    n.DefaultRoles,
		AuthType: AuthTypeNoop,
	}, nil
}
