//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3670: the widget Resources of Home reads the newest files of all
// libraries a person can open. What one person put into one folder within an
// hour is one row, so that an upload leaves the other files in the list. How
// fast it is with the files of a large installation is held by the test beside
// the list, on a database with those files.
//
// Wire forms: GET /api/v1/portal/resources/list takes group, only, library,
// f.group, f.project, sort and per_page in the query; manage_resource takes its
// arguments as strings; POST /bulk takes a JSON object.

const (
	uploads3670 = files3349 + "/list?group=uploads&sort=-changed&per_page="
	many3670    = 300
)

// upload3670 is many files of c in one folder of their own library.
func upload3670(t *testing.T, c *client, folder string, n int) {
	t.Helper()
	ids := []string{}
	t.Cleanup(func() {
		c.rest(http.MethodPost, files3349+"/bulk", jsonBody(t, map[string]any{"action": "trash", "ids": ids, "args": map[string]any{}}))
	})
	for i := range n {
		out := c.call("manage_resource", map[string]any{
			"action": "create", "filename": fmt.Sprintf("photo-%d.csv", i), "display_name": fmt.Sprintf("Photo %d", i), "path": folder,
			"description": "Acceptance #3670.", "content": "a\n1\n", "content_type": "text/csv",
		})
		id := asString(out["resource_id"])
		if id == "" {
			t.Fatalf("creating file %d: %v", i, out)
		}
		ids = append(ids, id)
	}
}

func TestIssue3670_AnUploadIsOneRowAndTheOthersAreStillThere(t *testing.T) {
	p := newPair3349(t, "3670")
	first, second := file3349(t, p.ann.c, "First", "acc3670/plans", "x\n1\n"), file3349(t, p.ann.c, "Second", "acc3670/prices", "x\n2\n")
	upload3670(t, p.ann.c, "acc3670/photos", many3670)

	items := rows(t, p.ann.c.got(uploads3670+"5&library=mine"), "items")
	if len(items) != 3 {
		t.Fatalf("%d rows, want the upload and the two others: %s", len(items), asJSON(items))
	}
	if n := number2588(asMap(items[0]["upload"])["files"]); n != many3670 || items[0]["path"] != "acc3670/photos" || items[0]["changed_by"] != p.ann.email {
		t.Errorf("the upload says %d files: %s", n, asJSON(items[0]))
	}
	if items[1]["id"] != second || items[2]["id"] != first || items[1]["upload"] != nil {
		t.Errorf("the others are %s", asJSON(items[1:]))
	}
	if everywhere := rows(t, p.ann.c.got(uploads3670+"20"), "items"); named(everywhere, "id", items[0]["id"]) == nil || named(everywhere, "id", first) == nil {
		t.Errorf("among all files she can open: %s", asJSON(everywhere))
	}

	// The other person has none of them, in rows or in numbers.
	his := p.bob.c.got(uploads3670 + "20")
	if strings.Contains(asJSON(his), "acc3670") || strings.Contains(asJSON(his), p.ann.email) {
		t.Errorf("somebody else is told of the upload: %s", asJSON(his))
	}
	shared := asString(items[0]["id"])
	change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+shared+"/shares", map[string]any{"shared_with_email": p.bob.email, "permission": "viewer", "notify": false}, http.StatusCreated)
	one := rows(t, p.bob.c.got(uploads3670+"20&library=shared"), "items")
	if len(one) != 1 || one[0]["id"] != shared || one[0]["upload"] != nil || asString(one[0]["path"]) != "" {
		t.Errorf("of 300 files one is shared with him, and he is told %s", asJSON(one))
	}
}

func TestIssue3670_EachSettingChangesTheList(t *testing.T) {
	w := newWork3259(t, "Files 3670")
	p := newPair3349(t, "3670s")
	w.member(t, p.ann.email, "member")
	small, large := file3349(t, p.ann.c, "Small", "acc3670/a", "x\n1\n"), file3349(t, p.ann.c, "Large", "acc3670/b", "x\n"+strings.Repeat("1\n", 500))
	inProject := asString(w.lead.call("manage_resource", file3567(w.id, "plan-3670.txt", nil))["resource_id"])
	t.Cleanup(func() { w.lead.rest(http.MethodDelete, "/api/v1/resources/"+inProject, http.NoBody) })
	rowsOnly := files3349 + "/list?only=rows&per_page=20"
	for query, want := range map[string]string{
		"&library=mine&sort=name":                large + " " + small,
		"&library=mine&sort=-size":               large + " " + small,
		"&library=mine&f.group=tables&sort=name": large + " " + small,
		"&library=mine&f.group=pictures":         "",
		"&f.project=" + w.id:                     inProject,
	} {
		if got := ids3349(t, p.ann.c.got(rowsOnly+query)); got != want {
			t.Errorf("with %s: %q, want %q", query, got, want)
		}
	}
	if got := p.bob.c.got(uploads3670 + "20"); strings.Contains(asJSON(got["items"]), inProject) {
		t.Error("someone who is not on the project is told of its file")
	}
	for _, query := range []string{"group=uploads&sort=name", "group=uploads&sort=-changed&page=2", "group=days"} {
		if status, _ := p.ann.c.rest(http.MethodGet, files3349+"/list?"+query, http.NoBody); status != http.StatusBadRequest {
			t.Errorf("%s answers %d", query, status)
		}
	}
}
