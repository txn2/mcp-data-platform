// Package gateway provides an MCP gateway toolkit that proxies tools from
// an upstream MCP server through the platform's auth, persona, and audit pipeline.
package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/apigwtls"
	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

const (
	// Kind is the toolkit kind identifier. Each connection of this kind is
	// a remote MCP server that the platform's gateway feature proxies. The
	// kind value is what operators see in the connection picker; the
	// gateway terminology is reserved for the platform-side feature
	// (admin endpoints, internal package, DB tables) that does the proxying.
	Kind = "mcp"

	// AuthModeNone disables outbound authentication.
	AuthModeNone = "none"
	// AuthModeBearer sends "Authorization: Bearer <credential>" on upstream requests.
	AuthModeBearer = "bearer"
	// AuthModeAPIKey sends "X-API-Key: <credential>" on upstream requests.
	AuthModeAPIKey = "api_key"
	// AuthModeOAuth acquires a bearer token via an OAuth 2.1 grant
	// (client_credentials in v1) and refreshes it before expiry.
	AuthModeOAuth = "oauth"

	// OAuthGrantClientCredentials is the machine-to-machine grant type.
	// Requires a token URL, client id, and client secret. No user
	// interaction — the platform exchanges the credentials for a token on
	// behalf of all platform users.
	OAuthGrantClientCredentials = "client_credentials"

	// OAuthGrantAuthorizationCode is the user-driven grant. The operator
	// completes a one-time browser flow at setup; the resulting refresh
	// token is persisted (encrypted) so subsequent platform restarts
	// and background workloads keep working without further interaction.
	OAuthGrantAuthorizationCode = "authorization_code"

	// TrustLevelUntrusted is the default. Upstream responses are treated as
	// untrusted content (reserved for future enforcement).
	TrustLevelUntrusted = "untrusted"
	// TrustLevelTrusted bypasses future content sanitization. Use only for
	// first-party upstreams under the operator's control.
	TrustLevelTrusted = "trusted"

	// DefaultConnectTimeout is the default timeout for initial upstream connection + tool discovery.
	DefaultConnectTimeout = 10 * time.Second
	// DefaultCallTimeout is the default per-tool-call timeout for upstream forwarding.
	DefaultCallTimeout = 60 * time.Second

	// ConfigKeyCABundle is the PEM certificates trusted beside the system's
	// roots (Config.CABundlePEM).
	ConfigKeyCABundle = "tls_ca_bundle_pem"

	// NamespaceSeparator joins the connection name and remote tool name (e.g. "crm__get_contact").
	NamespaceSeparator = "__"
)

// Config holds gateway toolkit configuration for a single upstream MCP connection.
type Config struct {
	// Endpoint is the streamable HTTP URL of the upstream MCP server. Required.
	Endpoint string
	// AuthMode is "none", "bearer", "api_key", or "oauth".
	AuthMode string
	// Credential is the bearer token or API key. Ignored when AuthMode is "none" or "oauth".
	Credential string
	// OAuth carries the OAuth-specific configuration used when AuthMode is "oauth".
	OAuth OAuthConfig
	// ConnectionName is the audit-visible connection identifier and also the
	// tool-name prefix. Defaults to the toolkit instance name when unset.
	ConnectionName string
	// ConnectTimeout caps the initial connection + ListTools call.
	ConnectTimeout time.Duration
	// CallTimeout caps each forwarded tool invocation.
	CallTimeout time.Duration
	// TrustLevel is "untrusted" (default) or "trusted".
	TrustLevel string
	// TracePropagation sends traceparent and tracestate with every request
	// to the upstream server, so its own telemetry joins the caller's trace.
	// On by default; trace_propagation: false turns it off (#1895).
	TracePropagation bool
	// CABundlePEM are certificates trusted beside the system's roots for the
	// upstream server and for its authorization server (#3249).
	CABundlePEM string
}

