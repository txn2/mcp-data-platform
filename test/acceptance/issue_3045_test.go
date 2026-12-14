//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Acceptance for #3045: an administrator writes which DNS record a domain
// needs, and whoever adds one reads it: in the portal, and through manage_site
// for an agent.
//
// Wire forms: dns_instructions is a string, or absent, in the settings PUT's
// JSON object; text, "" and the key left out are each sent. manage_site takes
// command, site, environment, hostname and application as strings, sent as
// literal tools/call params.

const (
	settings3045 = "/api/v1/admin/settings/sites"
	field3045    = "dns_instructions"
)

// settings3045With is the settings as saved, for a PUT, with over on top; a
// nil value leaves the key out.
func settings3045With(t *testing.T, over map[string]any) map[string]any {
	t.Helper()
	status, got := rest2559(t, keyAdmin2559, http.MethodGet, settings3045, nil)
	want2559(t, "reading the sites settings", status, http.StatusOK, got)
	for k, v := range over {
		got[k] = v
		if v == nil {
			delete(got, k)
		}
	}
	delete(got, "_raw")
	return got
}

// save3045 saves the settings with over on top, and waits for every replica
// to answer text (absent when "") on the administrators' list.
func save3045(t *testing.T, over map[string]any, text string) {
	t.Helper()
	status, got := rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, over))
	want2559(t, "saving the sites settings", status, http.StatusOK, got)
	await3045(t, text)
}

func await3045(t *testing.T, text string) {
	t.Helper()
	for _, rep := range replicas(t) {
		pollUntil(t, "the DNS instructions on "+rep.name, pollFor2518, func() (bool, string) {
			_, list := restOn2559(t, rep.base, keyAdmin2559, http.MethodGet, "/api/v1/admin/sites/domains", nil)
			v, held := list[field3045]
			if text == "" {
				return !held, "still carries " + field3045
			}
			return v == text, "not the saved text"
		})
	}
}

// keep3045 puts back the text the deployment had when the test ends.
func keep3045(t *testing.T) {
	t.Helper()
	before, _ := settings3045With(t, nil)[field3045].(string)
	t.Cleanup(func() {
		_, _ = rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{field3045: before}))
	})
}

func text3045(target string) string {
	return "For `www.example.com`, create a **CNAME** to `" + target + "`.\n\n" +
		"<script>window.__dns = 1</script>\n\n<img src=\"x\" onerror=\"window.__dns = 1\">\n\n[help](javascript:window.__dns=1)"
}

// TestIssue3045_SavedReloadedClearedAndKept: the saved text reads back as
// written with who saved it and when; another setting's save, with the field
// as read or left out, leaves it; an empty save clears it and stays empty
// through a later save that leaves it out; a text over the limit is refused by
// name and changes nothing.
func TestIssue3045_SavedReloadedClearedAndKept(t *testing.T) {
	keep3045(t)
	text := text3045("edge-" + unique1579() + ".example.net")
	save3045(t, map[string]any{field3045: text}, text)

	_, got := rest2559(t, keyAdmin2559, http.MethodGet, settings3045, nil)
	if got[field3045] != text || got["updated_by"] != "admin@example.com" || got["updated_at"] == nil {
		t.Fatalf("read back %v", got["_raw"])
	}

	crawl := got["crawl_max_pages"]
	t.Cleanup(func() {
		_, _ = rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{"crawl_max_pages": crawl}))
	})
	save3045(t, map[string]any{"crawl_max_pages": 1234}, text)
	save3045(t, map[string]any{"crawl_max_pages": 1235, field3045: nil}, text)

	status, refused := rest2559(t, keyAdmin2559, http.MethodPut, settings3045, settings3045With(t, map[string]any{field3045: strings.Repeat("é", 4001)}))
	raw, _ := refused["_raw"].(string)
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "DNS instructions") || !strings.Contains(raw, "4,000") {
		t.Fatalf("4,001 characters answered %d %s", status, raw)
	}
	await3045(t, text)
	long := strings.Repeat("é", 4000)
	save3045(t, map[string]any{field3045: long}, long)

	save3045(t, map[string]any{field3045: ""}, "")
	save3045(t, map[string]any{field3045: nil}, "")
	if status, got := rest2559(t, keyEngineer2559, http.MethodPut, settings3045, map[string]any{field3045: "mine"}); status != http.StatusForbidden {
		t.Errorf("someone who is not an administrator saved it: %d %v", status, got["_raw"])
	}
	await3045(t, "")
}

