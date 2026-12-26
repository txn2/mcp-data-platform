package connceiling

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every form the settings are stored in: numbers and texts from JSON, whole
// numbers from the configuration file.
func TestOver(t *testing.T) {
	graphql, both := []string{"graphql"}, []string{"api", "graphql"}
	for name, tc := range map[string]struct {
		at, over any
		kinds    []string
	}{
		"max_query_depth":    {float64(1000), float64(1001), graphql},
		"namespace_depth":    {10, 11, graphql},
		"connect_timeout":    {"1h", "1h0m1s", both},
		"call_timeout":       {float64(3600), float64(3601), both},
		"max_response_bytes": {float64(2 << 30), float64(2<<30 + 1), both},
	} {
		for _, kind := range tc.kinds {
			assert.Empty(t, Over(kind, map[string]any{name: tc.at}), "%s of %s at its limit", name, kind)
			over := Over(kind, map[string]any{name: tc.over})
			if assert.Len(t, over, 1, "%s of %s over its limit", name, kind) {
				assert.Equal(t, name, over[0].Key)
				assert.NotEmpty(t, over[0].Label)
				assert.NotEmpty(t, over[0].Most)
			}
		}
	}
	assert.Empty(t, Over("graphql", map[string]any{}))
	assert.Empty(t, Over("api", map[string]any{"max_query_depth": 5000}), "an API has no such setting")
	assert.Empty(t, Over("trino", map[string]any{"max_query_depth": 5000}), "another kind has no such limit")
	assert.Len(t, Over("graphql", map[string]any{"max_query_depth": "5000", "call_timeout": 2 * time.Hour}), 2)
}

func TestNewlyOver(t *testing.T) {
	saved := map[string]any{"max_query_depth": float64(5000), "call_timeout": "2h"}
	for name, tc := range map[string]struct {
		cfg  map[string]any
		over string
	}{
		"the saved value again":       {map[string]any{"max_query_depth": float64(5000), "call_timeout": "2h"}, ""},
		"the same time written anew":  {map[string]any{"call_timeout": "7200s"}, ""},
		"lowered to the limit":        {map[string]any{"max_query_depth": float64(1000)}, ""},
		"raised further":              {map[string]any{"max_query_depth": float64(5001)}, "max_query_depth"},
		"lowered, but still over":     {map[string]any{"max_query_depth": float64(4999)}, "max_query_depth"},
		"another setting is over now": {map[string]any{"max_query_depth": float64(5000), "namespace_depth": 11}, "namespace_depth"},
	} {
		got, found := NewlyOver("graphql", tc.cfg, saved)
		assert.Equal(t, tc.over != "", found, name)
		assert.Equal(t, tc.over, got.Key, name)
	}
	_, found := NewlyOver("graphql", map[string]any{"max_query_depth": 1001}, nil)
	assert.True(t, found, "a new connection")
}

func TestASettingOnTheWire(t *testing.T) {
	raw, err := json.Marshal(Over("graphql", map[string]any{"max_response_bytes": float64(4 << 30)}))
	require.NoError(t, err)
	assert.JSONEq(t, `[{"key":"max_response_bytes","label":"Maximum response size","most":"2 GB"}]`, string(raw))
}

// A number too large to be read as time or bytes is over the limit, not a
// smaller one it would turn into.
func TestOver_NumbersThatDoNotFit(t *testing.T) {
	for key, v := range map[string]any{"call_timeout": float64(1e12), "connect_timeout": int64(1 << 40), "max_response_bytes": float64(1e30)} {
		assert.Len(t, Over("api", map[string]any{key: v}), 1, key)
	}
}
