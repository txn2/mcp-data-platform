package siterender

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site/siteescape"
)

// The comparison helpers read a record's marks as the characters they stand
// for, in every shape a record's value takes (#3080).

func TestComparedReadsMarksInEveryShape(t *testing.T) {
	m := siteescape.Mark
	assert.Equal(t, "a;b", compared(m("a;b")))
	assert.Equal(t, []any{"a;b", 2}, compared([]any{m("a;b"), 2}))
	assert.Equal(t, []any{"x=y"}, compared([]string{m("x=y")}))
	assert.Equal(t, sortedMap{"k:1": "v/2"}, compared(sortedMap{m("k:1"): m("v/2")}))
	assert.Equal(t, 7, compared(7))
	assert.True(t, same(m("a;b"), "a;b"))
	assert.True(t, before("a", m("b;")))
	assert.True(t, holds([]any{m("x;y")}, "x;y"))
}

func TestSplitCutsAtTheTemplatesSeparator(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, split("a "+"\t b  ", " "))
	assert.Equal(t, []string{}, split("", ","))
	assert.Equal(t, []string{"a", "b"}, split("a,b,,", ","))
}

func TestWhereMatchesKeyAndValueThroughMarks(t *testing.T) {
	m := siteescape.Mark
	list := []any{
		map[string]any{m("a:b"): m("x;y")},
		map[string]any{"a:b": false},
		map[string]any{"other": 1},
	}
	none := func(v any) any { return v }
	assert.Equal(t, list[:1], where(list, "a:b", none))
	assert.Equal(t, list[:1], where(list, "a:b", func(any) any { return "x;y" }))
	assert.Equal(t, []any{}, where(list, "a:b", func(any) any { return "z" }))
}

func TestSortOrdersByPlainTextWithMissingKeysFirst(t *testing.T) {
	m := siteescape.Mark
	items := []any{map[string]any{"n": m("b;")}, map[string]any{}, map[string]any{"n": "a"}}
	sorted := sortBy(false)(items, "n")
	assert.Equal(t, []any{items[1], items[2], items[0]}, sorted)
	natural := sortBy(true)(items, "n")
	assert.Equal(t, []any{items[1], items[2], items[0]}, natural)
	assert.Equal(t, []any{"a", m("B;"), "c"}, sortBy(true)([]any{"c", m("B;"), "a"}, nil))
	assert.Equal(t, 0, order(nil, nil))
	assert.Equal(t, 1, order("a", nil))
	assert.Equal(t, 0, order("a", "a"))
	assert.Equal(t, 1, order("b", "a"))
}

func TestUniqCountsEqualOnceComparedOnce(t *testing.T) {
	m := siteescape.Mark
	got := uniq([]any{m("a;"), "a;", nil, nil, []any{"x"}, []any{"x"}, []any{"y"}})
	assert.Equal(t, []any{m("a;"), nil, []any{"x"}, []any{"y"}}, got)
}