// TestIssue3045_AnAgentReadsThemWhereItsCallerManagesTheSite: add_domain
// answers the text for a site's domain and an application's, get for the
// site's managers before a domain is added, the portal the same; someone who
// only views the site gets it from neither, the Sites list never carries it,
// a changed text shows on the next read, and with none saved the field is
// absent everywhere.
func TestIssue3045_AnAgentReadsThemWhereItsCallerManagesTheSite(t *testing.T) {
	keep3045(t)
	target := "edge-" + unique1579() + ".example.net"
	text := text3045(target)
	save3045(t, map[string]any{field3045: text}, text)

	s := newSite2559(t, keyEngineer2559)
	status, shared := rest2559(t, keyEngineer2559, http.MethodPut, s.path("/access"), map[string]any{"email": emailDirector2559, "level": "view"})
	want2559(t, "sharing the site to view", status, http.StatusOK, shared)
	owner, viewer, admin := connectAs(t, keyEngineer2559), connectAs(t, keyDirector2559), connect(t)
	app := "acc3045-" + unique1579()
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance 3045"})
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "name": app})
	})

	if got := owner.call("manage_site", map[string]any{"command": "get", "site": s.name}); got[field3045] != text {
		t.Errorf("get answered the owner %v", got[field3045])
	}
	if got := owner.call("manage_site", map[string]any{"command": "add_domain", "site": s.name, "environment": "prod", "hostname": "a." + app + ".example.test"}); got[field3045] != text {
		t.Errorf("add_domain for a site answered %v", got)
	}
	if got := admin.call("manage_site", map[string]any{"command": "add_domain", "application": app, "hostname": "b." + app + ".example.test"}); got[field3045] != text {
		t.Errorf("add_domain for an application answered %v", got)
	}
	status, made := rest2559(t, keyEngineer2559, http.MethodPost, s.path("/domains"), map[string]any{"hostname": "c." + app + ".example.test", "environment": "prod"})
	if status != http.StatusCreated || made[field3045] != text {
		t.Errorf("adding a domain in the portal answered %d %v", status, made["_raw"])
	}
	if _, one := rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil); one[field3045] != text {
		t.Errorf("the portal answered the owner %v", one[field3045])
	}

	never := func(what, body string) {
		t.Helper()
		if strings.Contains(body, target) || strings.Contains(body, field3045) {
			t.Errorf("%s carries the DNS instructions", what)
		}
	}
	_, body, err := viewer.callRaw("manage_site", map[string]any{"command": "get", "site": s.name})
	if err != nil || !strings.Contains(body, s.name) {
		t.Fatalf("the viewer could not read the site: %v %s", err, body)
	}
	never("get, for a viewer,", body)
	status, one := rest2559(t, keyDirector2559, http.MethodGet, s.path(""), nil)
	want2559(t, "the viewer's portal read", status, http.StatusOK, one)
	never("the portal's site, for a viewer,", one["_raw"].(string)) //nolint:errcheck,forcetypeassert // always the raw body
	for _, key := range []string{keyDirector2559, keyEngineer2559, keyAdmin2559} {
		_, list := rest2559(t, key, http.MethodGet, portal2559, nil)
		never("the Sites list", list["_raw"].(string)) //nolint:errcheck,forcetypeassert // always the raw body
	}

	next := text3045("second-" + target)
	save3045(t, map[string]any{field3045: next}, next)
	if got := owner.call("manage_site", map[string]any{"command": "get", "site": s.name}); got[field3045] != next {
		t.Errorf("get after a change answered %v", got[field3045])
	}

	save3045(t, map[string]any{field3045: ""}, "")
	_, body, _ = owner.callRaw("manage_site", map[string]any{"command": "get", "site": s.name})
	never("get, with none saved,", body)
	_, body, _ = owner.callRaw("manage_site", map[string]any{"command": "add_domain", "site": s.name, "environment": "prod", "hostname": "d." + app + ".example.test"})
	never("add_domain, with none saved,", body)
	_, one = rest2559(t, keyEngineer2559, http.MethodGet, s.path(""), nil)
	never("the portal, with none saved,", one["_raw"].(string)) //nolint:errcheck,forcetypeassert // always the raw body
}

