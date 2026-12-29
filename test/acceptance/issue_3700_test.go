//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3700: a bulk change loses no audit record. A move of 50,000
// files, in five folders at once, leaves one row per file; a database that
// restarts, hangs or refuses one record costs no other record, and calls answer
// meanwhile. The database's behavior is a trigger on audit_logs that acts on
// the rows of this test's own calls and no others, as in issue_3177_test.go.
//
// What no client can bring about is held where it can be: the writer's bounds
// behind a store that never answers, a shutdown during a burst, and the log
// lines and metric of 10,000 lost events in pkg/audit/batchwrite_test.go;
// connections cut during a burst and 50,000 events from one loop on a real
// PostgreSQL in pkg/audit/postgres/insert_realdb_integration_test.go.
//
// Threat model: a record is written with the arguments the single write kept,
// redacted and cut before it is queued; a line about lost records names a tool
// and a request, never an argument.
//
// Wire forms: manage_resource takes action, folder, scope and path as strings,
// one form each. Nothing here has a page: the rows are those Activity lists.

// refuse3700 runs do for the first n audit rows written for path, and returns
// how often it did. A sequence counts, because a refused write rolls back
// everything else.
func refuse3700(t *testing.T, db *sql.DB, path string, n int, do string) func() int {
	t.Helper()
	label := "acc_3700_" + unique1579()
	exec := func(statement string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DROP TRIGGER IF EXISTS ` + label + ` ON audit_logs`)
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
END $$`, label, n, do))
	exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON audit_logs FOR EACH ROW
		WHEN (NEW.parameters->>'path' = '%s') EXECUTE FUNCTION %s()`, label, path, label))
	return func() int {
		var last int
		var called bool
		if err := db.QueryRowContext(t.Context(), `SELECT last_value, is_called FROM `+label+`_n`).Scan(&last, &called); err != nil {
			t.Fatalf("reading how often the trigger acted: %v", err)
		}
		if !called {
			return 0
		}
		return min(last, n)
	}
}

// list3700 makes one audited call that names path.
func list3700(c *client, path string) error {
	_, _, err := c.callRaw("manage_resource", map[string]any{"action": "list", "path": path})
	return err
}

// rows3700 is how many audit rows name path.
func rows3700(t *testing.T, db *sql.DB, path string) int {
	t.Helper()
	return issue1904Count(t, db, `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_resource' AND parameters->>'path' = $1`, path)
}

