package listanswer

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestCap(t *testing.T) {
	assert.Equal(t, MaxRows, Cap(0))
	assert.Equal(t, MaxRows, Cap(500))
	assert.Equal(t, 5, Cap(5))
}

func TestRow(t *testing.T) {
	sc := &script.Script{ID: "script_1", Name: "n", Description: "long", Library: true}
	full := Row(sc, false)
	assert.Equal(t, "long", full["description"])
	assert.Equal(t, true, full["library"])
	assert.Equal(t, []string{}, full["tags"], "no tags is [] never null")
	brief := Row(sc, true)
	assert.NotContains(t, brief, "description")
	assert.NotContains(t, brief, "library")
	assert.Equal(t, "script_1", brief["id"], "a brief list joins to a list of runs on the id")
}

func TestAddTotal(t *testing.T) {
	out := map[string]any{}
	AddTotal(out, 3, 3)
	assert.Empty(t, out, "a total no larger than the rows shown cut nothing")
	AddTotal(out, 2, 5)
	assert.Equal(t, map[string]any{
		"total": 5, "truncated": true,
		"message": "2 of 5 matching scripts are listed. Narrow the list with owner_email, search, category or tags.",
	}, out)
}
