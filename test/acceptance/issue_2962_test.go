//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2962: an asset is saved from a stored file, and a refusal
// names every reference that cannot be used.
//
// Wire forms: save_asset and manage_asset take content_ref as a JSON string, in
// both its forms, mcp:resource:<id> and the file's mcp:// address, content as a
// string, an object and an array, and references as a JSON array of strings.

// file2962 files one document and returns its two names.
func file2962(t *testing.T, c *client, folder, filename, content, ctype string) (reference, uri string) {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": folder, "filename": filename, "display_name": filename,
		"description": "Acceptance #2962.", "content": content, "content_type": ctype,
	})
	reference, uri = asString(out["reference"]), asString(out["uri"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": reference, "force": true})
	})
	return reference, uri
}

// saved2962 saves an asset that is removed when the test ends.
func saved2962(t *testing.T, c *client, args map[string]any) string {
	t.Helper()
	args["name"] = "Acceptance 2962 " + unique1579()
	id := asString(c.call("save_asset", args)["asset_id"])
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

func content2962(c *client, id string) string {
	return asString(c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": id})["content"])
}

func TestIssue2962_AnAssetIsACopyOfAStoredFile(t *testing.T) {
	c := connect(t)
	const page = "<h1>Filed</h1>\n"
	ref, uri := file2962(t, c, "acc-2962-"+unique1579(), "page.html", page, "text/html")
	for _, at := range []string{ref, uri} {
		id := saved2962(t, c, map[string]any{"content_ref": at, "content_type": "text/html"})
		if got := content2962(c, id); got != page {
			t.Errorf("saved from %s: %q", at, got)
		}
		c.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "<p>inline</p>"})
		c.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content_ref": at})
		if got := content2962(c, id); got != page {
			t.Errorf("updated from %s: %q", at, got)
		}
	}
	// A later change to the file leaves the asset as it was.
	id := saved2962(t, c, map[string]any{"content_ref": ref, "content_type": "text/html"})
	c.call("manage_resource", map[string]any{"action": "replace_content", "reference": ref, "content": "<h1>Later</h1>\n"})
	if got := content2962(c, id); got != page {
		t.Errorf("the asset followed its file: %q", got)
	}
}

func TestIssue2962_Refusals(t *testing.T) {
	c := connect(t)
	ref, _ := file2962(t, c, "acc-2962-"+unique1579(), "page.html", "<h1>Filed</h1>\n", "text/html")
	with := func(extra map[string]any) map[string]any {
		extra["name"], extra["content_type"] = "Acceptance 2962", "text/html"
		return extra
	}
	for what, content := range map[string]any{"a string": "<p>x</p>", "an object": map[string]any{"a": 1}, "an array": []any{1}} {
		if msg := refused2539(t, c, "save_asset", with(map[string]any{"content": content, "content_ref": ref})); !strings.Contains(msg, "not both") {
			t.Errorf("content as %s with content_ref: %s", what, msg)
		}
	}
	if msg := refused2539(t, c, "save_asset", with(map[string]any{})); !strings.Contains(msg, "content_ref") {
		t.Errorf("neither: %s", msg)
	}
	// A file the caller cannot read answers as one that is not there.
	peer := connectAs(t, devPeerAPIKey)
	theirs := refused2539(t, peer, "save_asset", with(map[string]any{"content_ref": ref}))
	none := refused2539(t, peer, "save_asset", with(map[string]any{"content_ref": "mcp:resource:no-such-file"}))
	none, _, _ = strings.Cut(none, " "+issue2885Refusal) // a second refusal adds this
	if strings.ReplaceAll(theirs, ref, "X") != strings.ReplaceAll(none, "mcp:resource:no-such-file", "X") {
		t.Errorf("a file of someone else's: %s\none that is not there: %s", theirs, none)
	}
}

func TestIssue2962_ARefusalNamesEveryReferenceAndTheRetryIsSmall(t *testing.T) {
	c := connect(t)
	folder := "acc-2962-" + unique1579()
	_, photo := file2962(t, c, folder, "photo.svg", "<svg xmlns=\"http://www.w3.org/2000/svg\"/>", "image/svg+xml")
	doc, _ := file2962(t, c, folder, "page.html", "<img src=\""+photo+"\">\n", "text/html")
	base := strings.TrimSuffix(photo, "photo.svg")
	save := map[string]any{
		"name": "Acceptance 2962", "content_type": "text/html", "content_ref": doc,
		"references": []string{base + "photo.jpg", base + "nothing-like-it.css", "mcp:asset:no-such-asset"},
	}
	msg := refused2539(t, c, "save_asset", save)
	for _, want := range []string{"3 references", base + "photo.jpg", photo, base + "nothing-like-it.css", "mcp:asset:no-such-asset"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the refusal does not name %s: %s", want, msg)
		}
	}
	// Someone who cannot read the folder is told of no file in it.
	if theirs := refused2539(t, connectAs(t, devPeerAPIKey), "save_asset", map[string]any{
		"name": "Acceptance 2962", "content_type": "text/html", "content": "<p>x</p>", "references": []string{base + "photo.jpg"},
	}); strings.Contains(theirs, "photo.svg") {
		t.Errorf("a refusal named a file its reader cannot read: %s", theirs)
	}
	id := saved2962(t, c, map[string]any{"content_type": "text/html", "content_ref": doc, "references": []string{photo}})
	if got := content2962(c, id); !strings.Contains(got, "<img") {
		t.Errorf("the retry saved %q", got)
	}
}
