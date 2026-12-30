//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3708: a first release the upgrade gave an environment none of
// whose migrations are applied is taken back: the environment is not released,
// its endpoint answers 404 and not 500, its page lists what is not applied, and
// promoting the application applies all of it. The statements of 000298 are run
// for one application of the stack, then those of 000427 as they are.
// TestMigrationsAgainstRealPostgres_FirstReleaseByItsOwnSchema holds the
// environments that keep what they have.
//
// Wire forms: manage_application takes strings.

// statements3708 runs a migration's statements in one transaction.
func statements3708(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, s := range statements {
		if _, err := tx.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("%.80s: %v", s, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func migration3708(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../../pkg/database/migrate/migrations/" + name) // #nosec G304 -- this tree's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestIssue3708_AReleaseOfTheUpgradeOverNoTablesIsTakenBack(t *testing.T) {
	l := newLagging3707(t, "acc3708-")
	db := devDB(t)
	all := migration3708(t, "000298_first_release_at_upgrade.up.sql")
	one := strings.Replace(all, "WHERE e.released_only", "WHERE e.application_id = '"+l.id+"' AND e.released_only", 1)
	if one == all {
		t.Fatal("000298 is not limited to one application")
	}
	statements3708(t, db, `UPDATE application_environments SET released_only = TRUE WHERE application_id = '`+l.id+`' AND name = 'prod'`, one)
	get := func() int {
		return endpointRequest(t, l.admin.base, http.MethodGet, "/endpoints/"+l.ep+"/", bearer(l.admin.apiKey), "").status
	}
	answers := func(when string, want int) {
		t.Helper()
		pollUntil(t, fmt.Sprintf("prod's endpoint answering %d %s", want, when), time.Minute, func() (bool, string) {
			got := get()
			return got == want, fmt.Sprint(got)
		})
	}
	answers("after 000298, which is the fault", http.StatusInternalServerError)

	statements3708(t, db, migration3708(t, "000427_first_release_by_its_own_schema.up.sql"))
	answers("after the correction", http.StatusNotFound)
	var recorded int
	if err := db.QueryRowContext(t.Context(), `SELECT migration_version FROM application_releases WHERE application_id = $1 AND created_by = 'platform-upgrade'`, l.id).Scan(&recorded); err != nil || recorded != 0 {
		t.Errorf("the upgrade's release records migration %d (%v)", recorded, err)
	}
	got := get2539(l.admin, l.app)
	prod := func(list any) map[string]any {
		for _, e := range asSlice3707(list) {
			if m := asMap(e); m["name"] == "prod" || m["environment"] == "prod" {
				return m
			}
		}
		t.Fatalf("no prod in %s", asJSON(list))
		return nil
	}
	if r, _ := prod(asMap(got["application"])["environments"])["release"].(float64); r != 0 {
		t.Errorf("prod shows release %v", r)
	}
	if p := asJSON(prod(asMap(got["schema"])["environments"])); !strings.Contains(p, `"pending":1`) && !strings.Contains(p, `"pending":[`) {
		t.Errorf("prod's schema does not say what is not applied: %s", p)
	}
	playwright3706(t, "site-preview", "the application shows prod as not released", "SITE_APPLICATION="+l.app)

	l.admin.application(map[string]any{"command": "promote", "application": l.app, "environment": "dev"})
	answers("after the promote", http.StatusOK)
}
