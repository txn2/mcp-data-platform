package siterender

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/osteele/liquid/filters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// markReview is what each stock filter does with a content record's marks
// (#3080). A filter the engine gains has to be read against a marked string
// and listed here, so an upgrade cannot bring the gap back.
var markReview = map[string]string{
	"abs": "a number; marks are not numbers", "at_least": "numbers", "at_most": "numbers", "ceil": "numbers", "divided_by": "numbers",
	"floor": "numbers", "minus": "numbers", "modulo": "numbers", "plus": "numbers", "round": "numbers", "times": "numbers", "sum": "numbers",
	"append": "adds the template's text; the record's marks stay", "prepend": "adds the template's text; the record's marks stay",
	"capitalize": "case only; a mark has no case", "downcase": "case only", "upcase": "case only",
	"compact": "drops nils", "concat": "joins lists", "first": "an item", "last": "an item", "reverse": "order", "size": "counts characters, a mark is one",
	"default": "keeps the value", "date": "replaced: reads the date's plain text", "join": "replaced: joins pieces, marks kept",
	"escape": "escapes HTML characters; a mark is not one and the page escapes it", "escape_once": "replaced in content renders: reads only entities",
	"handle": "a mark becomes '-', as its character would", "handleize": "a mark becomes '-', as its character would",
	"inspect": "JSON of the value; the page escapes its marks", "json": "JSON of the value; the page escapes its marks", "type": "the Go type",
	"lstrip": "whitespace only", "rstrip": "whitespace only", "strip": "whitespace only", "strip_newlines": "newlines only", "newline_to_br": "newlines only",
	"map":       "property names; a record's marked key is matched by the replaced where and sort, map reads names written plainly",
	"pluralize": "numbers", "slice": "runes; a mark is one", "truncate": "runes; a mark is one", "truncatewords": "spaces only",
	"strip_html": "replaced in content renders: removes the tags Mark let through", "url_encode": "replaced in content renders: encodes the plain text",
	"url_decode": "replaced in content renders: decodes, then marks", "remove": "replaced: matches through marks",
	"remove_first": "replaced: matches through marks", "remove_last": "replaced: matches through marks", "replace": "replaced: matches through marks",
	"replace_first": "replaced: matches through marks", "replace_last": "replaced: matches through marks", "split": "replaced: matches through marks",
	"where": "replaced: matches key and value through marks", "sort": "replaced: orders by the plain text", "sort_natural": "replaced: orders by the plain text",
	"uniq": "replaced: equal once compared counts once",
}

func TestEveryStockFilterIsReviewedForMarks(t *testing.T) {
	var names filterNames
	filters.AddStandardFilters(&names)
	for _, name := range names {
		assert.NotEmpty(t, markReview[name], "filter %q: read what it does with a marked string, then list it", name)
	}
}

