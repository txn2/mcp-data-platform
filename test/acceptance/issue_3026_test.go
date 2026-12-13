//go:build integration

package acceptance

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3026: a file keeps the name it was given beside its
// lowercased address, and every download offers it under that name.
//
// Wire forms: manage_resource takes action, path, filename, content,
// content_type, display_name, description and reference as strings, the one
// form its schema admits for each, and size_bytes and max_files as JSON
// numbers, sent as literal tools/call params; the upload link's PUT carries
// the file as its raw body; the portal routes are GET /api/v1/resources/{id}
// and GET /api/v1/resources/{id}/content.

// create3026 files content at folder/name and returns its reference and id.
func create3026(t *testing.T, c *client, folder, name string) (ref, id string) {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": folder, "filename": name, "display_name": "Acceptance 3026",
		"description": "A file that keeps the name it was given (#3026).", "content": "# Skill\n", "content_type": "text/markdown",
	})
	ref, _ = out["reference"].(string)
	id, _ = out["resource_id"].(string)
	if ref == "" || id == "" {
		t.Fatalf("create %s: %v", name, out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	return ref, id
}

// savedName3026 is the name a Content-Disposition header saves a file as.
func savedName3026(t *testing.T, header string) string {
	t.Helper()
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		t.Fatalf("Content-Disposition %q does not parse: %v", header, err)
	}
	return params["filename"]
}

// get3026 GETs url, with the client's key when withKey, and returns the
// status and the Content-Disposition.
func get3026(t *testing.T, c *client, url string, withKey bool) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	if withKey {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close() //nolint:errcheck // drained below
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, res.Header.Get("Content-Disposition")
}

// TestIssue3026_ACreateKeepsTheNameItWasGiven: SKILL.md is filed at
// skill.md, get and the portal's resource route report the name it was
// given, and a download link and the portal's Download save it as SKILL.md.
func TestIssue3026_ACreateKeepsTheNameItWasGiven(t *testing.T) {
	c := connect(t)
	folder := "acc-3026/" + unique1579()
	ref, id := create3026(t, c, folder, "SKILL.md")

	got := c.call("manage_resource", map[string]any{"action": "get", "reference": ref})
	res, _ := got["resource"].(map[string]any)
	if res["filename"] != "skill.md" || res["original_filename"] != "SKILL.md" {
		t.Fatalf("get reports filename %v, original_filename %v; want skill.md and SKILL.md", res["filename"], res["original_filename"])
	}
	status, row := c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
	if status != http.StatusOK || row["original_filename"] != "SKILL.md" {
		t.Errorf("the Resources page's route answered %d with original_filename %v", status, row["original_filename"])
	}

	link := c.call("manage_resource", map[string]any{"action": "download_link", "reference": ref})
	url, _ := link["url"].(string)
	if url == "" {
		t.Fatalf("download_link: %v", link)
	}
	if status, cd := get3026(t, c, url, false); status != http.StatusOK || savedName3026(t, cd) != "SKILL.md" {
		t.Errorf("the download link answered %d and saves as %q (%s)", status, savedName3026(t, cd), cd)
	}
	if status, cd := get3026(t, c, c.base+"/api/v1/resources/"+id+"/content", true); status != http.StatusOK || savedName3026(t, cd) != "SKILL.md" {
		t.Errorf("the portal's Download answered %d and saves as %q (%s)", status, savedName3026(t, cd), cd)
	}
}

// TestIssue3026_ASecondCreateAtTheSameAddressIsRefused: skill.md is taken by
// SKILL.md, so creating skill.md in the folder is a name clash as before.
func TestIssue3026_ASecondCreateAtTheSameAddressIsRefused(t *testing.T) {
	c := connect(t)
	folder := "acc-3026/" + unique1579()
	create3026(t, c, folder, "SKILL.md")
	res, text, err := c.callRaw("manage_resource", map[string]any{
		"action": "create", "path": folder, "filename": "skill.md", "display_name": "Clash",
		"description": "The address is taken.", "content": "x\n", "content_type": "text/markdown",
	})
	if err != nil || !res.IsError {
		t.Fatalf("a second create at skill.md was not refused: %v %s", err, text)
	}
}

// TestIssue3026_APathPartIsNeverRecorded: ../Evil.md is recorded as Evil.md.
func TestIssue3026_APathPartIsNeverRecorded(t *testing.T) {
	c := connect(t)
	folder := "acc-3026/" + unique1579()
	ref, _ := create3026(t, c, folder, "../Evil.md")
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": ref})
	res, _ := got["resource"].(map[string]any)
	if res["original_filename"] != "Evil.md" || res["filename"] != "evil.md" {
		t.Errorf("../Evil.md was recorded as %v at %v", res["original_filename"], res["filename"])
	}
}

// TestIssue3026_AnUploadLinkRecordsTheNameThePUTCarried: a PUT of Makefile
// to a link that takes each file's name in its URL records Makefile.
func TestIssue3026_AnUploadLinkRecordsTheNameThePUTCarried(t *testing.T) {
	c := connect(t)
	folder := "acc-3026/" + unique1579()
	out := c.call("manage_resource", map[string]any{
		"action": "upload_link", "path": folder, "content_type": "text/plain", "size_bytes": 1000, "max_files": 2,
	})
	link, _ := out["upload_url"].(string)
	if link == "" {
		t.Fatalf("upload_link: %v", out)
	}
	body := []byte("all:\n\techo ok\n")
	status, got := put2639(t, strings.TrimSuffix(link, "/")+"/Makefile", bytes.NewReader(body), int64(len(body)))
	if status != http.StatusCreated {
		t.Fatalf("PUT Makefile answered %d: %v", status, got["_raw"])
	}
	ref, _ := got["reference"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	read := c.call("manage_resource", map[string]any{"action": "get", "reference": ref})
	res, _ := read["resource"].(map[string]any)
	if res["original_filename"] != "Makefile" {
		t.Errorf("the PUT of Makefile recorded original_filename %v", res["original_filename"])
	}
}
