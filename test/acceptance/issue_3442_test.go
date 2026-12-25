//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3442: the page of a tool says what assistants are told about it, who
// may use it and how it is used.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3442_AToolSaysWhatItIsAndHowItIsUsed(t *testing.T) {
	c := connect(t)
	const tool = "/api/v1/admin/tools/list_connections/"
	page := c.got(tool + "page")
	if page["description"] == "" || page["original"] == "" || page["arguments"] == nil || page["text_key"] != "tool.list_connections.description" {
		t.Errorf("the page of the tool: %v", page)
	}
	if status, _ := c.rest(http.MethodPost, tool+"try", jsonBody(t, map[string]any{})); status != http.StatusOK {
		t.Fatalf("running the tool: %d", status)
	}
	// A call is recorded a moment after its answer.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		out := c.got(tool + "activity?at=1h&tz=UTC")
		now, _ := out["now"].(map[string]any)
		if n, _ := now["calls"].(float64); n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the call is not counted: %v", out)
		}
	}
	if status, _ := c.rest(http.MethodGet, "/api/v1/admin/tools/no_such_tool/page", http.NoBody); status != http.StatusNotFound {
		t.Errorf("a tool that does not exist: %d", status)
	}
}

func TestIssue3442_OnlyAdministratorsReadIt(t *testing.T) {
	onlyAdministrators(t, "/api/v1/admin/tools/search/page", "/api/v1/admin/tools/search/activity")
}