func TestIssue3700_AMoveOfFiftyThousandFilesIsRecordedWhole(t *testing.T) {
	const folders, each = 5, 10_000
	c := connectFor(t, 10*time.Minute)
	db := devDB(t)
	top := "acceptance-3700/" + unique1579()
	t.Cleanup(func() {
		issue2837Remove(top)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_, _ = devDB(t).ExecContext(ctx, `DELETE FROM audit_logs WHERE tool_name = 'resource_move' AND parameters->>'from_path' LIKE $1 || '/%'`, top)
	})
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes,
		                       s3_key, uri, tags, uploader_sub, index_policy, content_text, content_indexed_at)
		SELECT 'acc3700-' || md5($1 || f || '-' || g), 'global', NULL, $1 || '/from-' || f, 'file-' || g || '.bin', 'Bulk ' || g, 'Acceptance #3700',
		       'application/octet-stream', 10, 'acc3700/' || $1 || '/' || f || '/' || g, 'mcp://global/' || $1 || '/from-' || f || '/file-' || g || '.bin',
		       ARRAY[]::text[], 'acceptance-3700', 'none', '', now()
		  FROM generate_series(1, $2::int) f, generate_series(1, $3::int) g`, top, folders, each); err != nil {
		t.Fatalf("seeding the files: %v", err)
	}

	var wg sync.WaitGroup
	for f := 1; f <= folders; f++ {
		wg.Go(func() {
			_, text, err := c.callRaw("manage_resource", map[string]any{
				"action": "move", "folder": fmt.Sprintf("mcp://global/%s/from-%d/", top, f), "scope": "global", "path": fmt.Sprintf("%s/to-%d", top, f),
			})
			if err != nil {
				t.Errorf("moving folder %d: %v %.300s", f, err, text)
			}
		})
	}
	wg.Wait()

	var rows, files int
	waitFor(t, "a row for each of the 50,000 moved files", func() (bool, string) {
		err := db.QueryRowContext(t.Context(), `SELECT count(*), count(DISTINCT parameters->>'resource_id') FROM audit_logs
			WHERE tool_name = 'resource_move' AND parameters->>'from_path' LIKE $1 || '/%'`, top).Scan(&rows, &files)
		return err == nil && files >= folders*each, fmt.Sprintf("%d rows of %d files, %v", rows, files, err)
	})
	if rows != folders*each {
		t.Errorf("%d rows for %d files: a file was recorded twice", rows, files)
	}
}

func TestIssue3700_ARestartingDatabaseLosesNoRecord(t *testing.T) {
	for label, do := range map[string]string{
		"it is starting up":         `RAISE EXCEPTION 'the database system is starting up' USING ERRCODE = '57P03';`,
		"the connection is dropped": `PERFORM pg_terminate_backend(pg_backend_pid()); PERFORM pg_sleep(1);`,
	} {
		t.Run(label, func(t *testing.T) {
			c, db := connect(t), devDB(t)
			path := "acceptance-3700/" + unique1579()
			const times = 4
			refused := refuse3700(t, db, path, times, do)
			if err := list3700(c, path); err != nil {
				t.Fatalf("a call failed for its audit record: %v", err)
			}
			waitFor(t, "the call's record", func() (bool, string) {
				n := rows3700(t, db, path)
				return n == 1, fmt.Sprintf("%d rows after %d refusals", n, refused())
			})
			if got := refused(); got != times {
				t.Fatalf("the write was refused %d times, want %d: the criterion did not meet the failure it is about", got, times)
			}
		})
	}
}

func TestIssue3700_AHangingDatabaseHoldsNoCallUp(t *testing.T) {
	c, db := connect(t), devDB(t)
	path := "acceptance-3700/" + unique1579()
	// Longer than one write may take, so the write is given up and made again.
	hung := refuse3700(t, db, path, 1, `PERFORM pg_sleep(20);`)
	const calls = 60
	began := time.Now()
	var wg sync.WaitGroup
	for range calls {
		wg.Go(func() {
			if err := list3700(c, path); err != nil {
				t.Errorf("a call failed while the database hung: %v", err)
			}
		})
	}
	wg.Wait()
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("%d calls took %s behind a hanging audit write", calls, took)
	}
	waitFor(t, "every call's record", func() (bool, string) {
		n := rows3700(t, db, path)
		return n == calls, fmt.Sprintf("%d of %d rows", n, calls)
	})
	if hung() != 1 {
		t.Fatal("no write hung: the criterion did not meet the failure it is about")
	}
}

func TestIssue3700_ARefusedRecordCostsNoOther(t *testing.T) {
	c, db := connect(t), devDB(t)
	path := "acceptance-3700/" + unique1579()
	bad := path + "/refused"
	refused := refuse3700(t, db, bad, 1<<30, `RAISE EXCEPTION 'value too long' USING ERRCODE = '22001';`)
	const calls = 40
	var wg sync.WaitGroup
	for i := range calls + 1 {
		wg.Go(func() {
			at := path
			if i == calls/2 {
				at = bad
			}
			if err := list3700(c, at); err != nil {
				t.Errorf("a call failed for its audit record: %v", err)
			}
		})
	}
	wg.Wait()
	waitFor(t, "the records beside the refused one", func() (bool, string) {
		n := rows3700(t, db, path)
		return n == calls && refused() > 0, fmt.Sprintf("%d of %d rows, %d refusals", n, calls, refused())
	})
	if n := rows3700(t, db, bad); n != 0 {
		t.Errorf("the refused record has %d rows", n)
	}
}
