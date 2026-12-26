//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3370: each environment says what it runs and how far it is
// behind, and a promotion or a rollback is shown before it is made.
//
// Wire forms: GET .../environment-facts takes no parameter; GET
// .../environments/{env}/preview takes action (promote, rollback) and release as query
// strings; GET .../rollback-preview takes release.

func TestIssue3370_AMoveIsShownBeforeItIsMade(t *testing.T) {
	admin := connect(t)
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})
	migration2539(admin, conn2539, s.schema, 2, "ALTER TABLE invoices ADD COLUMN paid bool", "ALTER TABLE invoices DROP COLUMN paid")
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "paid"})
	base := "/api/v1/portal/applications/" + s.name

	envs := map[string]map[string]any{}
	for _, e := range rows(t, admin.got(base+"/environment-facts"), "environments") {
		envs[asString(e["name"])] = e
	}
	if envs["prod"]["before"] != "dev" || number2588(envs["prod"]["behind"]) != 1 || envs["prod"]["addresses"] == nil {
		t.Errorf("prod: %v", envs["prod"])
	}
	show := admin.got(base + "/environments/dev/preview?action=promote")
	apply := rows(t, asMap(show["migrations"]), "apply")
	if show["action"] != "promote" || show["from"] != "dev" || show["environment"] != "prod" || len(apply) != 1 || number2588(apply[0]["version"]) != 2 {
		t.Fatalf("the promotion shown: %s", asJSON(show))
	}
	if got := targetPSQL(t, "SELECT count(*) FROM information_schema.columns WHERE table_schema = '"+s.schema+"' AND column_name = 'paid'"); !strings.Contains(got, "0") {
		t.Fatalf("showing the promotion changed the database: %s", got)
	}
	status, moved := admin.rest(http.MethodPost, base+"/environments/dev/promote", http.NoBody)
	if status != http.StatusOK || !strings.Contains(asJSON(moved), `"applied":[2]`) {
		t.Fatalf("the promotion does not apply what was shown: %d %v", status, moved)
	}
	if got := targetPSQL(t, "SELECT count(*) FROM information_schema.columns WHERE table_schema = '"+s.schema+"' AND column_name = 'paid'"); !strings.Contains(got, "1") {
		t.Fatalf("the promotion did not change the database as shown: %s", got)
	}
	back := admin.got(base + "/environments/prod/preview?action=rollback&release=1")
	if revert := rows(t, asMap(back["migrations"]), "revert"); len(revert) != 1 || number2588(revert[0]["version"]) != 2 {
		t.Errorf("the rollback shown: %s", asJSON(back))
	}
	if status, out := admin.rest(http.MethodGet, base+"/environments/prod/preview?action=rollback&release=99", http.NoBody); status/100 != 4 {
		t.Errorf("a release there is not: %d %v", status, out)
	}
}
