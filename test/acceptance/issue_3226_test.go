//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Acceptance for #3226: each row of the administrator's run list names its
// script and the script's owner, read with the runs in one query, so an agent
// asking what failed overnight makes one call; a run whose script is gone
// keeps its id and has no name; manage_script's brief list carries each
// script's id, so the two lists join; and the list the portal's Runs section
// reads names every row from the row itself.
//
// Deleting a script deletes its runs (docs/scripts/running.md), so no surface
// makes a run whose script is gone. That criterion takes the script away from
// under a run in the database, past the foreign key.
//
// Wire forms: GET /api/v1/admin/scripts/runs and GET
// /api/v1/portal/scripts/runs take status, per_page and script_id as query
// strings; manage_script takes command and search as JSON strings and brief as
// a JSON boolean. No parameter admits a second form.

const says3226 = `def main():
    """Says it ran."""
    platform.result({"ran": True})
`

// ran3226 saves a script as c and runs it once, returning its name, its id
// and the run's.
func ran3226(t *testing.T, c *client, prefix string) (name, scriptID, runID string) {
	t.Helper()
	name = endpointName(prefix)
	c.saveScript(map[string]any{"command": "create", "name": name, "source": says3226}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != "succeeded" {
		t.Fatalf("the run of %s: %v", name, run)
	}
	return name, issue2179ScriptID(t, c, name), asString(run["run_id"])
}

// row3226 is the run runID in the list at route.
func row3226(t *testing.T, admin *client, route, runID string) map[string]any {
	t.Helper()
	status, out := admin.rest(http.MethodGet, route, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("%s answered %d: %v", route, status, out)
	}
	for _, row := range listOf(out, "data") {
		if row["id"] == runID {
			return row
		}
	}
	t.Fatalf("%s does not list run %s", route, runID)
	return nil
}

func TestIssue3226_EachRunNamesItsScriptAndItsOwner(t *testing.T) {
	admin, ana, lee := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	for _, by := range []struct {
		c     *client
		email string
	}{{ana, devOwnerEmail}, {ana, devOwnerEmail}, {lee, devPeerEmailAddr}} {
		name, scriptID, runID := ran3226(t, by.c, "acc-3226-run")
		for _, route := range []string{"/api/v1/admin/scripts/runs", "/api/v1/portal/scripts/runs"} {
			row := row3226(t, admin, route, runID)
			if row["script_name"] != name || row["owner_email"] != by.email || row["script_id"] != scriptID {
				t.Errorf("%s lists the run of %s, owned by %s, as %v", route, name, by.email, row)
			}
		}
	}
}

func TestIssue3226_ARunOfADeletedScriptKeepsItsID(t *testing.T) {
	admin := connect(t)
	db := devDB(t)
	_, _, runID := ran3226(t, admin, "acc-3226-gone")
	gone := "00000000-0000-4000-8000-" + fmt.Sprintf("%012d", time.Now().UnixNano()%1e12)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`SET LOCAL session_replication_role = replica`,
		fmt.Sprintf(`UPDATE script_runs SET script_id = '%s' WHERE id = %s`, gone, pq.QuoteLiteral(runID)),
	} {
		if _, err := tx.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("taking the script from under the run: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.WithoutCancel(t.Context()), `DELETE FROM script_runs WHERE id = $1`, runID); err != nil {
			t.Errorf("removing the run: %v", err)
		}
	})
	row := row3226(t, admin, "/api/v1/admin/scripts/runs", runID)
	name, named := row["script_name"]
	owner, owned := row["owner_email"]
	if row["script_id"] != gone || !named || name != "" || !owned || owner != "" {
		t.Errorf("the run of a deleted script is listed as %v, want its script id and an empty name and owner", row)
	}
	if row := row3226(t, admin, "/api/v1/portal/scripts/runs", runID); row["script_id"] != gone || asString(row["script_name"]) != "" {
		t.Errorf("the portal's list has the run of a deleted script as %v", row)
	}
}

// counted3226 is a Postgres connector that counts the statements it runs.
type counted3226 struct {
	driver.Connector
	n *atomic.Int64
}

func (c counted3226) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	return countedConn3226{conn, c.n}, err
}

type countedConn3226 struct {
	driver.Conn
	n *atomic.Int64
}

func (c countedConn3226) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.n.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
}

func (c countedConn3226) CheckNamedValue(v *driver.NamedValue) error {
	if checker, ok := c.Conn.(driver.NamedValueChecker); ok {
		return checker.CheckNamedValue(v)
	}
	return driver.ErrSkip
}

