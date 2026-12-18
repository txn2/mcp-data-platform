//go:build integration

package acceptance

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3089: manage_resource copy and move take several files, by
// references or by filenames in a folder, up to 500, and answer applied and
// skipped; download_link with references, filenames or a folder answers one
// link to a zip of them, up to 1,000; and the portal's Download of a selection
// mints the same zip. The threat model: the zip holds only what the caller
// could download one at a time when the link was made, and names the rest as
// left out; a folder's link holds the files the folder held then, so a file
// added later is never in it; the link carries only its signed id, so its URL
// stays under 512 bytes for 1,000 files; every entry name is a relative path with no
// "..", no leading slash and no drive letter; and the audit row of a bulk copy
// names each file's reference and never its content.
//
// Wire forms: manage_resource copy and move take references as a JSON array of
// strings, each entry in both forms the schema admits (an mcp:resource:<id>
// reference and an mcp:// address), or filenames as a JSON array of strings
// with folder as a string (a path, and an mcp:// address ending in /); path,
// if_exists and expires as strings; download_link takes the same, or folder
// alone. The portal route is POST /api/v1/resources/zip-links with a JSON
// object {scope, scope_id, path, ids, folders, expires}. The zip link is
// fetched with plain GET and HEAD requests carrying no credential.

const path3089 = "acceptance-3089"

// file3089 is one file filed for a criterion.
type file3089 struct{ id, ref, uri, name, folder, body string }

// create3089 files a small CSV as c in folder and removes it when the test
// ends.
func create3089(t *testing.T, c *client, folder, name, marker string) file3089 {
	t.Helper()
	body := fmt.Sprintf("name,marker\n%s,%s\n", name, marker)
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": folder, "filename": name, "display_name": name,
		"description": "Acceptance #3089: a file copied, moved or zipped in a list.", "content": body, "content_type": "text/csv",
	})
	f := file3089{id: asString(out["resource_id"]), ref: asString(out["reference"]), uri: asString(out["uri"]), name: name, folder: folder, body: body}
	if f.id == "" || f.ref == "" || f.uri == "" {
		t.Fatalf("manage_resource create answered %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = connect(t).callRaw("manage_resource", map[string]any{"action": "delete", "reference": f.ref, "force": true})
	})
	return f
}

// folder3089 is a fresh folder in the caller's library.
func folder3089(label string) string { return path3089 + "/" + label + "-" + unique1579() }

// placed3089 is a copy or move naming several files, decoded.
type placed3089 struct {
	requested int
	applied   []map[string]any
	skipped   []map[string]any
	message   string
}

func place3089(t *testing.T, c *client, args map[string]any) placed3089 {
	t.Helper()
	out := c.call("manage_resource", args)
	for _, p := range asList(out["applied"]) {
		ref := asString(p["reference"])
		t.Cleanup(func() {
			_, _, _ = connect(t).callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
		})
	}
	return placed3089{requested: asInt(out["requested"]), applied: asList(out["applied"]), skipped: asList(out["skipped"]), message: asString(out["message"])}
}

// listed3089 is the filenames c sees in folder.
func listed3089(t *testing.T, c *client, folder string) []string {
	t.Helper()
	names := []string{}
	for _, r := range asList(c.call("manage_resource", map[string]any{"action": "list", "path": folder, "limit": 100})["resources"]) {
		if asString(r["path"]) == folder {
			names = append(names, asString(r["filename"]))
		}
	}
	slices.Sort(names)
	return names
}

// fetchZip3089 downloads a zip link with no credential and opens it.
func fetchZip3089(t *testing.T, link string) map[string]string {
	t.Helper()
	status, _, body := fetch2847(t, link)
	if status != http.StatusOK {
		t.Fatalf("the zip link answered %d: %.300s", status, body)
	}
	return unzip3089(t, []byte(body))
}

