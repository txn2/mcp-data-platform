//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3469: the console is offered the names of the database, and
// maintenance runs without the page, which finds how it ended.
//
// Wire forms: GET .../names takes q as a query string; POST .../maintenance takes command
// and table as strings and background as a boolean; POST .../console takes sql and mode
// as before.

func TestIssue3469_MaintenanceRunsWithoutThePage(t *testing.T) {
	admin := connect(t)
	s := newShop2539(t, admin, "ops3469")
	if names := rows(t, admin.got(db3467+"/names?q="+s.schema), "items"); len(names) == 0 {
		t.Error("the names offered to the console do not hold the schema's table")
	}
	status, started := admin.rest(http.MethodPost, db3467+"/maintenance", jsonBody(t, map[string]any{
		"command": "vacuum", "table": s.schema + ".t", "background": true,
	}))
	if status != http.StatusAccepted || asString(started["id"]) == "" {
		t.Fatalf("starting it: %d %v", status, started)
	}
	var ended map[string]any
	pollUntil(t, "the end of the maintenance", time.Minute, func() (bool, string) {
		out := admin.got(db3467 + "/maintenance")
		for _, run := range rows(t, out, "items") {
			if run["id"] == started["id"] {
				ended = run
			}
		}
		return ended != nil, asJSON(out)
	})
	if ended["done"] != true || ended["command"] != "vacuum" || ended["table"] != s.schema+".t" {
		t.Errorf("how it ended: %v", ended)
	}
}

func TestIssue3469_TheConsoleStillReadsOnlyByDefault(t *testing.T) {
	admin := connect(t)
	s := newShop2539(t, admin, "read3469")
	status, out := admin.rest(http.MethodPost, db3467+"/console", jsonBody(t, map[string]any{"sql": "DELETE FROM " + s.schema + ".t"}))
	// What PostgreSQL said is the console's answer (#2427), so it is a 200.
	if status != http.StatusOK || out["committed"] != false || !strings.Contains(asJSON(out["error"]), "25006") {
		t.Errorf("a change without asking for one: %d %v", status, out)
	}
	if got := targetPSQL(t, "SELECT count(*) FROM "+s.schema+".t"); got == "" || got[0] == '0' {
		t.Errorf("rows were removed: %q", got)
	}
}
