//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3009: Liquid's blank and empty compare in a site's
// templates as Shopify Liquid defines them, on the page the site serves.
//
// Wire forms: manage_site publish takes files as a JSON array of objects whose
// path and content are strings; each page's front matter sets x as an empty
// string, a string of spaces, an empty list and a word, or leaves it out. The
// served page is an HTTP GET naming the environment's public hostname in Host.

// cases3009 is each page's front matter value for x and what its comparisons
// render: [<x != blank>|<x == empty>].
var cases3009 = []struct {
	page, front, want string
}{
	{"empty-string.html", "x: \"\"\n", "[|e]"},
	{"spaces.html", "x: \"  \"\n", "[|]"},
	{"empty-list.html", "x: []\n", "[|e]"},
	{"unset.html", "", "[|]"},
	{"word.html", "x: \"a\"\n", "[shown|]"},
}

// body3009 compares x to each keyword, from the right as the ticket writes
// it, and blank from the left too, which must agree.
const body3009 = `<p id="r">[{% if page.x != blank %}shown{% endif %}|{% if page.x == empty %}e{% endif %}]</p>` +
	`<p id="l">{% unless blank == page.x %}shown{% endunless %}</p>`

// TestIssue3009_BlankAndEmptyOnTheServedPage is the ticket's criteria through
// a published site: x != blank renders nothing for "", "  ", [] and an unset
// x and "shown" for "a"; x == empty renders "e" for "" and [] and nothing for
// "a"; blank on the left agrees.
func TestIssue3009_BlankAndEmptyOnTheServedPage(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3009-")
	files := []map[string]any{{"path": "_layouts/base.html", "content": "<main>{{ content }}</main>"}, {"path": "index.html", "content": "---\nlayout: base\n---\nready-3009"}}
	for _, c := range cases3009 {
		files = append(files, map[string]any{"path": c.page, "content": "---\nlayout: base\n" + c.front + "---\n" + body3009})
	}
	out := connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	if _, warned := out["warnings"]; warned {
		t.Errorf("publishing templates that compare to blank and empty warned: %v", out["warnings"])
	}
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	promote2602(t, s, "stage", 1)
	host := s.publicDomain(t, "stage")
	settled2619(t, host, nil, func(r pageResponse) bool { return r.status == http.StatusOK && strings.Contains(r.body, "ready-3009") })

	for _, c := range cases3009 {
		r := onHost(t, host, http.MethodGet, "/"+c.page, nil, "")
		if r.status != http.StatusOK {
			t.Errorf("%s answers %d", c.page, r.status)
			continue
		}
		if !strings.Contains(r.body, `<p id="r">`+c.want+`</p>`) {
			t.Errorf("%s (%q) renders %q, not %s", c.page, c.front, r.body, c.want)
		}
		left := strings.Contains(c.want, "shown")
		if strings.Contains(r.body, `<p id="l">shown</p>`) != left {
			t.Errorf("%s: blank on the left disagrees: %q", c.page, r.body)
		}
	}
}
