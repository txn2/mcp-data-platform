//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2936: a schedule that comes due and cannot run
// shows why, where its owner looks: one run ended with cause refused for each
// unbroken stretch of refused fires, and the reason on the handler.
//
// Wire forms: manage_script handler_set takes name, kind, cron and
// environment as JSON strings; manage_application takes released_only as a
// JSON boolean; the portal routes are GETs.

// refused2936 is an application whose prod runs released versions only and
// has none, with a schedule on its script.
func refused2936(t *testing.T) (a *app2696, scriptID string, sched map[string]any) {
	t.Helper()
	a = newApp2696(t)
	scriptID = scriptID2696(t, a)
	a.admin.application(map[string]any{"command": "release", "application": a.name})
	a.admin.application(map[string]any{"command": "set_environment", "application": a.name, "environment": "prod", "released_only": true})
	out := a.admin.call("manage_script", map[string]any{"command": "handler_set", "name": a.endpoint, "kind": "schedule", "cron": "0 3 * * *", "environment": "prod"})
	t.Cleanup(func() { a.admin.schedulesOff(a.endpoint) })
	return a, scriptID, out
}

func refusedRuns2936(t *testing.T, a *app2696, scriptID string) []map[string]any {
	t.Helper()
	status, got := a.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+scriptID+"/runs", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the runs: %d %v", status, got)
	}
	var out []map[string]any
	for _, r := range listOf(got, "data") {
		if r["cause"] == "refused" {
			out = append(out, r)
		}
	}
	return out
}

func TestIssue2936_AScheduleThatCannotRunSaysSo(t *testing.T) {
	a, id, sched := refused2936(t)
	if m, _ := sched["message"].(string); !strings.Contains(m, "will not run in environment prod yet") {
		t.Errorf("handler_set does not say it will not run: %v", sched)
	}
	dueSchedule1575(t, id)
	issue1904Await(t, "the refused fire's run", func() bool { return len(refusedRuns2936(t, a, id)) == 1 })
	run := refusedRuns2936(t, a, id)[0]
	if run["status"] != "failed" || !strings.Contains(asJSON(run), "released versions only") {
		t.Errorf("the refused run does not say why: %v", run)
	}
	got := a.admin.call("manage_script", map[string]any{"command": "handler_get", "handler": idOf(sched)})
	if !strings.Contains(asJSON(got["cannot_run"]), "released versions only") {
		t.Errorf("the handler does not say why it cannot run: %v", got)
	}
	_, listed := a.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+id+"/handlers", http.NoBody)
	if !strings.Contains(asJSON(listed), "cannot_run") {
		t.Errorf("the portal's handlers do not say why it cannot run: %s", asJSON(listed))
	}

	// The next fire of the same stretch is counted, not recorded again.
	fires := func() (n int) {
		row := devDB(t).QueryRow(`SELECT COALESCE(SUM(fires), 0) FROM script_schedule_refusals WHERE schedule_id IN
			(SELECT id FROM script_schedules WHERE script_id = $1)`, id)
		if err := row.Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	dueSchedule1575(t, id)
	issue1904Await(t, "the second refused fire", func() bool { return fires() == 2 })
	if n := len(refusedRuns2936(t, a, id)); n != 1 {
		t.Errorf("two refused fires in a row recorded %d runs, want 1", n)
	}

	// Released, it runs, and the handler says which version.
	a.admin.application(map[string]any{"command": "promote", "application": a.name, "environment": "dev"})
	got = a.admin.call("manage_script", map[string]any{"command": "handler_get", "handler": idOf(sched)})
	if got["cannot_run"] != nil || number(t, got, "runs_version") != 1 {
		t.Errorf("the handler after the promote: %v", got)
	}
	dueSchedule1575(t, id)
	issue1904Await(t, "the stretch ending", func() bool {
		var open int
		if err := devDB(t).QueryRow(`SELECT count(*) FROM script_schedule_refusals WHERE ended_at IS NULL AND schedule_id IN
			(SELECT id FROM script_schedules WHERE script_id = $1)`, id).Scan(&open); err != nil {
			t.Fatal(err)
		}
		return open == 0
	})

	// What it refuses is nobody else's to see.
	peer := connectAs(t, devPeerAPIKey)
	_, theirs := peer.rest(http.MethodGet, "/api/v1/portal/scripts/"+id+"/handlers", http.NoBody)
	if strings.Contains(asJSON(theirs), "cannot_run") {
		t.Errorf("someone else reads the reason: %s", asJSON(theirs))
	}
}