// quoted is c written as a Liquid string.
func quoted(s string) string {
	if strings.ContainsAny(s, `"\`) {
		return "'" + s + "'"
	}
	return `"` + s + `"`
}

func TestFiltersMatchARecordsPunctuationAsTheTemplatesOwn(t *testing.T) {
	for _, c := range "<>\"'&\\`(){}=;:/" {
		ch := string(c)
		text := "a" + ch + "1" + ch + "2"
		q := quoted(ch)
		exprs := func(v string) string {
			return strings.Join([]string{
				"{{ " + v + " | remove: " + q + " }}",
				"{{ " + v + " | remove_first: " + q + " | remove: " + q + " }}",
				"{{ " + v + " | remove_last: " + q + " | remove: " + q + " }}",
				"{{ " + v + " | replace: " + q + ", '-' }}",
				"{{ " + v + " | replace_first: " + q + ", '-' | remove: " + q + " }}",
				"{{ " + v + " | replace_last: " + q + ", '-' | remove: " + q + " }}",
				"{{ " + v + " | split: " + q + " | size }}",
				"{{ " + v + " | split: " + q + " | join: '+' }}",
				"{% if " + v + " contains " + q + " %}has{% else %}no{% endif %}",
				"{% if " + v + " == lit %}same{% else %}differ{% endif %}",
				"{% if lit == " + v + " %}same{% else %}differ{% endif %}",
				"{% if " + v + " != lit %}differ{% else %}same{% endif %}",
				"{% case " + v + " %}{% when 'nothing', lit %}when{% else %}else{% endcase %}",
				"{% assign found = site.data.posts | where: 't', lit %}{{ found.size }}",
				"{% assign list = " + v + " | split: '1' | sort %}{{ list.size }}",
				"{% assign list = " + v + " | split: '1' | uniq %}{{ list.size }}",
			}, "|")
		}
		files := map[string]string{
			"_data/posts/a.json": mustJSON(t, map[string]string{"t": text}),
			"index.html":         "---\n---\n{% capture lit %}" + text + "{% endcapture %}{% for p in site.data.posts %}R[" + exprs("p.t") + "]L[" + exprs("lit") + "]{% endfor %}",
		}
		out, err := renderContent(t, files, posts)
		require.NoError(t, err, ch)
		page := out.files["index.html"]
		r, l := between(page, "R[", "]L["), between(page, "]L[", "]")
		assert.Equal(t, l, r, "character %q: a record's text and the template's give the same results", ch)
		assert.Contains(t, r, "a12|", ch)
		assert.Contains(t, r, "a-1-2|", ch)
		assert.Contains(t, r, "|3|a+1+2|has|same|same|same|when|1|2|2", ch)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func between(s, from, to string) string {
	_, rest, _ := strings.Cut(s, from)
	out, _, _ := strings.Cut(rest, to)
	return out
}

// The template from #3080, with the record in a content folder.
func TestSplitOnASemicolonInARecord(t *testing.T) {
	files := map[string]string{
		"_data/posts/a.json": `{"title": "Lamp", "colors": "red;green;blue"}`,
		"index.html":         "---\n---\n" + `{% for item in site.data.posts %}{% assign list = item.colors | split: ";" %}{{ list.size }}{% endfor %}`,
	}
	out, err := renderContent(t, files, posts)
	require.NoError(t, err)
	assert.Equal(t, "3", out.files["index.html"])
}

// TestChangedFiltersStillEscape holds that what a record holds is escaped for
// where it lands after passing through every filter #3080 changed.
func TestChangedFiltersStillEscape(t *testing.T) {
	bad := `<script>alert(1)</script>" onload="alert(2)javascript:alert(3)</style><b>`
	pipes := []string{
		"remove: 'zz'", "remove_first: 'zz'", "remove_last: 'zz'", "replace: 'zz', 'q'", "replace_first: 'zz', 'q'",
		"replace_last: 'zz', 'q'", "split: 'zz' | first", "split: 'zz' | sort | first", "split: 'zz' | sort_natural | first",
		"split: 'zz' | uniq | first", "split: ';' | join: ';'",
	}
	for _, f := range pipes {
		x := "{{ p.t | " + f + " }}"
		files := map[string]string{
			"_data/posts/a.json": mustJSON(t, map[string]string{"t": bad}),
			"index.html": "---\n---\n<html><body>{% for p in site.data.posts %}<style>p{content:\"" + x + "\"}</style><p>" + x + "</p><a title=\"" + x + "\" href=\"" + x +
				"\">l</a><script>var s = \"" + x + "\";</script>{% if p.t contains 'onload=&#34;alert(2)' %}{% assign w = site.data.posts | where: 't', p.t %}<i>{{ w.first.t | " + f + " }}</i>{% endif %}{% endfor %}</body></html>",
		}
		out, err := renderContent(t, files, posts)
		require.NoError(t, err, f)
		page := out.files["index.html"]
		assert.NotContains(t, page, "<script>alert", f)
		assert.NotContains(t, page, `" onload="`, f)
		assert.NotContains(t, page, `href="javascript:`, f)
		assert.Equal(t, 1, strings.Count(page, "</style>"), f)
		assert.Equal(t, 1, strings.Count(page, "<script>"), f)
		assert.Contains(t, page, "<i>", "contains and where matched the record through its marks: %s", f)
	}
}
