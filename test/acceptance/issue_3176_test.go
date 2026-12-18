//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3176: the Scratch Tables listing, GET /api/v1/tables, and one table's
// page, GET /api/v1/tables/{regID}, say where a conversion stands as GET
// /api/v1/resources/{id}/tables does: while it runs, when it stopped
// reporting, when it failed and when it is done.
//
// Wire forms: the three routes take no body; the listing's `q` is a query
// string. manage_table register sends `reference`, `connection` and
// `table_name` as JSON strings, the only form each admits.

// issue3176Read is a registration as each of the three routes answers it.
type issue3176Read struct{ file, list, one map[string]any }

func issue3176Routes(t *testing.T, c *client, resourceID, rid, table string) issue3176Read {
	t.Helper()
	get := func(path, under string) map[string]any {
		status, body := c.rest(http.MethodGet, path, http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("GET %s: %d %v", path, status, body)
		}
		if under == "" {
			return body
		}
		rows, _ := body[under].([]any)
		for _, r := range rows {
			if row, _ := r.(map[string]any); row["id"] == rid {
				return row
			}
		}
		t.Fatalf("GET %s does not list %s: %v", path, rid, body)
		return nil
	}
	return issue3176Read{
		file: get("/api/v1/resources/"+resourceID+"/tables", "table_registrations"),
		list: get("/api/v1/tables?q="+table, "data"),
		one:  get("/api/v1/tables/"+rid, ""),
	}
}

// issue3176Agree checks the two cross-source routes say what the file's says.
func issue3176Agree(t *testing.T, got issue3176Read, fields ...string) {
	t.Helper()
	for name, row := range map[string]map[string]any{"the listing": got.list, "the table's page": got.one} {
		for _, field := range fields {
			if row[field] != got.file[field] {
				t.Errorf("%s answers %s = %v, and the file's route %v", name, field, row[field], got.file[field])
			}
		}
		if sample, _ := row["sample_sql"].(string); got.file["state"] != nil && sample != "" {
			t.Errorf("%s has a sample of a table that does not exist: %q", name, sample)
		}
	}
}

// issue3176Await reads the routes until the file's says state, to a bound.
func issue3176Await(t *testing.T, read func() issue3176Read, state any) issue3176Read {
	t.Helper()
	deadline := time.Now().Add(issue3147Bound)
	for {
		got := read()
		if got.file["state"] == state {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversion did not reach %v: %v", state, got.file)
		}
		time.Sleep(time.Second)
	}
}

// TestIssue3176_AConversionReadsTheSameEverywhere: while one runs both routes
// carry its state and progress and no sample; once it is done both say the
// table reads a copy and why, with a sample.
func TestIssue3176_AConversionReadsTheSameEverywhere(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	id, _ := issue2395Upload(t, c, "acc-3176-"+stamp+".csv", "text/csv", issue3147CSV(issue3147Lines))
	table := "acc_3176_" + stamp
	answer := issue3147Register(t, c, "mcp:resource:"+id, table)
	rid, _ := answer["registration_id"].(string)
	read := func() issue3176Read { return issue3176Routes(t, c, id, rid, table) }

	running := read()
	if running.file["state"] != "converting" || running.one["state"] != "converting" {
		t.Fatalf("a conversion of 120 MB was not running right after its register: %v", running.file)
	}
	issue3176Agree(t, running, "state", "converted", "converted_because", "total_bytes")
	last := -1.0
	for _, row := range []map[string]any{running.file, running.list, running.one} {
		n, _ := row["read_bytes"].(float64)
		if n < last {
			t.Errorf("read_bytes went from %v to %v between the routes", last, n)
		}
		last = n
		if s, _ := row["conversion"].(string); !strings.Contains(s, "Converting the file") {
			t.Errorf("a route does not say the conversion runs: %v", row)
		}
	}

	done := issue3176Await(t, read, nil)
	issue3176Agree(t, done, "state", "converted", "converted_because", "conversion", "read_bytes", "total_bytes", "sample_sql")
	if sample, _ := done.one["sample_sql"].(string); done.one["converted"] != true || sample == "" {
		t.Errorf("the finished table's page: %v", done.one)
	}
}

// TestIssue3176_AConversionThatStoppedReadsFailed: one that failed, and one
// that has not reported for longer than 2 minutes, read failed with the reason
// on every route, with no sample.
func TestIssue3176_AConversionThatStoppedReadsFailed(t *testing.T) {
	c := connect(t)
	stamp := issue1833Stamp()
	id, _ := issue2395Upload(t, c, "acc-3176-torn-"+stamp+".csv.gz", "application/gzip",
		issue3147Gzip(t, []byte("id,name\n1,a\n2\n")))
	table := "acc_3176_torn_" + stamp
	answer := issue3147Register(t, c, "mcp:resource:"+id, table)
	rid, _ := answer["registration_id"].(string)
	read := func() issue3176Read { return issue3176Routes(t, c, id, rid, table) }
	fields := []string{"state", "converted", "conversion", "conversion_error", "read_bytes", "total_bytes"}

	failed := issue3176Await(t, read, "failed")
	issue3176Agree(t, failed, fields...)
	if why, _ := failed.list["conversion"].(string); !strings.Contains(why, "line 3") {
		t.Errorf("the listing does not say which line stopped the conversion: %q", why)
	}

	// A conversion whose replica went away is the record it left: converting,
	// and last heard of some time ago.
	issue3176Silent(t, rid)
	stopped := read()
	if stopped.file["state"] != "failed" {
		t.Fatalf("a conversion silent for 10 minutes reads %v", stopped.file["state"])
	}
	issue3176Agree(t, stopped, fields...)
}

// issue3176Silent leaves a registration as a stopped replica does.
func issue3176Silent(t *testing.T, rid string) {
	t.Helper()
	db, err := sql.Open("postgres", issue1682DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close() //nolint:errcheck // test cleanup
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := db.ExecContext(ctx, `UPDATE table_registrations SET conversion_state = 'converting',
		 conversion_error = '', conversion_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, rid)
	if err != nil {
		t.Fatalf("silencing the conversion: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("silenced %d registrations; want 1", n)
	}
}
