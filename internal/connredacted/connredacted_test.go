package connredacted

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFill(t *testing.T) {
	submitted := map[string]any{
		"host":     "new-host",
		"password": "[REDACTED]",
		"api_key":  "new-key",
	}
	existing := map[string]any{
		"host":     "old-host",
		"password": "real-password",
		"api_key":  "old-key",
	}

	merged := Fill(submitted, existing)
	assert.Equal(t, "new-host", merged["host"])
	assert.Equal(t, "real-password", merged["password"])
	assert.Equal(t, "new-key", merged["api_key"])
}

func TestHeld(t *testing.T) {
	assert.True(t, Held(map[string]any{"password": "[REDACTED]"}))
	assert.False(t, Held(map[string]any{"password": "real"}))
	assert.False(t, Held(map[string]any{"host": "[REDACTED]"}))
	assert.False(t, Held(map[string]any{}))
}

func TestHeld_StaticHeaders(t *testing.T) {
	assert.True(t, Held(map[string]any{
		"static_headers": map[string]any{"X-Sub": "[REDACTED]"},
	}))
	assert.False(t, Held(map[string]any{
		"static_headers": map[string]any{"X-Sub": "real-value"},
	}))
}

func TestHeld_StaticHeaders_MapStringString(t *testing.T) {
	assert.True(t, Held(map[string]any{
		"static_headers": map[string]string{"X-Sub": "[REDACTED]"},
	}))
	assert.False(t, Held(map[string]any{
		"static_headers": map[string]string{"X-Sub": "real"},
	}))
}

func TestNestedHeld_NonMapPassthrough(t *testing.T) {
	assert.False(t, nestedHeld(nil))
	assert.False(t, nestedHeld("not-a-map"))
	assert.False(t, nestedHeld(42))
}

func TestAsMap_AllShapes(t *testing.T) {
	t.Run("map[string]any returned as-is", func(t *testing.T) {
		in := map[string]any{"k": "v"}
		got := asMap(in)
		require.NotNil(t, got)
		assert.Equal(t, "v", got["k"])
	})
	t.Run("map[string]string upcast", func(t *testing.T) {
		got := asMap(map[string]string{"a": "b"})
		require.NotNil(t, got)
		assert.Equal(t, "b", got["a"])
	})
	t.Run("nil returns nil", func(t *testing.T) {
		assert.Nil(t, asMap(nil))
	})
	t.Run("non-map returns nil", func(t *testing.T) {
		assert.Nil(t, asMap("oops"))
	})
}

func TestFill_StaticHeaders(t *testing.T) {
	t.Run("redacted inner values are restored from existing", func(t *testing.T) {
		submitted := map[string]any{
			"static_headers": map[string]any{
				"X-Goog-User-Project": "[REDACTED]",
				"X-New":               "freshly-added",
			},
		}
		existing := map[string]any{
			"static_headers": map[string]any{
				"X-Goog-User-Project": "real-secret",
				"X-Removed":           "stale-value",
			},
		}
		merged := Fill(submitted, existing)
		inner, ok := merged["static_headers"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "real-secret", inner["X-Goog-User-Project"])
		assert.Equal(t, "freshly-added", inner["X-New"])
		_, hasRemoved := inner["X-Removed"]
		assert.False(t, hasRemoved, "operator-deleted header must not be resurrected")
	})

	t.Run("absent submitted leaves field absent", func(t *testing.T) {
		submitted := map[string]any{"base_url": "https://x"}
		existing := map[string]any{"static_headers": map[string]any{"X": "y"}}
		merged := Fill(submitted, existing)
		_, has := merged["static_headers"]
		assert.False(t, has, "absent static_headers must not be revived from existing")
	})
}
