package wirejson

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWordsAreReadInEveryForm(t *testing.T) {
	for raw, want := range map[string]Words{
		`["a", "b"]`:       {"a", "b"},
		`"[\"a\", \"b\"]"`: {"a", "b"},
		`" one word "`:     {"one word"},
		`""`:               nil,
		`[]`:               {},
	} {
		var got Words
		require.NoError(t, json.Unmarshal([]byte(raw), &got), raw)
		assert.Equal(t, want, got, raw)
	}
	for _, raw := range []string{`{"a": 1}`, `"[1]"`, `7`} {
		var got Words
		assert.Error(t, json.Unmarshal([]byte(raw), &got), raw)
	}
}
