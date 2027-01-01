package connsecretref

import (
	"context"
	"errors"
	"fmt"
	"testing"

	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
	s3kit "github.com/txn2/mcp-data-platform/pkg/toolkits/s3"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/sessionlogin"
)

func TestAllowed(t *testing.T) {
	cc := map[string]any{"auth_mode": "oauth", "oauth_grant": "client_credentials"}
	ac := map[string]any{"auth_mode": "oauth", "oauth_grant": "authorization_code"}
	legacy := map[string]any{"auth_mode": "oauth2_client_credentials"}
	pw := map[string]any{"auth_mode": "oauth", "oauth_grant": "password"}
	cases := []struct {
		kind string
		cfg  map[string]any
		path string
		want bool
	}{
		{"api", nil, "credential", true},
		{"graphql", nil, "password", true},
		{"api", nil, "session_login_body", true},
		{"api", nil, "session_login_secret", true},
		{"api", nil, "aws_secret_access_key", true},
		{"graphql", nil, "aws_secret_access_key", true},
		{"mcp", nil, "aws_secret_access_key", false},
		{"api", nil, "aws_access_key_id", false},
		{"api", nil, "static_headers.X-Sub", true},
		{"api", nil, "session_login_headers.X-Key", true},
		{"api", nil, "static_headers", false},
		{"api", nil, "static_headers.a.b", false},
		{"api", nil, "base_url", false},
		{"api", cc, "oauth_client_secret", true},
		{"api", legacy, "oauth_client_id", true},
		{"api", ac, "oauth_client_secret", true},
		{"api", ac, "oauth_client_id", true},
		{"graphql", ac, "oauth_client_secret", true},
		{"mcp", ac, "oauth_client_id", true},
		{"api", map[string]any{"auth_mode": "oauth2_authorization_code"}, "oauth_client_secret", true},
		{"api", ac, "oauth_client_secret.x", false},
		{"api", ac, "oauth_password", false},
		{"api", map[string]any{"auth_mode": "bearer"}, "oauth_client_secret", false},
		{"api", pw, "oauth_password", true},
		{"graphql", pw, "oauth_username", true},
		{"api", pw, "oauth_client_secret", true},
		{"api", pw, "oauth_password.x", false},
		{"api", cc, "oauth_password", false},
		{"mcp", pw, "oauth_password", false},
		{"mcp", pw, "oauth_client_secret", false},
		{"mcp", nil, "credential", true},
		{"mcp", cc, "oauth_client_secret", true},
		{"mcp", nil, "static_headers.X", false},
		{"trino", nil, "password", true},
		{"trino", nil, "user", false},
		{"s3", nil, "access_key_id", true},
		{"s3", nil, "secret_access_key", true},
		{"s3", nil, "session_token", true},
		{"s3", nil, "endpoint", false},
		{"s3", nil, "access_key_id.x", false},
		{"appdb", nil, "password", true},
		{"appdb", nil, "persona_role_passwords.analyst", true},
		{"appdb", nil, "persona_role_passwords", false},
		{"appdb", nil, "persona_role_passwords.a.b", false},
		{"appdb", nil, "persona_roles.analyst", false},
		{"appdb", nil, "user", false},
		{"ftp", nil, "token", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, Allowed(tc.kind, tc.cfg, tc.path), "%s %s", tc.kind, tc.path)
	}
	assert.Contains(t, Fields("api"), "static_headers")
	assert.Contains(t, Fields("api"), "oauth_username and oauth_password")
	assert.Contains(t, Fields("mcp"), "credential, and oauth_client_id")
	assert.Equal(t, "password", Fields("trino"))
	assert.Equal(t, "password and the values of persona_role_passwords", Fields("appdb"))
	assert.Equal(t, "access_key_id, secret_access_key and session_token", Fields("s3"))
	assert.Equal(t, "none of a ftp connection's fields", Fields("ftp"))
	assert.Contains(t, Fields("api"), "client_credentials and authorization_code grants")
}

// TestFilledFor holds the save check and every fill to one connection name:
// an mcp connection's connection_name when it sets one, else its own name.
func TestFilledFor(t *testing.T) {
	assert.Equal(t, "crm", FilledFor("api", "crm", map[string]any{"connection_name": "other"}))
	assert.Equal(t, "vendor", FilledFor("mcp", "inst", map[string]any{"connection_name": "vendor"}))
	assert.Equal(t, "inst", FilledFor("mcp", "inst", map[string]any{"connection_name": ""}))
	assert.Equal(t, "inst", FilledFor("mcp", "inst", nil))
}