// drive3089 is a Windows drive letter at the start of a name.
var drive3089 = regexp.MustCompile(`^[A-Za-z]:`)

// unzip3089 is a zip's entries by name, each name checked to be a safe
// relative path.
func unzip3089(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("the download is not a zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, `\`) || drive3089.MatchString(f.Name) {
			t.Errorf("the zip holds an unsafe entry name %q", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatalf("opening entry %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		out[f.Name] = string(b)
	}
	return out
}

// Criterion 1: copy naming 12 files by reference, one of them a file the
// caller cannot read, copies the 11 and lists the twelfth as skipped. The
// references are sent in both entry forms.
func TestIssue3089_CopyTwelveByReference(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	src, dst := folder3089("src"), folder3089("dst")
	refs := []any{}
	for i := range 11 {
		f := create3089(t, owner, src, fmt.Sprintf("part-%02d.csv", i), "m")
		if i%2 == 0 {
			refs = append(refs, f.ref)
		} else {
			refs = append(refs, f.uri)
		}
	}
	private := create3089(t, connect(t), folder3089("admin-only"), "private-"+unique1579()+".csv", "m")
	refs = append(refs, private.ref)
	out := place3089(t, owner, map[string]any{"action": "copy", "references": refs, "path": dst})
	if out.requested != 12 || len(out.applied) != 11 || len(out.skipped) != 1 || asString(out.skipped[0]["reference"]) != private.ref {
		t.Fatalf("copy of 12 with one unreadable: requested %d, applied %d, skipped %v", out.requested, len(out.applied), out.skipped)
	}
	if got := listed3089(t, owner, dst); len(got) != 11 {
		t.Errorf("the target holds %d files after the copy: %v", len(got), got)
	}
	if got := listed3089(t, owner, src); len(got) != 11 {
		t.Errorf("a copy changed the source folder: %v", got)
	}
}

// Criterion 2: copy by filenames with if_exists unset skips a name the target
// already holds and says so; with if_exists=replace it writes that file's
// next version. The folder is sent as a path and as an mcp:// address.
func TestIssue3089_CopyByFilenameAndReplace(t *testing.T) {
	c := connect(t)
	src, dst := folder3089("src"), folder3089("dst")
	a, b := create3089(t, c, src, "a.csv", "new-a"), create3089(t, c, src, "b.csv", "new-b")
	taken := create3089(t, c, dst, "b.csv", "old-b")
	out := place3089(t, c, map[string]any{"action": "copy", "folder": src, "filenames": []any{a.name, b.name}, "path": dst})
	if len(out.applied) != 1 || len(out.skipped) != 1 || asString(out.skipped[0]["filename"]) != "b.csv" ||
		!strings.Contains(asString(out.skipped[0]["reason"]), "already") {
		t.Fatalf("copy onto a taken name: %+v", out)
	}
	folderURI := strings.TrimSuffix(a.uri, a.name)
	out = place3089(t, c, map[string]any{"action": "copy", "folder": folderURI, "filenames": []any{b.name}, "path": dst, "if_exists": "replace"})
	if len(out.applied) != 1 || asString(out.applied[0]["resource_id"]) != taken.id || asInt(out.applied[0]["version"]) != 2 {
		t.Fatalf("copy with if_exists=replace: %+v", out)
	}
	if got := content3088(t, c, taken.id); got != b.body {
		t.Errorf("the replaced file reads %q, want the copied bytes", got)
	}
}

// Move takes several files by filename, as copy does, and leaves none behind.
func TestIssue3089_MoveSeveral(t *testing.T) {
	c := connect(t)
	src, dst := folder3089("src"), folder3089("dst")
	a, b := create3089(t, c, src, "a.csv", "m"), create3089(t, c, src, "b.csv", "m")
	out := place3089(t, c, map[string]any{"action": "move", "folder": src, "filenames": []any{a.name, b.name}, "path": dst})
	if len(out.applied) != 2 || len(out.skipped) != 0 {
		t.Fatalf("move of two: %+v", out)
	}
	if got := listed3089(t, c, dst); !slices.Equal(got, []string{"a.csv", "b.csv"}) {
		t.Errorf("the target holds %v after the move", got)
	}
	if got := listed3089(t, c, src); len(got) != 0 {
		t.Errorf("the move left %v behind", got)
	}
}

// Threat model: the audit row of a bulk copy names each file's reference and
// never its content.
func TestIssue3089_TheCopyAuditNamesReferencesOnly(t *testing.T) {
	c := connect(t)
	marker := "secret-body-3089-" + unique1579()
	src, dst := folder3089("src"), folder3089("dst")
	a, b := create3089(t, c, src, "a.csv", marker), create3089(t, c, src, "b.csv", marker)
	place3089(t, c, map[string]any{"action": "copy", "references": []any{a.ref, b.uri}, "path": dst})
	db := devDB(t)
	issue1904Await(t, "the bulk copy's audit row", func() bool {
		var n int
		// The audit sanitizer takes the library out of an mcp:// URI, so the
		// row is found by the copy's target and the id reference it names.
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_resource'
			AND parameters->>'path' = $1 AND parameters::text LIKE '%' || $2 || '%'`, dst, a.ref).Scan(&n)
		return err == nil && n > 0
	})
	var copyLeaks int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_resource'
		AND parameters->>'action' = 'copy' AND (parameters::text LIKE '%' || $1 || '%' OR COALESCE(error_message, '') LIKE '%' || $1 || '%')`, marker).Scan(&copyLeaks); err != nil {
		t.Fatalf("reading the copy's audit row: %v", err)
	}
	if copyLeaks != 0 {
		t.Errorf("%d bulk copy audit rows carry the files' content", copyLeaks)
	}
}

// Criterion 3 and 4: download_link with a folder answers one link whose zip
// holds the folder's files, below it, with names and bytes unchanged; a
// single download expires within the hour and ends after its first download,
// a six-hour link six hours out.
func TestIssue3089_AFolderZip(t *testing.T) {
	c := connect(t)
	folder := folder3089("zip")
	files := []file3089{create3089(t, c, folder, "orders.csv", "1"), create3089(t, c, folder, "refunds.csv", "2"), create3089(t, c, folder+"/raw", "events.csv", "3")}
	out := c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder})
	link := asString(out["url"])
	expires, err := time.Parse(time.RFC3339, asString(out["expires_at"]))
	if link == "" || out["expires"] != "single_download" || err != nil || time.Until(expires) > 61*time.Minute || time.Until(expires) < 55*time.Minute {
		t.Fatalf("download_link of a folder answered %v", out)
	}
	if status, _, _ := request2847(t, http.MethodHead, link, ""); status != http.StatusOK {
		t.Errorf("a HEAD of the zip link answered %d", status)
	}
	got := fetchZip3089(t, link)
	want := map[string]string{"orders.csv": files[0].body, "refunds.csv": files[1].body, "raw/events.csv": files[2].body}
	if asJSON(got) != asJSON(want) {
		t.Errorf("the folder's zip holds %v, want %v", got, want)
	}
	if status, _, _ := fetch2847(t, link); status != http.StatusForbidden {
		t.Errorf("a second download of a single-download zip answered %d", status)
	}
	six := c.call("manage_resource", map[string]any{"action": "download_link", "folder": strings.TrimSuffix(files[0].uri, files[0].name), "expires": "6h"})
	expires, err = time.Parse(time.RFC3339, asString(six["expires_at"]))
	if err != nil || time.Until(expires) < 355*time.Minute || time.Until(expires) > 361*time.Minute {
		t.Errorf("a six-hour zip link expires at %v", six["expires_at"])
	}
	for range 2 {
		if got := fetchZip3089(t, asString(six["url"])); len(got) != 3 {
			t.Errorf("the six-hour zip holds %d files", len(got))
		}
	}
}

// Threat model: a folder's link holds what the folder held when it was made;
// a file added later, or a later version of a file, is never in it.
func TestIssue3089_AFolderLinkNeverGrows(t *testing.T) {
	c := connect(t)
	folder := folder3089("pinned")
	a := create3089(t, c, folder, "a.csv", "before")
	link := asString(c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder, "expires": "6h"})["url"])
	create3089(t, c, folder, "later.csv", "after")
	c.call("manage_resource", map[string]any{"action": "replace_content", "reference": a.ref, "content": "name,marker\na.csv,changed\n"})
	got := fetchZip3089(t, link)
	if len(got) != 1 || got["a.csv"] != a.body {
		t.Errorf("a folder's link grew or changed after it was made: %v", got)
	}
}