// OAuthConfig describes the OAuth 2.1 parameters used when AuthMode is
// "oauth". The grant determines whether the token is acquired from
// machine-to-machine credentials or via a one-time browser flow that
// hands the platform a refresh token for long-running background use.
type OAuthConfig struct {
	// Grant selects the OAuth flow. One of "client_credentials" or
	// "authorization_code".
	Grant string
	// TokenURL is the upstream's OAuth token endpoint.
	TokenURL string
	// AuthorizationURL is the upstream's authorization endpoint. Only
	// used by the authorization_code grant; the platform redirects the
	// admin's browser here to start the flow.
	AuthorizationURL string
	// ClientID is the platform's registered client id with the upstream.
	ClientID string
	// ClientSecret is the platform's registered client secret. Encrypted
	// at rest (same field-level encryption as Credential).
	ClientSecret string
	// Scope is the operator-supplied space-delimited scope string,
	// sent to the IdP verbatim. Empty scope is permitted — most IdPs
	// apply a client-default scope when none is requested. Operators
	// who need long-lived refresh tokens (refresh that survives
	// platform restarts beyond the IdP's SSO Session Idle window)
	// must add the IdP-specific offline-token scope themselves:
	// `offline_access` for Keycloak/Auth0/Okta, `refresh_token` for
	// Salesforce. The platform does NOT inject any scope automatically
	// — operators' input is the source of truth.
	Scope string
	// Prompt is an optional OIDC prompt parameter (RFC OIDC §3.1.2.1).
	// When non-empty, the platform appends ?prompt=<value> to the
	// authorize URL on every browser-side flow start. Common values:
	//
	//   "login"          — force fresh credential prompt every time
	//                      (defeats stale-Keycloak-form bugs; correct
	//                      posture for admin Reconnect flows).
	//   "consent"        — force the consent screen.
	//   "select_account" — force account picker.
	//   "none"           — silent auth; fail if interaction needed.
	//   ""  (default)    — emit no prompt parameter; let the IdP
	//                      decide. Required for non-OIDC OAuth providers
	//                      that reject unknown parameters with
	//                      invalid_request.
	//
	// Operators of strict OIDC realms (Keycloak, Auth0, Okta) typically
	// set this to "login" for connections an admin holds. Operators
	// running pure-OAuth providers should leave it empty.
	Prompt string
	// EndpointAuthStyle controls how the client credentials are
	// transmitted to the token endpoint. One of:
	//
	//   "header" (default) — HTTP Basic on the token request; the
	//                        OAuth 2.1 recommended style.
	//   "params"           — form-body parameters; required by some
	//                        legacy / strict-spec IdPs (older
	//                        Keycloak, some self-hosted authorization
	//                        servers).
	//
	// Empty defaults to "header". Mirrors the apigateway toolkit's
	// `oauth2_endpoint_auth_style`.
	EndpointAuthStyle string
	// Registration is the record of a client the platform registered itself
	// (#3249), nil when an administrator entered the client id and secret, and
	// one with no Method while nothing is registered.
	Registration *connoauth.Registration
	// CABundlePEM is the connection's own (Config.CABundlePEM), for the token
	// requests.
	CABundlePEM string
	// SentTo is the connection's endpoint, which the access token is sent to
	// (connoauth.Config.SentTo).
	SentTo string
}

// OAuthAuthStyle values for OAuthConfig.EndpointAuthStyle.
const (
	OAuthAuthStyleHeader = "header"
	OAuthAuthStyleParams = "params"
)

// MultiConfig holds one or more parsed per-connection gateway configs along
// with the aggregate toolkit's default connection name.
type MultiConfig struct {
	DefaultName string
	Instances   map[string]Config
}

// ParseMultiConfig validates and returns the parsed config for every
// instance. Per-instance parse errors are logged and the bad instance is
// skipped so one misconfigured connection cannot block startup.
// Dial/connectivity errors are handled at load time in NewMulti, not here.
func ParseMultiConfig(defaultName string, raw map[string]map[string]any) (MultiConfig, error) {
	parsed := make(map[string]Config, len(raw))
	for name, r := range raw {
		c, err := ParseConfig(r)
		if err != nil {
			slog.Warn("skipping invalid connection instance",
				"kind", Kind, "instance", name, "error", err)
			continue
		}
		if c.ConnectionName == "" {
			c.ConnectionName = name
		}
		parsed[name] = c
	}
	return MultiConfig{DefaultName: defaultName, Instances: parsed}, nil
}

