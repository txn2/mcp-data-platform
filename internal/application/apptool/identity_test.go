package apptool

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
)

// fakeIdentity records what the identity commands asked of the manager.
type fakeIdentity struct {
	set     []appidentity.Provider
	waits   bool
	removed []string
	ended   []string
}

func (f *fakeIdentity) Set(_ context.Context, _ application.Actor, _ string, p appidentity.Provider, _ string) (*appidentity.SetResult, error) {
	f.set = append(f.set, p)
	if f.waits {
		return &appidentity.SetResult{Provider: &p, Status: appidentity.StatusAwaitingApproval, Approval: &approval.Request{ID: "apr_9"}}, nil
	}
	return &appidentity.SetResult{Provider: &p, Status: appidentity.StatusSaved}, nil
}

func (f *fakeIdentity) Remove(_ context.Context, _ application.Actor, _, env string) error {
	f.removed = append(f.removed, env)
	return nil
}

func (*fakeIdentity) Providers(context.Context, application.Actor, string) ([]appidentity.Provider, error) {
	return []appidentity.Provider{{Environment: "dev", Issuer: "https://idp.example", ClientSecret: "partner-oidc"}}, nil
}

func (*fakeIdentity) Sessions(context.Context, application.Actor, string, string) ([]appidentity.Session, error) {
	return []appidentity.Session{{ID: "as_1", Subject: "u-1"}}, nil
}

func (f *fakeIdentity) EndSession(_ context.Context, _ application.Actor, _, _, id string) (int, error) {
	f.ended = append(f.ended, id)
	return 1, nil
}

func (*fakeIdentity) SessionCounts(context.Context, application.Actor, string) (map[string]int, error) {
	return map[string]int{"dev": 1}, nil
}

// #2878: an application environment's identity provider and its sessions
// through manage_application.
func TestTool_IdentityProvider(t *testing.T) {
	id := &fakeIdentity{}
	tool := &Tool{Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}, Identity: id}}
	cs := session(t, tool, pcFor("owner@example.com", false))

	text, isErr := call(t, cs, map[string]any{
		"command": "set_identity_provider", "application": "partner", "environment": "dev", "issuer": "https://idp.example",
		"client_id": "partner-dev", "client_secret": "{{secret:partner-oidc}}", "scopes": []string{"openid", "email"},
		"claim_roles": "realm_access.roles", "require_verified_email": false, "session_seconds": 7200, "idle_seconds": 600,
	})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"status":"saved"`)
	require.Len(t, id.set, 1)
	assert.Equal(t, appidentity.Provider{
		Environment: "dev", Issuer: "https://idp.example", ClientID: "partner-dev", ClientSecret: "{{secret:partner-oidc}}",
		Scopes: []string{"openid", "email"}, ClaimRoles: "realm_access.roles", SessionSeconds: 7200, IdleSeconds: 600,
	}, id.set[0])

	id.waits = true
	text, isErr = call(t, cs, map[string]any{"command": "set_identity_provider", "application": "partner", "environment": "prod", "issuer": "https://idp.example", "client_id": "c", "client_secret": "s"})
	require.True(t, isErr, "an agent's change that waits is APPROVAL_REQUIRED")
	assert.Contains(t, text, "APPROVAL_REQUIRED")
	assert.Contains(t, text, "apr_9")
	assert.True(t, id.set[1].RequireVerifiedEmail, "a verified email is required unless said otherwise")

	text, isErr = call(t, cs, map[string]any{"command": "identity_providers", "application": "partner"})
	require.False(t, isErr, text)
	assert.Contains(t, text, "partner-oidc")
	text, isErr = call(t, cs, map[string]any{"command": "sessions", "application": "partner", "environment": "dev"})
	require.False(t, isErr, text)
	assert.Contains(t, text, "as_1")
	text, isErr = call(t, cs, map[string]any{"command": "end_sessions", "application": "partner", "environment": "dev", "session_id": "as_1"})
	require.False(t, isErr, text)
	assert.Equal(t, []string{"as_1"}, id.ended)
	text, isErr = call(t, cs, map[string]any{"command": "remove_identity_provider", "application": "partner", "environment": "dev"})
	require.False(t, isErr, text)
	assert.Equal(t, []string{"dev"}, id.removed)
}

func TestTool_IdentityWithNoService(t *testing.T) {
	tool := &Tool{Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}}}
	cs := session(t, tool, pcFor("owner@example.com", false))
	for _, cmd := range []string{"identity_providers", "set_identity_provider", "remove_identity_provider", "sessions", "end_sessions"} {
		text, isErr := call(t, cs, map[string]any{"command": cmd, "application": "partner", "environment": "dev"})
		assert.True(t, isErr, cmd)
		assert.Contains(t, text, "signs no one in", cmd)
	}
}
