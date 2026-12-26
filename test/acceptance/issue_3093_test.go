//go:build integration

package acceptance

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3093: manage_site export files a zip of a release in the
// caller's library and answers its reference and a download link; the portal's
// Download release does the same through its route.
//
// Wire forms: manage_site takes command, site, environment, path, filename,
// scope and archive as strings, release as an integer, rendered as a boolean
// (sent as true, as false and left out), and files as a list of objects whose
// path, content and encoding are strings (content utf-8 text, or base64 with
// encoding "base64"). The portal route takes a JSON object whose rendered is
// a boolean and path and filename strings, sent as {} and with each field.
// manage_resource takes action and path as strings.

var (
	png3093   = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0xff, 0x00}
	woff3093  = []byte{'w', 'O', 'F', '2', 0, 1, 0, 0, 0xde, 0xad, 0xbe, 0xef}
	files3093 = map[string][]byte{
		"index.html":       []byte("<!doctype html><h1>acceptance 3093</h1>"),
		"css/site.css":     []byte("body{color:#123}\n"),
		"img/logo.png":     png3093,
		"fonts/text.woff2": woff3093,
	}
)

// publish3093 publishes files3093 to the site's dev, the binary ones as base64.
func publish3093(t *testing.T, c *client, site string) {
	t.Helper()
	files := []map[string]any{}
	for path, body := range files3093 {
		f := map[string]any{"path": path, "content": string(body)}
		if strings.HasSuffix(path, ".png") || strings.HasSuffix(path, ".woff2") {
			f["content"], f["encoding"] = base64.StdEncoding.EncodeToString(body), "base64"
		}
		files = append(files, f)
	}
	c.call("manage_site", map[string]any{"command": "publish", "site": site, "files": files})
}

