package storable

import (
	"encoding/json"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
)

func TestStorableJSON(t *testing.T) {
	for doc, want := range map[string]string{
		`{"a":"one"}`:                  `{"a":"one"}`,
		`{"a\u0000":"b\u0000\u0000c"}`: `{"a` + replacement + `":"b` + replacement + replacement + `c"}`,
		`{"a":"\\u0000"}`:              `{"a":"\\u0000"}`,
		`{"a":"\\\u0000"}`:             `{"a":"\\` + replacement + `"}`,
		`{"a":"\\\\u0000 \u0000"}`:     `{"a":"\\\\u0000 ` + replacement + `"}`,
		`{"a":"\"\u0000\\"}`:           `{"a":"\"` + replacement + `\\"}`,
	} {
		assert.Equal(t, want, string(storableJSON([]byte(doc))), doc)
	}
}

func TestStorable(t *testing.T) {
	sent := []string{"a\x00b", "\xff"}
	got := Args([]any{"a\x00b\xff", sent, []string(nil), json.RawMessage(`{"a":"\u0000"}`), 7, nil})
	assert.Equal(t, []any{
		"a" + replacement + "b" + replacement, pq.Array([]string{"a" + replacement + "b", replacement}),
		pq.Array([]string(nil)), []byte(`{"a":"` + replacement + `"}`), 7, nil,
	}, got)
	assert.Equal(t, []string{"a\x00b", "\xff"}, sent, "the caller's own list is as it was")
}