// Threat model: a zip of references holds only what the caller could
// download one at a time, and names the rest as left out; the file names in
// the zip are the files' own.
func TestIssue3089_AZipLeavesOutWhatTheCallerCannotDownload(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	folder := folder3089("mine")
	a, b := create3089(t, owner, folder, "a.csv", "1"), create3089(t, owner, folder, "b.csv", "2")
	private := create3089(t, connect(t), folder3089("admin-only"), "private-"+unique1579()+".csv", "secret")
	out := owner.call("manage_resource", map[string]any{"action": "download_link", "references": []any{a.ref, b.uri, private.ref}})
	left := asList(out["left_out"])
	if len(left) != 1 || asString(left[0]["reference"]) != private.ref || strings.Contains(asJSON(out), private.name) {
		t.Fatalf("the zip of three with one unreadable answered %v", out)
	}
	got := fetchZip3089(t, asString(out["url"]))
	if len(got) != 2 || got["a.csv"] != a.body || got["b.csv"] != b.body {
		t.Errorf("the zip holds %v", got)
	}
	byName := owner.call("manage_resource", map[string]any{"action": "download_link", "folder": folder, "filenames": []any{"a.csv", "missing.csv"}})
	if len(asList(byName["files"])) != 1 || len(asList(byName["left_out"])) != 1 {
		t.Errorf("a zip of filenames with one missing answered %v", byName)
	}
}

