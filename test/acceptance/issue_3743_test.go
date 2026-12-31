//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3743: a capture of a site says what the page's own
// Content-Security-Policy stopped, with the directive, the address or
// "inline", how often and, for an inline script, the hash that allows it; the
// portal's screenshot answers the same.
//
// Wire forms: manage_site takes command, site, path and note as strings, sizes
// as a list of strings, left out in the other calls, and files as a list of
// objects of strings; the portal's capture route takes path as a string in a
// JSON body.

const (
	policy3743 = "script-src 'self'; img-src 'self'"
	marker3743 = "SCRIPT3743BODY"
	// menu3743 is an inline script that paints the page green.
	menu3743 = `/* ` + marker3743 + ` */ document.body.style.setProperty("background", "rgb(0,170,0)");`
)

// policied3743 publishes a page of body to a site whose _headers sets policy.
func policied3743(t *testing.T, c *client, site, policy, body string) {
	t.Helper()
	c.call("manage_site", map[string]any{"command": "publish", "site": site, "note": "policy", "files": files3706(
		"index.html", `<!doctype html><title>Menu</title><body>`+body+`</body>`, "_headers", "/*\n  Content-Security-Policy: "+policy+"\n")})
}

func site3743(t *testing.T) (*site2604, *client) {
	t.Helper()
	return newSite2604(t, keyOwner2604, "acc3743-"), connectAs(t, keyOwner2604)
}

// blocked3743 is what a capture lists as blocked, by its address.
func blocked3743(out map[string]any) map[string]map[string]any {
	found := map[string]map[string]any{}
	list, _ := out["blocked"].([]any)
	for _, raw := range list {
		one := asMap(raw)
		found[asString(one["address"])] = one
	}
	return found
}

// TestIssue3743_AnInlineScriptIsBlockedWithTheHashThatAllowsIt: the script
// stopped by script-src 'self' is listed with its hash and none of its text;
// with that hash in _headers it runs, and nothing is blocked.
func TestIssue3743_AnInlineScriptIsBlockedWithTheHashThatAllowsIt(t *testing.T) {
	s, owner := site3743(t)
	policied3743(t, owner, s.name, policy3743, "<script>"+menu3743+"</script>")
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	sum := sha256.Sum256([]byte(menu3743))
	want := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	inline := blocked3743(got.out)["inline"]
	if inline["hash"] != want || inline["count"] != float64(1) || !strings.HasPrefix(asString(inline["directive"]), "script-src") {
		t.Fatalf("blocked is %v, not the inline script with %s", got.out["blocked"], want)
	}
	if notes := asJSON(got.out["notes"]); !strings.Contains(notes, "Content-Security-Policy stopped") || !strings.Contains(notes, "_headers") {
		t.Errorf("the notes do not say it in words: %s", notes)
	}
	if strings.Contains(asJSON(got.out), marker3743) {
		t.Error("the answer holds the script's text")
	}
	if p := got.at(300, 300); p.R < 200 {
		t.Errorf("the stopped script ran: %v", p)
	}

	policied3743(t, owner, s.name, "script-src 'self' '"+asString(inline["hash"])+"'; img-src 'self'", "<script>"+menu3743+"</script>")
	got, refusal = capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if _, ok := got.out["blocked"]; ok {
		t.Errorf("with its hash in _headers it is still blocked: %v", got.out["blocked"])
	}
	if p := got.at(300, 300); p.G < 150 || p.R > 40 {
		t.Errorf("the allowed script has not run: %v", p)
	}
}

// TestIssue3743_APictureFromAnotherHostIsBlocked: a picture that img-src stops
// is listed with its address, without its query, by the tool and by the
// portal's screenshot.
func TestIssue3743_APictureFromAnotherHostIsBlocked(t *testing.T) {
	s, owner := site3743(t)
	const picture = "https://images.example.com/menu.png"
	policied3743(t, owner, s.name, policy3743, `<img alt="" src="`+picture+`?token=SECRET3743">`)
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if one := blocked3743(got.out)[picture]; one["directive"] != "img-src" {
		t.Errorf("blocked is %v, not the picture stopped by img-src", got.out["blocked"])
	}
	if strings.Contains(asJSON(got.out["blocked"]), "SECRET3743") {
		t.Error("a blocked address holds its query")
	}
	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/"})
	want2559(t, "a screenshot in the portal", status, http.StatusOK, out)
	if !strings.Contains(asString(out["_raw"]), `"blocked"`) || !strings.Contains(asString(out["_raw"]), picture) {
		t.Errorf("the portal's screenshot does not say what was blocked: %s", firstRunes(asString(out["_raw"]), 500))
	}
}

// TestIssue3743_FiftyAreListedAndTheRestCounted: 200 different pictures that
// are stopped answer 50 and say 150 more, and several sizes list each once.
func TestIssue3743_FiftyAreListedAndTheRestCounted(t *testing.T) {
	s, owner := site3743(t)
	var body strings.Builder
	for i := range 200 {
		fmt.Fprintf(&body, `<img alt="" src="https://images.example.com/%d.png">`, i)
	}
	policied3743(t, owner, s.name, policy3743, body.String())
	many, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if n := len(blocked3743(many.out)); n != 50 || many.out["blocked_more"] != float64(150) {
		t.Errorf("%d blocked and %v more, not 50 and 150", n, many.out["blocked_more"])
	}

	policied3743(t, owner, s.name, policy3743, `<script>`+menu3743+`</script><img alt="" src="https://images.example.com/a.png">`)
	sizes, refusal := captureSite3066(t, owner, map[string]any{"site": s.name, "path": "/", "sizes": []string{"phone", "tablet", "desktop"}})
	if refusal != "" {
		t.Fatal(refusal)
	}
	list, _ := sizes.out["blocked"].([]any)
	if len(sizes.pics) != 3 || len(list) != 2 || len(blocked3743(sizes.out)) != 2 {
		t.Errorf("%d pictures and blocked %v, not three and each finding once", len(sizes.pics), sizes.out["blocked"])
	}
	for address, one := range blocked3743(sizes.out) {
		if one["count"] != float64(1) {
			t.Errorf("%s was stopped once at each size and is counted %v times", address, one["count"])
		}
	}
}

// TestIssue3743_APageWithNoPolicyHasNoBlocked: nothing is said of a policy
// where there is none.
func TestIssue3743_APageWithNoPolicyHasNoBlocked(t *testing.T) {
	s, owner := site3743(t)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "no policy", "files": files3706("index.html", "<!doctype html><body><script>"+menu3743+"</script></body>")})
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	for _, field := range []string{"blocked", "blocked_more"} {
		if v, ok := got.out[field]; ok {
			t.Errorf("a page with no policy answers %s: %v", field, v)
		}
	}
	if p := got.at(300, 300); p.G < 150 || p.R > 40 {
		t.Errorf("its script has not run: %v", p)
	}
}
