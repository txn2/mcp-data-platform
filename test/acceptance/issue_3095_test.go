//go:build integration

package acceptance

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3095: an entry of manage_site publish's files takes
// content_ref, a managed resource whose bytes become the file.
//
// Wire forms: manage_site takes command, site and note as strings, base as an
// integer, and files as a list of objects whose path, content and content_ref
// are strings and delete a boolean; content_ref is sent as the resource's
// mcp:resource:<id> reference and as its mcp:// uri. manage_resource takes
// limit as an integer and action, path, filename, display_name, description, content, content_base64
// and content_type as strings. The portal file route takes path and release in
// the query string.

const (
	app3095   = "console.log('built outside the conversation');\n"
	index3095 = "<h1>acceptance 3095</h1>"
	about3095 = "<p>about</p>"
)

var png3095 = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0xfe, 0x00}

// resource3095 files a resource in c's own library: text in content, bytes in
// content_base64. It answers the reference and the uri.
func resource3095(t *testing.T, c *client, filename string, body []byte, text bool) (ref, uri string) {
	t.Helper()
	args := map[string]any{
		"action": "create", "path": "acc-3095/" + unique1579(), "filename": filename,
		"display_name": "Acceptance 3095 " + filename, "description": "A file a site publishes by reference (#3095).",
	}
	if text {
		args["content"], args["content_type"] = string(body), "text/javascript"
	} else {
		args["content_base64"], args["content_type"] = base64.StdEncoding.EncodeToString(body), "image/png"
	}
	out := c.call("manage_resource", args)
	ref, uri = asString(out["reference"]), asString(out["uri"])
	if ref == "" || uri == "" {
		t.Fatalf("create answered %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	return ref, uri
}

// site3095 is the owner's site with release 1 holding three files.
func site3095(t *testing.T) (*site2604, *client) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "ref3095-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": []map[string]any{
		{"path": "index.html", "content": index3095},
		{"path": "app.js", "content": "console.log('old');"},
		{"path": "about.html", "content": about3095},
	}})
	return s, owner
}

// file3095 is a release's file as the portal's viewer reads it.
func file3095(t *testing.T, s *site2604, path, release string) string {
	t.Helper()
	status, got := s.rest(t, keyOwner2604, http.MethodGet, "/file/content?path="+url.QueryEscape(path)+"&release="+release, nil)
	want2559(t, "reading "+path, status, http.StatusOK, got)
	return asString(got["_raw"])
}

// TestIssue3095_AContentRefReplacesOneFileByteForByte: publish with base and a
// content_ref writes a release whose app.js is the resource's bytes and whose
// other files are unchanged; a PNG named by uri is published byte for byte;
// the answer names dev as serving them, and no folder is made in the library.
func TestIssue3095_AContentRefReplacesOneFileByteForByte(t *testing.T) {
	s, owner := site3095(t)
	appRef, _ := resource3095(t, owner, "app.js", []byte(app3095), true)
	_, pngURI := resource3095(t, owner, "logo.png", png3095, false)

	out := owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": []map[string]any{
		{"path": "app.js", "content_ref": appRef},
		{"path": "img/logo.png", "content_ref": pngURI},
	}})
	if got := file3095(t, s, "app.js", "2"); got != app3095 {
		t.Errorf("app.js is %q, the resource is %q", got, app3095)
	}
	if got := file3095(t, s, "img/logo.png", "2"); got != string(png3095) {
		t.Errorf("logo.png is %q, the resource is %q", got, png3095)
	}
	if file3095(t, s, "index.html", "2") != index3095 || file3095(t, s, "about.html", "2") != about3095 {
		t.Error("a file the publish did not name changed")
	}
	if !strings.Contains(asString(out["served_note"]), "dev now serves app.js, img/logo.png") {
		t.Errorf("the answer does not say which environment serves the files: %v", out)
	}

	listing := owner.call("manage_resource", map[string]any{"action": "list", "limit": 200})
	for _, r := range listing["resources"].([]any) {
		if strings.Contains(asString(asMap(r)["path"]), s.name) {
			t.Errorf("the publish made a folder in the library: %v", asMap(r)["path"])
		}
	}
}

// TestIssue3095_RefusalsTellNothingOfTheResource: content and content_ref
// together are refused; a resource the caller cannot read is refused in the
// words a missing one is; a caller who may not publish is refused without the
// resource being read or named; nothing is published by any of them.
func TestIssue3095_RefusalsTellNothingOfTheResource(t *testing.T) {
	s, owner := site3095(t)
	appRef, _ := resource3095(t, owner, "app.js", []byte(app3095), true)
	refuse := func(c *client, files []map[string]any) string {
		t.Helper()
		res, text, err := c.callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": files})
		if err != nil || !res.IsError {
			t.Fatalf("publish %v was not refused: %v %s", files, err, firstRunes(text, 300))
		}
		return text
	}

	if got := refuse(owner, []map[string]any{{"path": "app.js", "content": "x", "content_ref": appRef}}); !strings.Contains(got, "send content or content_ref, not both") {
		t.Errorf("content and content_ref together answered %s", got)
	}
	if got := refuse(owner, []map[string]any{{"path": "app.js", "delete": true, "content_ref": appRef}}); !strings.Contains(got, "not both") {
		t.Errorf("content_ref and delete together answered %s", got)
	}

	admin := connectAs(t, keyAdmin2604)
	hiddenRef, _ := resource3095(t, admin, "secret.js", []byte("const key = 1;\n"), true)
	missingRef := "mcp:resource:" + strings.Repeat("0", 8) + unique1579()
	hidden := refuse(owner, []map[string]any{{"path": "app.js", "content_ref": hiddenRef}})
	missing := refuse(owner, []map[string]any{{"path": "app.js", "content_ref": missingRef}})
	if strings.ReplaceAll(hidden, hiddenRef, missingRef) != missing {
		t.Errorf("a resource the caller cannot read is refused as %q, a missing one as %q", hidden, missing)
	}
	if strings.Contains(hidden, "secret.js") || strings.Contains(hidden, "const key") {
		t.Errorf("the refusal tells of the resource: %s", hidden)
	}

	owner.call("manage_site", map[string]any{"command": "grant", "site": s.name, "email": emailPeer2604, "level": "view"})
	peer := connectAs(t, keyPeer2604)
	viewer := refuse(peer, []map[string]any{{"path": "app.js", "content_ref": appRef}})
	if strings.Contains(viewer, appRef) || strings.Contains(viewer, "managed resource") {
		t.Errorf("a caller who may not publish was answered about the resource: %s", viewer)
	}

	releases := owner.call("manage_site", map[string]any{"command": "releases", "site": s.name})
	if total, _ := releases["total"].(float64); total != 1 {
		t.Errorf("a refused publish wrote a release: total %v", total)
	}
}