// TestKeysAreTheOnesTheKindsRead pins the spelling of every key Allowed
// names to the key internal/upstreamauth parses, so a rename in one cannot
// leave the save check approving a field nothing fills.
func TestKeysAreTheOnesTheKindsRead(t *testing.T) {
	c, err := upstreamauth.Parse("api", "apigateway", "https://h.example.com", map[string]any{
		keyAuthMode: "basic", keyCredential: "c", keyUsername: "u", keyPassword: "p", keyPathSecret: "s",
		keyStaticHeaders: map[string]any{"X-A": "v"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "u", "p", "s", "v"}, []string{c.Credential, c.Username, c.Password, c.PathSecret, c.StaticHeaders["X-A"]})
	s := sessionlogin.Parse("https://h.example.com", map[string]any{
		sessionlogin.ConfigKeyLoginBody: "b", sessionlogin.ConfigKeyLoginSecret: "s", sessionlogin.ConfigKeyLoginHeaders: map[string]any{"X": "h"},
	})
	assert.Equal(t, []string{"b", "s", "h"}, []string{s.LoginBody, s.Secret, s.LoginHeaders["X"]})
}

// scopes is a store that knows two secrets: one usable by connection
// "vendor", one limited to a persona.
type scopes map[string]secretstore.Secret

func (s scopes) Get(_ context.Context, name string) (secretstore.Secret, error) {
	if name == "down" {
		return secretstore.Secret{}, errors.New("database down")
	}
	sec, ok := s[name]
	if !ok {
		return secretstore.Secret{}, secretstore.ErrNotFound
	}
	return sec, nil
}

func (s scopes) Waiting(context.Context) ([]string, error) {
	if _, down := s["down"]; down {
		return nil, errors.New("database down")
	}
	var out []string
	for name, sec := range s {
		if sec.Waiting {
			out = append(out, name)
		}
	}
	return out, nil
}

var known = scopes{
	"vendor-token": {Name: "vendor-token", AllowConnections: []string{"vendor"}},
	"finance-only": {Name: "finance-only", AllowConnections: []string{"vendor"}, AllowPersonas: []string{"finance"}},
	"seed":         {Name: "seed", AllowConnections: []string{"instance"}, Kind: secretstore.KindTOTP, Waiting: true},
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	require.NoError(t, Check(ctx, known, "api", "vendor", map[string]any{"base_url": "https://x"}), "no reference, nothing to check")
	require.NoError(t, Check(ctx, known, "api", "vendor", map[string]any{
		"credential": "{{secret:vendor-token}}", "static_headers": map[string]string{"X-K": "{{secret:vendor-token}}"},
	}))
	// An mcp connection is addressed by its connection_name.
	require.NoError(t, Check(ctx, known, "mcp", "instance", map[string]any{"credential": "{{secret:vendor-token}}", "connection_name": "vendor"}))

	for name, c := range map[string]struct {
		scopes Scopes
		kind   string
		cfg    map[string]any
		want   string
	}{
		"out of scope":                   {known, "mcp", map[string]any{"credential": "{{secret:vendor-token}}"}, `may not be used by connection "instance"`},
		"missing":                        {known, "api", map[string]any{"credential": "{{secret:nope}}"}, `which does not exist; create it under Admin > Secrets with "instance"`},
		"personas":                       {known, "mcp", map[string]any{"credential": "{{secret:finance-only}}", "connection_name": "vendor"}, "clear its allow_personas"},
		"unreadable":                     {known, "api", map[string]any{"credential": "{{secret:down}}"}, "could not be read"},
		"no store":                       {nil, "api", map[string]any{"credential": "{{secret:vendor-token}}"}, "not available on this deployment"},
		"malformed":                      {known, "api", map[string]any{"credential": "{{secret:Bad}}"}, "not {{secret:<name>}}"},
		"one-time code":                  {known, "api", map[string]any{"credential": "{{totp:vendor-token}}"}, "filled only in an api call's request"},
		"an authenticator's seed":        {known, "api", map[string]any{"credential": "{{secret:seed}}"}, "names a value secret"},
		"unfilled field":                 {known, "api", map[string]any{"base_url": "https://x/{{secret:vendor-token}}"}, "field base_url names a stored secret"},
		"a list entry":                   {known, "api", map[string]any{"scopes": []any{"{{secret:vendor-token}}"}}, "field scopes[0] names a stored secret"},
		"a trino field it does not fill": {known, "trino", map[string]any{"host": "{{secret:vendor-token}}"}, "may be named in password"},
		"a trino password out of scope":  {known, "trino", map[string]any{"password": "{{secret:vendor-token}}"}, `may not be used by connection "instance"`},
	} {
		err := Check(ctx, c.scopes, c.kind, "instance", c.cfg)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), c.want, name)
	}
}

