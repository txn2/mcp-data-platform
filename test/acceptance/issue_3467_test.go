//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3467: the health of an application database says who holds a lock
// others wait for, lists every table, and shows the last days.
//
// Wire forms: GET /api/v1/admin/connection-instances/appdb/{name}/health,
// .../health/days (days, tz) and .../tables/list (q, f.schema, sort) take query strings.

const db3467 = "/api/v1/admin/connection-instances/appdb/" + conn2539

func TestIssue3467_TheReportTheDaysAndTheTables(t *testing.T) {
	admin := connect(t)
	s := newShop2539(t, admin, "health3467")
	report := admin.got(db3467 + "/health")
	server := asMap(report["server"])
	if number2588(server["tables"]) == 0 || report["blocking"] == nil {
		t.Errorf("the report: %s", asJSON(server))
	}
	out := admin.got(db3467 + "/tables/list?f.schema=" + s.schema + "&sort=-size")
	if items := rows(t, out, "items"); len(items) != 1 || items[0]["name"] != "t" || items[0]["row_estimate"] == nil {
		t.Errorf("the tables of the schema: %s", asJSON(out["items"]))
	}
	if days := admin.got(db3467 + "/health/days?days=14&tz=Europe/Berlin"); len(rows(t, days, "days")) > 14 {
		t.Errorf("fourteen days: %v", days)
	}
	if status, body := admin.rest(http.MethodGet, db3467+"/health/days?tz=Nowhere/Here", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a time zone there is not: %d %v", status, body)
	}
	onlyAdministrators(t, db3467+"/health", db3467+"/health/days", db3467+"/tables/list", db3467+"/names", db3467+"/schemas", db3467+"/maintenance")
}
