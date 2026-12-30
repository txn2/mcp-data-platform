//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3502: every section of Settings says who saved it last, where
// each value comes from and under which version it is saved, and a save based on
// an older version is refused.
//
// Wire forms: PUT /api/v1/admin/settings/embed-hosts takes a JSON object whose
// hosts is an array of strings, with If-Match; the reads take no parameters.

const sections3502 = "/api/v1/admin/settings/sections"

// section3502 is one section as its page reads it.
func section3502(c *client, id string) map[string]any {
	c.t.Helper()
	return c.got(sections3502 + "/" + id)
}

// facts3502 is what is true now beside a section.
func facts3502(c *client, id string) map[string]any {
	c.t.Helper()
	view := section3502(c, id)
	if view["facts_failed"] == true {
		c.t.Fatalf("the figures of %s could not be read: %v", id, view)
	}
	return asMap(view["facts"])
}

func TestIssue3502_EverySectionOpensAndSaysWhetherItCanBeSaved(t *testing.T) {
	c := connect(t)
	list := rows(t, c.got(sections3502), "sections")
	// A floor: the exact number is held by the settings test in internal/httpserver.
	if len(list) < 26 {
		t.Errorf("Settings lists %d sections, want at least 26", len(list))
	}
	for _, s := range list {
		view := section3502(c, asString(s["id"]))
		if view["facts_failed"] == true {
			t.Errorf("the figures of %v could not be read", s["id"])
		}
		if view["can_save"] == false && asString(view["why_not"]) == "" {
			t.Errorf("%v cannot be saved and does not say why", s["id"])
		}
		if view["can_save"] == true && asString(view["version"]) == "" {
			t.Errorf("%v has no version to save with: %v", s["id"], view)
		}
	}
	onlyAdministrators(t, sections3502, sections3502+"/email")
}

func TestIssue3502_ASaveBasedOnAnOlderVersionIsRefused(t *testing.T) {
	const path = "/api/v1/admin/settings/embed-hosts"
	c := connect(t)
	before := section3502(c, "embed-hosts")
	t.Cleanup(func() { c.based(http.MethodPut, path, "", map[string]any{"hosts": asMap(before["settings"])["hosts"]}) })
	version := asString(before["version"])
	host := "https://acc-" + unique1579() + ".example.com"
	if status, out := c.based(http.MethodPut, path, version, map[string]any{"hosts": []string{host}}); status != http.StatusOK {
		t.Fatalf("saving with the version just read: %d %v", status, out)
	}
	after := section3502(c, "embed-hosts")
	if after["version"] == before["version"] || asString(after["changed_by"]) == "" || asString(after["changed_at"]) == "" {
		t.Errorf("the save is not said: %v", after)
	}
	if asMap(after["sources"])["hosts"] != "settings" {
		t.Errorf("a list saved here does not say so: %v", after["sources"])
	}
	status, out := c.based(http.MethodPut, path, version, map[string]any{"hosts": []string{}})
	if status != http.StatusConflict || out["type"] != "urn:mcp-data-platform:problem:changed-since" || asString(out["changed_by"]) == "" {
		t.Errorf("a save over somebody else's answered %d %v", status, out)
	}
}
