//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3402: every handler, for administrators.
//
// Wire forms: query strings, and a JSON object with an array of ids. No
// parameter admits a second form.

// TestIssue3402_AHandlerIsFoundByWhatItDoes and turned off with others.
func TestIssue3402_AHandlerIsFoundByWhatItDoes(t *testing.T) {
	owner, admin := connectAs(t, devOwnerAPIKey), connect(t)
	id, _ := owner.automation("acc3402", regionReport, nil, nil)
	h := owner.starts(id, map[string]any{"kind": "schedule", "cron": "15 4 * * *", "timezone": "UTC"})
	list := "/api/v1/admin/handlers/list?f.automation=" + id
	out := admin.got(list + "&f.type=schedule&f.type=webhook")
	row := named(rows(t, out, "items"), "id", h["handler"])
	if row == nil || row["state"] != "on" || under(out, "filters", "type") == nil {
		t.Fatalf("the list has %v", out)
	}
	admin.does(http.StatusOK, http.MethodPost, handlersAPI+"/bulk", "", map[string]any{"action": "disable", "ids": []any{h["handler"]}})
	if row := named(rows(t, admin.got(list+"&f.show=off"), "items"), "id", h["handler"]); row == nil {
		t.Error("it is not among those that are off")
	}
	onlyAdministrators(t, list)
}
