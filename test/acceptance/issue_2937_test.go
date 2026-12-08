//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2937: test databases that cannot be removed stop more being
// made, are shown to administrators, and one that cannot be dropped does not
// keep the rest.
//
// A database marked as a template is one the server refuses to drop, which is
// how these criteria make one that cannot be removed.
//
// Wire forms: GET and POST routes with no body; manage_script takes command,
// name and source as JSON strings.

const leftovers2937 = "/api/v1/admin/connection-instances/appdb/" + conn2404 + "/test-databases"

// made2937 creates a test database on the server, age old, removed at the end.
func made2937(t *testing.T, age time.Duration, stuck bool, owner string) string {
	t.Helper()
	name := fmt.Sprintf("mcpc_%d_%016x", time.Now().Add(-age).Unix(), time.Now().UnixNano())
	// Owned and marked as it is created: a sweep may come a moment later.
	options := ""
	if owner != "" {
		options += " OWNER " + owner
	}
	if stuck {
		options += " IS_TEMPLATE true"
	}
	targetPSQL(t, "CREATE DATABASE "+name+options)
	t.Cleanup(func() {
		if exists2937(t, name) {
			targetPSQL(t, "ALTER DATABASE "+name+" IS_TEMPLATE false")
			targetPSQL(t, "DROP DATABASE IF EXISTS "+name)
		}
	})
	return name
}

func exists2937(t *testing.T, name string) bool {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM pg_database WHERE datname = '"+name+"'")) == "1"
}

func TestIssue2937_LeftoversStopMoreBeingMade(t *testing.T) {
	admin := connect(t)
	role := "acc2937_" + unique1579()
	targetPSQL(t, "CREATE ROLE "+role)
	t.Cleanup(func() { targetPSQL(t, "DROP ROLE IF EXISTS "+role) })
	theirs := made2937(t, 2*time.Hour, false, role)
	running := made2937(t, 0, false, "")
	var stuck []string
	for range 20 {
		stuck = append(stuck, made2937(t, 2*time.Hour, true, ""))
	}
	last := made2937(t, time.Hour+time.Minute, false, "") // after them in the sweep's order

	issue1904Await(t, "the sweep going past those it cannot drop", func() bool { return !exists2937(t, last) })

	status, got := admin.rest(http.MethodGet, leftovers2937, http.NoBody)
	if status != http.StatusOK || len(listOf(got, "databases")) < 20 || got["stopped"] != true || got["limit"] != float64(20) {
		t.Fatalf("what an administrator sees: %d %v", status, got)
	}
	text := asJSON(got)
	for _, name := range []string{theirs, running} {
		if strings.Contains(text, name) {
			t.Errorf("%s is listed as a leftover", name)
		}
	}

	// A test is not run, and it is not the script's failure.
	out := scriptTest2407(t, admin, "acc-2937-"+unique1579(), `def main():
    """Does nothing."""
    return None

def test_needs_a_database():
    testing.database("`+conn2404+`")
    assert.eq(platform.query("SELECT 1 AS n", connection="`+conn2404+`")["rows"][0]["n"], 1)
`)
	said := asJSON(out)
	if out["ok"] == true || !strings.Contains(said, "could not be removed") || !strings.Contains(said, `"not_run":true`) {
		t.Errorf("a test at the limit: %s", said)
	}
	for _, s := range []string{said, text} {
		if strings.Contains(s, "password") {
			t.Errorf("an answer names a password: %s", s)
		}
	}
	// The health pass is due once there is no recent sample.
	issue1904Exec(t, devDB(t), `DELETE FROM appdb_health_samples`)
	issue1904Await(t, "the metric counting them", func() bool {
		return metricSeries(scrapeOne(t, metricsURLs()[0]), "appdb_health_leftover_test_databases", map[string]string{"connection": conn2404}) >= 20
	})

	// Only an administrator lists or removes them.
	for _, key := range []string{devOwnerAPIKey, viewerKey2947} {
		p := connectAs(t, key)
		if status, _ := p.rest(http.MethodGet, leftovers2937, http.NoBody); status < http.StatusBadRequest {
			t.Errorf("someone else lists them: %d", status)
		}
		if status, _ := p.rest(http.MethodPost, leftovers2937+"/remove", http.NoBody); status < http.StatusBadRequest {
			t.Errorf("someone else removes them: %d", status)
		}
	}

	for _, name := range stuck {
		targetPSQL(t, "ALTER DATABASE "+name+" IS_TEMPLATE false")
	}
	status, got = admin.rest(http.MethodPost, leftovers2937+"/remove", http.NoBody)
	if status != http.StatusOK || len(listOf(got, "databases")) != 0 || got["stopped"] != false {
		t.Errorf("removing them: %d %v", status, got)
	}
	for what, name := range map[string]string{"another owner's": theirs, "a running test's": running} {
		if !exists2937(t, name) {
			t.Errorf("%s database was dropped", what)
		}
	}
	schema := users2407(t, admin)
	if out := scriptTest2407(t, admin, "acc-2937-after-"+unique1579(), usersScript2407(conn2404, schema)); out["ok"] != true {
		t.Errorf("a test once there is room: %v", out)
	}
}