// Criterion 5: the portal's Download of a selection, a folder in view with a
// file and a folder selected, gives the same zip the tool gives; the portal's
// zip names a file the caller cannot download by its id alone; and an empty
// list answers [] not null.
func TestIssue3089_ThePortalDownloadsTheSameZip(t *testing.T) {
	c := connect(t)
	folder := folder3089("portal")
	a := create3089(t, c, folder, "a.csv", "1")
	create3089(t, c, folder+"/raw", "events.csv", "2")
	byTool := fetchZip3089(t, asString(c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder})["url"]))

	status, out := c.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{
		"scope": "user", "path": folder, "ids": []string{a.id}, "folders": []string{folder + "/raw"},
	}))
	if status != http.StatusOK || out["name"] != folder[strings.LastIndex(folder, "/")+1:]+".zip" || asInt(out["files"]) != 2 {
		t.Fatalf("the portal's zip link answered %d %v", status, out)
	}
	if left, ok := out["left_out"].([]any); !ok || len(left) != 0 {
		t.Errorf("left_out of a zip that left nothing out is %v, not []", out["left_out"])
	}
	if byPortal := fetchZip3089(t, asString(out["url"])); asJSON(byPortal) != asJSON(byTool) {
		t.Errorf("the portal's zip %v differs from the tool's %v", byPortal, byTool)
	}

	owner := connectAs(t, devOwnerAPIKey)
	mine := create3089(t, owner, folder3089("owner"), "mine.csv", "3")
	status, out = owner.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{
		"scope": "user", "path": "", "ids": []string{mine.id, a.id}, "expires": "6h",
	}))
	left := asList(out["left_out"])
	if status != http.StatusOK || len(left) != 1 || left[0]["id"] != a.id || strings.Contains(asJSON(out), a.name) {
		t.Errorf("the portal's zip with a file the caller cannot download answered %d %v", status, out)
	}
}

