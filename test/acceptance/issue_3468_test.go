//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3468: the schemas of a database with the application each belongs to,
// and a plan that names what its migrations make, change and remove.
//
// Wire forms: GET .../appdb/{name}/schemas takes no parameter; POST
// .../migrations/plan takes schema as a query string.

func TestIssue3468_ASchemaNamesItsApplicationAndAPlanWhatChanges(t *testing.T) {
	admin := connect(t)
	s := newShop2539(t, admin, "plan3468")
	migration2539(admin, conn2539, s.schema, 2, "ALTER TABLE t ADD COLUMN note text", "ALTER TABLE t DROP COLUMN note")
	var found map[string]any
	for _, one := range rows(t, admin.got(db3467+"/schemas"), "items") {
		if one["name"] == s.schema {
			found = one
		}
	}
	if found == nil || found["exists"] != true || number2588(found["tables"]) != 1 || number2588(found["migrations"]) != 2 || asMap(found["application"])["name"] != s.app {
		t.Fatalf("the schema: %v", found)
	}
	status, plan := admin.rest(http.MethodPost, db3467+"/migrations/plan?schema="+s.schema, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the plan: %d %v", status, plan)
	}
	changed := false
	for _, o := range rows(t, plan, "objects") {
		changed = changed || (o["name"] == "note" && o["change"] == "new")
	}
	if !changed {
		t.Errorf("the plan does not name the new column: %s", asJSON(plan["objects"]))
	}
	if got := admin.got(db3467 + "/tables/list?f.schema=" + s.schema); number2588(got["total"]) != 1 {
		t.Errorf("the plan changed the database: %v", got)
	}
}
