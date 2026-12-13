package trinoengine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/txn2/mcp-trino/pkg/multiserver"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

type lister []registry.Toolkit

func (l lister) All() []registry.Toolkit { return l }

func toolkit(t *testing.T, def string, instances map[string]trinokit.Config) registry.Toolkit {
	t.Helper()
	multi, err := trinokit.NewMulti(trinokit.MultiConfig{DefaultConnection: def, Instances: instances})
	require.NoError(t, err)
	t.Cleanup(func() { _ = multi.Close() })
	return multi
}

func TestPeersAreTheConnectionsToOneAddress(t *testing.T) {
	tk := toolkit(t, "warehouse", map[string]trinokit.Config{
		"warehouse": {Host: "Trino.example.com", Port: 8080, User: "u", Catalog: "hive"},
		"reporting": {Host: "trino.example.com.", Port: 8080, User: "v", Catalog: "iceberg"},
		"otherport": {Host: "trino.example.com", Port: 8081, User: "u", Catalog: "hive"},
		"otherhost": {Host: "trino2.example.com", Port: 8080, User: "u", Catalog: "hive"},
	})
	second := toolkit(t, "elsewhere", map[string]trinokit.Config{
		"elsewhere": {Host: "trino.example.com", Port: 8080, User: "u"},
	})
	all := lister{tk, second}
	assert.Equal(t, []string{"elsewhere", "reporting", "warehouse"}, Peers(all, "reporting"), "across toolkits too")
	assert.Equal(t, []string{"otherport"}, Peers(all, "otherport"))
	assert.Equal(t, []string{"otherhost"}, Peers(all, "otherhost"))
	assert.Equal(t, []string{}, Peers(all, "gone"), "no configuration, nothing to decide by")
	assert.Equal(t, []string{}, Peers(nil, "warehouse"))
}

func TestKey(t *testing.T) {
	a := Key(multiserver.ConnectionInfo{Host: "trino.internal", Port: 8080})
	assert.Equal(t, a, Key(multiserver.ConnectionInfo{Host: " TRINO.internal. ", Port: 8080}))
	assert.NotEqual(t, a, Key(multiserver.ConnectionInfo{Host: "trino.internal", Port: 443}))
	assert.NotContains(t, a, "trino", "the address is not in the key")
	assert.Empty(t, Key(multiserver.ConnectionInfo{Port: 8080}))
}
