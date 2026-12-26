//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3081: manage_resource delete names up to 500 files in one
// call, decides permission and audits per file, and answers applied and
// skipped; a skipped file the caller cannot see reads as one that is not
// there.
//
// Wire forms: manage_resource delete takes references as a JSON array of
// strings, each entry in both forms the schema admits for an entry (an
// mcp:resource:<id> reference and an mcp:// address); filenames as a JSON
// array of strings beside path as a string; force as a boolean sent true and
// left out. run_draft takes allow_writes as a boolean left out. save_asset
// takes references as a JSON array of strings. DELETE /api/v1/resources/{id}
// takes no body.

const path3081 = "acceptance-3081"

// file3081 is one file filed in c's own library.
type file3081 struct{ id, ref, uri, name string }

// create3081 files a small CSV under path3081 as c and removes it after the
// test if it is still there.
func create3081(t *testing.T, c *client, label string) file3081 {
	t.Helper()
	name := fmt.Sprintf("%s-%s.csv", label, unique1579())
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": path3081, "filename": name, "display_name": name,
		"description": "Acceptance #3081: a file deleted in a list.", "content": "a,b\n1,2\n", "content_type": "text/csv",
	})
	f := file3081{name: name}
	f.id, _ = out["resource_id"].(string)
	f.ref, _ = out["reference"].(string)
	f.uri, _ = out["uri"].(string)
	if f.id == "" || f.ref == "" || f.uri == "" {
		t.Fatalf("manage_resource create answered %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": f.ref, "force": true})
	})
	return f
}

// exists3081 reports whether c still finds the file by its reference.
func exists3081(c *client, f file3081) bool {
	out := c.call("manage_resource", map[string]any{"action": "get", "reference": f.ref})
	return out["found"] == true
}

// batch3081 is a delete naming several files, decoded.
type batch3081 struct {
	Requested int `json:"requested"`
	Applied   []struct {
		ResourceID string `json:"resource_id"`
		Filename   string `json:"filename"`
	} `json:"applied"`
	Skipped []struct {
		Reference string `json:"reference"`
		Filename  string `json:"filename"`
		Reason    string `json:"reason"`
	} `json:"skipped"`
	Message string `json:"message"`
}

func delete3081(t *testing.T, c *client, args map[string]any) batch3081 {
	t.Helper()
	args["action"] = "delete"
	raw, err := json.Marshal(c.call("manage_resource", args))
	if err != nil {
		t.Fatal(err)
	}
	var out batch3081
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("the delete answered %s: %v", raw, err)
	}
	return out
}

func appliedIDs3081(out batch3081) []string {
	ids := []string{}
	for _, a := range out.Applied {
		ids = append(ids, a.ResourceID)
	}
	slices.Sort(ids)
	return ids
}

// TestIssue3081_ThreeFilenamesOneMissing: one call naming three files in a
// folder, one of which does not exist, deletes two and lists the third as
// skipped; each deleted file has its own audit record.
func TestIssue3081_ThreeFilenamesOneMissing(t *testing.T) {
	c := connect(t)
	a, b := create3081(t, c, "a"), create3081(t, c, "b")
	missing := "missing-" + unique1579() + ".csv"
	out := delete3081(t, c, map[string]any{"path": path3081, "filenames": []any{a.name, b.name, missing}})
	want := []string{a.id, b.id}
	slices.Sort(want)
	if out.Requested != 3 || !slices.Equal(appliedIDs3081(out), want) || len(out.Skipped) != 1 || out.Skipped[0].Filename != missing {
		t.Fatalf("three names, one missing: %+v", out)
	}
	if exists3081(c, a) || exists3081(c, b) {
		t.Error("a file the call reported deleted is still there")
	}
	audited3081(t, c, a.id, b.id)
}

// audited3081 waits, to a bound, for one resource_delete audit row per id.
func audited3081(t *testing.T, admin *client, ids ...string) {
	t.Helper()
	rowEach3081(t, admin, "resource_delete", ids...)
}

