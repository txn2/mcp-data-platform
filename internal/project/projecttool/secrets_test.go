package projecttool

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
)

// secretsOf answers an administrator one secret by name and anyone else a
// count, failing for project "broken".
type secretsOf struct{ broken string }

func (s secretsOf) Of(_ context.Context, actor project.Actor, id string, _ bool) (*projectsecret.View, error) {
	if id == s.broken {
		return nil, errors.New("the project's secrets could not be read")
	}
	if !actor.Admin {
		return &projectsecret.View{Named: []projectsecret.Secret{}, Hidden: 1}, nil
	}
	return &projectsecret.View{Named: []projectsecret.Secret{{
		Name: "registrar-login", Kind: "totp", AllowConnections: []string{"registrar"}, AllowPersonas: []string{}, Linked: true,
		Reasons: []projectsecret.Reason{{Why: projectsecret.WhyLinked, Text: "Linked by an administrator"}},
	}}}, nil
}

// TestSecretsThroughTheTool (#3158): get answers the project's secrets beside
// everything it answered before, and an administrator alone links one, named
// in kind and item or in items.
func TestSecretsThroughTheTool(t *testing.T) {
	tool, repo := newTool(t)
	tool.Secrets = secretsOf{}
	tool.PortalBase = "https://platform.example.com"
	priya := client(t, tool, project.Actor{Email: "priya@example.com"})
	admin := client(t, tool, project.Actor{Email: "admin@example.com", Admin: true})
	made, text, failed := call(t, priya, map[string]any{"command": "create", "name": "Acme"})
	require.False(t, failed, text)
	id, _ := made["id"].(string)

	for _, args := range []map[string]any{
		{"command": "link", "project": id, "kind": "secret", "item": "registrar-login"},
		{"command": "unlink", "project": id, "kind": "secret", "item": "registrar-login"},
		{"command": "items", "project": id, "kind": "secret"},
		{"command": "projects_of", "kind": "secret", "item": "registrar-login"},
	} {
		_, text, failed = call(t, priya, args)
		assert.True(t, failed, "%v", args)
		assert.Equal(t, "only an administrator links, unlinks or looks up a secret: not allowed", text)
	}
	out, text, failed := call(t, admin, map[string]any{"command": "link", "project": id, "items": []any{map[string]any{"kind": "secret", "item": "registrar-login"}}})
	require.False(t, failed, text)
	assert.Len(t, out["applied"], 1)
	require.Len(t, repo.LinkList, 1)

	out, text, failed = call(t, admin, map[string]any{"command": "get", "project": id})
	require.False(t, failed, text)
	secrets, _ := out["secrets"].(map[string]any)
	assert.Len(t, secrets["named"], 1)
	assert.Equal(t, "Acme", out["name"], "the project is still the answer")
	assert.NotEmpty(t, out["portal_url"])
	_, text, failed = call(t, priya, map[string]any{"command": "get", "project": id})
	require.False(t, failed, text)
	assert.NotContains(t, text, "registrar")
	assert.Contains(t, text, `"secrets":{"named":[],"hidden":1}`)

	tool.Secrets = secretsOf{broken: id}
	_, text, failed = call(t, priya, map[string]any{"command": "get", "project": id})
	assert.True(t, failed)
	assert.Equal(t, "the project could not be read or changed: the project's secrets could not be read", text)
}
