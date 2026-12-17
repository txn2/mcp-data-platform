package apigateway

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/hostlist"
	"github.com/txn2/mcp-data-platform/internal/membudget"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth"
)

// upstreamErrPrefix names this toolkit in every message the shared
// upstream auth and transport policy produces, so an operator whose
// connection save is refused reads "apigateway: ..." and not the name
// of a seam that appears in no configuration file.
const upstreamErrPrefix = "apigateway"

// Authenticator applies a connection's authentication scheme to an
// outbound HTTP request. The implementations and every auth mode live
// in internal/upstreamauth, shared with the platform's other
// HTTP-based connection kinds; this alias keeps the toolkit's own
// vocabulary intact at its call sites.
type Authenticator = upstreamauth.Authenticator

// ErrNeedsReauth is the structured error api_invoke_endpoint surfaces
// when an authorization_code connection's stored refresh token is
// missing, expired beyond refresh_expires_at, or definitively rejected
// by the IdP (RFC 6749 §5.2 invalid_grant on the refresh_token grant).
// Transient failures (network, 5xx, request cancellation) DO NOT
// produce this error.
var ErrNeedsReauth = upstreamauth.ErrNeedsReauth

// NewAuthenticator returns the Authenticator implementation for a
// validated Config.
func NewAuthenticator(c Config) (Authenticator, error) {
	//nolint:wrapcheck // the message already carries this toolkit's prefix; wrapping would state it twice
	return upstreamauth.NewAuthenticator(c.upstream())
}

// upstream projects the toolkit's Config onto the authentication and
// transport slice internal/upstreamauth owns. The toolkit keeps its own
// exported Config — its keys, its defaults, its public API — and this
// is the single place the two are related, so a field added to either
// side has exactly one place to be joined up.
func (c Config) upstream() upstreamauth.Config {
	return upstreamauth.Config{
		Kind:                Kind,
		ErrPrefix:           upstreamErrPrefix,
		ConnectionName:      c.ConnectionName,
		AuthMode:            c.AuthMode,
		Credential:          c.Credential,
		CredentialPlacement: c.CredentialPlacement,
		APIKeyHeader:        c.APIKeyHeader,
		APIKeyParam:         c.APIKeyParam,
		Username:            c.Username,
		Password:            c.Password,
		OAuth2:              c.OAuth2,
		SignedJWT:           c.SignedJWT,
		Google:              c.Google,
		HMAC:                c.HMAC,
		Session:             c.Session,
		ConnectTimeout:      c.ConnectTimeout,
		CallTimeout:         c.CallTimeout,
		MaxConcurrentCalls:  c.MaxConcurrentCalls,
		MaxResponseBytes:    c.MaxResponseBytes,
		StaticHeaders:       c.StaticHeaders,
		MTLSClientCertPEM:   c.MTLSClientCertPEM,
		MTLSClientKeyPEM:    c.MTLSClientKeyPEM,
		TLSCABundlePEM:      c.TLSCABundlePEM,
		IdentityPassthrough: c.IdentityPassthrough,
		SelfDispatch:        c.SelfDispatch,
		TracePropagation:    c.TracePropagation,
		PathSecret:          c.PathSecret,
		Hosts:               c.hosts(),
	}
}

// hosts is the connection's base URL and additional hosts (#3130).
func (c Config) hosts() hostlist.List {
	return hostlist.List{BaseURL: c.BaseURL, Hosts: c.AdditionalHosts, ErrPrefix: upstreamErrPrefix + ": "}
}

// validateAdditionalHosts refuses a list hostlist refuses, and any list on a
// handler=internal connection, which makes no outbound call.
func (c Config) validateAdditionalHosts() error {
	if len(c.AdditionalHosts) > 0 && c.Handler == HandlerInternal {
		return errors.New("apigateway: additional_hosts is not available on a handler=internal connection")
	}
	if err := c.hosts().Validate(); err != nil {
		return fmt.Errorf("apigateway: %w", err)
	}
	return nil
}

// configFromUpstream is the inverse of Config.upstream: it seeds a
// Config with the authentication and transport values Parse read, so
// ParseConfig only has to fill in the keys this toolkit owns. Kept
// beside upstream() because the two must be changed together.
func configFromUpstream(up upstreamauth.Config) Config {
	return Config{
		AuthMode:            up.AuthMode,
		Credential:          up.Credential,
		CredentialPlacement: up.CredentialPlacement,
		APIKeyHeader:        up.APIKeyHeader,
		APIKeyParam:         up.APIKeyParam,
		Username:            up.Username,
		Password:            up.Password,
		OAuth2:              up.OAuth2,
		SignedJWT:           up.SignedJWT,
		Google:              up.Google,
		HMAC:                up.HMAC,
		Session:             up.Session,
		ConnectTimeout:      up.ConnectTimeout,
		CallTimeout:         up.CallTimeout,
		MaxConcurrentCalls:  up.MaxConcurrentCalls,
		MaxResponseBytes:    up.MaxResponseBytes,
		StaticHeaders:       up.StaticHeaders,
		MTLSClientCertPEM:   up.MTLSClientCertPEM,
		MTLSClientKeyPEM:    up.MTLSClientKeyPEM,
		TLSCABundlePEM:      up.TLSCABundlePEM,
		IdentityPassthrough: up.IdentityPassthrough,
		SelfDispatch:        up.SelfDispatch,
		TracePropagation:    up.TracePropagation,
		PathSecret:          up.PathSecret,
	}
}

// newHTTPClient builds the per-connection HTTP client from the shared
// transport policy: the call timeout, the connection's TLS material,
// and a CheckRedirect that refuses 3xx.
func newHTTPClient(cfg Config) *http.Client {
	return upstreamauth.NewHTTPClient(cfg.upstream())
}

// readLimit is the most of a response to read given a configured limit,
// falling back to the default cap when there is none. The one definition
// the buffered call, a page of a walk, and the memory reservation share,
// so the three cannot drift.
func readLimit(limit int64) int64 {
	return upstreamauth.ReadLimit(limit)
}

// readBody reads at most maxBytes of an upstream response, reporting
// whether it was cut short.
func readBody(r io.Reader, maxBytes int64) (body []byte, truncated bool, err error) {
	//nolint:wrapcheck // the message already carries this toolkit's prefix
	return upstreamauth.ReadBody(upstreamErrPrefix, r, maxBytes)
}

// reserveBodyBudget reserves the worst-case buffer for one response
// against the shared in-flight budget, returning the amount to release
// and whether the reservation was granted.
func reserveBodyBudget(b *membudget.Budget, contentLength, readCap int64) (reserved int64, ok bool) {
	return upstreamauth.ReserveBodyBudget(b, contentLength, readCap)
}