// zipOf3093 downloads link and reads the zip's entries.
func zipOf3093(t *testing.T, link string) map[string][]byte {
	t.Helper()
	status, _, body := fetch2847(t, link)
	if status != http.StatusOK {
		t.Fatalf("the download link answered %d: %s", status, firstRunes(body, 200))
	}
	zr, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("the download is not a zip: %v", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatalf("opening %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		out[f.Name] = b
	}
	return out
}

// export3093 exports through manage_site and reads the zip it filed.
func export3093(t *testing.T, c *client, args map[string]any) (map[string]any, map[string][]byte) {
	t.Helper()
	args["command"] = "export"
	out := c.call("manage_site", args)
	link, ref := asString(out["download_link"]), asString(out["reference"])
	if link == "" || ref == "" {
		t.Fatalf("export answered no reference or download_link: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	return out, zipOf3093(t, link)
}

// TestIssue3093_TheZipHoldsTheReleaseByteForByte: an export of a release with
// HTML, CSS, PNG and woff2 files gives a zip whose entries are the release's
// files path for path and byte for byte, filed in the caller's own library
// where nobody else sees it.
func TestIssue3093_TheZipHoldsTheReleaseByteForByte(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "exp3093-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)

	out, entries := export3093(t, owner, map[string]any{"site": s.name, "environment": "dev"})
	if len(entries) != len(files3093) {
		t.Errorf("the zip holds %d entries, the release %d", len(entries), len(files3093))
	}
	for path, want := range files3093 {
		if !bytes.Equal(entries[path], want) {
			t.Errorf("%s in the zip is %q, the release's is %q", path, entries[path], want)
		}
	}
	res := asMap(out["resource"])
	if res["path"] != "exports/sites/"+s.name || res["filename"] != s.name+"-1.zip" || res["scope"] != "user" {
		t.Errorf("the zip was filed at %v/%v in scope %v, not the caller's exports/sites/%s", res["path"], res["filename"], res["scope"], s.name)
	}
	if out["served"] == true || !strings.Contains(asString(out["message"]), "Nobody else sees it until you share it.") {
		t.Errorf("a zip in the caller's library reads as served: %v", out["message"])
	}

	again, by := export3093(t, owner, map[string]any{"site": s.name, "release": 1, "filename": s.name + "-again.zip"})
	if again["release"] != float64(1) || !bytes.Equal(by["img/logo.png"], png3093) {
		t.Errorf("an export by release number answered %v", again)
	}
	taken, text, err := owner.callRaw("manage_site", map[string]any{"command": "export", "site": s.name, "release": 1})
	if err != nil || !taken.IsError || !strings.Contains(text, "already exists in exports/sites/"+s.name) {
		t.Errorf("an export onto a taken name answered %v %s", err, firstRunes(text, 300))
	}
}

const (
	layout3093 = "<html><body class=\"acc3093\">{{ content }}</body></html>"
	page3093   = "---\nlayout: base\ntitle: Home\n---\n<h1>{{ page.title }}</h1>"
)

// TestIssue3093_RenderedGivesServedPagesAndTheSourcePublishesBack: rendered
// true on a site with layouts gives the served HTML, false the templates, and
// the source zip published back with publish archive= to a new site gives the
// same served output.
func TestIssue3093_RenderedGivesServedPagesAndTheSourcePublishesBack(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "lay3093-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": []map[string]any{
		{"path": "_layouts/base.html", "content": layout3093},
		{"path": "index.html", "content": page3093},
		{"path": "img/logo.png", "content": base64.StdEncoding.EncodeToString(png3093), "encoding": "base64"},
	}})

	_, served := export3093(t, owner, map[string]any{"site": s.name, "environment": "dev", "rendered": true})
	if page := string(served["index.html"]); !strings.Contains(page, `class="acc3093"`) || !strings.Contains(page, "<h1>Home</h1>") {
		t.Fatalf("the served zip's index.html is %q, not the rendered page", page)
	}
	if _, ok := served["_layouts/base.html"]; ok {
		t.Error("the served zip holds the layout")
	}
	srcOut, source := export3093(t, owner, map[string]any{"site": s.name, "environment": "dev", "rendered": false})
	if string(source["_layouts/base.html"]) != layout3093 || string(source["index.html"]) != page3093 {
		t.Fatalf("the source zip holds %q and %q", source["_layouts/base.html"], source["index.html"])
	}
	if asMap(srcOut["resource"])["filename"] != s.name+"-1-source.zip" {
		t.Errorf("the source zip is named %v", asMap(srcOut["resource"])["filename"])
	}
	_, defaulted := export3093(t, owner, map[string]any{"site": s.name, "release": 1, "filename": "left-out.zip"})
	if string(defaulted["index.html"]) != string(served["index.html"]) {
		t.Error("rendered left out did not export the served pages")
	}

	copySite := newSite2604(t, keyOwner2604, "back3093-")
	owner.call("manage_site", map[string]any{"command": "publish", "site": copySite.name, "archive": asString(srcOut["reference"])})
	_, again := export3093(t, owner, map[string]any{"site": copySite.name, "environment": "dev"})
	if len(again) != len(served) {
		t.Errorf("the site published from the source zip serves %d files, the original %d", len(again), len(served))
	}
	for path, want := range served {
		if !bytes.Equal(again[path], want) {
			t.Errorf("%s from the source zip is %q, the original serves %q", path, again[path], want)
		}
	}
}

// TestIssue3093_OnlyAnEditorExports: someone who can view the site but not
// edit it is refused, by the tool and the portal route, and nothing is
// written to their library.
func TestIssue3093_OnlyAnEditorExports(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "ed3093-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)
	owner.call("manage_site", map[string]any{"command": "grant", "site": s.name, "email": emailPeer2604, "level": "view"})

	peer := connectAs(t, keyPeer2604)
	for _, args := range []map[string]any{
		{"command": "export", "site": s.name, "environment": "dev"},
		{"command": "export", "site": s.name, "environment": "prod", "rendered": true},
		{"command": "export", "site": s.name, "release": 1, "rendered": false},
	} {
		res, text, err := peer.callRaw("manage_site", args)
		if err != nil || !res.IsError {
			t.Errorf("a viewer's export %v was not refused: %v %s", args, err, firstRunes(text, 200))
		}
	}
	status, got := s.rest(t, keyPeer2604, http.MethodPost, "/releases/1/export", map[string]any{})
	if status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("a viewer's portal export answered %d: %v", status, got["_raw"])
	}
	listing := peer.call("manage_resource", map[string]any{"action": "list", "path": "exports/sites/" + s.name})
	if total, _ := listing["total"].(float64); total != 0 {
		t.Fatalf("a refused export wrote %v files to the viewer's library: %v", total, listing["resources"])
	}
}

