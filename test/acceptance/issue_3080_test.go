//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3080: a template's filters and comparisons match the
// punctuation a content record holds, and what is left of the record is still
// escaped for where it lands. A published site renders the ticket's template
// over a record in a folder mounted with content true; remove, replace,
// contains, ==, case and where give the same result for a record's text as for
// the same text written in the template, for each of the characters a record's
// text is marked in; and a record holding markup and script stays escaped in
// text, an attribute, a link, a script and a style after passing through each
// changed filter.
//
// Wire forms: manage_site update takes media as a list of objects whose content
// is a boolean; publish takes command, site and note as strings and files as a
// list of {path, content} objects. A record is a JSON file uploaded to POST
// /api/v1/resources. This change adds no parameter. A page is an HTTP GET on
// the stage environment's public domain.

// chars3080 are the characters a record's text is marked in.
const chars3080 = "<>\"'&\\`(){}=;:/"

// quoted3080 is ch as a Liquid string.
func quoted3080(ch string) string {
	if strings.ContainsAny(ch, `"\`) {
		return "'" + ch + "'"
	}
	return `"` + ch + `"`
}

// exprs3080 is each filter and comparison over v, the record's text or the
// template's own, with lit the template's.
func exprs3080(v, ch string) string {
	q := quoted3080(ch)
	return strings.Join([]string{
		"{{ " + v + " | remove: " + q + " }}",
		"{{ " + v + " | replace: " + q + ", '-' }}",
		"{% if " + v + " contains " + q + " %}has{% else %}no{% endif %}",
		"{% if " + v + " == lit %}same{% else %}differ{% endif %}",
		"{% case " + v + " %}{% when 'nothing', lit %}when{% else %}else{% endcase %}",
		"{% assign found = site.data.posts | where: 't', lit %}{{ found.size }}",
	}, "|")
}

// pipes3080 are the changed filters a record's text passes through before it
// lands on the escape page.
var pipes3080 = []string{
	"remove: 'zz'", "remove_first: 'zz'", "remove_last: 'zz'", "replace: 'zz', 'q'", "replace_first: 'zz', 'q'",
	"replace_last: 'zz', 'q'", "split: 'zz' | first", "split: 'zz' | sort | first", "split: 'zz' | sort_natural | first",
	"split: 'zz' | uniq | first", "split: ';' | join: ';'",
}

const bad3080 = `<script>alert(1)</script>" onload="alert(2)javascript:alert(3)</style><b>`

// site3080 is a site whose posts folder, mounted with content true, holds the
// ticket's record, one record per character and one holding markup and
// script, with a page comparing each character and a page per changed filter.
func site3080(t *testing.T) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3080-")
	lib := newLibrary2591(t, keyOwner2604)
	lib.post(t, "lamp.json", `{"n": "lamp", "title": "Lamp", "colors": "red;green;blue"}`)
	files := []map[string]any{
		// A layouts folder makes the release a template source that is rendered.
		{"path": "_layouts/plain.html", "content": "{{ content }}"},
		{"path": "index.html", "content": "---\n---\n<p>{% for item in site.data.posts %}{% if item.n == 'lamp' %}{% assign list = item.colors | split: \";\" %}{{ list.size }}{% endif %}{% endfor %}</p>"},
	}
	for i, c := range chars3080 {
		ch := string(c)
		text := "a" + ch + "1" + ch + "2"
		body, err := json.Marshal(map[string]string{"n": fmt.Sprintf("c%d", i), "t": text})
		if err != nil {
			t.Fatal(err)
		}
		lib.post(t, fmt.Sprintf("c%d.json", i), string(body))
		files = append(files, map[string]any{"path": fmt.Sprintf("chars/%d.html", i), "content": fmt.Sprintf(
			"---\n---\n{%% capture lit %%}%s{%% endcapture %%}{%% for p in site.data.posts %%}{%% if p.n == 'c%d' %%}R[%s]L[%s]{%% endif %%}{%% endfor %%}",
			text, i, exprs3080("p.t", ch), exprs3080("lit", ch))})
	}
	body, err := json.Marshal(map[string]string{"n": "bad", "t": bad3080})
	if err != nil {
		t.Fatal(err)
	}
	lib.post(t, "bad.json", string(body))
	for i, f := range pipes3080 {
		x := "{{ p.t | " + f + " }}"
		files = append(files, map[string]any{"path": fmt.Sprintf("escape/%d.html", i), "content": "---\n---\n<html><body>{% for p in site.data.posts %}{% if p.n == 'bad' %}" +
			"<style>p{content:\"" + x + "\"}</style><p>" + x + "</p><a title=\"" + x + "\" href=\"" + x + "\">l</a><script>var s = \"" + x + "\";</script>" +
			"{% if p.t contains 'onload=&#34;alert(2)' %}{% assign w = site.data.posts | where: 't', p.t %}<i>{{ w.first.t | " + f + " }}</i>{% endif %}{% endif %}{% endfor %}</body></html>"})
	}
	mount := lib.mount("/content/")
	mount["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{mount}})
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	s.promote(t, "dev", "stage")
	s.publicDomain(t, "stage")
	return s
}

// Criteria 1, 2 and 3 on one published site.
func TestIssue3080_FiltersMatchARecordsPunctuation(t *testing.T) {
	s := site3080(t)

	// Criterion 1: the ticket's template renders 3.
	shows2955(t, s, "/", "<p>3</p>")

	// Criterion 2: each filter and comparison gives the same result for the
	// record's text as for the template's, for every character.
	for i, c := range chars3080 {
		page := shows2955(t, s, fmt.Sprintf("/chars/%d.html", i), "R[").body
		r, l := between3080(page, "R[", "]L["), between3080(page, "]L[", "]")
		if r != l || r != "a12|a-1-2|has|same|when|1" {
			t.Errorf("character %q: the record's text gives %q, the template's %q, want both a12|a-1-2|has|same|when|1", c, r, l)
		}
	}

	// Criterion 3 and the threat model: the record stays escaped in text, an
	// attribute, a link, a script and a style after each changed filter, and
	// contains and where still matched it.
	for i, f := range pipes3080 {
		page := shows2955(t, s, fmt.Sprintf("/escape/%d.html", i), "<i>").body
		switch {
		case strings.Contains(page, "<script>alert"):
			t.Errorf("%s: a record's script is on the page: %s", f, page)
		case strings.Contains(page, `" onload="`):
			t.Errorf("%s: a record's attribute is on the page: %s", f, page)
		case strings.Contains(page, `href="javascript:`):
			t.Errorf("%s: a record's script link is on the page: %s", f, page)
		case strings.Count(page, "</style>") != 1 || strings.Count(page, "<script>") != 1:
			t.Errorf("%s: a record closed or opened a style or script: %s", f, page)
		}
	}
}

func between3080(s, from, to string) string {
	_, rest, _ := strings.Cut(s, from)
	out, _, _ := strings.Cut(rest, to)
	return out
}
