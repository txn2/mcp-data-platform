package connkeys

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnknown(t *testing.T) {
	cfg := map[string]any{"end_point": "https://x", "endpoint": "https://x", "auth_mode": "none", "zeta": 1, "oauth": map[string]any{}}
	assert.Equal(t, []string{"end_point", "zeta"}, Unknown("mcp", cfg))
	assert.Equal(t, []string{}, Unknown("mcp", map[string]any{"endpoint": "https://x"}))
	assert.Equal(t, []string{}, Unknown("nosuch", cfg), "a kind with no schema reports nothing")
}

func TestKnown(t *testing.T) {
	assert.Contains(t, Known("mcp"), "endpoint")
	assert.IsIncreasing(t, Known("mcp"))
	assert.Empty(t, Known("nosuch"))
}

func TestIsEnumValue(t *testing.T) {
	assert.True(t, IsEnumValue("mcp", "auth_mode", "oauth"))
	assert.False(t, IsEnumValue("mcp", "auth_mode", "sk-live-abc"))
	assert.False(t, IsEnumValue("mcp", "endpoint", "https://x"), "a key with no enum lists nothing")
	assert.False(t, IsEnumValue("nosuch", "auth_mode", "oauth"))
}

func TestNearest(t *testing.T) {
	assert.Equal(t, "endpoint", Nearest("mcp", "end_point"))
	assert.Equal(t, "endpoint", Nearest("mcp", "Endpont"))
	assert.Equal(t, "", Nearest("mcp", "zzzzzzzz"))
	assert.Equal(t, "", Nearest("nosuch", "endpoint"))
}

// A refusal keeps the words it shares with a sent value of letters alone, a
// short value or a word of the kind's schema, and takes out every other value,
// nested ones included (#3248).
func TestSentValuesLeavesOutWordsARefusalShares(t *testing.T) {
	got := SentValues("api", map[string]any{
		"user":       "platform",
		"short":      "s3",
		"oauth_pkce": "false",
		"password":   "platform_secret",
		"oauth":      map[string]any{"grant": "sk-live-0123"},
		"scopes":     []any{"read-4567"},
		"port":       5432,
	})
	assert.ElementsMatch(t, []string{"platform_secret", "sk-live-0123", "read-4567"}, got)
}
