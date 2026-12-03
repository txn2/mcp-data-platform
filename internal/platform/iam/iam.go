// Package iam builds the platform's authentication and authorization identity
// layer: the authenticator chain (NewIdentity), the persona authorizer
// (NewAuthorizer), and the role-to-persona membership resolver
// (PersonasForRoles) that persona-scoped surfaces read a caller's memberships
// through.
//
// Constructors take an explicit Input rather than the platform config, so the
// layer can be built and tested on its own. The package must not import
// pkg/platform: the auth config types live there, so importing it would create a
// cycle. Callers translate their config into Input at the boundary.
package iam

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// PersonasForRoles returns the resolver that answers which personas a caller
// BELONGS TO, given their roles. It is distinct from the single resolved persona
// a request acts as: surfaces whose visibility rule is membership (managed
// resources, prompt completion, discovery) scope on this set.
func PersonasForRoles(pr *persona.Registry) middleware.PersonasForRoles {
	return func(roles []string) []string {
		// Every persona the roles grant, whatever personas.combine says, and
		// the ones assigned in the platform (#2269, #2882).
		var names []string
		for _, per := range pr.HeldForRolesIf(roles, persona.CombineAll) {
			names = append(names, per.Name)
		}
		return names
	}
}

// Authority returns what a request presenting roles acts as: the persona the
// authorizer resolves them to, and whether that persona is the
// administrator's, which isAdmin decides from its name (the registry's
// IsAdminName, so an external persona carrying the name is not, #2257). It is
// how work the platform does on a person's behalf outside a request, a
// managed-script run's library write (#2080), is held to the authority that
// person's own request would have. Nil without an authorizer.
func Authority(authz middleware.Authorizer, isAdmin func(name string) bool) func(roles []string) (name string, admin bool) {
	if authz == nil {
		return nil
	}
	return func(roles []string) (string, bool) {
		// The persona does not depend on the tool or connection asked for;
		// the authorizer names it whether or not it would allow the call.
		_, name, _ := authz.IsAuthorized(context.Background(), "", roles, "", "")
		return name, name != "" && isAdmin != nil && isAdmin(name)
	}
}

// Input holds the values NewIdentity and NewAuthorizer need. Callers build it
// from their own config, keeping platform config types out of this package.
type Input struct {
	// OAuthEnabled gates the OAuth JWT authenticator (for tokens issued by our
	// own OAuth server). It is only added when a signing key is also present.
	OAuthEnabled bool
	OAuthJWT     auth.OAuthJWTConfig

	// OIDCEnabled gates the OIDC authenticator (for tokens from an external IdP).
	OIDCEnabled bool
	OIDC        auth.OIDCConfig

	// APIKeysEnabled gates the API key authenticator.
	APIKeysEnabled bool
	APIKeys        []auth.APIKey

	// AllowAnonymous permits unauthenticated access through the chained
	// authenticator; ignored when no authenticators are configured (noop).
	AllowAnonymous bool

	// Authorizer inputs.
	PersonaRegistry *persona.Registry
	RoleClaimPath   string
	RolePrefix      string
	OIDCToPersona   map[string]string
}

// Identity is the authenticator half of the identity layer.
type Identity struct {
	// Authenticator is the assembled authenticator (a chain, or a noop when
	// nothing is configured).
	Authenticator middleware.Authenticator
	// APIKeyAuth is the API key authenticator when API keys are enabled, or nil.
	// The caller keeps it so DB-backed keys can be appended after startup.
	APIKeyAuth *auth.APIKeyAuthenticator
}

// NewIdentity builds the authenticator chain from in. Authenticators are ordered
// OAuth JWT → OIDC → API key so a token issued by our own OAuth server is
// checked first; when none are configured a permissive noop is returned.
func NewIdentity(in Input) (Identity, error) {
	var authenticators []middleware.Authenticator

	// OAuth JWT authenticator, checked first: tokens from our OAuth server use it.
	if in.OAuthEnabled && len(in.OAuthJWT.SigningKey) > 0 {
		oauthAuth, err := auth.NewOAuthJWTAuthenticator(in.OAuthJWT)
		if err != nil {
			return Identity{}, fmt.Errorf("creating OAuth JWT authenticator: %w", err)
		}
		authenticators = append(authenticators, oauthAuth)
	}

	// OIDC authenticator, for tokens from external IdPs (e.g. Keycloak).
	if in.OIDCEnabled {
		oidcAuth, err := auth.NewOIDCAuthenticator(in.OIDC)
		if err != nil {
			return Identity{}, fmt.Errorf("creating OIDC authenticator: %w", err)
		}
		authenticators = append(authenticators, oidcAuth)
	}

	// API key authenticator.
	var apiKeyAuth *auth.APIKeyAuthenticator
	if in.APIKeysEnabled {
		apiKeyAuth = auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{Keys: in.APIKeys})
		authenticators = append(authenticators, apiKeyAuth)
	}

	// No authenticators configured: noop identity. It carries the same
	// RoleAnonymous the allowed-anonymous fallback does, so the two
	// unidentified-caller shapes are granted access the same way — by a persona
	// naming that role — rather than one of them being a special case. Without a
	// persona that lists it, this identity maps to none and reaches nothing.
	if len(authenticators) == 0 {
		return Identity{
			Authenticator: &middleware.NoopAuthenticator{
				DefaultUserID: "anonymous",
				DefaultRoles:  []string{auth.RoleAnonymous},
			},
		}, nil
	}

	return Identity{
		Authenticator: auth.NewChainedAuthenticator(
			auth.ChainedAuthConfig{AllowAnonymous: in.AllowAnonymous, Observe: recordAttempt},
			authenticators...,
		),
		APIKeyAuth: apiKeyAuth,
	}, nil
}

// NewAuthorizer builds the persona-based authorizer from in. It is independent
// of NewIdentity so a caller can override one without constructing the other.
func NewAuthorizer(in Input) middleware.Authorizer {
	mapper := &persona.OIDCRoleMapper{
		ClaimPath:      in.RoleClaimPath,
		RolePrefix:     in.RolePrefix,
		PersonaMapping: in.OIDCToPersona,
		Registry:       in.PersonaRegistry,
	}
	return persona.NewAuthorizer(in.PersonaRegistry, mapper)
}

// recordAttempt counts one credential validation in auth_attempts_total
// (#1898), on the recorder the observability layer installed.
func recordAttempt(ctx context.Context, method, result, reason string) {
	opsobs.Metrics().RecordAuthAttempt(ctx, method, result, reason)
}
