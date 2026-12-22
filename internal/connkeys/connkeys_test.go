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
