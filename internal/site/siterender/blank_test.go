package siterender

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBlankAndEmpty_CompareAsShopifyDefinesThem holds #3009's criteria: a
// comparison to blank or empty on either side, in if, elsif and unless,
// matches what Shopify Liquid's keywords match.
func TestBlankAndEmpty_CompareAsShopifyDefinesThem(t *testing.T) {
	unset := struct{}{}
	cases := []struct {
		tpl  string
		x    any
		want string
	}{
		{`{% if x != blank %}shown{% endif %}`, "", ""},
		{`{% if x != blank %}shown{% endif %}`, "  ", ""},
		{`{% if x != blank %}shown{% endif %}`, []any{}, ""},
		{`{% if x != blank %}shown{% endif %}`, unset, ""},
		{`{% if x != blank %}shown{% endif %}`, nil, ""},
		{`{% if x != blank %}shown{% endif %}`, false, ""},
		{`{% if x != blank %}shown{% endif %}`, map[string]any{}, ""},
		{`{% if x != blank %}shown{% endif %}`, sortedMap{}, ""},
		{`{% if x != blank %}shown{% endif %}`, "a", "shown"},
		{`{% if x != blank %}shown{% endif %}`, 0, "shown"},
		{`{% if x != blank %}shown{% endif %}`, true, "shown"},
		{`{% if x != blank %}shown{% endif %}`, []any{"a"}, "shown"},
		{`{% if x == blank %}b{% endif %}`, "", "b"},
		{`{% if x == blank %}b{% endif %}`, "a", ""},
		{`{% if blank == x %}b{% endif %}`, " ", "b"},
		{`{% if x == empty %}e{% endif %}`, "", "e"},
		{`{% if x == empty %}e{% endif %}`, []any{}, "e"},
		{`{% if x == empty %}e{% endif %}`, map[string]any{}, "e"},
		{`{% if x == empty %}e{% endif %}`, "a", ""},
		{`{% if x == empty %}e{% endif %}`, " ", ""},
		{`{% if x == empty %}e{% endif %}`, unset, ""},
		{`{% if x != empty %}n{% endif %}`, []any{1}, "n"},
		{`{% unless x == blank %}u{% endunless %}`, "a", "u"},
		{`{% if false %}{% elsif x != blank %}el{% endif %}`, "a", "el"},
		{`{% if 1 == 2 or x == blank %}or{% endif %}`, "", "or"},
		{`{% if x != blank and x.size > 1 %}both{% endif %}`, "ab", "both"},
		{`{% if (x == blank) %}p{% endif %}`, "", "p"},
		{`{%- if x != blank -%} t {%- endif -%}`, "a", "t"},
		{`{% if x.first != blank %}f{% endif %}`, []any{"a"}, "f"},
		{`{% if x["k"] == blank %}k{% endif %}`, map[string]any{"k": ""}, "k"},
		{`[{{ blank }}{{ empty }}]`, "", "[]"},
	}
	for _, c := range cases {
		vars := map[string]any{}
		if c.x != unset {
			vars["x"] = c.x
		}
		got, err := renderText(t, Limits{}, c.tpl, vars, nil)
		require.NoError(t, err, c.tpl)
		assert.Equal(t, c.want, got, "%s with x = %#v", c.tpl, c.x)
	}
}

// TestBlank_InAnIsolatedRender holds that the keywords are bound wherever a
// template runs: an isolated render sees them too.
func TestBlank_InAnIsolatedRender(t *testing.T) {
	store := memStore{"_includes/n.html": `{% if notice != blank %}[{{ notice }}]{% endif %}`}
	got, err := renderText(t, Limits{}, `{% render "n.html", notice: x %}|{% include "n.html", notice: x %}`, map[string]any{"x": ""}, store)
	require.NoError(t, err)
	assert.Equal(t, "|", got)
	got, err = renderText(t, Limits{}, `{% render "n.html", notice: x %}`, map[string]any{"x": "hi"}, store)
	require.NoError(t, err)
	assert.Equal(t, "[hi]", got)
}
