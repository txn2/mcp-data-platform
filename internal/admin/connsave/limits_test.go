package connsave

import (
	"context"
	"maps"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A save is held to the upper limits, and a value saved before there were any
// does not keep the rest of the connection from being changed (#3476).
func TestASaveIsHeldToTheUpperLimits(t *testing.T) {
	config := func(depth any) map[string]any {
		return map[string]any{"endpoint_url": "https://api.example.com/graphql", "auth_mode": "none", "max_query_depth": depth}
	}
	s := service(saved{"graphql/deep": config(float64(5000))})
	prepare := func(name string, cfg map[string]any) error {
		_, err := s.Prepare(context.Background(), "graphql", name, cfg)
		return err
	}
	require.NoError(t, prepare("new", config(float64(1000))))

	var no *RefusedError
	require.ErrorAs(t, prepare("new", config(float64(1001))), &no)
	assert.Equal(t, http.StatusBadRequest, no.Status)
	assert.Equal(t, "Most levels in a query (max_query_depth) can be up to 1,000.", no.Text)

	same := config(float64(5000))
	same["read_only"] = true
	require.NoError(t, prepare("deep", same), "the saved value stays")
	require.ErrorAs(t, prepare("deep", config(float64(6000))), &no)
	require.ErrorAs(t, prepare("new", config(float64(5000))), &no, "it is not another connection's")
}

// The same for an API connection, in the numbers its page asks for (#3477).
func TestAnAPIConnectionIsHeldToTheUpperLimits(t *testing.T) {
	config := func(change map[string]any) map[string]any {
		cfg := map[string]any{"base_url": "https://api.example.com", "auth_mode": "none"}
		maps.Copy(cfg, change)
		return cfg
	}
	s := service(saved{"api/slow": config(map[string]any{"call_timeout": "2h"})})
	prepare := func(name string, change map[string]any) error {
		_, err := s.Prepare(context.Background(), "api", name, config(change))
		return err
	}
	require.NoError(t, prepare("new", map[string]any{"connect_timeout": "1h", "call_timeout": "60m", "max_response_bytes": float64(2 << 30)}))
	for text, change := range map[string]map[string]any{
		"Longest wait for a connection (connect_timeout) can be up to 1 hour.": {"connect_timeout": "61m"},
		"Longest call (call_timeout) can be up to 1 hour.":                     {"call_timeout": "2h"},
		"Largest answer (max_response_bytes) can be up to 2 GB.":               {"max_response_bytes": float64(2<<30 + 1)},
	} {
		var no *RefusedError
		require.ErrorAs(t, prepare("new", change), &no)
		assert.Equal(t, http.StatusBadRequest, no.Status)
		assert.Equal(t, text, no.Text)
	}
	require.NoError(t, prepare("slow", map[string]any{"call_timeout": "2h", "connect_timeout": "20s"}), "the saved value stays")
}
