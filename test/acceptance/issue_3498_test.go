//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3498: an administrator finds what blocked agents, marks posts, and
// takes it back.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form. manage_feedback is called as in issue_2820_test.go.

const posts3498 = "/api/v1/admin/platform-feedback/posts"

// report3498 has an agent report something and returns the post's id and the
// word to find it by.
func report3498(t *testing.T, c *client) (id, word string) {
	t.Helper()
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	word = fmt.Sprintf("acc3498w%d", time.Now().UnixNano())
	refused, text, out := issue2820Post(t, c, word+" read the orders table", "The catalog "+word+" does not exist")
	if refused {
		t.Fatalf("the report was refused: %s", text)
	}
	id = fmt.Sprint(out["id"])
	ids = append(ids, id)
	return id, word
}

func TestIssue3498_APostIsFoundMarkedAndTakenBack(t *testing.T) {
	c := connect(t)
	id, word := report3498(t, c)
	list := posts3498 + "/list?f.kind=blocked&f.st=open&f.tool=trino_query&f.del=none&q=" + word
	items := rows(t, c.got(list), "items")
	if len(items) != 1 || items[0]["id"] != id || items[0]["delivery"] != "none" || len(items[0]["persona_names"].([]any)) != 1 {
		t.Fatalf("the post in the list: %v", items)
	}
	mark := func(body map[string]any) (int, map[string]any) {
		return c.based(http.MethodPost, posts3498+"/bulk", "", body)
	}
	if status, _ := mark(map[string]any{"action": "done", "ids": []string{id}}); status != http.StatusBadRequest {
		t.Errorf("shipped in no release: %d", status)
	}
	status, out := mark(map[string]any{"action": "declined", "ids": []string{id, "pfb_none"}, "args": map[string]any{"reason": "The catalog is right."}})
	if status != http.StatusOK || len(rows(t, out, "skipped")) != 1 || rows(t, out, "posts")[0]["status_reason"] != "The catalog is right." {
		t.Fatalf("declining: %d %v", status, out)
	}
	if n := c.got(list)["total"]; n != float64(0) {
		t.Errorf("a declined post is still open: %v", n)
	}
	step, _ := out["undo"].(map[string]any)
	if status, _ := c.rest(http.MethodPost, fmt.Sprintf("/api/v1/portal/undo/%v", step["id"]), http.NoBody); status >= http.StatusBadRequest {
		t.Fatalf("taking it back: %d", status)
	}
	if n := c.got(list)["total"]; n != float64(1) {
		t.Errorf("it was not taken back: %v", n)
	}
	week := c.got("/api/v1/admin/platform-feedback/week")
	if open, _ := week["open"].(map[string]any); week["enabled"] != true || open["blocked"] == float64(0) {
		t.Errorf("what stands above the list: %v", week)
	}
}

func TestIssue3498_OnlyAdministratorsReadIt(t *testing.T) {
	onlyAdministrators(t, posts3498+"/list", "/api/v1/admin/platform-feedback/week", "/api/v1/admin/platform-feedback/releases")
	if status, _ := connectAs(t, devAnalystKey).based(http.MethodPost, posts3498+"/bulk", "", map[string]any{"action": "open", "ids": []string{"x"}}); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("an analyst marks posts: %d", status)
	}
}