// ParseConfig parses a gateway configuration from a map.
func ParseConfig(cfg map[string]any) (Config, error) {
	c := Config{
		AuthMode:         AuthModeNone,
		ConnectTimeout:   DefaultConnectTimeout,
		CallTimeout:      DefaultCallTimeout,
		TrustLevel:       TrustLevelUntrusted,
		TracePropagation: true,
	}

	if err := refusePKCEKey(cfg); err != nil {
		return Config{}, err
	}
	c.Endpoint = getString(cfg, cfgKeyEndpoint)
	c.AuthMode = getStringDefault(cfg, cfgKeyAuthMode, c.AuthMode)
	c.Credential = getString(cfg, cfgKeyCredential)
	oauthCfg, err := parseOAuthConfig(cfg)
	if err != nil {
		return Config{}, err
	}
	c.OAuth = oauthCfg
	c.ConnectionName = getString(cfg, cfgKeyConnectionName)
	c.ConnectTimeout = getDuration(cfg, cfgKeyConnectTimeout, c.ConnectTimeout)
	c.CallTimeout = getDuration(cfg, cfgKeyCallTimeout, c.CallTimeout)
	c.TrustLevel = getStringDefault(cfg, cfgKeyTrustLevel, c.TrustLevel)
	c.TracePropagation = cfgmap.BoolDefault(cfg, cfgKeyTracePropagation, true)
	c.CABundlePEM = getString(cfg, ConfigKeyCABundle)

	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// refusePKCEKey refuses oauth_pkce, at the top level or in the nested oauth
// block, whatever its value: MCP authorization requires PKCE, so there is
// nothing for the key to choose (#3238).
func refusePKCEKey(cfg map[string]any) error {
	_, set := cfg[connoauth.ConfigKeyPKCE]
	if nested, ok := cfg["oauth"].(map[string]any); ok && !set {
		_, short := nested["pkce"]
		_, long := nested[connoauth.ConfigKeyPKCE]
		set = short || long
	}
	if set {
		return fmt.Errorf("gateway: %s is not available on an mcp connection: MCP authorization requires PKCE. Remove the key",
			connoauth.ConfigKeyPKCE)
	}
	return nil
}

// Validate returns an error if the configuration is missing required fields
// or contains invalid values. It names every problem it finds at once, each
// by its key and never by the value sent under it, so a config is corrected
// in one try and a secret sent under the wrong key is not repeated (#3248).
func (c Config) Validate() error {
	var problems []string
	if c.Endpoint == "" {
		problems = append(problems, "endpoint is required")
	}
	problems = append(problems, c.authProblems()...)
	switch c.TrustLevel {
	case TrustLevelUntrusted, TrustLevelTrusted:
	default:
		problems = append(problems, "invalid trust_level (want untrusted or trusted)")
	}
	if c.ConnectTimeout <= 0 {
		problems = append(problems, "connect_timeout must be positive")
	}
	if c.CallTimeout <= 0 {
		problems = append(problems, "call_timeout must be positive")
	}
	if err := apigwtls.Validate(apigwtls.Material{CABundlePEM: c.CABundlePEM}); err != nil {
		problems = append(problems, ConfigKeyCABundle+" contains no valid certificates")
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New("gateway: " + strings.Join(problems, "; "))
}

// authProblems checks the credential / OAuth shape based on AuthMode.
func (c Config) authProblems() []string {
	switch c.AuthMode {
	case AuthModeNone:
		return nil
	case AuthModeBearer, AuthModeAPIKey:
		if c.Credential == "" {
			return []string{fmt.Sprintf("credential is required when auth_mode is %q", c.AuthMode)}
		}
		return nil
	case AuthModeOAuth:
		return oauthProblems(c.OAuth)
	default:
		return []string{"invalid auth_mode (want none, bearer, api_key, or oauth)"}
	}
}

// oauthProblems names each OAuth key the grant needs and the config lacks.
func oauthProblems(o OAuthConfig) []string {
	var problems []string
	switch o.Grant {
	case OAuthGrantClientCredentials, OAuthGrantAuthorizationCode:
	default:
		// connoauth refused any grant it does not know, so this names one of
		// its grants, never a value the caller made up.
		problems = append(problems, fmt.Sprintf("oauth.grant %q not supported (want %q or %q)",
			o.Grant, OAuthGrantClientCredentials, OAuthGrantAuthorizationCode))
	}
	for _, r := range requiredOAuth(o) {
		if r.value == "" {
			problems = append(problems, r.key+" is required")
		}
	}
	return problems
}

// requiredKey is an OAuth key a config must hold, and what it holds.
type requiredKey struct{ key, value string }

// requiredOAuth lists the keys o's grant cannot work without: none while the
// platform has yet to register its client, and no secret for a client it
// registered, which may be a public one (#3249).
func requiredOAuth(o OAuthConfig) []requiredKey {
	if o.Registration != nil && !o.Registration.Registered() {
		return nil
	}
	required := []requiredKey{{connoauth.ConfigKeyTokenURL, o.TokenURL}, {connoauth.ConfigKeyClientID, o.ClientID}}
	if o.Registration == nil {
		required = append(required, requiredKey{connoauth.ConfigKeyClientSecret, o.ClientSecret})
	}
	if o.Grant == OAuthGrantAuthorizationCode {
		required = append(required, requiredKey{connoauth.ConfigKeyAuthorizationURL, o.AuthorizationURL})
	}
	return required
}

// parseOAuthConfig extracts the OAuth section from the raw config map.
// Parsing of the canonical oauth_* keys (and the legacy oauth2_*
// fallback) is delegated to the shared connoauth.ParseConfig so every
// toolkit kind reads one schema. The raw config may nest the oauth
// fields under an "oauth" key (the admin-friendly form); that shape is
// flattened to the canonical top-level keys before parsing.
//
// Returns the zero OAuthConfig (no error) for non-OAuth connections so
// the unconditional call site stays valid; connoauth.ParseConfig is
// only invoked when auth_mode is "oauth".
func parseOAuthConfig(cfg map[string]any) (OAuthConfig, error) {
	if getString(cfg, cfgKeyAuthMode) != AuthModeOAuth {
		return OAuthConfig{}, nil
	}
	flat := FlattenOAuth(cfg)
	parsed, err := connoauth.ParseConfig(Kind, getString(cfg, cfgKeyConnectionName), flat)
	if err != nil {
		return OAuthConfig{}, fmt.Errorf("gateway: %w", err)
	}
	parsed.CABundlePEM = getString(cfg, ConfigKeyCABundle)
	parsed.SentTo = []string{getString(cfg, cfgKeyEndpoint)}
	return projectConnoauthOAuth(forEndpoint(parsed, getString(cfg, cfgKeyEndpoint))), nil
}

// forEndpoint is c without its client when the platform registered it for
// another server than endpoint: a client is one server's, and is never sent to
// another (#3249).
func forEndpoint(c connoauth.Config, endpoint string) connoauth.Config {
	if !c.Registration.Registered() || c.Registration.Endpoint == endpoint {
		return c
	}
	c.Registration = &connoauth.Registration{}
	c.TokenURL, c.AuthorizationURL, c.ClientID, c.ClientSecret = "", "", "", ""
	return c
}

// FlattenOAuth returns a config map with any nested "oauth" block
// promoted to the canonical top-level oauth_* keys. Top-level keys are
// preserved and win over nested ones, so a config that mixes shapes is
// resolved deterministically. The "oauth" block itself is dropped from
// the result so it is not mistaken for a scalar elsewhere.
func FlattenOAuth(cfg map[string]any) map[string]any {
	nested, ok := cfg["oauth"].(map[string]any)
	if !ok {
		return cfg
	}
	nestedToCanonical := map[string]string{
		"grant":               connoauth.ConfigKeyGrant,
		"token_url":           connoauth.ConfigKeyTokenURL,
		"authorization_url":   connoauth.ConfigKeyAuthorizationURL,
		"client_id":           connoauth.ConfigKeyClientID,
		"client_secret":       connoauth.ConfigKeyClientSecret,
		"scope":               connoauth.ConfigKeyScope,
		"prompt":              connoauth.ConfigKeyPrompt,
		"endpoint_auth_style": connoauth.ConfigKeyEndpointAuthStyle,
		"registration":        connoauth.ConfigKeyRegistration,
	}
	// Unsized: a hint summed from two caller-sized maps is an allocation
	// size an overflowing sum could set (go/allocation-size-overflow).
	flat := make(map[string]any)
	for nestedKey, canonicalKey := range nestedToCanonical {
		if v, present := nested[nestedKey]; present {
			flat[canonicalKey] = v
		}
	}
	for k, v := range cfg {
		if k == "oauth" {
			continue
		}
		flat[k] = v // top-level keys win over the nested block
	}
	return flat
}

// projectConnoauthOAuth maps the shared connoauth.Config onto the
// gateway's OAuthConfig projection. The scope is rejoined to the
// verbatim space-delimited string the gateway's status and round-trip
// paths expect; the endpoint auth style is mapped back to the
// operator-facing string form.
func projectConnoauthOAuth(c connoauth.Config) OAuthConfig {
	style := OAuthAuthStyleHeader
	if c.EndpointAuthStyle == oauth2.AuthStyleInParams {
		style = OAuthAuthStyleParams
	}
	return OAuthConfig{
		Grant:             c.Grant,
		TokenURL:          c.TokenURL,
		AuthorizationURL:  c.AuthorizationURL,
		ClientID:          c.ClientID,
		ClientSecret:      c.ClientSecret,
		Scope:             strings.Join(c.Scopes, " "),
		Prompt:            c.Prompt,
		EndpointAuthStyle: style,
		Registration:      c.Registration,
		CABundlePEM:       c.CABundlePEM,
		SentTo:            strings.Join(c.SentTo, " "),
	}
}

func getString(cfg map[string]any, key string) string {
	if v, ok := cfg[key].(string); ok {
		return v
	}
	return ""
}

func getStringDefault(cfg map[string]any, key, defaultVal string) string {
	if v, ok := cfg[key].(string); ok && v != "" {
		return v
	}
	return defaultVal
}

func getDuration(cfg map[string]any, key string, defaultVal time.Duration) time.Duration {
	raw, ok := cfg[key]
	if !ok {
		return defaultVal
	}
	switch v := raw.(type) {
	case string:
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	case time.Duration:
		return v
	case int:
		return time.Duration(v) * time.Second
	case int64:
		return time.Duration(v) * time.Second
	case float64:
		return time.Duration(v) * time.Second
	}
	return defaultVal
}