// TestIssue3045_TheAgentIsToldToRelayThemAndNeverToInventARecord: the tool's
// description and the built-in page say so.
func TestIssue3045_TheAgentIsToldToRelayThemAndNeverToInventARecord(t *testing.T) {
	c := connect(t)
	described := false
	for _, tool := range c.tools() {
		if tool.Name == "manage_site" {
			described = strings.Contains(tool.Description, field3045) && strings.Contains(tool.Description, "never invent a record")
		}
	}
	if !described {
		t.Error("manage_site's description does not say how to use dns_instructions")
	}
	_, page, err := c.callRaw("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-pages-and-sites", "purpose": "Acceptance #3045: what the built-in page tells an agent about DNS."})
	if err != nil || !strings.Contains(page, field3045) || !strings.Contains(page, "Never invent a record") {
		t.Errorf("the built-in page does not say how to use dns_instructions: %v", err)
	}
}

// browser3045 runs the browser cases whose names match grep over two sites of
// the owner's: one with no domain, and one with a domain that the peer may view.
func browser3045(t *testing.T, target, grep string) {
	t.Helper()
	bare, with := newSite2559(t, keyEngineer2559), newSite2559(t, keyEngineer2559)
	host := with.name + ".example.test"
	status, got := rest2559(t, keyEngineer2559, http.MethodPost, with.path("/domains"), map[string]any{"hostname": host, "environment": "prod"})
	want2559(t, "adding a domain", status, http.StatusCreated, got)
	status, got = rest2559(t, keyEngineer2559, http.MethodPut, with.path("/access"), map[string]any{"email": emailDirector2559, "level": "view"})
	want2559(t, "sharing the site to view", status, http.StatusOK, got)

	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/dns-instructions/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "DNS_BASE_URL="+baseURL(), "DNS_OWNER_KEY="+keyEngineer2559, "DNS_VIEWER_KEY="+keyDirector2559,
		"DNS_ADMIN_KEY="+keyAdmin2559, "DNS_SITE="+with.name, "DNS_SITE_EMPTY="+bare.name, "DNS_DOMAIN="+host, "DNS_TARGET="+target)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// TestIssue3045_PeopleReadThemWhereTheyAddADomain: a site's manager on the
// Domains tab, with and without a domain, and in Add domain; an administrator
// on Admin > Domains, its dialog and the setting; someone who only views the
// site nowhere; and the script and links in the text run on none of them.
func TestIssue3045_PeopleReadThemWhereTheyAddADomain(t *testing.T) {
	keep3045(t)
	target := "edge-" + unique1579() + ".example.net"
	text := text3045(target)
	save3045(t, map[string]any{field3045: text}, text)
	browser3045(t, target, "site's manager reads|only views the site|administrator reads")
}

// TestIssue3045_WithNoneSavedOnlyAnAdministratorIsLinkedToTheSetting.
func TestIssue3045_WithNoneSavedOnlyAnAdministratorIsLinkedToTheSetting(t *testing.T) {
	keep3045(t)
	save3045(t, map[string]any{field3045: ""}, "")
	browser3045(t, "none", "with none saved")
}
