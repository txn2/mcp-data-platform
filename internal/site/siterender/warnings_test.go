package siterender

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWarnings(t *testing.T) {
	base := map[string]string{"_layouts/base.html": baseLayout, "_data/banners/a.json": "{}", "index.html": "---\nlayout: base\n---\n"}
	with := func(files map[string]string) []Warning {
		all := map[string]string{}
		for _, m := range []map[string]string{base, files} {
			maps.Copy(all, m)
		}
		_, idx := renderTree(t, all)
		return idx.Warnings
	}
	index := func(body string) map[string]string {
		return map[string]string{"index.html": "---\nlayout: base\n---\n" + body}
	}

	assert.Empty(t, with(nil), "a correct tree")
	for name, body := range map[string]string{
		"a folder there is":       "{% for b in site.data.banners %}{{ b.slug }}{% endfor %}{{ site.data['banners'].size }}",
		"how many folders":        "{{ site.data.size }}",
		"a name held in a value":  "{{ site.data[page.kind] }}",
		"text that is not Liquid": "<p>site.data.nothing</p>",
		"a quoted string":         `{{ "site.data.nothing" }}`,
		"another value's field":   "{{ page.site.data.nothing }}",
		"a comment":               "{% comment %}{{ site.data.nothing }}{% endcomment %}",
		"raw text":                "{% raw %}{{ site.data.nothing }}{% endraw %}",
	} {
		assert.Empty(t, with(index(body)), name)
	}

	assert.Equal(t, []Warning{{File: "_data/banners.json", Message: "nothing reads this file: site.data.banners is a folder of records, one file each, such as _data/banners/<record>.json"}},
		with(map[string]string{"_data/banners.json": "[]"}))
	assert.Contains(t, with(map[string]string{"_data/prices.csv": "a"})[0].Message, "_data/prices/<record>.json")

	got := with(index("<p>\n{% comment %}\n\n{% endcomment %}{% for b in site.data.baners %}{% endfor %}"))
	assert.Equal(t, []Warning{{File: "index.html", Line: 7, Message: "site.data.baners is empty: the site has no folder _data/baners; did you mean site.data.banners?"}}, got)

	got = with(map[string]string{
		"_layouts/base.html": "{{ site.data.footer | size }}{{ site.data.footer }}{{ content }}", "_includes/nav.html": "\n{{ site.data[\"nav\"] }}",
	})
	assert.Len(t, got, 2, "one per name and line")
	assert.Equal(t, "_includes/nav.html", got[0].File)
	assert.Equal(t, 2, got[0].Line)
	assert.Equal(t, "_layouts/base.html", got[1].File)
}

func TestWarnings_AreBounded(t *testing.T) {
	var b strings.Builder
	for i := range 2 * maxWarnings {
		fmt.Fprintf(&b, "{{ site.data.x%d }}\n", i)
	}
	_, idx := renderTree(t, map[string]string{"_layouts/base.html": b.String()})
	assert.Len(t, idx.Warnings, maxWarnings)
}

// A tree that compiles and runs no Liquid has no site.data to warn about.
func TestWarnings_NoneWithoutLiquid(t *testing.T) {
	_, idx := renderTree(t, map[string]string{"_build.json": `{"entries":["a.ts"]}`, "a.ts": "export {}", "_data/x.json": "{}", "i.html": "{{ site.data.x }}"})
	assert.Empty(t, idx.Warnings)
}
