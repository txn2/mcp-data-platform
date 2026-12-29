//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3088: manage_resource's content actions (manage_asset's until
// #3692) work on a text file in the library, named by its mcp:resource:<id> reference or its
// mcp:// address. A patch writes the file's next version through the write
// replace_content makes, so the version history shows it and can restore the
// one before, and a table registered over the file reads the new rows. A stale
// base_version is refused with PATCH_STALE_BASE and nothing written. locate
// answers line numbers and get_content a line range. The threat model: a
// patch needs the right to replace the file's content, the same check as
// replace_content, so a person who can only read the file can locate and read
// it and is refused a patch; a patch of a file in a folder a site serves says
// so; and a refusal names the anchor it could not find and never repeats the
// file's content beyond the window the caller asked for.
//
// Wire forms: manage_resource takes action, reference (a reference string and an
// mcp:// address string, both sent), find and change_summary as strings;
// edits as a JSON array of {find, replace} objects; base_version, line_start,
// line_end and context_lines as JSON numbers; dry_run as a JSON boolean sent
// true and left out. manage_resource and manage_table take their strings as
// literal tools/call params. GET /api/v1/resources/{id}/versions and
// POST .../versions/{n}/restore take no body.

const path3088 = "acceptance-3088"

// far3088 is a line far from every edit: no answer and no refusal may carry
// it, since none asks for a window that reaches it.
const far3088 = "far-away-line-3088"

// file3088 is a text file filed for a criterion.
type file3088 struct{ id, ref, uri, name, body string }

// json3088 is a JSON document of about 30 KB with one threshold to change and
// far3088 near its end.
func json3088() string {
	var b strings.Builder
	b.WriteString("{\n  \"threshold\": 10,\n  \"rows\": [\n")
	for i := range 600 {
		fmt.Fprintf(&b, "    {\"id\": %d, \"region\": \"north-%03d\", \"units\": %d},\n", i, i%50, i*7)
	}
	b.WriteString("    {\"id\": -1, \"note\": \"" + far3088 + "\"}\n  ]\n}\n")
	return b.String()
}

// create3088 files a text file as c in scope ("" is the caller's own) and
// removes it when the test ends.
func create3088(t *testing.T, c *client, scope, name, contentType, body string) file3088 {
	t.Helper()
	args := map[string]any{
		"action": "create", "path": path3088 + "/" + unique1579(), "filename": name, "display_name": name,
		"description": "Acceptance #3088: a text file edited in place.", "content": body, "content_type": contentType,
	}
	if scope != "" {
		args["scope"] = scope
	}
	out := c.call("manage_resource", args)
	f := file3088{id: asString(out["resource_id"]), ref: asString(out["reference"]), uri: asString(out["uri"]), name: name, body: body}
	if f.id == "" || f.ref == "" || f.uri == "" {
		t.Fatalf("manage_resource create answered %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = connect(t).callRaw("manage_resource", map[string]any{"action": "delete", "reference": f.ref, "force": true})
	})
	return f
}

// content3088 is the file's current bytes as the portal reads them.
func content3088(t *testing.T, c *client, id string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/resources/"+id+"/content", http.NoBody) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("reading the file's content: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // read below
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("reading the file's content answered %d: %s", res.StatusCode, raw)
	}
	return string(raw)
}

// version3088 is the newest version in the file's history, as the portal's
// version panel reads it; manage_resource get still finds the file.
func version3088(t *testing.T, c *client, f file3088) int {
	t.Helper()
	if out := c.call("manage_resource", map[string]any{"action": "get", "reference": f.ref}); out["found"] != true {
		t.Fatalf("manage_resource get: %v", out)
	}
	newest := 0
	for _, v := range versions1577(t, c, f.id) {
		newest = max(newest, asInt(v["version"]))
	}
	return newest
}