// Download of more than 1,000 files is refused with the limit and nothing is
// minted.
func TestIssue3089_MoreThanAThousandIsRefused(t *testing.T) {
	c := connect(t)
	ids := make([]string, 0, 1001)
	refs := make([]any, 0, 1001)
	for i := range 1001 {
		id := fmt.Sprintf("%032x", i+1)
		ids = append(ids, id)
		refs = append(refs, "mcp:resource:"+id)
	}
	res, text, err := c.callRaw("manage_resource", map[string]any{"action": "download_link", "references": refs})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "1000") {
		t.Errorf("a zip of 1,001 references: %v %s", err, text)
	}
	mine := create3089(t, c, folder3089("many"), "one.csv", "1")
	status, out := c.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{"scope": "user", "ids": append(ids, mine.id)}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["error"]), "up to 1,000 files picked one by one. This selection has 1002") {
		t.Errorf("the portal's zip of 1,002 answered %d %v", status, out)
	}
}

// The link's URL carries only its signed id: a zip of 1,000 files, by the tool
// and by the portal, has a URL under 512 bytes, and it downloads all 1,000.
func TestIssue3089_AThousandFileLinkStaysShort(t *testing.T) {
	c := connect(t)
	folder := folder3089("thousand")
	entries := make([]issue1879Entry, 0, 1000)
	for i := range 1000 {
		entries = append(entries, issue1879Entry{name: fmt.Sprintf("f%04d.csv", i), body: fmt.Sprintf("n\n%d\n", i)})
	}
	archive := issue1879Store(t, c, "thousand-"+unique1579()+".zip", issue1879Zip(t, entries...))
	issue1879Cleanup(t, c, archive)
	// 1,000 members run as a background job (#3141); summary false answers each.
	members := issue1879Members(t, extract3141(t, c, map[string]any{"action": "extract", "reference": archive, "path": folder, "summary": false}))
	refs := make([]any, 0, len(members))
	for _, m := range members {
		refs = append(refs, m["reference"])
	}
	t.Cleanup(func() {
		for start := 0; start < len(refs); start += 500 {
			batch := refs[start:min(start+500, len(refs))]
			_, _, _ = connect(t).callRaw("manage_resource", map[string]any{"action": "delete", "references": batch, "force": true})
		}
	})
	if len(refs) != 1000 {
		t.Fatalf("the extract filed %d files, want 1000", len(refs))
	}

	byTool := c.call("manage_resource", map[string]any{"action": "download_link", "folder": folder, "expires": "6h"})
	status, byPortal := c.rest(http.MethodPost, "/api/v1/resources/zip-links", jsonBody(t, map[string]any{
		"scope": "user", "path": folder, "folders": []string{folder},
	}))
	// A folder's answer counts every file and names the first 50 (#3153).
	if status != http.StatusOK || asInt(byPortal["files"]) != 1000 || asInt(byTool["file_count"]) != 1000 || len(asList(byTool["files"])) != 50 {
		t.Fatalf("a zip of 1,000 files: the tool answered %.300v, the portal %d %.300v", byTool, status, byPortal)
	}
	for name, link := range map[string]string{"tool": asString(byTool["url"]), "portal": asString(byPortal["url"])} {
		if len(link) == 0 || len(link) >= 512 {
			t.Errorf("the %s's link to 1,000 files is %d bytes, want under 512: %.600s", name, len(link), link)
		}
		got := fetchZip3089(t, link)
		if len(got) != 1000 || got["f0000.csv"] != "n\n0\n" || got["f0999.csv"] != "n\n999\n" {
			t.Errorf("the %s's zip holds %d files", name, len(got))
		}
	}
}
