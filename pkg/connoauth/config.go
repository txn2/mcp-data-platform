package connoauth

import "golang.org/x/oauth2"

// Config carries the per-connection OAuth 2.1 settings required by
// the authorization_code flow. Built by callers (admin handler /
// toolkit Authenticator) from their respective per-kind connection
// config schemas — connoauth itself is kind-agnostic.
//
// SECURITY: Config carries the client secret in memory; do not log
// it. The Source's error returns are sanitized to keep secret
// material out of model/log output (see source.go:tokenFetchError).
type Config struct {
	// Grant is the OAuth flow the connection uses. One of
	// `authorization_code` (browser-driven, refresh-token-persisting),
	// `client_credentials` (machine-to-machine) or `jwt_bearer` (a
	// signed assertion exchanged at the token endpoint). Surfaced through
	// Status so the admin UI can adapt its prompts. The Source itself
	// uses the value only for status reporting — refresh-token
	// exchanges are identical for both grants once the initial token
	// has been persisted.
	Grant string
	// AuthorizationURL is the IdP's authorization endpoint (where the
	// operator's browser is sent to sign in). Used only by the admin
	// handler's authorization-URL builder, not by this package's
	// token operations, but kept here so a single Config value carries
	// every field the flow needs.
	AuthorizationURL string
	// TokenURL is the IdP's token endpoint. Used by both the initial
	// code→token exchange and every silent refresh.
	TokenURL string
	// ClientID identifies the platform's registration with the IdP.
	ClientID string
	// ClientSecret is the matching credential. Stored encrypted in
	// connection_instances; decrypted by the connection-store layer
	// before reaching this struct.
	ClientSecret string
	// Scopes is the space-delimited list of OAuth scopes negotiated
	// with the IdP. Operators of Keycloak/Auth0/Okta typically need
	// `offline_access` (or vendor equivalent) for the IdP to issue a
	// refresh token at all.
	Scopes []string
	// EndpointAuthStyle selects how the client credentials reach the
	// token endpoint. Defaults to AuthStyleInHeader (HTTP Basic) per
	// OAuth 2.1's recommended style; AuthStyleInParams sends them in
	// the form body (some legacy IdPs require this).
	EndpointAuthStyle oauth2.AuthStyle
	// Prompt is the optional OIDC `prompt` parameter
	// (RFC OIDC §3.1.2.1). Common values: empty (default), "login",
	// "consent", "select_account". Pure-OAuth providers that don't
	// recognize it should leave this empty so the IdP doesn't reject
	// the authorize request with invalid_request.
	Prompt string
	// PKCEOff signs in without PKCE: no code_challenge on the authorization
	// request and no code_verifier on the exchange. Only for a provider that
	// refuses PKCE from a web app (#3238). It is named for the exception so
	// the zero Config keeps PKCE.
	PKCEOff bool
	// CABundlePEM is an optional PEM bundle of root CAs added to the
	// trust store used for credential-bearing POSTs to the IdP's
	// token endpoint (both initial exchange and refresh). Required
	// only when the IdP's TLS certificate is signed by a private CA
	// not present in the host's default cert store. Public CAs are
	// always trusted; the bundle is appended, not substituted.
	// Empty is the common case (public IdPs like Auth0, Okta, and
	// public Keycloak deployments).
	CABundlePEM string
	// SecretsFor is the connection a ClientID or ClientSecret naming a
	// stored secret ({{secret:<name>}}, #3016) is filled for: the name the
	// secret's allowed connections list (connsecretref.FilledFor). The
	// values are read as each token request is made and never kept here;
	// a Config naming a stored secret with SecretsFor empty is refused
	// before any request, so a placeholder is never sent as written.
	SecretsFor string
	// Registration is the record of a client the platform registered itself
	// (#3249), nil for one an administrator entered. Its addresses came from a
	// server's metadata, so a request to them dials through the egress guard,
	// and that server's text is never repeated.
	Registration *Registration
	// SentTo are the addresses the access token is sent to: the connection's
	// own, and any other host its calls may go to. They are part of the place
	// a sign-in belongs to (Place).
	SentTo []string
}
