//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// Acceptance for #2946: manage_resource copies and moves a stored file.
//
// Wire forms: manage_resource takes action, reference, path, filename, scope,
// scope_id and if_exists as JSON strings, one form each; the portal's move is
// PATCH /api/v1/resources/{id} with the same names in a JSON object.

func copy2946(c *client, args map[string]any) (map[string]any, string) {
	c.t.Helper()
	res, text, err := c.callRaw("manage_resource", args)
	if err != nil {
		c.t.Fatal(err)
	}
	if res.IsError {
		return nil, text
	}
	out := c.parse(text)
	if id, _ := out["resource_id"].(string); id != "" {
		c.t.Cleanup(func() { connect(c.t).rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	}
	return out, text
}

func TestIssue2946_ACopyReachesASiteAndTheOriginalStays(t *testing.T) {
	s := mediaSite2591(t)
	owner := connectAs(t, keyOwner2604)
	lib := newLibrary2591(t, keyOwner2604)
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("image-bytes-", 400))
	lib.upload(t, keyOwner2604, "", "first.png", "image/png", png)
	owner.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{lib.mount("/media/")}})

	elsewhere := newLibrary2591(t, keyOwner2604)
	elsewhere.folder += "-private"
	id := elsewhere.upload(t, keyOwner2604, "", "photo.png", "image/png", png)
	args := map[string]any{"action": "copy", "reference": "mcp:resource:" + id, "path": lib.folder, "filename": "team.png"}
	out, text := copy2946(owner, args)
	if out == nil || out["resource_id"] == id || !strings.Contains(asString(out["message"]), "site serves this folder") {
		t.Fatalf("the copy: %s", text)
	}
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := getMedia2591(t, s, "/media/team.png", nil)
		return r, r.status == http.StatusOK
	})
	if r.status != http.StatusOK || r.body != string(png) {
		t.Errorf("the site serves the copy with %d and %d bytes", r.status, len(r.body))
	}
	if _, row := owner.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody); row["path"] != elsewhere.folder {
		t.Errorf("the original moved: %v", row)
	}

	// What is there is refused, and replaced only when asked.
	if out, text := copy2946(owner, map[string]any{"action": "copy", "reference": "mcp:resource:" + id, "path": lib.folder, "filename": "team.png"}); out != nil {
		t.Errorf("a copy onto a file that is there: %s", text)
	}
	again, text := copy2946(owner, map[string]any{"action": "copy", "reference": "mcp:resource:" + id, "path": lib.folder, "filename": "team.png", "if_exists": "replace"})
	if again == nil || again["resource_id"] != out["resource_id"] || again["version"] != float64(2) {
		t.Errorf("a replacing copy: %s", text)
	}
	issue1904Await(t, "the copy's audit row", func() bool {
		return issue1904Count(t, devDB(t), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_resource' AND parameters::text LIKE '%'||$1||'%' AND parameters::text LIKE '%'||$2||'%'`, id, lib.folder) > 0
	})
}

func TestIssue2946_ACopyPastAToolCallsSize(t *testing.T) {
	c := connect(t)
	body := archive2639(t, 20<<20)
	at := "acc-2946/" + unique1579()
	link := link2639(t, c, at, "big.zip", "application/zip", int64(len(body)), nil)
	u, _ := link["upload_url"].(string)
	status, up := put2639(t, u, bytes.NewReader(body), int64(len(body)))
	id, _ := up["resource_id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("the upload: %d %v", status, up["_raw"])
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	out, text := copy2946(c, map[string]any{"action": "copy", "reference": "mcp:resource:" + id, "path": at + "/copies"})
	if out == nil {
		t.Fatalf("the copy was refused: %s", text)
	}
	_, row := c.rest(http.MethodGet, "/api/v1/resources/"+fmt.Sprint(out["resource_id"]), http.NoBody)
	if row["size_bytes"] != float64(len(body)) {
		t.Errorf("the copy is %v bytes, want %d", row["size_bytes"], len(body))
	}
}

func TestIssue2946_WhoCopiesAndMoves(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	lib := newLibrary2591(t, devOwnerAPIKey)
	id := lib.upload(t, devOwnerAPIKey, "", "mine.txt", "text/plain", []byte("mine"))
	ref := "mcp:resource:" + id

	// A library the caller cannot write: nothing is written there.
	for _, action := range []string{"copy", "move"} {
		if out, text := copy2946(owner, map[string]any{"action": action, "reference": ref, "path": lib.folder, "scope": "global"}); out != nil {
			t.Errorf("%s into the global library: %s", action, text)
		}
		// A source the caller cannot read is not found.
		out, text := copy2946(peer, map[string]any{"action": action, "reference": ref, "path": "acc-2946"})
		if out != nil || !strings.Contains(text, "no such managed resource") {
			t.Errorf("a stranger's %s: %s", action, text)
		}
	}
	if n := issue1904Count(t, devDB(t), `SELECT count(*) FROM resources WHERE scope = 'global' AND path = $1`, lib.folder); n != 0 {
		t.Errorf("%d files reached the global library", n)
	}
}

// A move through the tool is the portal's move: the id stays, and an asset
// that referenced the file still loads it.
func TestIssue2946_AMoveKeepsTheFile(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	lib := newLibrary2591(t, devOwnerAPIKey)
	byTool := lib.upload(t, devOwnerAPIKey, "", "a.png", "image/png", pngBytes(t))
	byPortal := lib.upload(t, devOwnerAPIKey, "", "b.png", "image/png", pngBytes(t))
	_, row := owner.rest(http.MethodGet, "/api/v1/resources/"+byTool, http.NoBody)
	was, _ := row["uri"].(string)
	saved := owner.call("save_asset", map[string]any{
		"name": "Acc 2946 " + unique1579(), "content_type": "text/html", "description": "Acceptance #2946.",
		"content": `<img src="` + was + `">`, "references": []string{was},
	})
	assetID, _ := saved["asset_id"].(string)
	t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/portal/assets/"+assetID, http.NoBody) })

	to := lib.folder + "/moved"
	out, text := copy2946(owner, map[string]any{"action": "move", "reference": "mcp:resource:" + byTool, "path": to})
	if out == nil || out["resource_id"] != byTool {
		t.Fatalf("the move: %s", text)
	}
	if status, got := owner.rest(http.MethodPatch, "/api/v1/resources/"+byPortal, jsonBody(t, map[string]any{"path": to})); status != http.StatusOK {
		t.Fatalf("the portal's move: %d %v", status, got)
	}
	for id, name := range map[string]string{byTool: "a.png", byPortal: "b.png"} {
		_, row := owner.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
		if row["path"] != to || !strings.HasSuffix(fmt.Sprint(row["uri"]), to+"/"+name) {
			t.Errorf("%s after its move: %v", name, row)
		}
	}
	_, page := rawGet(t, owner.base, "/api/v1/portal/assets/"+assetID+"/content", owner.apiKey)
	m := regexp.MustCompile(`src="(?:https?://[^/"]+)?(/[^"]+)"`).FindSubmatch(page)
	if m == nil {
		t.Fatalf("the asset no longer names the moved file: %s", page)
	}
	status, raw := rawGet(t, owner.base, string(m[1]), owner.apiKey)
	if status != http.StatusOK || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Errorf("the asset no longer loads the moved file at %s: %d", m[1], status)
	}
}
