//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3326: a folder of Resources linked to a project says how many files
// it holds and their size.
//
// Wire forms: GET .../items/folders takes q in the query; GET .../items/list takes
// f.kind; manage_project link takes strings.

func TestIssue3326_ALinkedFolderSaysWhatItHolds(t *testing.T) {
	admin := connect(t)
	name := "acc-3326-" + unique1579() + ".csv"
	made := issue1665Create(admin, name, "day,high\nmon,71\n", nil)
	t.Cleanup(func() { issue1665Delete(t, admin, map[string]any{"action": "delete", "reference": made["reference"]}) })
	id := project2892(t, admin, "Folders", "")
	base := "/api/v1/portal/projects/" + id
	found := rows(t, admin.got(base+"/items/folders?q="+issue1665Folder), "items")
	if len(found) == 0 || number2588(asMap(found[0]["facts"])["files"]) < 1 {
		t.Fatalf("the folder in Add: %v", found)
	}
	status, out := admin.rest(http.MethodPost, base+"/links", jsonBody(t, map[string]any{"items": []any{map[string]any{"kind": "resource_folder", "item": found[0]["id"]}}}))
	if !succeeded(status) {
		t.Fatalf("adding it: %d %v", status, out)
	}
	list := rows(t, admin.got(base+"/items/list?f.kind=resource_folder"), "items")
	if len(list) != 1 {
		t.Fatalf("the linked folder: %v", list)
	}
	facts := asMap(list[0]["facts"])
	if _, err := time.Parse(time.RFC3339, asString(facts["updated_at"])); number2588(facts["files"]) < 1 || number2588(facts["size_bytes"]) < 1 || err != nil {
		t.Errorf("what it holds: %v", facts)
	}
}
