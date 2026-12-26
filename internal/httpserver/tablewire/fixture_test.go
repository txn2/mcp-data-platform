package tablewire

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// choiceToolkit is a single-connection toolkit for the enumerator tests: it is
// the fallback shape connview uses when a toolkit does not enumerate its own
// connections, and it is enough to prove which names the persona boundary lets
// through.
type choiceToolkit struct {
	kind, name, conn string
}

func (c *choiceToolkit) Kind() string                          { return c.kind }
func (c *choiceToolkit) Name() string                          { return c.name }
func (c *choiceToolkit) Connection() string                    { return c.conn }
func (*choiceToolkit) RegisterTools(_ *mcp.Server)             {}
func (*choiceToolkit) Tools() []string                         { return nil }
func (*choiceToolkit) SetSemanticProvider(_ semantic.Provider) {}
func (*choiceToolkit) SetQueryProvider(_ query.Provider)       {}
func (*choiceToolkit) Close() error                            { return nil }

// enumeratorFixture is two connections and one persona granted only the first,
// which is what makes the boundary observable rather than assumed.
func enumeratorFixture(t *testing.T) (toolkits *registry.Registry, personas *persona.Registry) {
	t.Helper()
	toolkits = registry.NewRegistry()
	require.NoError(t, toolkits.Register(&choiceToolkit{kind: "trino", name: "wh", conn: "warehouse"}))
	require.NoError(t, toolkits.Register(&choiceToolkit{kind: "s3", name: "lk", conn: "lake"}))

	personas = persona.NewRegistry()
	require.NoError(t, personas.Register(&persona.Persona{
		Name: "analyst", Roles: []string{"dp_analyst"},
		Connections: persona.ConnectionRules{Allow: []string{"warehouse"}},
	}))
	return toolkits, personas
}

func newTestPlatform(t *testing.T, cfg *platform.Config) *platform.Platform {
	t.Helper()
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	return p
}
