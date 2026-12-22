package admin

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A refusal repeats no value sent anywhere in the config: under a nested key
// (an oauth block), in a list, or inside a longer value, which is taken out
// whole rather than leaving its ends behind (#3248).
func TestConfigRefusalTakesOutEveryValueSent(t *testing.T) {
	config := map[string]any{
		"oauth":    map[string]any{"grant": "sk-live-nested-0123"},
		"scopes":   []any{"list-secret-4567"},
		"short":    "tok9",
		"longer":   "tok9-and-more-89ab",
		"endpoint": "https://mcp.example.com/mcp",
		"number":   42,
	}
	err := errors.New(`bad grant "sk-live-nested-0123", scope list-secret-4567, token tok9-and-more-89ab and tok9`)
	got := configRefusal("mcp", config, err)
	for _, leaked := range []string{"sk-live", "list-secret", "tok9", "and-more", "89ab"} {
		assert.NotContains(t, got, leaked)
	}
	assert.Contains(t, got, "bad grant")
	assert.Contains(t, got, "[value]")
	assert.Contains(t, got, "GET /api/v1/admin/connection-kinds/mcp")
}
