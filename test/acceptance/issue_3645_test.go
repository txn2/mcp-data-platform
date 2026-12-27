//go:build integration

package acceptance

import (
	"net/url"
	"slices"
	"testing"
	"time"
)

// Issue #3645: which automations start at the same minute. Only those with a
// set time are counted, from five on, and two schedules of one automation are
// one automation.
//
// Wire forms: query strings, and JSON objects of strings. No parameter admits a
// second form.

// day3645 is the day after tomorrow of the schedules whose automation has word
// in its name.
func day3645(c *client, word string) map[string]any {
	c.t.Helper()
	day := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	return c.got("/api/v1/portal/schedules/timeline?by=day&tz=UTC&from=" + day + "&q=" + url.QueryEscape(word))
}

func TestIssue3645_OnlyRunsAtASetTimeAreCounted(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	word := "minute" + unique1579()
	var ids, set []string
	at := func(cron string) string {
		id, _ := c.automation("acc3645", regionReport, nil, map[string]any{"display_name": word + " " + cron})
		ids = append(ids, id)
		return asString(c.starts(id, map[string]any{"kind": "schedule", "cron": cron, "timezone": "UTC"})["handler"])
	}
	for range 4 {
		set = append(set, at("0 22 * * *"))
	}
	for _, cron := range []string{"*/5 * * * *", "*/30 * * * *", "0 */2 * * *"} {
		at(cron)
	}
	// A second schedule of one automation that starts at that minute too.
	set = append(set, asString(c.starts(ids[0], map[string]any{"kind": "schedule", "cron": "0 10,22 * * *", "timezone": "UTC"})["handler"]))
	line := day3645(c, word)
	if n := len(rows(t, line, "rows")); n != 8 {
		t.Fatalf("the day has %d schedules, want 8: %s", n, asJSON(line))
	}
	if line["busy"] != nil {
		t.Errorf("four automations at one minute are said to be many: %s", asJSON(line["busy"]))
	}

	for range 5 {
		set = append(set, at("0 22 * * *"))
	}
	busy := asMap(day3645(c, word)["busy"])
	if busy["automations"] != float64(9) || busy["others"] != float64(3) {
		t.Errorf("the busiest minute is %s, want 9 automations and 3 others", asJSON(busy))
	}
	if when, err := time.Parse(time.RFC3339, asString(busy["at"])); err != nil || when.UTC().Format("15:04") != "22:00" {
		t.Errorf("the busiest minute is at %v, want 22:00", busy["at"])
	}
	var got []string
	for _, id := range busy["schedules"].([]any) {
		got = append(got, asString(id))
	}
	slices.Sort(got)
	slices.Sort(set)
	if !slices.Equal(got, set) {
		t.Errorf("the schedules that start then are %v, want %v", got, set)
	}
}
