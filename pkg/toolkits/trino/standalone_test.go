package trino

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/trinotool"
)

// A connection that stands alone sends nothing of the default one (#3472).
func TestAStandaloneConnectionTakesNothingFromTheDefault(t *testing.T) {
	home, other := newTLSCoordinator(t), newTLSCoordinator(t)
	def := home.instance("home-pw")
	def["catalog"] = "sales"
	tk := startMulti(t, "main", map[string]map[string]any{"main": def})
	at := other.instance("")
	delete(at, "password")
	alone := map[string]any{"standalone": true}
	maps.Copy(alone, at)

	require.NoError(t, tk.AddConnection("takes", at))
	require.NoError(t, selectOne(tk, "takes"))
	assert.Equal(t, []string{"svc:home-pw"}, other.passwords(), "one that says nothing takes the default's, as before")

	require.NoError(t, tk.AddConnection("alone", alone))
	require.NoError(t, selectOne(tk, "alone"))
	assert.NotContains(t, other.passwords(), "svc:home-pw")
	for _, info := range tk.ConnectionInfos() {
		if info.Name == "alone" {
			assert.Empty(t, info.Catalog)
		}
	}
	delete(alone, "user")
	assert.ErrorContains(t, tk.ValidateConnection("alone", alone), "user is required")

	// A change of the default reaches the ones that take from it, and no other.
	changed := home.instance("changed-pw")
	require.NoError(t, tk.UpdateConnection("main", changed))
	require.NoError(t, selectOne(tk, "takes"))
	assert.Equal(t, []string{"svc:changed-pw"}, other.passwords())
	require.NoError(t, selectOne(tk, ""))
	assert.Contains(t, home.passwords(), "svc:changed-pw")
	require.Error(t, tk.RemoveConnection("main"), "the others take from it")
}

func TestEachConnectionBoundsItsOwnStatements(t *testing.T) {
	parse := func(more map[string]any) Config {
		c := map[string]any{"host": "localhost", "user": "u"}
		maps.Copy(c, more)
		cfg, err := ParseConfig(c)
		require.NoError(t, err)
		return cfg
	}
	tk, err := NewMulti(MultiConfig{DefaultConnection: "main", Instances: map[string]Config{
		"main": parse(map[string]any{"default_limit": 50, "max_limit": 500}),
		"same": parse(nil),
		"long": parse(map[string]any{"timeout": "30m", "max_limit": 9}),
	}})
	require.NoError(t, err)
	defer func() { _ = tk.Close() }()
	require.NoError(t, tk.AddConnection("added", map[string]any{"host": "localhost", "timeout": 45.0, "default_limit": 7.0}))

	usual := func(rows, most int) trinotool.Bounds {
		return trinotool.Bounds{Rows: rows, MostRows: most, Time: 2 * time.Minute, MostTime: 5 * time.Minute}
	}
	for name, want := range map[string]trinotool.Bounds{
		"main": usual(50, 500), "same": usual(50, 500),
		"long":  {Rows: 50, MostRows: 9, Time: 30 * time.Minute, MostTime: 30 * time.Minute},
		"added": {Rows: 7, MostRows: 500, Time: 45 * time.Second, MostTime: 45 * time.Second},
	} {
		served, got := tk.boundsFor(name)
		assert.Equal(t, name, served)
		assert.Equal(t, want, got, name)
	}
	served, _ := tk.boundsFor("")
	assert.Equal(t, "main", served)
}
