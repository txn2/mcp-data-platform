//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3366: the list of applications is searched, filtered and
// sorted by the server and says what needs attention; what is an application's
// owner's to read stays so.
//
// Wire forms: GET /api/v1/portal/application-list takes q, f.<name>, sort, page
// and per_page as query strings; manage_application takes command, name and
// description as JSON strings.

const list3366 = "/api/v1/portal/application-list?"

// row3366 is one application in the list, once its counts were read.
func row3366(t *testing.T, c *client, app string) map[string]any {
	t.Helper()
	var row map[string]any
	pollUntil(t, "the counts of "+app, time.Minute, func() (bool, string) {
		out := c.got(list3366 + "q=" + url.QueryEscape(app))
		items := rows(t, out, "items")
		if len(items) != 1 {
			return false, asJSON(out)
		}
		row = items[0]
		return row["counts_state"] == "read", asJSON(row)
	})
	return row
}

func TestIssue3366_SearchFilterAndSort(t *testing.T) {
	c, admin := connect(t), connect(t)
	first, second := app2539(t, c, admin, "a3366"), app2539(t, c, admin, "b3366")
	row := row3366(t, c, first)
	if notes := rows(t, row, "notes"); len(notes) != 1 || notes[0]["kind"] != "nothing" {
		t.Errorf("an application nobody released: %v", notes)
	}
	row3366(t, c, second)
	out := c.got(list3366 + "q=3366&f.status=nothing&f.attention=no&f.schema=no&f.updated=1h&sort=-name&per_page=200")
	names := []string{}
	for _, one := range rows(t, out, "items") {
		names = append(names, asString(one["name"]))
	}
	at := strings.Join(names, " ")
	if !strings.Contains(at, first) || !strings.Contains(at, second) || strings.Index(at, second) > strings.Index(at, first) {
		t.Errorf("sorted by name, the last first: %v", names)
	}
	if number2588(out["total"]) != len(names) || out["filters"] == nil {
		t.Errorf("the list does not count itself: %v of %d", out["total"], len(names))
	}
	if status, body := c.rest(http.MethodGet, list3366+"sort=nothing", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("an order there is not: %d %v", status, body)
	}
}

// Everyone signed in reads an application, as before; its secrets, its variables, what
// can be added and what a move would do are its owner's and the administrators'.
func TestIssue3366_AnotherMemberReadsTheApplicationAndNotWhatIsItsOwners(t *testing.T) {
	c, admin := connect(t), connect(t)
	app := app2539(t, c, admin, "mine3366")
	analyst := connectAs(t, devAnalystKey)
	if out := analyst.got(list3366 + "q=" + app); number2588(out["total"]) != 1 {
		t.Errorf("an analyst does not find the application: %v", out)
	}
	base := "/api/v1/portal/applications/" + app
	for _, path := range []string{"/variables/list", "/secrets/list", "/candidates/list", "/environments/prod/sign-in", "/environments/prod/sessions/list", "/environments/prod/preview?action=promote", "/rollback-preview"} {
		if status, body := analyst.rest(http.MethodGet, base+path, http.NoBody); status != http.StatusForbidden {
			t.Errorf("an analyst reads %s: %d %v", path, status, body)
		}
	}
	if status, out := analyst.rest(http.MethodPost, base+"/parts/bulk", jsonBody(t, map[string]any{"action": "remove", "ids": []string{"script:none"}})); status == http.StatusOK && len(rows(t, out, "applied")) != 0 {
		t.Errorf("an analyst took a part out: %v", out)
	}
}
