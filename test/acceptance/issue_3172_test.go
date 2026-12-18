//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3172: a publish answers how many redirect and header rules
// the release has and lists only the ones that changed; verbose answers every
// rule.
//
// Wire forms: manage_site publish takes command, site and note as JSON
// strings, base as a number, files as a list of {path, content} objects, and
// verbose as a JSON boolean, sent true, false and left out; it admits no other
// form.

// redirects3172 is a _redirects file of n rules, and the extra lines.
func redirects3172(n int, extra ...string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "/old-%d /new-%d 301\n", i, i)
	}
	return b.String() + strings.Join(extra, "\n")
}

func publish3172(c *client, site, page, redirects string, more map[string]any) map[string]any {
	args := map[string]any{"command": "publish", "site": site, "note": page, "files": []map[string]any{
		{"path": "index.html", "content": "<h1>" + page + "</h1>"},
		{"path": "_redirects", "content": redirects},
		{"path": "_headers", "content": "/*\n  Referrer-Policy: no-referrer\n"},
	}}
	for k, v := range more {
		args[k] = v
	}
	return c.call("manage_site", args)
}

// rules3172 asserts the counts and how many rules are listed as changed.
func rules3172(t *testing.T, what string, got map[string]any, total, added, removed int) {
	t.Helper()
	if number(t, got, "redirects") != float64(total) || len(asList(got["redirects_added"])) != added || len(asList(got["redirects_removed"])) != removed {
		t.Errorf("%s: redirects %v, %d added, %d removed; want %d, %d, %d", what, got["redirects"],
			len(asList(got["redirects_added"])), len(asList(got["redirects_removed"])), total, added, removed)
	}
	for _, key := range []string{"redirects_added", "redirects_removed", "headers_added", "headers_removed"} {
		if _, ok := got[key].([]any); !ok {
			t.Errorf("%s: %s is %v, want a list", what, key, got[key])
		}
	}
}

// TestIssue3172_APublishListsOnlyTheRulesThatChanged: with 400 redirects and no
// redirect changed the answer counts them and lists none; one more is listed
// as added and one taken away as removed; verbose true returns every rule.
func TestIssue3172_APublishListsOnlyTheRulesThatChanged(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3172-")
	c := connectAs(t, keyOwner2604)
	rules3172(t, "the first publish", publish3172(c, s.name, "one", redirects3172(400), nil), 400, 400, 0)

	for name, more := range map[string]map[string]any{"left out": nil, "false": {"verbose": false}} {
		got := publish3172(c, s.name, "page changed, verbose "+name, redirects3172(400), more)
		rules3172(t, "a page changed, verbose "+name, got, 400, 0, 0)
		if text := fmt.Sprint(got); strings.Contains(text, "/old-") || strings.Contains(text, "no-referrer") {
			t.Errorf("verbose %s: the answer lists rules that did not change: %s", name, firstRunes(text, 400))
		}
		if number(t, got, "headers") != 1 {
			t.Errorf("verbose %s: headers %v, want 1", name, got["headers"])
		}
	}

	got := publish3172(c, s.name, "one more", redirects3172(400, "/added-3172 /here 302"), nil)
	rules3172(t, "one redirect added", got, 401, 1, 0)
	if added := fmt.Sprint(got["redirects_added"]); !strings.Contains(added, "/added-3172") {
		t.Errorf("the added redirect is not named: %s", added)
	}
	got = publish3172(c, s.name, "one fewer", redirects3172(400), nil)
	rules3172(t, "one redirect removed", got, 400, 0, 1)

	got = publish3172(c, s.name, "every rule", redirects3172(400), map[string]any{"verbose": true})
	rules3172(t, "verbose", got, 400, 0, 0)
	release := asMap(got["release"])
	if len(asList(release["redirects"])) != 400 || len(asList(release["headers"])) != 1 {
		t.Errorf("verbose lists %d redirects and %d headers, want 400 and 1", len(asList(release["redirects"])), len(asList(release["headers"])))
	}
}
