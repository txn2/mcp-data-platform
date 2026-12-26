//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3349: Resources is a file manager. A person sees the
// libraries they have, the folders and files of one with their sizes, narrows
// and sorts, changes many files at once and takes it back, and a deleted file
// waits in Trash.
//
// Wire forms: GET /api/v1/portal/resources/libraries takes nothing, /folders
// library, path and q, /list library, path, direct, q, f.group, f.kind, f.tag,
// sort in the query. POST /bulk takes a JSON object. manage_resource takes its
// arguments as strings, and permanent as true or false.

const files3349 = "/api/v1/portal/resources"

// pair3349 is two people of one persona and an administrator.
type pair3349 struct {
	admin    *client
	ann, bob keyed2907
	persona  string
}

func newPair3349(t *testing.T, label string) pair3349 {
	t.Helper()
	admin := connect(t)
	p := newPersona2290(t, admin, label, nil)
	return pair3349{admin: admin, ann: newKeyed2907(t, admin, p, label+"a"), bob: newKeyed2907(t, admin, p, label+"b"), persona: p.name}
}

// file3349 is a text file in the caller's own library.
func file3349(t *testing.T, c *client, name, folder, content string) string {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "filename": name + ".csv", "display_name": name, "path": folder, "description": "Acceptance of the file pages.",
		"content": content, "content_type": "text/csv",
	})
	id, _ := out["resource_id"].(string)
	if id == "" {
		t.Fatalf("creating a file: %v", out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id
}

// ids3349 is the ids of the items of an answer, in its order.
func ids3349(t *testing.T, out map[string]any) string {
	t.Helper()
	list := []string{}
	for _, it := range rows(t, out, "items") {
		list = append(list, fmt.Sprint(it["id"]))
	}
	return strings.Join(list, " ")
}

// change3349 sends a change and requires its status.
func change3349(t *testing.T, c *client, method, path string, body any, want int) map[string]any {
	t.Helper()
	status, out := c.rest(method, path, jsonBody(t, body))
	if status != want {
		t.Fatalf("%s %s: %d instead of %d: %v", method, path, status, want, out)
	}
	return out
}

// undo3349 takes back what an answer offers to.
func undo3349(t *testing.T, c *client, done map[string]any) {
	t.Helper()
	id, _ := asMap(done["undo"])["id"].(string)
	if status, out := c.rest(http.MethodPost, "/api/v1/portal/undo/"+id, http.NoBody); id == "" || status >= http.StatusMultipleChoices {
		t.Fatalf("taking it back: %d %v; the change was %v", status, out, done)
	}
}

func TestIssue3349_AFolderShowsItsFilesAndFoldersWithTheirSizes(t *testing.T) {
	p := newPair3349(t, "3349f")
	a := file3349(t, p.ann.c, "Alpha", "acc3349/one", "a,b\n1,2\n")
	b := file3349(t, p.ann.c, "Beta", "acc3349", "a,b\n1,2\n3,4\n")
	got := p.ann.c.got(files3349 + "/folders?library=mine&path=acc3349")
	if one := rows(t, got, "items"); len(one) != 1 || one[0]["name"] != "one" || number2588(one[0]["files"]) != 1 || number2588(asMap(got["folder"])["files"]) != 2 {
		t.Errorf("the folder holds one folder and two files with its own: %s", asJSON(got))
	}
	if got := ids3349(t, p.ann.c.got(files3349+"/list?library=mine&path=acc3349&sort=-size")); got != b+" "+a {
		t.Errorf("the largest file first, with subfolders: %s", got)
	}
	if got := ids3349(t, p.ann.c.got(files3349+"/list?library=mine&path=acc3349&direct=true")); got != b {
		t.Errorf("without subfolders: %s", got)
	}
	var mine int
	for _, l := range rows(t, p.ann.c.got(files3349+"/libraries"), "items") {
		if l["library"] == "mine" {
			mine = number2588(l["files"])
		}
	}
	if mine != 2 {
		t.Errorf("her own library has 2 files, not %d", mine)
	}
	// Another person of the same persona finds and counts nothing of it.
	other := p.bob.c.got(files3349 + "/list?q=Alpha")
	if number2588(other["total"]) != 0 || strings.Contains(asJSON(other), "ann") {
		t.Errorf("another person sees %s", asJSON(other))
	}
	if status, _ := p.bob.c.rest(http.MethodGet, files3349+"/list?library="+url.QueryEscape("user:"+p.ann.email), http.NoBody); status != http.StatusNotFound {
		t.Errorf("the library of somebody else answers %d", status)
	}
}

func TestIssue3349_ManyFilesMoveAtOnceAndGoBack(t *testing.T) {
	p := newPair3349(t, "3349m")
	a, b := file3349(t, p.ann.c, "Alpha", "acc3349/a", "x\n1\n"), file3349(t, p.ann.c, "Beta", "acc3349/b", "x\n2\n")
	foreign := file3349(t, p.bob.c, "Gamma", "acc3349", "x\n3\n")
	done := change3349(t, p.ann.c, http.MethodPost, files3349+"/bulk", map[string]any{
		"action": "move", "ids": []string{a, b, foreign}, "args": map[string]any{"library": "mine", "path": "acc3349/new"},
	}, http.StatusOK)
	if len(done["applied"].([]any)) != 2 || len(done["skipped"].([]any)) != 1 {
		t.Fatalf("two moved and one, of somebody else, not: %s", asJSON(done))
	}
	if got := number2588(p.ann.c.got(files3349 + "/list?library=mine&path=acc3349/new")["total"]); got != 2 {
		t.Errorf("%d files in the new folder", got)
	}
	undo3349(t, p.ann.c, done)
	if got := ids3349(t, p.ann.c.got(files3349+"/list?library=mine&path=acc3349/a")); got != a {
		t.Errorf("after undo the first folder holds %q", got)
	}
}

func TestIssue3349_ADeletedFileIsInTrashFor30DaysThroughEveryDoor(t *testing.T) {
	p := newPair3349(t, "3349t")
	page, tool := file3349(t, p.ann.c, "By page", "acc3349", "x\n1\n"), file3349(t, p.ann.c, "By tool", "acc3349", "x\n2\n")
	change3349(t, p.ann.c, http.MethodDelete, "/api/v1/resources/"+page, nil, http.StatusNoContent)
	p.ann.c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + tool})
	trash := p.ann.c.got("/api/v1/portal/trash/list?f.kind=resource")
	if number2588(trash["total"]) != 2 {
		t.Fatalf("both files are in Trash: %s", asJSON(trash))
	}
	for _, it := range rows(t, trash, "items") {
		if left := number2588(it["days_left"]); left < 29 || it["deleted_by"] != p.ann.email {
			t.Errorf("an item of Trash: %s", asJSON(it))
		}
	}
	for _, id := range []string{page, tool} {
		if status, _ := p.ann.c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody); status != http.StatusNotFound {
			t.Errorf("a deleted file answers %d", status)
		}
	}
	if status, _ := p.bob.c.rest(http.MethodPost, "/api/v1/portal/trash/resource/"+page+"/restore", http.NoBody); status != http.StatusNotFound {
		t.Errorf("somebody else restoring it answers %d", status)
	}
	if status, out := p.ann.c.rest(http.MethodPost, "/api/v1/portal/trash/resource/"+page+"/restore", http.NoBody); status >= http.StatusMultipleChoices {
		t.Fatalf("restoring it: %d %v", status, out)
	}
	if status, out := p.ann.c.rest(http.MethodGet, "/api/v1/resources/"+page, http.NoBody); status != http.StatusOK {
		t.Errorf("the restored file answers %d %v", status, out)
	}
}

