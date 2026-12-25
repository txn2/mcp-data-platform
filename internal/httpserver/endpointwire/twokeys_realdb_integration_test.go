//go:build integration

package endpointwire

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// A key made in the portal and a key of the configuration file have the same
// name. Each signs in with its own value, and the access is of the one that was
// given it, on an endpoint and on an automation (#3421).
func TestTwoKeysOfOneName_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	keys := apikeystore.NewPostgres(db)
	manager := auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{Keys: []auth.APIKey{{Key: "file-value", Name: "till", Roles: []string{"analyst"}}}})
	manager.SetHashedKeySource(keys)
	signIn := portal.NewAuthenticator(manager)
	bindings, grants := epstore.New(db), scriptgrant.NewPostgres(db)
	var scriptID string
	require.NoError(t, db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ('stock', 'jane@example.com') RETURNING id::text`).Scan(&scriptID))

	makeKey := func() string {
		t.Helper()
		value, err := auth.NewKeyValue()
		require.NoError(t, err)
		hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.MinCost)
		require.NoError(t, err)
		require.NoError(t, keys.Create(ctx, apikeystore.Definition{Name: "till", KeyHash: string(hash), KeyDigest: auth.DigestKey(value), Roles: []string{"analyst"}}))
		return value
	}
	// reaches is what a request with the key's value may do.
	reaches := func(value string) (endpoint, automation bool) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/endpoints/stock", http.NoBody)
		r.Header.Set("X-API-Key", value)
		caller, err := Authenticator(signIn, Personas{})(r)
		require.NoError(t, err)
		require.NotNil(t, caller)
		b, err := bindings.GetByName(ctx, "stock")
		require.NoError(t, err)
		endpoint = b.Admits(epbinding.Caller{APIKey: caller.KeyName, APIKeyID: caller.APIKeyID})

		user, err := signIn.Authenticate(r)
		require.NoError(t, err)
		id := scripthttp.PortalIdentityOf(func([]string) bool { return false }, nil)(r.WithContext(portal.ContextWithUser(ctx, user)))
		automation, err = grants.Allows(ctx, scriptID, scriptgrant.Caller{UserID: id.UserID, KeyID: id.APIKeyID, Roles: id.Roles})
		require.NoError(t, err)
		return endpoint, automation
	}
	give := func() {
		t.Helper()
		require.NoError(t, grants.Add(ctx, scriptgrant.Grant{ScriptID: scriptID, Kind: scriptgrant.KindAPIKey, Principal: "till"}))
		_, err := db.Exec(`UPDATE script_endpoints SET callers = $1 WHERE name = 'stock'`, pq.Array([]string{"api_key:till"}))
		require.NoError(t, err)
	}
	has := func(value string, want bool, why string) {
		t.Helper()
		endpoint, automation := reaches(value)
		assert.Equal(t, want, endpoint, "endpoint: %s", why)
		assert.Equal(t, want, automation, "automation: %s", why)
	}
	_, err := db.Exec(`INSERT INTO script_endpoints (script_id, name, methods, auth_mode, timeout_seconds, max_memory_bytes, max_body_bytes, rate_limit, caller_rate_limit)
		VALUES ($1, 'stock', '{GET}', 'authenticated', 10, 1048576, 1024, 10, 10)`, scriptID)
	require.NoError(t, err)

	inPortal := makeKey()
	give()
	has(inPortal, true, "the portal's key was given access")
	has("file-value", false, "the file's key was not")

	before, err := bindings.Stamp(ctx, "stock")
	require.NoError(t, err)
	require.NoError(t, keys.Delete(ctx, "till"))
	has("file-value", false, "the file's key does not take over what the deleted key had")
	after, err := bindings.Stamp(ctx, "stock")
	require.NoError(t, err)
	assert.True(t, after.Binding.After(before.Binding), "each replica learns that the endpoint it holds has changed")

	give()
	has("file-value", true, "alone, the file's key is given access itself")
	has(makeKey(), false, "a key made later in the portal has none of it")
}
