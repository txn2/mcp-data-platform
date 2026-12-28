//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3642: dead rows are an alert only when autovacuum is behind.
// A table replaced on a schedule and vacuumed by autovacuum after each replace
// raises nothing although samples fall between the two; one whose dead rows
// stay raises warning and then critical, and the alert says what was seen.
// PostgreSQL's own autovacuum runs in both, on a short autovacuum_naptime.
//
// Wire forms: the health route takes the connection in its path and the
// history route days as a query integer; the settings route takes a JSON
// object of numbers, a list and threshold objects. No parameter admits a
// second form.

// naptime3642 is how often autovacuum visits the target during a criterion.
// Dead rows count after five of them.
const naptime3642 = 4 * time.Second

// shortNaptime3642 has the target's autovacuum come round every few seconds,
// and puts the server's own setting back at the end.
func shortNaptime3642(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		targetPSQL(t, "ALTER SYSTEM RESET autovacuum_naptime")
		targetPSQL(t, "SELECT pg_reload_conf()")
	})
	targetPSQL(t, fmt.Sprintf("ALTER SYSTEM SET autovacuum_naptime = '%ds'", int(naptime3642.Seconds())))
	targetPSQL(t, "SELECT pg_reload_conf()")
}

// watched3642 is a connection whose table prices, about 30 MB in 60,000 rows,
// is sampled every 10 seconds with only the dead row alert on.
func watched3642(t *testing.T, admin *client, options string) (conn, table string, env mattermostEnv) {
	t.Helper()
	shortNaptime3642(t)
	conn = appdbConn(t, admin, "acc-3642", "orders_app", "orders_secret")
	schema := "acc3642_" + unique1579()
	migrate(t, admin, conn, schema, "CREATE TABLE prices (id bigint, note text) WITH ("+options+")")
	table = schema + ".prices"
	targetPSQL(t, "INSERT INTO "+table+" SELECT g, repeat('x', 460) FROM generate_series(1, 60000) g")
	channel := "acc-3642-" + unique1579()
	env = issue2148Channel(t, admin, channel)
	body := quietHealth(channel)
	body["dead_tuple_percent"] = map[string]any{"warning": 20, "critical": 50}
	putSettings(t, admin, healthSettings2406, body)
	return conn, table, env
}

// deadFinding3642 is the health report's finding of dead rows in table.
func deadFinding3642(report map[string]any, table string) map[string]any {
	findings, _ := report["findings"].([]any)
	for _, f := range findings {
		m, _ := f.(map[string]any)
		if m["kind"] == "dead_tuples" && m["table"] == table {
			return m
		}
	}
	return nil
}

func TestIssue3642_ATableReplacedOnAScheduleAndVacuumedAfterEachRaisesNoAlert(t *testing.T) {
	admin := connectFor(t, 10*time.Minute)
	conn, table, env := watched3642(t, admin, "autovacuum_vacuum_cost_delay = 0")

	// The replaces come as often as the samples, and each lasts until
	// autovacuum's next round: some samples and some readings of the page fall
	// between the two.
	readDead := 0
	for range 9 {
		targetPSQL(t, "WITH gone AS (DELETE FROM "+table+" RETURNING id, note) INSERT INTO "+table+" SELECT * FROM gone")
		for range 5 {
			report := health(t, admin, conn)
			if ratio, _ := tableStats(report, strings.TrimSuffix(table, ".prices"), "prices")["dead_ratio"].(float64); ratio >= 0.45 {
				readDead++
			}
			if f := deadFinding3642(report, table); f != nil {
				t.Fatalf("the health report finds dead rows autovacuum is about to remove: %v", f)
			}
			time.Sleep(2 * time.Second)
		}
	}
	if readDead == 0 {
		t.Fatal("no reading fell between a replace and autovacuum, so nothing was tested")
	}
	if n := issue2148Count(t, env, conn); n != 0 {
		t.Errorf("%d alerts were posted about %s", n, conn)
	}
	vacuums := strings.TrimSpace(targetPSQL(t, "SELECT autovacuum_count FROM pg_stat_user_tables WHERE relid = '"+table+"'::regclass"))
	if vacuums == "0" {
		t.Error("autovacuum never ran on the table, so the criterion's premise did not hold")
	}
	code, out := admin.rest(http.MethodGet, appdbPath(conn, "/health/history?"+url.Values{"days": {"1"}}.Encode()), http.NoBody)
	points, _ := out["points"].([]any)
	if code != http.StatusOK || len(points) < 4 {
		t.Errorf("the loop took %d samples while the table was replaced (%d)", len(points), code)
	}
}

func TestIssue3642_DeadRowsThatStayRaiseWarningThenCriticalAndSayWhatWasSeen(t *testing.T) {
	admin := connectFor(t, 10*time.Minute)
	conn, table, env := watched3642(t, admin, "autovacuum_enabled = false")
	title := "Application database " + conn + ": "

	targetPSQL(t, "UPDATE "+table+" SET note = repeat('y', 460) WHERE id <= 28000")
	waitFor(t, "the warning", func() (bool, string) {
		n := issue2148Count(t, env, "Warning: "+title, table, "28,000 dead and 60,000 live rows and takes", "Autovacuum has never finished it.")
		return n >= 1, fmt.Sprintf("%d posts; finding %v", n, deadFinding3642(health(t, admin, conn), table))
	})
	if f := deadFinding3642(health(t, admin, conn), table); f["level"] != "warning" {
		t.Errorf("the health report's finding is %v, want level warning as the alert", f)
	}

	targetPSQL(t, "UPDATE "+table+" SET note = repeat('z', 460)")
	waitFor(t, "the critical alert", func() (bool, string) {
		n := issue2148Count(t, env, "Critical: "+title, table)
		return n >= 1, fmt.Sprintf("%d posts; finding %v", n, deadFinding3642(health(t, admin, conn), table))
	})

	targetPSQL(t, "VACUUM "+table)
	waitFor(t, "the resolution", func() (bool, string) {
		n := issue2148Count(t, env, "Resolved: "+title)
		return n >= 1, fmt.Sprintf("%d resolved posts", n)
	})
}
