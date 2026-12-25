//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
)

// Issue #3448: Storage says how full each store is and when it will be, what
// each table is for, and which files nothing uses.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3448_StorageSaysWhatFillsIt(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/storage"
	report := c.got(page)
	database, _ := report["database"].(map[string]any)
	var log map[string]any
	for _, one := range rows(t, database, "tables") {
		if one["holds"] == nil || one["holds"] == "" {
			t.Errorf("nobody says what %v is for", one["name"])
		}
		if one["name"] == "audit_logs" {
			log = one
		}
	}
	if n, _ := log["bytes"].(float64); n == 0 {
		t.Errorf("the audit log takes no room: %v", log)
	}
	if report["unread"] == nil || len(rows(t, report, "stores")) == 0 {
		t.Errorf("the stores: %v", report)
	}
	for _, b := range rows(t, report, "buckets") {
		out := c.got(fmt.Sprintf("%s/files/list?of=unused&bucket=%v&purpose=%v", page, b["bucket"], b["purpose"]))
		if out["items"] == nil {
			t.Errorf("the unused files of %v: %v", b["bucket"], out)
		}
	}
	c.got(page + "/history?store=database&days=7&step=day&tz=UTC")
	if status, _ := c.rest(http.MethodGet, page+"/files/list?of=all&bucket=x&purpose=y", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("files that are neither unused nor missing: %d", status)
	}
	onlyAdministrators(t, page, page+"/files/list?of=unused&bucket=x&purpose=y")
}
