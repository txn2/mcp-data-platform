//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3646: what the timeline draws from. A frequent schedule says how often
// it runs a day and sends each run while a wide screen has room for the lines;
// one that runs every minute sends the first and the last. The number of runs
// at set times leaves the frequent ones out.
//
// The drawing itself is held by ui/e2e/interactive/schedules.spec.ts.
//
// Wire forms: query strings, and JSON objects of strings. No parameter admits a
// second form.

func TestIssue3646_EachRunIsSentWhileItCanBeDrawn(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	word := "rhythm" + unique1579()
	for _, cron := range []string{"15 6 * * *", "*/10 * * * *", "* * * * *", "0 */3 * * *"} {
		id, _ := c.automation("acc3646", regionReport, nil, map[string]any{"display_name": word + " " + cron})
		c.starts(id, map[string]any{"kind": "schedule", "cron": cron, "timezone": "UTC"})
	}
	day := day3645(c, word)
	got := map[string]map[string]any{}
	for _, row := range rows(t, day, "rows") {
		got[asString(asMap(row["schedule"])["cron_spec"])] = row
	}
	for cron, want := range map[string]struct {
		often              string
		perDay             any
		marks, lines, bars int
	}{
		"15 6 * * *":   {"days", nil, 1, 0, 0},
		"0 */3 * * *":  {"hours", float64(8), 8, 0, 0},
		"*/10 * * * *": {"minutes", float64(144), 0, 144, 0},
		"* * * * *":    {"minutes", float64(1440), 0, 0, 1},
	} {
		row := got[cron]
		if row == nil {
			t.Errorf("%s is not on the timeline: %s", cron, asJSON(day))
			continue
		}
		schedule := asMap(row["schedule"])
		if schedule["how_often"] != want.often || schedule["runs_per_day"] != want.perDay {
			t.Errorf("%s runs by %v, %v a day, want %s, %v", cron, schedule["how_often"], schedule["runs_per_day"], want.often, want.perDay)
		}
		marks, _ := row["marks"].([]any)
		lines, _ := asMap(row["lines"])["planned"].([]any)
		bars, _ := row["bars"].([]any)
		if len(marks) != want.marks || len(lines) != want.lines || len(bars) != want.bars {
			t.Errorf("%s sends %d marks, %d lines and %d bars, want %d, %d and %d", cron, len(marks), len(lines), len(bars), want.marks, want.lines, want.bars)
		}
	}
	starts, _ := day["starts"].([]any)
	if len(starts) != 24 {
		t.Fatalf("the day counts %d hours", len(starts))
	}
	for hour, n := range starts {
		if want := map[bool]float64{true: 1}[hour == 6]; n != want {
			t.Errorf("%d:00 counts %v runs at set times, want %v", hour, n, want)
		}
	}
}