// TestIssue3093_DownloadReleaseInThePortalGivesTheSameZip: the portal route
// Download release calls files the same zip in the caller's library, under
// the name the caller gives, and answers a download link.
func TestIssue3093_DownloadReleaseInThePortalGivesTheSameZip(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "ui3093-")
	owner := connectAs(t, keyOwner2604)
	publish3093(t, owner, s.name)
	_, viaTool := export3093(t, owner, map[string]any{"site": s.name, "release": 1})

	status, got := s.rest(t, keyOwner2604, http.MethodPost, "/releases/1/export", map[string]any{"rendered": true, "path": "exports/sites/" + s.name, "filename": "portal.zip"})
	want2559(t, "Download release", status, http.StatusOK, got)
	if asMap(got["resource"])["filename"] != "portal.zip" {
		t.Errorf("the portal filed %v", asMap(got["resource"])["filename"])
	}
	portalRef := asString(got["reference"])
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_resource", map[string]any{"action": "delete", "reference": portalRef})
	})
	viaPortal := zipOf3093(t, asString(got["download_link"]))
	if len(viaPortal) != len(viaTool) {
		t.Fatalf("the portal's zip holds %d entries, the tool's %d", len(viaPortal), len(viaTool))
	}
	for path, want := range viaTool {
		if !bytes.Equal(viaPortal[path], want) {
			t.Errorf("%s differs between the portal's zip and the tool's", path)
		}
	}
	status, empty := s.rest(t, keyOwner2604, http.MethodPost, "/releases/1/export", map[string]any{"filename": "empty-body.zip"})
	want2559(t, "Download release with only a name", status, http.StatusOK, empty)
	emptyRef := asString(empty["reference"])
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_resource", map[string]any{"action": "delete", "reference": emptyRef})
	})
	status, taken := s.rest(t, keyOwner2604, http.MethodPost, "/releases/1/export", map[string]any{"filename": "portal.zip"})
	if status == http.StatusOK || !strings.Contains(asString(taken["_raw"]), "already exists in") {
		t.Errorf("a taken name answered %d: %v", status, taken["_raw"])
	}
}

// TestIssue3093_ServedFoldersAndContentFoldersAreSaid: a zip filed in a folder
// a site serves says it is served now; a site's content folders are named as
// left out of the zip.
func TestIssue3093_ServedFoldersAndContentFoldersAreSaid(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "srv3093-")
	admin := connectAs(t, keyAdmin2604)
	publish3093(t, admin, s.name)
	served := "acc-3093/" + unique1579() + "/files"
	posts := "acc-3093/" + unique1579() + "/posts"
	admin.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{
		{"prefix": "/files/", "scope": "global", "folder": served},
		{"prefix": "/news/", "scope": "global", "folder": posts, "content": true},
	}})

	out, _ := export3093(t, admin, map[string]any{"site": s.name, "release": 1, "scope": "global", "path": served})
	if out["served"] != true || !strings.Contains(asString(out["message"]), "A site serves this folder") {
		t.Errorf("a zip filed in a served folder does not say so: served %v, %v", out["served"], out["message"])
	}
	left := asMap(out["left_out"])
	if fmt.Sprint(left["content_folders"]) != "["+posts+"]" || !strings.Contains(asString(left["note"]), "not in the zip") {
		t.Errorf("the content folder is not named as left out: %v", out["left_out"])
	}
}
