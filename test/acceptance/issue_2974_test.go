//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #2974: an asset's declared references resolve the same way
// however its content arrived (inline, by content_ref from a file filed
// through an upload link, or by update), and a write whose declared
// references the content does not name says so.
//
// Wire forms: manage_resource upload_link takes action, filename, path,
// display_name, description and content_type as strings and size_bytes as a
// JSON number; the PUT carries the page as its raw body. save_asset takes
// content_ref and content as JSON strings and references as a JSON array of
// strings; manage_asset update takes the same.

// page2974 is an HTML page naming uri as an image.
func page2974(uri string) string {
	return `<!DOCTYPE html><html><body><img src="` + uri + `" alt="logo"></body></html>`
}

// globalLogo2974 files a logo in Global, as the report's page named one.
func globalLogo2974(t *testing.T, c *client, folder string) string {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": folder, "filename": "logo.svg", "display_name": "logo.svg",
		"description": "Acceptance #2974.", "content": `<svg xmlns="http://www.w3.org/2000/svg"/>`, "content_type": "image/svg+xml",
	})
	ref := asString(out["reference"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
	})
	return asString(out["uri"])
}

// served2974 reads an asset's content through the portal's content route.
func served2974(t *testing.T, c *client, id string) string {
	t.Helper()
	status, raw := c.restText("/api/v1/portal/assets/" + id + "/content")
	if status != http.StatusOK {
		t.Fatalf("GET content of %s: %d %s", id, status, raw)
	}
	return raw
}

// uploaded2974 files page through an upload link and returns its reference.
func uploaded2974(t *testing.T, c *client, folder, page string) string {
	t.Helper()
	out := link2639(t, c, folder, "page.html", "text/html", int64(len(page)), nil)
	status, filed := put2639(t, asString(out["upload_url"]), strings.NewReader(page), int64(len(page)))
	if status/100 != 2 {
		t.Fatalf("PUT the page: %d %v", status, filed)
	}
	ref := asString(filed["reference"])
	if ref == "" {
		ref = "mcp:resource:" + asString(filed["id"])
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
	})
	return ref
}

func TestIssue2974_ReferencesResolveHoweverTheContentArrived(t *testing.T) {
	c := connect(t)
	folder := "acc-2974-" + unique1579()
	logo := globalLogo2974(t, c, "brand-"+unique1579())
	page := page2974(logo)
	ref := uploaded2974(t, c, folder, page)
	refs := []string{logo}

	inline := saved2962(t, c, map[string]any{"content_type": "text/html", "content": page, "references": refs})
	fromFile := saved2962(t, c, map[string]any{"content_type": "text/html", "content_ref": ref, "references": refs})
	updated := saved2962(t, c, map[string]any{"content_type": "text/html", "content": "<p>first</p>"})
	c.call("manage_asset", map[string]any{"action": "update", "asset_id": updated, "content_ref": ref, "references": refs})

	for what, id := range map[string]string{"inline": inline, "content_ref": fromFile, "update content_ref": updated} {
		got := served2974(t, c, id)
		if strings.Contains(got, logo) || !strings.Contains(got, "/portal/refs/") {
			t.Errorf("%s: the declared reference was not rewritten: %s", what, got)
		}
		status, out := c.rest(http.MethodGet, "/api/v1/portal/assets/"+id+"/references", nil)
		if status != http.StatusOK {
			t.Fatalf("%s: references: %d", what, status)
		}
		if !strings.Contains(asJSON(out), `"occurrences"`) {
			t.Errorf("%s: the reference lists no occurrences: %s", what, asJSON(out))
		}
		// The public share page serves the same rewrite.
		share := c.call("manage_asset", map[string]any{
			"action": "share", "asset_id": id, "access_mode": "public", "expires_in": "1h",
			"purpose": "Check a shared page loads the files it declares (#2974).",
		})
		shareURL := asString(share["share_url"])
		at := strings.Index(shareURL, "/portal/view/")
		if at < 0 {
			t.Fatalf("%s: share returned no viewer URL: %v", what, share)
		}
		res, body := issue1767Get(t, c.base, shareURL[at:])
		if res.StatusCode != http.StatusOK || strings.Contains(string(body), logo) || !strings.Contains(string(body), "/portal/refs/") {
			t.Errorf("%s: the public page did not serve the rewritten reference (%d)", what, res.StatusCode)
		}
		// manage_asset get returns the declared references.
		if got := toStrings(c.call("manage_asset", map[string]any{"action": "get", "asset_id": id})["references"]); !slices.Equal(got, refs) {
			t.Errorf("%s: get answered references %v", what, got)
		}
	}
}

func TestIssue2974_AReaderWhoIsNotAnAdministrator(t *testing.T) {
	admin := connect(t)
	logo := globalLogo2974(t, admin, "brand-"+unique1579())
	c := connectAs(t, devPeerAPIKey)
	page := page2974(logo)
	ref := uploaded2974(t, c, "acc-2974-"+unique1579(), page)
	refs := []string{logo}
	inline := saved2962(t, c, map[string]any{"content_type": "text/html", "content": page, "references": refs})
	fromFile := saved2962(t, c, map[string]any{"content_type": "text/html", "content_ref": ref, "references": refs})
	for what, id := range map[string]string{"inline": inline, "content_ref": fromFile} {
		if got := served2974(t, c, id); strings.Contains(got, logo) || !strings.Contains(got, "/portal/refs/") {
			t.Errorf("%s: the declared reference was not rewritten: %s", what, got)
		}
	}
}

func TestIssue2974_AWriteSaysWhichDeclaredReferenceTheContentDoesNotName(t *testing.T) {
	c := connect(t)
	folder := "acc-2974-" + unique1579()
	_, logo := file2962(t, c, folder, "logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`, "image/svg+xml")
	_, other := file2962(t, c, folder, "other.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`, "image/svg+xml")
	ref := uploaded2974(t, c, folder, page2974(logo))
	out := c.call("save_asset", map[string]any{
		"name": "Acceptance 2974 " + unique1579(), "content_type": "text/html", "content_ref": ref,
		"references": []string{logo, other},
	})
	id := asString(out["asset_id"])
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	if got := toStrings(out["unnamed_references"]); !slices.Equal(got, []string{other}) {
		t.Errorf("save_asset unnamed_references = %v, want [%s]", got, other)
	}
	upd := c.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content_ref": ref, "references": []string{logo, other}})
	if got := toStrings(upd["unnamed_references"]); !slices.Equal(got, []string{other}) {
		t.Errorf("manage_asset update unnamed_references = %v, want [%s]", got, other)
	}
}