func TestDropCarriedSessionSecret(t *testing.T) {
	body := `{"t":"{{secret:pat}}"}`
	cfg := map[string]any{sessionlogin.ConfigKeyLoginSecret: "[REDACTED]", sessionlogin.ConfigKeyLoginBody: body}
	DropCarriedSessionSecret(cfg, "[REDACTED]")
	assert.NotContains(t, cfg, sessionlogin.ConfigKeyLoginSecret)

	kept := map[string]any{sessionlogin.ConfigKeyLoginSecret: "[REDACTED]", sessionlogin.ConfigKeyLoginBody: `{"t":"{{secret}}"}`}
	DropCarriedSessionSecret(kept, "[REDACTED]")
	assert.Contains(t, kept, sessionlogin.ConfigKeyLoginSecret, "a body that still writes it keeps it")

	typed := map[string]any{sessionlogin.ConfigKeyLoginSecret: "typed", sessionlogin.ConfigKeyLoginBody: body}
	DropCarriedSessionSecret(typed, "[REDACTED]")
	assert.Contains(t, typed, sessionlogin.ConfigKeyLoginSecret, "a typed value is left for validation")
}

func TestNamesStoredSecret(t *testing.T) {
	assert.True(t, NamesStoredSecret("{{secret:pat}}"))
	assert.False(t, NamesStoredSecret("Bearer {{secret:pat}}"))
	assert.False(t, NamesStoredSecret(42))
}

// TestBuiltKeysAreTheOnesTheToolkitsFill pins the keys the save check lets a
// trino or s3 connection name a secret in to the keys those toolkits fill
// as they build their client (#1806).
func TestBuiltKeysAreTheOnesTheToolkitsFill(t *testing.T) {
	for kind, keys := range map[string][]string{kindTrino: trinokit.SecretKeys, kindS3: s3kit.SecretKeys, kindPG: postgreskit.SecretKeys} {
		assert.Len(t, builtKeys[kind], len(keys), kind)
		for _, k := range keys {
			assert.True(t, builtKeys[kind][k], "%s %s", kind, k)
		}
	}
}

// TestNames (#3158) lists the secrets a configuration names and nothing else
// it holds: a credential typed into a field is never answered.
func TestNames(t *testing.T) {
	got := Names(map[string]any{
		"credential": "{{secret:vendor-token}}", "password": "typed-credential",
		"static_headers": map[string]any{"X-A": "Key {{secret:header-key}}", "X-B": "{{secret:vendor-token}}"},
		"scopes":         []any{"{{totp:vendor-code}}"},
	})
	assert.ElementsMatch(t, []string{"vendor-token", "header-key", "totp:vendor-code"}, got)
	assert.Equal(t, []string{}, Names(nil))
}

// failingScopes cannot say which secrets wait.
type failingScopes struct{ scopes }

func (failingScopes) Waiting(context.Context) ([]string, error) { return nil, errors.New("down") }

func TestWaits(t *testing.T) {
	ctx := context.Background()
	cfg := map[string]any{
		"username": "{{secret:ship-user}}", "password": "{{secret:ship-key}}",
		"static_headers": map[string]any{"X-Key": "{{secret:known}}"}, keyGoogleKey: "google-key",
	}
	w, err := ReadWaits(ctx, scopes{
		"ship-key": {Name: "ship-key", Waiting: true}, "ship-user": {Name: "ship-user", Waiting: true},
		"google-key": {Name: "google-key", Waiting: true}, "known": {Name: "known"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ship-key", "ship-user", "google-key"}, w.For(cfg), "in the order the configuration's fields give")
	assert.Equal(t, []string{}, w.For(map[string]any{"password": "{{secret:known}}"}))
	assert.Equal(t, []string{}, w.For(map[string]any{"password": "typed"}))

	none, err := ReadWaits(ctx, nil)
	require.NoError(t, err, "without a store of secrets nothing waits")
	assert.Equal(t, []string{}, none.For(cfg))
	_, err = ReadWaits(ctx, failingScopes{})
	require.ErrorContains(t, err, "which secrets wait for a value")
}

// TestNotTested is what a test of a connection answers while secrets it names
// have no value (#3199).
func TestNotTested(t *testing.T) {
	assert.Empty(t, NotTested(nil))
	assert.Equal(t, "Not tested: ship-key has no value yet", NotTested([]string{"ship-key"}))
	assert.Equal(t, "Not tested: a, b and c have no value yet", NotTested([]string{"a", "b", "c"}))

	wrapped := fmt.Errorf("gateway: upstream %q: %w", "crm", &secretref.WaitingError{Secret: "crm-key", Connection: "crm"})
	assert.Equal(t, "Not tested: crm-key has no value yet", NotTestedFor(wrapped))
	assert.Empty(t, NotTestedFor(errors.New("connection refused")))
}

// TestGoogleKeySecretIsTheFieldTheAuthReads pins the one field that names a
// secret without a placeholder to its spelling in the code that reads it.
func TestGoogleKeySecretIsTheFieldTheAuthReads(t *testing.T) {
	c, err := upstreamauth.Parse("api", "apigateway", "https://h.example.com", map[string]any{
		keyAuthMode: "oauth", "oauth_grant": "jwt_bearer", keyGoogleKey: "google-key",
		"oauth_scope": "https://www.googleapis.com/auth/cloud-platform",
	})
	require.NoError(t, err)
	assert.Equal(t, "google-key", c.Google.Secret)
}
