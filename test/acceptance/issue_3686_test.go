//go:build integration

package acceptance

import (
	"fmt"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Acceptance for #3686: a table rebuilt again and again keeps one lineage row
// for each table it is made from, and the lineage of a table whose neighbors
// have thousands of writers is answered promptly. The walk itself, its edges and
// depths over a cycle and the temporary files it writes are measured in
// internal/platform/catalogstore/walk_realdb_integration_test.go, and the
// clean-up of the rows an upgrade finds in pkg/database/migrate. The portal's
// lineage reads the same rows and looks as it did.
//
// Wire forms: trino_execute takes sql and connection as strings; fetch takes
// reference as a string and include as a list of strings.

func TestIssue3686_ARebuiltTableKeepsOneRowPerSource(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	schema := schema1918(t, c, "3686", "orders", "daily")
	exec1918(c, "CREATE TABLE memory."+schema+".orders AS SELECT 1 AS id, 10 AS amount")
	target := catalog.DatasetRef("trino", conn1918, "memory", schema, "daily").String()
	db := devDB(t)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM catalog_lineage WHERE target_ref = $1`, target) })
	count := func() (n int) {
		if err := db.QueryRow(`SELECT count(*) FROM catalog_lineage WHERE target_ref = $1`, target).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := range 5 {
		exec1918(c, "DROP TABLE IF EXISTS memory."+schema+".daily")
		exec1918(c, fmt.Sprintf("CREATE TABLE memory.%s.daily AS SELECT id, sum(amount) AS total, %d AS build FROM memory.%s.orders GROUP BY id", schema, i, schema))
		eventually(t, "the statement's edge is recorded", func() bool { return count() > 0 })
	}
	time.Sleep(3 * time.Second)
	if n := count(); n != 1 {
		t.Fatalf("five builds of one table left %d lineage rows; want 1", n)
	}
}

func TestIssue3686_ATableWithThousandsOfWritersIsReadPromptly(t *testing.T) {
	c := connect(t)
	ref := issue1920Dataset(t).String()
	db := devDB(t)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM catalog_lineage WHERE writer_ref LIKE 'acc-3686-%'`) })
	// 30 tables lead to the dataset and 30 to each of those, each written by
	// 30 scripts: 27,900 rows.
	if _, err := db.Exec(`INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind, writer_ref, written_by, written_at)
		SELECT $1 || '-near-' || a, $1, 'script', 'acc-3686-' || w, 'acceptance', now() FROM generate_series(1, 30) a, generate_series(1, 30) w
		UNION ALL
		SELECT $1 || '-far-' || b, $1 || '-near-' || a, 'script', 'acc-3686-' || w, 'acceptance', now()
		FROM generate_series(1, 30) a, generate_series(1, 30) b, generate_series(1, 30) w`, ref); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got := fetch3111(t, c, ref, "lineage")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the lineage took %s", took)
	}
	if up, _ := got["upstream"].([]any); len(up) == 0 {
		t.Fatalf("no upstream in %v", got)
	}
}