// script3349 deletes the file it is given, as the call it is given says.
const script3349 = `def main():
    """Deletes a file it is finished with."""
    out = platform.call("manage_resource", {"action": "delete", "reference": "mcp:resource:%s"%s})
    print("permanent=" + str(out.get("permanent", False)))
`

// TestIssue3349_AFileAnAutomationDeletesIsGoneForGood: an automation that says
// nothing removes the content at once, one file or a list, so an upload it has
// read or a file that held a key is not left where a person can restore it; one
// that says permanent=False leaves the file in Trash.
func TestIssue3349_AFileAnAutomationDeletesIsGoneForGood(t *testing.T) {
	p := newPair3349(t, "3349s")
	store := resourceStore(t)
	run := func(how, id string) string {
		return asJSON(p.ann.c.call("manage_script", map[string]any{
			"command": "run_draft", "name": "acc-3349-" + unique1579(), "source": fmt.Sprintf(script3349, id, how), "allow_writes": true,
		}))
	}
	gone, kept := file3349(t, p.ann.c, "Held a key", "acc3349", "x\n1\n"), file3349(t, p.ann.c, "Kept", "acc3349", "x\n2\n")
	goneAt, keptAt := resourceS3Key1775(t, p.ann.c, gone), resourceS3Key1775(t, p.ann.c, kept)
	if out := run("", gone); !strings.Contains(out, "permanent=True") {
		t.Errorf("an automation's delete says it is for good: %s", out)
	}
	if out := run(`, "permanent": False`, kept); !strings.Contains(out, "permanent=False") {
		t.Errorf("an automation that asks for Trash is answered so: %s", out)
	}
	if store.exists(goneAt) || !store.exists(keptAt) {
		t.Errorf("the deleted content is stored: %t, the one in Trash: %t", store.exists(goneAt), store.exists(keptAt))
	}
	for id, want := range map[string]int{gone: http.StatusNotFound, kept: http.StatusOK} {
		p.ann.c.rest(http.MethodPost, "/api/v1/portal/trash/resource/"+id+"/restore", http.NoBody)
		if status, _ := p.ann.c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody); status != want {
			t.Errorf("after a restore the file answers %d, want %d", status, want)
		}
	}
}

