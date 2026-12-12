package liquidblank

import (
	"strings"
	"testing"

	"github.com/osteele/liquid/values"
	"github.com/stretchr/testify/assert"
)

// TestKeywordsFirst_LeavesWhatLiquidDoesNotRunAndKeepsLines holds that only
// conditions are turned: raw and comment bodies, output, strings and other
// tags are left as written, and every line stays where it was.
func TestKeywordsFirst_LeavesWhatLiquidDoesNotRunAndKeepsLines(t *testing.T) {
	for in, want := range map[string]string{
		`plain blank text`:                         `plain blank text`,
		`{% if x == blank %}`:                      `{% if blank == x %}`,
		`{% if a.b[0] != empty %}`:                 `{% if empty != a.b[0] %}`,
		`{% if x == blank and y == empty %}`:       `{% if blank == x and empty == y %}`,
		`{% if x == "blank" %}`:                    `{% if x == "blank" %}`,
		`{% if x == blank.size %}`:                 `{% if x == blank.size %}`,
		`{% if blank == blank %}`:                  `{% if blank == blank %}`,
		`{% raw %}{% if x == blank %}{% endraw %}`: `{% raw %}{% if x == blank %}{% endraw %}`,
		`{% comment %}{% if x == blank %}{% endcomment %}{% if y == blank %}`: `{% comment %}{% if x == blank %}{% endcomment %}{% if blank == y %}`,
		`{% assign z = x == blank %}`:                                         `{% assign z = x == blank %}`,
		`{{ x == blank }}`:                                                    `{{ x == blank }}`,
		`{% if x == blank ~ %}`:                                               `{% if x == blank ~ %}`,
		`{% if == blank %}`:                                                   `{% if == blank %}`,
		`{% if -1 == blank %}`:                                                `{% if blank == -1 %}`,
		`{% if x contains "a" or y == blank %}`:                               `{% if x contains "a" or blank == y %}`,
		`{% if x | size == blank %}`:                                          `{% if x | size == blank %}`,
		`{% if ok? == blank %}`:                                               `{% if blank == ok? %}`,
		`{% if x == blank and y == - %}`:                                      `{% if x == blank and y == - %}`,
		`{% if x | default: y == blank %}`:                                    `{% if x | default: y == blank %}`,
	} {
		assert.Equal(t, want, KeywordsFirst(in), in)
	}
	multi := "{% if x\n==\nblank %}\n{{ y }}"
	turned := KeywordsFirst(multi)
	assert.Equal(t, strings.Count(multi, "\n"), strings.Count(turned, "\n"), "the template keeps its lines")
	assert.Contains(t, turned, "blank == x")
}

// TestKeywords_AsValues covers the keyword values on their own.
func TestKeywords_AsValues(t *testing.T) {
	b := keywords[keywordBlank]
	assert.Nil(t, b.Interface())
	assert.Equal(t, 0, b.Int())
	assert.False(t, b.Test())
	assert.False(t, b.Less(values.ValueOf(1)))
	assert.False(t, b.Contains(values.ValueOf("")))
	assert.Nil(t, b.IndexValue(values.ValueOf(0)).Interface())
	assert.Nil(t, b.PropertyValue(values.ValueOf("size")).Interface())
	var nilMap *map[string]any
	assert.True(t, isBlank(nilMap))
	assert.False(t, isEmpty(nilMap))
	s := "  "
	assert.True(t, isBlank(&s))
	assert.False(t, isEmpty(&s))
	assert.False(t, isEmpty(3))
	empty := keywords[keywordEmpty]
	for v, want := range map[any][2]bool{ // blank, empty
		"":    {true, true},
		" ":   {true, false},
		"a":   {false, false},
		false: {true, false},
		true:  {false, false},
		0:     {false, false},
	} {
		assert.Equal(t, want[0], b.Equal(values.ValueOf(v)), "blank == %#v", v)
		assert.Equal(t, want[1], empty.Equal(values.ValueOf(v)), "empty == %#v", v)
	}
	assert.True(t, b.Equal(values.ValueOf(nil)), "nil is blank")
	assert.False(t, empty.Equal(values.ValueOf(nil)), "nil is not empty")
	assert.True(t, b.Equal(values.ValueOf([]any{})), "an empty list is blank")
	assert.True(t, empty.Equal(values.ValueOf(map[string]any{})), "an empty map is empty")
	assert.False(t, b.Equal(values.ValueOf([]any{1})), "a list with an item is not blank")

	vars := map[string]any{"blank": "mine"}
	assert.Equal(t, "mine", WithKeywords(vars)["blank"], "a variable a template set keeps its value")
	assert.NotContains(t, vars, "empty", "the caller's map is not changed")
}
