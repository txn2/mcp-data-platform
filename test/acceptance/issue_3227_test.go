//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3227: a script takes an instant to a named time zone and
// gets its local date, time and offset, clock changes applied; date.of takes
// the zone too and stays in UTC with none. A value that is not an instant and a
// zone that does not exist are refused by name. The same calls give the same
// answers in a draft, in a script's tests and in a scheduled run.
//
// Wire forms: manage_script takes command, name, source and cron as JSON
// strings, and handler_set timezone as one. The instants and the zones are
// Starlark inside source, not tool parameters.

// script3227 reads each instant in each zone, and the fire time in Auckland.
const script3227 = `CASES = [
    ("2026-03-31T22:30:00Z", "Europe/Berlin"),
    ("2026-03-31 22:30:00", "Europe/Berlin"),
    ("2026-03-29T00:59:00Z", "Europe/Berlin"),
    ("2026-03-29T01:01:00Z", "Europe/Berlin"),
    ("2026-10-25T00:59:00Z", "Europe/Berlin"),
    ("2026-10-25T01:01:00Z", "Europe/Berlin"),
    ("2026-03-31T22:30:00Z", "Asia/Kolkata"),
    ("2026-03-31T22:30:00Z", "UTC"),
]

def told(t, zone):
    """What each function says of one instant in one zone."""
    local = date.in_zone(t, zone)
    return " ".join([date.of(t, zone = zone), local["date"], local["time"], local["offset"], local["instant"], date.format(t, "DD/MM/YYYY HH:MI OFFSET", zone = zone)])

def main():
    """Reads instants in their zones."""
    platform.result({
        "told": [told(t, zone) for t, zone in CASES],
        "of": [date.of("2026-03-31T22:30:00Z"), date.of("2026-04-01T00:30:00+02:00"), date.of("2026-03-31")],
        "fired": date.of(run.fire_time, zone = "Pacific/Auckland") == date.in_zone(run.fire_time, "Pacific/Auckland")["date"],
    })
`

// told3227 is what script3227 hands back.
var told3227 = asJSON(map[string]any{
	"told": []string{
		"2026-04-01 2026-04-01 00:30:00 +02:00 2026-04-01T00:30:00+02:00 01/04/2026 00:30 +02:00",
		"2026-04-01 2026-04-01 00:30:00 +02:00 2026-04-01T00:30:00+02:00 01/04/2026 00:30 +02:00",
		"2026-03-29 2026-03-29 01:59:00 +01:00 2026-03-29T01:59:00+01:00 29/03/2026 01:59 +01:00",
		"2026-03-29 2026-03-29 03:01:00 +02:00 2026-03-29T03:01:00+02:00 29/03/2026 03:01 +02:00",
		"2026-10-25 2026-10-25 02:59:00 +02:00 2026-10-25T02:59:00+02:00 25/10/2026 02:59 +02:00",
		"2026-10-25 2026-10-25 02:01:00 +01:00 2026-10-25T02:01:00+01:00 25/10/2026 02:01 +01:00",
		"2026-04-01 2026-04-01 04:00:00 +05:30 2026-04-01T04:00:00+05:30 01/04/2026 04:00 +05:30",
		"2026-03-31 2026-03-31 22:30:00 +00:00 2026-03-31T22:30:00Z 31/03/2026 22:30 +00:00",
	},
	"of":    []string{"2026-03-31", "2026-03-31", "2026-03-31"},
	"fired": true,
})

// TestIssue3227_AnInstantInANamedZoneReadsTheSameEverywhere: in a draft, in a
// test of the script, and in a run its schedule fired.
func TestIssue3227_AnInstantInANamedZoneReadsTheSameEverywhere(t *testing.T) {
	c := connect(t)
	name := "acc-3227-" + unique1579()
	draft := c.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": script3227})
	if got := asJSON(draft["result"]); got != told3227 {
		t.Fatalf("the draft answers\n%s\nwant\n%s", got, told3227)
	}
	c.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3227: instants in their zones.", "source": script3227 + `
def test_reads_the_zones():
    """An order of late 31 March in UTC is one of 1 April in Berlin."""
    main()
    got = testing.outputs().result
    assert.eq(got["told"][0], "2026-04-01 2026-04-01 00:30:00 +02:00 2026-04-01T00:30:00+02:00 01/04/2026 00:30 +02:00")
    assert.eq(got["told"][7], "2026-03-31 2026-03-31 22:30:00 +00:00 2026-03-31T22:30:00Z 31/03/2026 22:30 +00:00")
`}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	c.scheduleSet(name, "0 3 1 1 *", "Pacific/Auckland", nil)
	t.Cleanup(func() { c.schedulesOff(name) })
	fireNow1986(t, scriptIDOf1579(t, c, name))
	fired := awaitRun1986(t, c, name, "a finished scheduled run", func(r map[string]any) bool {
		return r["trigger"] == "schedule" && (r["status"] == "succeeded" || r["status"] == "failed")
	})
	run := c.call("manage_script", map[string]any{"command": "get_run", "run_id": fired["run_id"]})
	if got := asJSON(run["result"]); run["status"] != "succeeded" || got != told3227 {
		t.Fatalf("the scheduled run answers\n%s\nwant\n%s\n%v", got, told3227, run["error"])
	}
}

// TestIssue3227_AnUnknownZoneAndAnotherDateFormAreRefusedByName: with what was
// expected instead; the host's own zone is no zone to name.
func TestIssue3227_AnUnknownZoneAndAnotherDateFormAreRefusedByName(t *testing.T) {
	c := connect(t)
	for expr, wants := range map[string][]string{
		`date.in_zone("2026-03-31T22:30:00Z", "Mars/Olympus")`: {"Mars/Olympus", "is not a time zone", "IANA name"},
		`date.of("2026-03-31T22:30:00Z", zone="Mars/Olympus")`: {"Mars/Olympus", "is not a time zone"},
		`date.in_zone("2026-03-31T22:30:00Z", "Local")`:        {"Local", "is not a time zone"},
		`date.in_zone("31/03/2026", "Europe/Berlin")`:          {"31/03/2026", "is not an instant", "2026-03-31T22:30:00Z"},
		`date.of("31/03/2026")`:                                {"31/03/2026", "neither an RFC 3339 timestamp"},
		`date.now()`:                                           {"now"},
	} {
		_, text, err := c.callRaw("manage_script", map[string]any{
			"command": "run_draft", "name": "acc-3227-refused-" + unique1579(),
			"source": "def main():\n    \"\"\"Reads a time.\"\"\"\n    platform.result(" + expr + ")\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, `"status":"succeeded"`) || strings.Contains(text, `"status": "succeeded"`) {
			t.Errorf("%s was answered: %s", expr, text)
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the refusal does not say %q: %s", expr, want, text)
			}
		}
	}
}
