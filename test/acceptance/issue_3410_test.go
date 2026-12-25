//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3410: the schedule builder.
//
// Wire forms: ends_on is a string, and "" removes it; cron and timezone are strings. No
// parameter admits a second form.

// TestIssue3410_AScheduleEndsAndKnowsTheLastDay of the month.
func TestIssue3410_AScheduleEndsAndKnowsTheLastDay(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	preview := c.got("/api/v1/portal/schedules/preview?timezone=UTC&cron=" + q("0 7 L * *"))
	runs, _ := preview["runs"].([]any)
	if len(runs) != 5 {
		t.Fatalf("the preview has %v", preview)
	}
	for _, r := range runs {
		at, err := time.Parse(time.RFC3339, fmt.Sprint(r))
		if err != nil || at.AddDate(0, 0, 1).Day() != 1 {
			t.Errorf("%v is not the last day of a month", r)
		}
	}
	if wrong := c.got("/api/v1/portal/schedules/preview?timezone=UTC&cron=" + q("0 7 31 2 *")); wrong["refusal"] == nil {
		t.Errorf("a day that never comes is not refused: %v", wrong)
	}
	id, _ := c.automation("acc3410", regionReport, nil, nil)
	end := time.Now().UTC().AddDate(0, 2, 0).Format(time.DateOnly)
	h := c.starts(id, map[string]any{"kind": "schedule", "cron": "0 7 L * *", "timezone": "UTC", "ends_on": end})
	if h["ends_on"] != end {
		t.Errorf("it ends on %v, want %s", h["ends_on"], end)
	}
	h = c.does(http.StatusOK, http.MethodPut, handlersAPI+"/"+fmt.Sprint(h["handler"]), "", map[string]any{"cron": "0 7 L * *", "timezone": "UTC", "ends_on": ""})
	if h["ends_on"] != nil {
		t.Errorf("it still ends on %v", h["ends_on"])
	}
}
