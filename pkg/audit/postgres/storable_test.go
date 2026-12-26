package postgres

import (
	"testing"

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