// TestIssue3349_AFileIsDeletedForGoodWhenTheCallSaysSo: a plain delete says how
// long the file is in Trash and how it is deleted for good; that call removes
// the content of every version at once and is recorded. It takes a file that is
// in Trash already, and nobody else's.
func TestIssue3349_AFileIsDeletedForGoodWhenTheCallSaysSo(t *testing.T) {
	p := newPair3349(t, "3349g")
	store := resourceStore(t)
	since := time.Now().Add(-time.Minute)
	live, trashed := file3349(t, p.ann.c, "Personal data", "acc3349", "x\n1\n"), file3349(t, p.ann.c, "Older", "acc3349", "x\n2\n")
	first := resourceS3Key1775(t, p.ann.c, live)
	p.ann.c.call("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + live, "content": "x\n3\n"})
	second := resourceS3Key1775(t, p.ann.c, live)

	said := p.ann.c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + trashed})
	message, _ := said["message"].(string)
	until, err := time.Parse(time.RFC3339, fmt.Sprint(said["purge_at"]))
	if err != nil || !strings.Contains(message, "In Trash until "+until.Format("2 January 2006")) || !strings.Contains(message, "permanent=true") {
		t.Errorf("a plain delete says until when it is in Trash and how it is deleted for good: %s", asJSON(said))
	}
	for _, id := range []string{live, trashed} {
		if res, text, err := p.bob.c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id, "permanent": true}); err != nil || !res.IsError {
			t.Errorf("somebody else deleting it for good: %v %s", err, text)
		}
		said := p.ann.c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id, "permanent": true})
		if said["permanent"] != true || !strings.Contains(fmt.Sprint(said["message"]), "Deleted for good") {
			t.Errorf("deleting it for good answers %s", asJSON(said))
		}
		if status, _ := p.ann.c.rest(http.MethodPost, "/api/v1/portal/trash/resource/"+id+"/restore", http.NoBody); status != http.StatusNotFound {
			t.Errorf("a file deleted for good is restored: %d", status)
		}
		waitFor(t, "the audit row", func() (bool, string) {
			n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE tool_name = 'resource_purge' AND timestamp >= $1 AND parameters->>'resource_id' = $2 AND user_email = $3`, since, id, p.ann.email)
			return n == 1, fmt.Sprintf("%d rows", n)
		})
	}
	if first == second || store.exists(first) || store.exists(second) {
		t.Errorf("the content of a version is still stored: %s %s", first, second)
	}
}
