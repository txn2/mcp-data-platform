//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3518: the Embed hosts section counts the assets that show each
// website, and names the entry it refuses.
//
// Wire forms: save_asset takes content as a string; PUT
// /api/v1/admin/settings/embed-hosts takes hosts as an array of strings.

func TestIssue3518_AssetsPerWebsite(t *testing.T) {
	c := connect(t)
	host := "acc-" + unique1579() + ".example.com"
	saved := c.call("save_asset", map[string]any{
		"name": "acc-3518 " + host, "content_type": "text/html", "description": "Acceptance #3518",
		"content": `<h1>Player</h1><iframe src="https://` + host + `/embed/1"></iframe><a href="https://linked-` + host + `">a link</a>`,
	})
	id := asString(saved["asset_id"])
	if id == "" {
		t.Fatalf("the asset has no id: %v", saved)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/assets/"+id, http.NoBody) })
	pollUntil(t, "the asset counted under its website", channelWait, func() (bool, string) {
		facts := facts3502(c, "embed-hosts")
		text := asJSON(facts["hosts"])
		return strings.Contains(text, `"host":"`+host+`"`) && !strings.Contains(text, "linked-"+host), asJSON(facts)
	})
	status, out := c.rest(http.MethodPut, "/api/v1/admin/settings/embed-hosts", jsonBody(t, map[string]any{"hosts": []string{"a.example.com", "http://b.example.com"}}))
	if status != http.StatusBadRequest || out["detail"] != "Website 2 has to start with https://." {
		t.Errorf("a website without https: %d %v", status, out)
	}
}
