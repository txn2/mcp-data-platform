//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3409: the handlers of an automation.
//
// Wire forms: a handler is a JSON object of strings; the runs are asked for with query
// strings. No
// parameter admits a second form.

// TestIssue3409_AHandlerSaysWhatItStarted, its runs are found by it, and a
// change is not made over somebody else's.
func TestIssue3409_AHandlerSaysWhatItStarted(t *testing.T) {
	c, admin := connectAs(t, devOwnerAPIKey), connect(t)
	id, name := c.automation("acc3409", regionReport, nil, nil)
	h := c.starts(id, map[string]any{"kind": "schedule", "cron": "* * * * *", "timezone": "UTC"})
	handler := fmt.Sprint(h["handler"])
	if h["version"] == nil || under(h, "runs", "total") != float64(0) {
		t.Fatalf("the new handler reads %v", h)
	}
	c.ran(name, "succeeded", nil) // not started by the schedule
	for deadline := time.Now().Add(3 * time.Minute); under(c.got(handlersAPI+"/"+handler), "runs", "total") == float64(0); time.Sleep(2 * time.Second) {
		if time.Now().After(deadline) {
			t.Fatal("the schedule started nothing in 3 minutes")
		}
	}
	started := rows(t, c.got(automationsAPI+"/"+id+"/runs/list?f.handler="+handler), "items")
	if len(started) == 0 || started[0]["started_by"] != "schedule" {
		t.Errorf("the runs of the handler are %v", started)
	}

	version := fmt.Sprint(h["version"])
	hourly := map[string]any{"cron": "0 * * * *", "timezone": "UTC"}
	if now := admin.does(http.StatusOK, http.MethodPut, handlersAPI+"/"+handler, version, hourly); now["version"] == version {
		t.Error("the change has no new version")
	}
	if out := c.does(http.StatusConflict, http.MethodPut, handlersAPI+"/"+handler, version, map[string]any{"cron": "0 3 * * *", "timezone": "UTC"}); out["changed_by"] == nil {
		t.Errorf("the refusal does not say who changed it: %v", out)
	}
	if now := c.got(handlersAPI + "/" + handler); now["cron"] != "0 * * * *" {
		t.Errorf("the schedule reads %v", now["cron"])
	}
}