// Criterion 1 and 5: one find/replace on a 30 KB JSON file, by reference,
// writes version 2 whose bytes are the old ones with that one change; the
// answer does not carry the far line; the version history lists both versions
// and restoring version 1 brings the old bytes back.
func TestIssue3088_APatchWritesTheNextVersion(t *testing.T) {
	c := connect(t)
	f := create3088(t, c, "", "flags-"+unique1579()+".json", "application/json", json3088())
	if len(f.body) < 30_000 {
		t.Fatalf("the fixture is %d bytes, not about 30 KB", len(f.body))
	}
	res, text, err := c.callRaw("manage_resource", map[string]any{
		"action": "patch", "reference": f.ref, "base_version": 1, "change_summary": "Raise the threshold.",
		"edits": editOf(`"threshold": 10,`, `"threshold": 20,`),
	})
	if err != nil || res.IsError {
		t.Fatalf("the patch: %v %s", err, text)
	}
	if strings.Contains(text, far3088) {
		t.Errorf("the patch answer carries content far from the edit: %.400s", text)
	}
	out := c.parse(text)
	if asInt(out["version"]) != 2 || out["resource_id"] != f.id || !strings.Contains(asString(out["message"]), "recorded as version 2") {
		t.Fatalf("the patch answered %v", out)
	}
	if got := version3088(t, c, f); got != 2 {
		t.Errorf("manage_resource get reports version %d after the patch", got)
	}
	want := strings.Replace(f.body, `"threshold": 10,`, `"threshold": 20,`, 1)
	if got := content3088(t, c, f.id); got != want {
		t.Errorf("after the patch the file is not the old bytes with the one change (%d bytes, want %d)", len(got), len(want))
	}
	if v := versionNumbered(versions1577(t, c, f.id), 2); v == nil {
		t.Fatalf("the version history does not list version 2: %v", versions1577(t, c, f.id))
	}
	if status, body := c.rest(http.MethodPost, "/api/v1/resources/"+f.id+"/versions/1/restore", http.NoBody); status >= 300 {
		t.Fatalf("restoring version 1 answered %d: %v", status, body)
	}
	if got := content3088(t, c, f.id); got != f.body {
		t.Errorf("restoring version 1 did not bring back the old bytes")
	}
}

// Criterion 2: a stale base_version is refused with PATCH_STALE_BASE and the
// file is not written; a dry run writes nothing either.
func TestIssue3088_AStaleBaseIsRefused(t *testing.T) {
	c := connect(t)
	f := create3088(t, c, "", "stale-"+unique1579()+".json", "application/json", json3088())
	msg := refused2588(t, c, map[string]any{"action": "patch", "reference": f.uri, "base_version": 7, "edits": editOf(`"threshold": 10,`, `"threshold": 30,`)})
	if !strings.Contains(msg, "PATCH_STALE_BASE") {
		t.Errorf("a stale base_version was refused with %q", msg)
	}
	dry := c.call("manage_resource", map[string]any{"action": "patch", "reference": f.ref, "dry_run": true, "edits": editOf(`"threshold": 10,`, `"threshold": 30,`)})
	if dry["dry_run"] != true {
		t.Errorf("the dry run answered %v", dry)
	}
	if got := version3088(t, c, f); got != 1 {
		t.Errorf("a refused patch and a dry run left version %d", got)
	}
	if got := content3088(t, c, f.id); got != f.body {
		t.Error("a refused patch or a dry run changed the file")
	}
}

// Criterion 3: locate with find answers the line it is on, and get_content
// with line_start and line_end answers those lines alone; both by address.
func TestIssue3088_LocateAndReadALineRange(t *testing.T) {
	c := connect(t)
	f := create3088(t, c, "", "lines-"+unique1579()+".json", "application/json", json3088())
	found := c.call("manage_resource", map[string]any{"action": "locate", "reference": f.uri, "find": `"region": "north-007"`, "context_lines": 0})
	matches := listOf(found, "matches")
	if len(matches) == 0 || asInt(matches[0]["line"]) != 11 {
		t.Fatalf("locate answered %.600s; want the first match on line 11", asJSON(found))
	}
	got := c.call("manage_resource", map[string]any{"action": "get_content", "reference": f.ref, "line_start": 2, "line_end": 3})
	want := strings.Join(strings.Split(f.body, "\n")[1:3], "\n")
	if content := strings.TrimSuffix(asString(got["content"]), "\n"); content != want {
		t.Errorf("get_content lines 2-3 answered %q, want %q", content, want)
	}
	if strings.Contains(asJSON(got), far3088) {
		t.Error("get_content of two lines carries the far line")
	}
}

