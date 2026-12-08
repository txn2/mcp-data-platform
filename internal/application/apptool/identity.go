package apptool

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
)

// An application environment's own identity provider and its sessions
// (#2878).
const (
	CmdIdentityProviders      = "identity_providers"
	CmdSetIdentityProvider    = "set_identity_provider"
	CmdRemoveIdentityProvider = "remove_identity_provider"
	CmdSessions               = "sessions"
	CmdEndSessions            = "end_sessions"
)

// IdentityInput is the identity commands' arguments.
type IdentityInput struct {
	Issuer               string   `json:"issuer,omitempty"`
	ClientID             string   `json:"client_id,omitempty"`
	ClientSecret         string   `json:"client_secret,omitempty"`
	Scopes               []string `json:"scopes,omitempty"`
	ClaimSubject         string   `json:"claim_subject,omitempty"`
	ClaimEmail           string   `json:"claim_email,omitempty"`
	ClaimName            string   `json:"claim_name,omitempty"`
	ClaimRoles           string   `json:"claim_roles,omitempty"`
	RequireVerifiedEmail *bool    `json:"require_verified_email,omitempty"`
	SessionSeconds       int      `json:"session_seconds,omitempty"`
	IdleSeconds          int      `json:"idle_seconds,omitempty"`
	SignedOutRedirect    string   `json:"signed_out_redirect,omitempty"`
	Reason               string   `json:"reason,omitempty"`
	SessionID            string   `json:"session_id,omitempty"`
}

func (t *Tool) identity() (appsvc.IdentityManager, error) {
	if t.Service.Identity == nil {
		return nil, &appsvc.RefusedError{Msg: "this deployment signs no one in through an application's own identity provider"}
	}
	return t.Service.Identity, nil
}

func (t *Tool) identityProviders(ctx context.Context, actor application.Actor, in Input) (any, error) {
	m, err := t.identity()
	if err != nil {
		return nil, err
	}
	list, err := m.Providers(ctx, actor, in.Application)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, "identity_providers": list}, nil
}

func (t *Tool) setIdentityProvider(ctx context.Context, actor application.Actor, in Input) (any, error) {
	m, err := t.identity()
	if err != nil {
		return nil, err
	}
	p := appidentity.Provider{
		Environment: in.Environment, Issuer: in.Issuer, ClientID: in.ClientID, ClientSecret: in.ClientSecret, Scopes: in.Scopes,
		ClaimSubject: in.ClaimSubject, ClaimEmail: in.ClaimEmail, ClaimName: in.ClaimName, ClaimRoles: in.ClaimRoles,
		RequireVerifiedEmail: in.RequireVerifiedEmail == nil || *in.RequireVerifiedEmail,
		SessionSeconds:       in.SessionSeconds, IdleSeconds: in.IdleSeconds, SignedOutRedirect: in.SignedOutRedirect,
	}
	res, err := m.Set(ctx, actor, in.Application, p, in.Reason)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	if res.Status == appidentity.StatusAwaitingApproval && actor.Agent {
		// An agent cannot decide it (#2643): a person does, in the portal.
		return nil, &appsvc.RefusedError{Msg: fmt.Sprintf("APPROVAL_REQUIRED: naming environment %s's identity provider waits on a person. "+
			"Request %s is in the portal's Approvals; give the person its id, and call again once it is approved.", in.Environment, res.Approval.ID)}
	}
	return res, nil
}

func (t *Tool) removeIdentityProvider(ctx context.Context, actor application.Actor, in Input) (any, error) {
	m, err := t.identity()
	if err != nil {
		return nil, err
	}
	if err := m.Remove(ctx, actor, in.Application, in.Environment); err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, keyEnvironment: in.Environment, "removed": true}, nil
}

func (t *Tool) sessions(ctx context.Context, actor application.Actor, in Input) (any, error) {
	m, err := t.identity()
	if err != nil {
		return nil, err
	}
	list, err := m.Sessions(ctx, actor, in.Application, in.Environment)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, keyEnvironment: in.Environment, "sessions": list}, nil
}

func (t *Tool) endSessions(ctx context.Context, actor application.Actor, in Input) (any, error) {
	m, err := t.identity()
	if err != nil {
		return nil, err
	}
	n, err := m.EndSession(ctx, actor, in.Application, in.Environment, in.SessionID)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, keyEnvironment: in.Environment, "ended": n}, nil
}

// identityHandlers are the identity commands' handlers.
func (t *Tool) identityHandlers() map[string]handler {
	return map[string]handler{
		CmdIdentityProviders: t.identityProviders, CmdSetIdentityProvider: t.setIdentityProvider,
		CmdRemoveIdentityProvider: t.removeIdentityProvider, CmdSessions: t.sessions, CmdEndSessions: t.endSessions,
	}
}

// identityProperties are the identity commands' schema properties.
func identityProperties() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{keyType: typString, keyDesc: desc} }
	num := func(desc string) map[string]any { return map[string]any{keyType: "integer", keyDesc: desc} }
	return map[string]any{
		"issuer":    str("set_identity_provider: the OpenID Connect provider's issuer address (https), whose discovery document the platform reads."),
		"client_id": str("set_identity_provider: the client the provider registered for this environment."),
		"client_secret": str("set_identity_provider: the stored secret holding the client secret, by name or {{secret:<name>}}; " +
			"its allow_connections must list application_identity. The secret itself is never sent here."),
		"scopes": map[string]any{
			keyType: "array", "items": map[string]any{keyType: typString},
			keyDesc: "set_identity_provider: the scopes asked for; openid email profile when omitted.",
		},
		"claim_subject":          str("set_identity_provider: the claim naming the person; sub when omitted."),
		"claim_email":            str("set_identity_provider: the claim holding the email; email when omitted."),
		"claim_name":             str("set_identity_provider: the claim holding the name; name when omitted."),
		"claim_roles":            str("set_identity_provider: a dotted path to the roles claim, handed to handlers as claims.roles; none when omitted."),
		"require_verified_email": map[string]any{keyType: typBool, keyDesc: "set_identity_provider: refuse a person whose provider has not verified their email; true when omitted."},
		"session_seconds":        num("set_identity_provider: how long a sign-in lasts; 28800 (8 hours) when omitted."),
		"idle_seconds":           num("set_identity_provider: how long a sign-in lasts with no request; 3600 when omitted."),
		"signed_out_redirect":    str("set_identity_provider: the path on the application's address a person is sent to after signing out."),
		"reason":                 str("set_identity_provider, and update with rename_to: why, for the person who approves it when it waits on one."),
		"session_id":             str("end_sessions: the session to end, from sessions; omitted ends every session of the environment."),
	}
}

// identityDescription is the identity commands' part of the description.
const identityDescription = " IDENTITY PROVIDER (#2878): an environment may name its own OpenID Connect provider " +
	"(set_identity_provider environment=<name> issuer client_id client_secret=<stored secret>), so people with no platform " +
	"account sign in on its site environments and page origin (/_auth/app/start) and call its endpoints whose auth_mode is " +
	"application. A handler reads req[\"caller\"] with auth_type application, issuer, subject, email, email_verified, name " +
	"and claims; it never sees a token. They never become platform users and cannot open the portal or call tools. " +
	"Changing who signs people in on an environment only people release into, or an agent doing so outside dev, waits on a " +
	"person in Approvals (APPROVAL_REQUIRED). sessions lists who is signed in; end_sessions ends one (session_id) or all."
