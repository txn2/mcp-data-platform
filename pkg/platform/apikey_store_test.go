package platform

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// TestLoadDBAPIKeys_AKeysPersonaIsRegisteredWithIt: the platform's
// authenticator reads a key whose role no registered persona answers to, and
// the persona stored for it is in the registry every surface resolves from.
func TestLoadDBAPIKeys_AKeysPersonaIsRegisteredWithIt(t *testing.T) {
	p := &Platform{
		config:          &Config{},
		personaRegistry: persona.NewRegistry(),
		personaStore: &mockPersonaStoreForTest{defs: []personastore.Definition{
			{Name: "analysts", DisplayName: "Analysts", Roles: []string{"analyst"}, ToolsAllow: []string{"search"}},
		}},
		apiKeyStore: fakeAPIKeyStore{},
		apiKeyAuth:  auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{}),
	}
	p.loadDBAPIKeys()

	if keys := p.apiKeyAuth.ListKeys(); len(keys) != 1 || keys[0].Name != "db-key" {
		t.Fatalf("the authenticator holds %+v; want the stored db-key", keys)
	}
	if got, ok := p.personaRegistry.GetForRoles([]string{"analyst"}); !ok || got.Name != "analysts" {
		t.Errorf("the key's role resolves to %+v; want the stored persona", got)
	}

	// A platform with no registry has no persona to re-read, and keeps its keys.
	p.personaRegistry = nil
	keys, err := keysWithPersonas(p).HashedKeys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Errorf("with no registry the store answered %d keys, %v; want 1", len(keys), err)
	}
}