// Criterion 4 and the threat model: a person who can read a file and not
// change it can locate it and read it, and is refused a patch with nothing
// written; the refusal does not repeat the file.
func TestIssue3088_AReaderCannotPatch(t *testing.T) {
	admin := connect(t)
	f := create3088(t, admin, "global", "shared-"+unique1579()+".json", "application/json", json3088())
	reader := connectAs(t, devOwnerAPIKey)
	if found := reader.call("manage_resource", map[string]any{"action": "locate", "reference": f.ref, "find": "threshold"}); len(listOf(found, "matches")) == 0 {
		t.Errorf("a reader's locate found nothing: %v", found)
	}
	if got := reader.call("manage_resource", map[string]any{"action": "get_content", "reference": f.uri, "line_start": 1, "line_end": 2}); !strings.Contains(asString(got["content"]), "threshold") {
		t.Errorf("a reader's get_content answered %v", got)
	}
	msg := refused2588(t, reader, map[string]any{"action": "patch", "reference": f.ref, "edits": editOf(`"threshold": 10,`, `"threshold": 99,`)})
	if !strings.Contains(msg, "cannot be patched") || strings.Contains(msg, far3088) {
		t.Errorf("a reader's patch was refused with %q", msg)
	}
	if got := version3088(t, admin, f); got != 1 {
		t.Errorf("a refused patch left version %d", got)
	}
}

// Threat model: an anchor that is not there is named in the refusal, and the
// refusal carries none of the file beyond it.
func TestIssue3088_ARefusalNamesTheAnchorOnly(t *testing.T) {
	c := connect(t)
	f := create3088(t, c, "", "anchor-"+unique1579()+".json", "application/json", json3088())
	msg := refused2588(t, c, map[string]any{"action": "patch", "reference": f.ref, "edits": editOf("no-such-anchor-3088", "x")})
	if !strings.Contains(msg, "no-such-anchor-3088") || strings.Contains(msg, far3088) || strings.Contains(msg, "north-049") {
		t.Errorf("the refusal of a missing anchor: %q", msg)
	}
}

// Criterion 6: patching a CSV a table is registered over makes a query of the
// table read the new row.
func TestIssue3088_APatchedCSVIsQueried(t *testing.T) {
	c := connect(t)
	stamp := unique1579()
	f := create3088(t, c, "", "units-"+stamp+".csv", "text/csv", "region,units\nnorth,10\nsouth,20\n")
	registered := register1577(t, c, f.ref, "acc3088_"+stamp, nil)
	table := asString(registered["query_table"])
	out := c.call("manage_resource", map[string]any{"action": "patch", "reference": f.ref, "edits": editOf("south,20\n", "south,20\neast,30\n")})
	if asInt(out["version"]) < 2 {
		t.Fatalf("the patch answered %v", out)
	}
	queried := c.call("trino_query", map[string]any{
		"connection": scratchResourceConnection,
		"sql":        "SELECT units FROM " + table + " WHERE region = 'east'",
		"purpose":    "Acceptance #3088: the table reads the patched file.",
	})
	if !strings.Contains(asJSON(queried), "30") {
		t.Errorf("after the patch the table does not read the new row: %v", queried)
	}
}

// Threat model: a patch of a file in a folder a site serves says that the
// site's readers can open it.
func TestIssue3088_APatchInAServedFolderSaysSo(t *testing.T) {
	s := newSite2604(t, keyAdmin2604, "srv3088-")
	admin := connectAs(t, keyAdmin2604)
	f := create3088(t, admin, "global", "served-"+unique1579()+".json", "application/json", json3088())
	folder := asString(asMap(admin.call("manage_resource", map[string]any{"action": "get", "reference": f.ref})["resource"])["path"])
	admin.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{
		{"prefix": "/files/", "scope": "global", "folder": folder},
	}})
	out := admin.call("manage_resource", map[string]any{"action": "patch", "reference": f.ref, "edits": editOf(`"threshold": 10,`, `"threshold": 11,`)})
	if !strings.Contains(asString(out["message"]), "A site serves this folder") {
		t.Errorf("a patch in a served folder does not say so: %v", out["message"])
	}
}
