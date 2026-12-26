package runagain

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestSecret(t *testing.T) {
	for name, c := range map[string]struct {
		key    string
		value  any
		secret bool
	}{
		"a plain word":              {"region", "west", false},
		"a key by its name":         {"api_key", "abc", true},
		"a password by its name":    {"DB-Password", "x", true},
		"a token by its shape":      {"note", "use ghp_abcdefghijklmnopqrstuvwxyz0123456789", true},
		"one inside a value":        {"options", map[string]any{"client_secret": "x"}, true},
		"JSON text without one":     {"body", `{ "b": 1, "a": 2 }`, false},
		"JSON text with one":        {"body", `{ "password": "x" }`, true},
		"a list":                    {"stores", []any{"1", "2"}, false},
		"what was hidden before it": {"note", "[REDACTED]", false},
	} {
		assert.Equal(t, c.secret, Secret(c.key, c.value), name)
	}
}

func TestCarry(t *testing.T) {
	params := []script.Param{
		{Name: "region", Type: "string", Required: true},
		{Name: "day", Type: "date"},
		{Name: "api_key", Type: "string", Required: true, Label: "Key"},
		{Name: "tenant", Type: "string", Bind: "caller.tenant"},
		{Name: "count", Type: "int"},
		{Name: "returns", Type: "bool"},
	}
	got := carry(map[string]any{"region": "west", "day": "2026-12-14", "api_key": "sk-1", "tenant": "somebody-else", "count": "many", "old": 1}, params)
	assert.Equal(t, map[string]any{"region": "west", "day": "2026-12-14"}, got.values)
	assert.Equal(t, []string{"api_key"}, got.enter)
	assert.Equal(t, []string{"returns"}, got.added)
	assert.Equal(t, []string{"old"}, got.gone)
	assert.Len(t, got.wrong, 1)
	assert.NotContains(t, asText(got.wrong), "sk-1")

	_, refusal := taken(got, params)
	assert.Equal(t, "Enter “Key” again. It holds a secret, so it is not taken from the earlier run.", refusal)
	_, refusal = taken(carry(map[string]any{"count": "many"}, params[4:5]), params)
	assert.Contains(t, refusal, "“count” does not fit any more")
	_, refusal = taken(carry(nil, params[:2]), params[:2])
	assert.Equal(t, "“region” is new and needs a value.", refusal)
	values, refusal := taken(carry(map[string]any{"region": "west"}, params[:2]), params[:2])
	assert.Empty(t, refusal)
	assert.Equal(t, map[string]any{"region": "west"}, values)
}