// TestIssue3226_FiftyRunsCostWhatOneDoes: 50 runs of 50 scripts are listed
// named, and the route's own handler, over the stack's database on a
// connection that counts its statements, sends as many for 50 as for one.
func TestIssue3226_FiftyRunsCostWhatOneDoes(t *testing.T) {
	admin := connect(t)
	store := scriptstore.New(devDB(t))
	marker := handlerNonce("acc-3226-many")
	for i := range 50 {
		sc := &script.Script{Name: fmt.Sprintf("%s-%02d", marker, i), Source: says3226, OwnerEmail: devOwnerEmail, Enabled: true}
		if err := store.Create(t.Context(), sc, script.Author{Email: devOwnerEmail}); err != nil {
			t.Fatalf("saving script %d: %v", i, err)
		}
		t.Cleanup(func() { _, _ = store.Delete(context.WithoutCancel(t.Context()), sc.ID) })
		version, err := store.GetVersion(t.Context(), sc.ID, sc.Version)
		if err != nil {
			t.Fatal(err)
		}
		// Due in a year, so no worker takes it while it is listed.
		run := &script.Run{
			ID: fmt.Sprintf("%s-run-%02d", marker, i), ScriptID: sc.ID, VersionID: version.ID, Version: sc.Version,
			Trigger: script.TriggerTool, ScheduledFor: time.Now().AddDate(1, 0, 0),
		}
		if err := store.Enqueue(t.Context(), run); err != nil {
			t.Fatalf("queueing run %d: %v", i, err)
		}
	}

	status, out := admin.rest(http.MethodGet, "/api/v1/admin/scripts/runs?status=pending", http.NoBody)
	named := map[string]bool{}
	for _, row := range listOf(out, "data") {
		if row["owner_email"] == devOwnerEmail {
			named[asString(row["script_name"])] = true
		}
	}
	for i := range 50 {
		if name := fmt.Sprintf("%s-%02d", marker, i); !named[name] {
			t.Errorf("the list (%d) does not name %s", status, name)
		}
	}

	connector, err := pq.NewConnector(issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	var statements atomic.Int64
	db := sql.OpenDB(counted3226{connector, &statements})
	t.Cleanup(func() { _ = db.Close() })
	reads := scriptstore.New(db)
	mux := http.NewServeMux()
	scripthttp.New(scripthttp.Deps{Scripts: reads, Versions: reads, Runs: reads}).
		RegisterAdmin(mux, "/api/v1/admin", func(h http.Handler) http.Handler { return h })
	cost := map[int]int64{}
	for _, n := range []int{1, 50} {
		statements.Store(0)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/api/v1/admin/scripts/runs?status=pending&per_page=%d", n), http.NoBody))
		var page map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(listOf(page, "data")) != n {
			t.Fatalf("a page of %d answered %d: %s", n, rec.Code, rec.Body)
		}
		cost[n] = statements.Load()
	}
	if cost[1] == 0 || cost[50] != cost[1] {
		t.Errorf("50 runs cost %d statements and one costs %d", cost[50], cost[1])
	}
}

func TestIssue3226_ABriefListJoinsTheRuns(t *testing.T) {
	admin, ana := connect(t), connectAs(t, devOwnerAPIKey)
	name, scriptID, runID := ran3226(t, ana, "acc-3226-brief")
	out := ana.call("manage_script", map[string]any{"command": "list", "brief": true, "search": name})
	rows := listOf(out, "scripts")
	if len(rows) == 0 {
		t.Fatalf("a brief list of %s answered %v", name, out)
	}
	found := false
	for _, row := range rows {
		if asString(row["id"]) == "" {
			t.Errorf("a brief row has no id: %v", row)
		}
		if _, described := row["description"]; described {
			t.Errorf("a brief row has a description: %v", row)
		}
		found = found || (row["name"] == name && row["id"] == scriptID)
	}
	if row := row3226(t, admin, "/api/v1/admin/scripts/runs", runID); !found || row["script_id"] != scriptID {
		t.Errorf("the brief list %v and the run %v do not join on %s", rows, row, scriptID)
	}
}

// TestIssue3226_EveryRowOfThePortalsListIsNamed: the list the Runs section
// shows names the script and owner of every run whose script exists, whichever
// scripts the reader's own list holds.
func TestIssue3226_EveryRowOfThePortalsListIsNamed(t *testing.T) {
	ran3226(t, connect(t), "acc-3226-portal")
	db := devDB(t)
	for _, key := range []string{devAPIKey(), devPeerAPIKey} {
		status, out := connectAs(t, key).rest(http.MethodGet, "/api/v1/portal/scripts/runs", http.NoBody)
		rows := listOf(out, "data")
		if status != http.StatusOK || len(rows) == 0 {
			t.Fatalf("the portal's run list answered %d: %v", status, out)
		}
		for _, row := range rows {
			exists := issue1904Count(t, db, `SELECT count(*) FROM scripts WHERE id::text = $1`, asString(row["script_id"])) > 0
			if exists && (asString(row["script_name"]) == "" || asString(row["owner_email"]) == "") {
				t.Errorf("run %v of a script that exists is not named: %v", row["id"], row)
			}
		}
	}
}
