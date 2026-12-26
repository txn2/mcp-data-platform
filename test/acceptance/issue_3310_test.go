//go:build integration

package acceptance

import (
	"fmt"
	"testing"
)

// Acceptance for #3310: Activity counts the person's own calls in a time they
// choose, by tool, with the slowest named.
//
// Wire forms: GET /api/v1/portal/activity/summary takes f.at and tz in the
// query.

const summary3310 = "/api/v1/portal/activity/summary?tz=America/New_York&f.at="

func TestIssue3310_ActivityCountsThePersonsOwnCalls(t *testing.T) {
	admin := connect(t)
	me := newKeyed2907(t, admin, newPersona2290(t, admin, "3310", nil), "3310")
	before := number2588(asMap(me.c.got(summary3310 + "24h")["total"])["calls"])
	for range 3 {
		me.c.call("list_connections", nil)
	}
	waitFor(t, "three more calls", func() (bool, string) {
		got := me.c.got(summary3310 + "24h")
		calls := number2588(asMap(got["total"])["calls"])
		var listed int
		for _, tool := range rows(t, got, "tools") {
			if tool["tool"] == "list_connections" && asString(tool["title"]) != "" {
				listed = number2588(tool["calls"])
			}
		}
		return calls >= before+3 && listed == 3 && got["step"] == "hour" && got["ever"] == true, fmt.Sprint(got)
	})
	var parts int
	got := me.c.got(summary3310 + "24h")
	for _, part := range rows(t, got, "parts") {
		parts += number2588(part["calls"])
	}
	if parts != number2588(asMap(got["total"])["calls"]) {
		t.Errorf("the bars add up to %d: %s", parts, asJSON(got["total"]))
	}
}
