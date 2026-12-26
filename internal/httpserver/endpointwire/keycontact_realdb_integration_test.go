//go:build integration

package endpointwire

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// An application that knows its customers by the address their key was made
// with goes on knowing them, for a key of the release before and for one made
// now, until a person has the address (#3421).
func TestAnEndpointIsToldTheContactOfAKey_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	keys := apikeystore.NewPostgres(db)
	manager := auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{})
	manager.SetHashedKeySource(keys)
	directory := people.NewResolver(people.NewStore(db))
	signIn := portal.NewAuthenticator(directory.Authenticator(manager, nil))

	value := func(name string) (key, hash string) {
		t.Helper()
		key, err := auth.NewKeyValue()
		require.NoError(t, err)
		sum, err := bcrypt.GenerateFromPassword([]byte(key), bcrypt.MinCost)
		require.NoError(t, err, name)
		return key, string(sum)
	}
	told := func(key string) (email, owner string) {
		t.Helper()
		require.NoError(t, directory.Reload(ctx))
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/endpoints/orders", http.NoBody)
		r.Header.Set("X-API-Key", key)
		caller, err := Authenticator(signIn, Personas{})(r)
		require.NoError(t, err)
		require.NotNil(t, caller)
		u, err := signIn.Authenticate(r)
		require.NoError(t, err)
		return caller.Email, u.Email
	}

	older, hash := value("shop-1")
	_, err := db.Exec(`INSERT INTO api_keys (name, key_hash, key_digest, email, roles) VALUES ('shop-1', $1, $2, 'shop-1@keys.example.com', '["customer"]')`, hash, auth.DigestKey(older))
	require.NoError(t, err)
	newer, hash := value("shop-2")
	require.NoError(t, keys.Create(ctx, apikeystore.Definition{Name: "shop-2", KeyHash: hash, KeyDigest: auth.DigestKey(newer), Email: "shop-2@keys.example.com", Roles: []string{"customer"}}))

	for name, key := range map[string]string{"shop-1": older, "shop-2": newer} {
		email, owner := told(key)
		assert.Equal(t, name+"@keys.example.com", email)
		assert.Equal(t, name+"@apikey.local", owner, "what it makes is its own")
	}

	_, err = db.Exec(`INSERT INTO users (email) VALUES ('shop-1@keys.example.com')`)
	require.NoError(t, err)
	email, _ := told(older)
	assert.Equal(t, "shop-1@apikey.local", email, "the address is a person's now")
	email, _ = told(newer)
	assert.Equal(t, "shop-2@keys.example.com", email)
}
