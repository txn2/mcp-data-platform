//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3082: nothing a person or an agent reads about a site calls
// dev its "working copy". The manage_site description, as a real client lists
// it, tells an agent to edit dev in place with manage_asset and not to
// download a site unless the person asks, sends it to the launch checklist
// before a public domain (#3085), and stays within 10 KiB; the refusals of a
// domain on dev and of dev taken offline, the note on dev's old name and the
// built-in guides say what dev is for. The portal's sentences (the site page
// with and without a release, the Branches tab, the New branch dialog and the
// Publish dialog's Upload tab) are drawn by the portal and checked by its
// tests in ui/src/pages/sites/SiteBranchCopy.test.tsx.
//
// Wire forms: manage_site takes command, site, hostname, environment and status
// as strings, all literal tools/call params; fetch takes reference and purpose
// as strings. The portal's routes take JSON objects: POST .../domains
// {hostname, environment} and PUT .../environments/dev {status}. This change
// adds no parameter.

// maxDescription3082 is the most the manage_site description may hold.
const maxDescription3082 = 10 << 10

// noWorkingCopy3082 fails when text calls dev a working copy.
func noWorkingCopy3082(t *testing.T, where, text string) {
	t.Helper()
	if strings.Contains(strings.ToLower(text), "working copy") {
		t.Errorf("%s says \"working copy\": %s", where, firstRunes(text, 400))
	}
}

// Criterion 4: the description as the client lists it.
func TestIssue3082_TheDescriptionSaysToEditDevInPlace(t *testing.T) {
	tool := listedTools1640(t, connectAs(t, keyOwner2604))["manage_site"]
	if tool == nil {
		t.Fatal("manage_site is not listed")
	}
	d := tool.Description
	for _, want := range []string{
		"To change a site, edit dev in place; do not resend it, and do not download it unless the person asks",
		"manage_asset reads and edits dev's files in place with mcp:site:<site>/dev/<path>",
		"Before asking a person to promote to a public domain, go through mcp:knowledge_page:platform-site-launch-checklist",
		"lands in dev, where changes are made",
	} {
		if !strings.Contains(d, want) {
			t.Errorf("the manage_site description lacks %q", want)
		}
	}
	noWorkingCopy3082(t, "the manage_site description", d)
	if len(d) > maxDescription3082 {
		t.Errorf("the manage_site description is %d bytes, more than %d", len(d), maxDescription3082)
	}
}

// Criterion 1: the refusals, through manage_site and the portal, the note on
// dev's old name, and the built-in guides.
func TestIssue3082_RefusalsAndGuidesSayWhatDevIsFor(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3082-")
	s.publish(t, s.key, "one")
	c := connectAs(t, s.key)

	_, text, _ := c.callRaw("manage_site", map[string]any{"command": "add_domain", "hostname": "www." + s.name + ".test", "site": s.name, "environment": "dev"})
	if !strings.Contains(text, "dev is where changes are made and cannot have a domain") {
		t.Errorf("add_domain on dev: %s", text)
	}
	noWorkingCopy3082(t, "add_domain on dev", text)
	status, got := s.rest(t, s.key, http.MethodPost, "/domains", map[string]any{"hostname": "www." + s.name + ".test", "environment": "dev"})
	if status != http.StatusUnprocessableEntity || !strings.Contains(asString(got["detail"]), "where changes are made") {
		t.Errorf("the portal's domain on dev: %d %v", status, got["_raw"])
	}

	_, text, _ = c.callRaw("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "dev", "status": "offline"})
	if !strings.Contains(text, "dev is where changes are made and is private, so it is always online") {
		t.Errorf("dev offline through manage_site: %s", text)
	}
	noWorkingCopy3082(t, "dev offline", text)
	status, got = s.rest(t, s.key, http.MethodPut, "/environments/dev", map[string]any{"status": "offline"})
	if status != http.StatusUnprocessableEntity || !strings.Contains(asString(got["detail"]), "where changes are made") {
		t.Errorf("the portal's dev offline: %d %v", status, got["_raw"])
	}

	_, text, _ = c.callRaw("manage_site", map[string]any{"command": "releases", "site": s.name, "environment": "default"})
	// The answer is JSON, so the note's quotation marks arrive escaped.
	if !strings.Contains(text, `is now \"dev\": where changes are made and checked before they are promoted`) {
		t.Errorf("the note on dev's old name: %s", firstRunes(text, 400))
	}
	noWorkingCopy3082(t, "the note on dev's old name", text)

	for _, ref := range []string{"mcp:knowledge_page:platform-pages-and-sites", "mcp:knowledge_page:platform-public-applications", "mcp:knowledge_page:platform-building-a-website"} {
		page := fmt.Sprint(c.call("fetch", map[string]any{"reference": ref, "purpose": "Acceptance #3082: no working copy in the site guides."}))
		if len(page) < 200 {
			t.Fatalf("%s: %s", ref, page)
		}
		noWorkingCopy3082(t, ref, page)
	}
}
