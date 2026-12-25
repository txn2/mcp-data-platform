//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3439: an administrator finds a failed call, opens it, and downloads
// what the list shows.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3439_AFailedCallIsFoundAndOpened(t *testing.T) {
	c := connect(t)
	word := fmt.Sprintf("acc3439w%d", time.Now().UnixNano())
	res, text, err := c.callRaw("trino_query", map[string]any{"sql": "SELECT 1 FROM no_such_catalog.x.y", "purpose": word})
	if err != nil || !res.IsError {
		t.Fatalf("the query did not fail: %v %s", err, text)
	}
	list := "/api/v1/admin/audit/events/list?f.at=1h&f.tool=trino_query&q=" + word
	var found map[string]any
	waitFor(t, "the call to be recorded", func() (bool, string) {
		items := rows(t, c.got(list), "items")
		if len(items) == 0 {
			return false, "no event yet"
		}
		found = items[0]
		return true, ""
	})
	if found["result"] != "failed" || found["reason_name"] == nil || found["title"] == "" {
		t.Errorf("the failed call reads %v", found)
	}
	page := c.got(fmt.Sprintf("/api/v1/admin/audit/events/%v/page?f.at=1h&f.tool=trino_query&q=%s", found["id"], word))
	event, _ := page["event"].(map[string]any)
	if place, _ := page["place"].(map[string]any); event["error_message"] == nil || place["position"] != float64(1) {
		t.Errorf("the page of the call: %v", page)
	}
	// The CSV has the columns of the released export, which has no id.
	for format, want := range map[string]string{"csv": word, "json": fmt.Sprint(found["id"])} {
		status, _, file := c.restGet(strings.Replace(list, "/list?", "/list/export?format="+format+"&", 1), nil)
		if status != http.StatusOK || !strings.Contains(file, want) {
			t.Errorf("the %s file: %d %.300s", format, status, file)
		}
	}
	if status, _ := c.rest(http.MethodGet, "/api/v1/admin/audit/events/no-such-event/page", http.NoBody); status != http.StatusNotFound {
		t.Errorf("an event that does not exist: %d", status)
	}
	onlyAdministrators(t, "/api/v1/admin/audit/events/list", "/api/v1/admin/audit/events/list/export", "/api/v1/admin/audit/events/x/page")
}
