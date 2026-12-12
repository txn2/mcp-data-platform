//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3030: one cadence with the same arguments may be scheduled
// once in each environment of an application. A second schedule in an
// environment that already holds one is refused naming that environment, and
// so is moving a schedule onto its twin; the portal's handler list shows the
// dev and prod schedules side by side.
//
// Wire forms: manage_script handler_set takes name, kind, cron and
// environment as JSON strings (args is left out: the script declares no
// parameters); handler_environment takes handler and environment as JSON
// strings. No parameter admits a second form.

const cron3030 = "15 4 * * *"

func TestIssue3030_TheSameScheduleRunsInDevAndProd(t *testing.T) {
	a := newApp2696(t)
	dev := a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "dev"})
	prod := a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "prod"})
	if dev["environment"] != "dev" || prod["environment"] != "prod" {
		t.Fatalf("the schedules do not name their environments: %v %v", dev, prod)
	}
	status, body := a.admin.rest(http.MethodGet, "/api/v1/portal/scripts/"+scriptID2696(t, a)+"/handlers", http.NoBody)
	listed := asJSON(body)
	if status != http.StatusOK || !strings.Contains(listed, `"environment":"dev"`) || !strings.Contains(listed, `"environment":"prod"`) {
		t.Fatalf("the portal's handlers do not show the dev and prod schedules: %d %s", status, listed)
	}
}

func TestIssue3030_ASecondScheduleInOneEnvironmentIsRefusedNamingIt(t *testing.T) {
	a := newApp2696(t)
	a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "dev"})
	out, text := a.admin.handlerSetRaw(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "dev"})
	if out != nil || !strings.Contains(text, "with these args in environment dev") {
		t.Fatalf("a repeat in dev: %v %s", out, text)
	}
}

func TestIssue3030_MovingAScheduleOntoItsTwinIsRefused(t *testing.T) {
	a := newApp2696(t)
	a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "dev"})
	prod := a.admin.handlerSet(a.endpoint, "schedule", map[string]any{"cron": cron3030, "environment": "prod"})
	id, _ := prod["handler"].(string)
	res, text, err := a.admin.callRaw("manage_script", map[string]any{"command": "handler_environment", "handler": id, "environment": "dev"})
	if err != nil || !res.IsError || !strings.Contains(text, "environment dev") {
		t.Fatalf("moving prod's schedule onto dev's: %s %v", text, err)
	}
	got := a.admin.call("manage_script", map[string]any{"command": "handler_get", "handler": id})
	if got["environment"] != "prod" {
		t.Fatalf("a refused move changed the schedule: %v", got)
	}
}
