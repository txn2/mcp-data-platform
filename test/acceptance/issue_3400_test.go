//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Issue #3400: schedules, their timeline, and several paused at once.
//
// Wire forms: query strings, and JSON objects of strings with an array of ids. No
// parameter admits a second form.

// TestIssue3400_ASchedulesDaysAndPause: it is in the list and on the timeline
// with its planned runs, and paused with others in one request.
func TestIssue3400_ASchedulesDaysAndPause(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	id, _ := c.automation("acc3400", regionReport, nil, nil)
	h := c.starts(id, map[string]any{"kind": "schedule", "cron": "30 5 * * *", "timezone": "UTC"})
	row := named(rows(t, c.got("/api/v1/portal/schedules/list?f.automation="+id), "items"), "id", h["handler"])
	if row == nil || row["state"] != "on" || row["how_often"] != "days" || row["next_run_at"] == nil {
		t.Fatalf("the list has %v", row)
	}
	// Next week: on a Sunday after 5:30 this one has no planned run left.
	next := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	week := c.got("/api/v1/portal/schedules/timeline?by=week&tz=UTC&from=" + next + "&f.automation=" + id)
	lines := rows(t, week, "rows")
	if len(lines) != 1 || len(rows(t, lines[0], "marks")) != 7 {
		t.Errorf("the week shows %v", week["rows"])
	}
	c.does(http.StatusOK, http.MethodPost, handlersAPI+"/bulk", "", map[string]any{"action": "disable", "ids": []any{h["handler"]}})
	row = named(rows(t, c.got("/api/v1/portal/schedules/list?f.show=paused&f.automation="+id), "items"), "id", h["handler"])
	if row == nil || row["state"] != "paused" {
		t.Errorf("after pausing the list has %v", row)
	}
}
