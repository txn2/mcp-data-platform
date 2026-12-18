//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"testing"
	"time"
)

// Acceptance for #3177: a run whose result write meets a database that cannot
// take it is written again, not run again. A trigger on the platform's own
// run table refuses one script's finishing write as a restarting server does
// (SQLSTATE 57P03), or ends the connection it arrived on, a set number of
// times; a sequence counts them, since a refused write rolls back everything
// else. The run then ends succeeded at its first attempt, never taken over,
// with its output listed once, and no read of it meanwhile says its replica
// is gone. That a worker which lost its lease stops, and that a stopping
// replica still releases its runs, are held by the worker's and the store's
// own tests (internal/platform/scriptexec, internal/platform/scriptstore),
// which can take a lease away between two writes.
//
// Wire forms: run_script takes name as a JSON string and wait_seconds as an
// integer, negative to queue and return; manage_script takes command and
// run_id as strings. No parameter changes here, and none admits a second form.

// refuseFinish3177 makes the first n finishing writes of the script's runs
// fail by running raise, and returns how many have.
func refuseFinish3177(t *testing.T, db *sql.DB, scriptID string, n int, raise string) func() int {
	t.Helper()
	label := "acc_3177_" + unique1579()
	exec := func(statement string) {
		t.Helper()
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DROP TRIGGER IF EXISTS ` + label + ` ON script_runs`)
		_, _ = db.Exec(`DROP FUNCTION IF EXISTS ` + label + `()`)
		_, _ = db.Exec(`DROP SEQUENCE IF EXISTS ` + label + `_n`)
	})
	exec(`CREATE SEQUENCE ` + label + `_n`)
	exec(fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF nextval('%[1]s_n') <= %[2]d THEN
    %[3]s
  END IF;
  RETURN NEW;
END $$`, label, n, raise))
	exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON script_runs FOR EACH ROW
		WHEN (OLD.script_id = '%s' AND OLD.status = 'running' AND NEW.status = 'succeeded') EXECUTE FUNCTION %s()`, label, scriptID, label))
	return func() int {
		var last int
		var called bool
		if err := db.QueryRow(`SELECT last_value, is_called FROM `+label+`_n`).Scan(&last, &called); err != nil {
			t.Fatalf("reading how many writes were refused: %v", err)
		}
		if !called {
			return 0
		}
		return min(last, n)
	}
}

// Every criterion of the ticket a person can see, for each way the database
// turns a write away.
func TestIssue3177_ARunWhoseResultWriteFailsIsNotRunAgain(t *testing.T) {
	db := devDB(t)
	for label, tc := range map[string]struct {
		raise string
		times int
	}{
		"the server is starting up": {`RAISE EXCEPTION 'the database system is starting up' USING ERRCODE = '57P03';`, 7},
		"the connection is dropped": {`PERFORM pg_terminate_backend(pg_backend_pid()); PERFORM pg_sleep(1);`, 3},
	} {
		t.Run(label, func(t *testing.T) {
			c := connectFor(t, 5*time.Minute)
			name := "acc-3177-" + unique1579()
			c.saveScript(map[string]any{
				"command": "create", "name": name, "description": "Acceptance #3177: one output, written once.",
				"source": "def main():\n    \"\"\"Writes one output.\"\"\"\n    platform.export(name = \"rows\", rows = [{\"region\": \"north\"}], format = \"csv\")\n    platform.result(1)\n",
			}, nil)
			t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
			scriptID, _ := c.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
			refused := refuseFinish3177(t, db, scriptID, tc.times, tc.raise)

			queued := c.call("run_script", map[string]any{"name": name, "wait_seconds": -1})
			runID, _ := queued["run_id"].(string)
			run := watched3177(t, c, runID)

			if got := refused(); got != tc.times {
				t.Fatalf("%d finishing writes were refused, want %d: the criterion did not meet the failure it is about", got, tc.times)
			}
			if run["status"] != "succeeded" || run["attempt"] != float64(1) || run["reclaims"] != float64(0) {
				t.Errorf("the run ended %v at attempt %v with %v reclaims, want succeeded at 1 with 0", run["status"], run["attempt"], run["reclaims"])
			}
			if outputs := asList(run["outputs"]); len(outputs) != 1 {
				t.Errorf("the run lists %d outputs, want 1: %v", len(outputs), run["outputs"])
			}
			var versions int
			if err := db.QueryRow(`SELECT count(*) FROM portal_asset_versions v JOIN portal_assets a ON a.id = v.asset_id
				WHERE a.owner_id = 'script:' || $1`, name).Scan(&versions); err != nil || versions != 1 {
				t.Errorf("the run wrote %d versions of its output, want 1 (%v)", versions, err)
			}
		})
	}
}

// watched3177 reads a run until it ends, failing where a read says its worker
// is gone while the worker is writing its result.
func watched3177(t *testing.T, c *client, runID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		run := c.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		switch run["status"] {
		case "succeeded", "failed", "canceled":
			return run
		case "running":
			if run["liveness"] != "executing" {
				t.Errorf("a run whose result is being written says its worker is %v: %v", run["liveness"], run["message"])
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s never ended: %v", runID, run)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