// rowEach3081 waits, to a bound, for one row of a deletion under tool per id.
func rowEach3081(t *testing.T, admin *client, tool string, ids ...string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		seen := map[string]int{}
		for _, raw := range admin.list("/api/v1/admin/audit/events?event_kind=resource_delete&per_page=200") {
			row, _ := raw.(map[string]any)
			params, _ := row["parameters"].(map[string]any)
			if id, _ := params["resource_id"].(string); id != "" && row["tool_name"] == tool {
				seen[id]++
			}
		}
		missing := []string{}
		for _, id := range ids {
			if seen[id] != 1 {
				missing = append(missing, fmt.Sprintf("%s (%d rows)", id, seen[id]))
			}
		}
		if len(missing) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no single %s audit row for %v", tool, missing)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// TestIssue3081_AFileAnAssetReferencesIsSkipped: a list holding a file an
// asset references skips that file with the reason, deletes the others, and
// leaves the asset working. References are sent in both entry forms.
func TestIssue3081_AFileAnAssetReferencesIsSkipped(t *testing.T) {
	c := connect(t)
	held, free, other := create3081(t, c, "held"), create3081(t, c, "free"), create3081(t, c, "other")
	asset := issue2530Save(t, c, issue2530Name("3081", "html"),
		`<!DOCTYPE html><html><body><pre id="d"></pre><script>fetch("`+held.uri+`").then(r => r.text()).then(t => { document.getElementById("d").textContent = t })</script></body></html>`,
		"text/html", []string{held.uri})
	out := delete3081(t, c, map[string]any{"references": []any{held.uri, free.ref, other.uri}})
	want := []string{free.id, other.id}
	slices.Sort(want)
	if !slices.Equal(appliedIDs3081(out), want) || len(out.Skipped) != 1 {
		t.Fatalf("the held file was not the one skipped: %+v", out)
	}
	if s := out.Skipped[0]; s.Reference != held.uri || !strings.Contains(s.Reason, "1 asset references this file") {
		t.Errorf("the skip does not give the reason: %+v", s)
	}
	if !exists3081(c, held) {
		t.Fatal("the held file was deleted")
	}
	got := c.call("manage_asset", map[string]any{"action": "get", "asset_id": asset, "purpose": "Acceptance #3081: the asset still works."})
	if !strings.Contains(asJSON(got), asset) {
		t.Errorf("the asset no longer answers: %v", got)
	}

	// With force the held file goes too, and the answer says what it broke.
	forced := delete3081(t, c, map[string]any{"references": []any{held.ref}, "force": true})
	if len(forced.Applied) != 1 || !strings.Contains(forced.Message, "forced past") {
		t.Errorf("a forced delete of the held file: %+v", forced)
	}
}

// TestIssue3081_AnotherPersonsFileReadsAsMissing: a list holding another
// person's private file answers for it exactly as for a name that does not
// exist, and the file is still there.
func TestIssue3081_AnotherPersonsFileReadsAsMissing(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	private := create3081(t, peer, "private")
	gone := "mcp:resource:res-not-there-" + unique1579()
	goneURI := strings.Replace(private.uri, private.name, "not-there-"+unique1579()+".csv", 1)
	out := delete3081(t, owner, map[string]any{"references": []any{private.ref, gone, private.uri, goneURI}})
	if len(out.Applied) != 0 || len(out.Skipped) != 4 {
		t.Fatalf("another person's file: %+v", out)
	}
	for _, s := range out.Skipped {
		if s.Reason != out.Skipped[1].Reason {
			t.Errorf("%s is answered %q; a name that does not exist is answered %q", s.Reference, s.Reason, out.Skipped[1].Reason)
		}
	}
	if !exists3081(peer, private) {
		t.Error("another person's file was deleted")
	}
}

// TestIssue3081_OverTheLimitDeletesNothing: a list over the limit is refused
// and deletes nothing.
func TestIssue3081_OverTheLimitDeletesNothing(t *testing.T) {
	c := connect(t)
	kept := create3081(t, c, "kept")
	names := []any{kept.name}
	for i := range 500 {
		names = append(names, fmt.Sprintf("f%d.csv", i))
	}
	res, text, err := c.callRaw("manage_resource", map[string]any{"action": "delete", "path": path3081, "filenames": names})
	if err != nil || !res.IsError || !strings.Contains(text, "Nothing was deleted") || !strings.Contains(text, "500") {
		t.Fatalf("501 names were not refused: %v %s", err, text)
	}
	if !exists3081(c, kept) {
		t.Error("a refused list deleted a file")
	}
}

// script3081 deletes the files it is given in one platform.call.
func script3081(names ...string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}
	return fmt.Sprintf(`NAMES = [%s]

def main():
    """Clears the exports in one call."""
    out = platform.call("manage_resource", {"action": "delete", "path": %q, "filenames": NAMES})
    platform.result({"deleted": len(out["applied"]), "skipped": len(out["skipped"])})
`, strings.Join(quoted, ", "), path3081)
}

// TestIssue3081_AScriptDeletesAListInOneCall: a script that deletes a list in
// one platform.call passes the save check, and a draft without allow_writes
// refuses it as a write.
func TestIssue3081_AScriptDeletesAListInOneCall(t *testing.T) {
	c := connect(t)
	a, b := create3081(t, c, "script-a"), create3081(t, c, "script-b")
	source := script3081(a.name, b.name)
	name := "acc-3081-" + unique1579()

	ran := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source})
	refused := asMap(ran["refused_write"])
	if ran["status"] != "failed" || refused["call"] != "manage_resource action=delete" {
		t.Fatalf("a draft without allow_writes did not refuse the delete as a write: %v", ran)
	}
	if !exists3081(c, a) || !exists3081(c, b) {
		t.Fatal("a refused draft deleted a file")
	}

	saved := c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3081: clears exports in one call.", "source": source}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	if strings.Contains(asJSON(saved), "Make one call for the whole set") {
		t.Errorf("the save flagged the one call as a call in a loop: %v", saved)
	}
	audited3081(t, c, a.id, b.id)
	rowEach3081(t, c, "resource_purge", a.id, b.id) // a script's delete is for good
}

// TestIssue3081_ThePortalsMultiDeleteIsUnchanged: a person deleting several
// selected files in the portal deletes each through its own route, as today,
// and each is audited once.
func TestIssue3081_ThePortalsMultiDeleteIsUnchanged(t *testing.T) {
	c := connect(t)
	a, b := create3081(t, c, "portal-a"), create3081(t, c, "portal-b")
	for _, f := range []file3081{a, b} {
		if status, body := c.rest(http.MethodDelete, "/api/v1/resources/"+f.id, http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
			t.Fatalf("the portal's delete of %s answered %d %v", f.name, status, body)
		}
	}
	if exists3081(c, a) || exists3081(c, b) {
		t.Error("a file the portal deleted is still there")
	}
	audited3081(t, c, a.id, b.id)
}
