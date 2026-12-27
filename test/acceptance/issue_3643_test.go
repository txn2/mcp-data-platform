//go:build integration

package acceptance

import (
	"testing"
	"time"
)

// Issue #3643: whether a schedule has run is read from the index, and is the
// same as before.
//
// The time with a million runs, the plan of the statement and a run that was
// continued are held by internal/automation/schedlist's tests against a real
// database.
//
// Wire forms: query strings, and JSON objects of strings. No parameter admits a
// second form.

func TestIssue3643_WhetherAScheduleHasRun(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	often, _ := c.automation("acc3643", regionReport, nil, nil)
	// Early in a minute, so that the first run is not due before the first look.
	if late := time.Now().Second(); late > 45 {
		time.Sleep(time.Duration(61-late) * time.Second)
	}
	ran := asString(c.starts(often, map[string]any{"kind": "schedule", "cron": "* * * * *", "timezone": "UTC"})["handler"])
	yearly, _ := c.automation("acc3643", regionReport, nil, nil)
	never := asString(c.starts(yearly, map[string]any{"kind": "schedule", "cron": "0 3 1 " + time.Now().UTC().AddDate(0, -2, 0).Format("1") + " *", "timezone": "UTC"})["handler"])
	hasRun := func(automation, handler string) any {
		row := named(rows(t, c.got("/api/v1/portal/schedules/list?f.automation="+automation), "items"), "id", handler)
		if row == nil {
			t.Fatalf("the schedule %s is not listed", handler)
		}
		return row["has_run"]
	}
	if hasRun(often, ran) != false {
		t.Error("a schedule that was just made has run")
	}
	for deadline := time.Now().Add(2 * time.Minute); hasRun(often, ran) != true; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatal("a schedule that starts every minute has not run after two")
		}
	}
	if hasRun(yearly, never) != false {
		t.Error("a schedule that never ran has run")
	}
}
