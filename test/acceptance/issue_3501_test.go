//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3501: the page of a post has every report, says who was told, and
// leads to the task made from it.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

func TestIssue3501_APostHasItsReportsAndItsTask(t *testing.T) {
	c := connect(t)
	id, word := report3498(t, c)
	page := "/api/v1/admin/platform-feedback/" + id
	out := c.got(page + "/page?f.kind=blocked&q=" + word)
	if place, _ := out["place"].(map[string]any); out["blocked_by"] == nil || out["channels"] == nil || place["position"] != float64(1) {
		t.Errorf("the page of the post: %v", out)
	}
	if reports := c.got(page + "/reports?per_page=20"); reports["total"] != float64(1) || rows(t, reports, "items")[0]["calls"].([]any)[0] != "mcp:call:acc2820" {
		t.Errorf("its reports: %v", reports)
	}

	project := project2892(t, c, "Acceptance #3501", "")
	status, task := c.rest(http.MethodPost, "/api/v1/portal/projects/"+project+"/work", jsonBody(t, map[string]any{"title": "Read the orders table"}))
	taskID, _ := task["id"].(string)
	if status >= http.StatusBadRequest || taskID == "" {
		t.Fatalf("making the task: %d %v", status, task)
	}
	if status, out = c.based(http.MethodPut, page+"/task", "", map[string]any{"task": taskID}); status != http.StatusOK || out["task"] != taskID {
		t.Fatalf("keeping the task: %d %v", status, out)
	}
	if c.got(page + "/page")["task"] != taskID {
		t.Error("the page does not lead to the task")
	}
	if status, _ = c.based(http.MethodPut, page+"/task", "", map[string]any{"task": "no-such-task"}); status != http.StatusNotFound {
		t.Errorf("a task that does not exist: %d", status)
	}
	onlyAdministrators(t, page+"/page", page+"/reports")
}
