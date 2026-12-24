//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3564: while a large import is drawn, the worker read the
// whole backlog between one tile and the next, 22 seconds of it over 190,000
// files, and the count of what is waiting timed out. Now 200,000 files due and
// owed a tile cost a claim an index probe, the count answers, what is owed
// nothing still leaves, and a file added meanwhile is drawn first.
//
// The backlog is written straight into the dev stack's database, and its files
// have no stored object, so the worker is through each as soon as it asks for
// it: what is timed is the time between claims, not the drawing. The statements'
// plans and times over 200,000 rows are held by
// TestResourceThumbnailWork_RealDB_ABacklogIsReadByType.
//
// Nothing is new in the portal: what a person sees is that a file they add gets
// its tile while an import is still being drawn, which is the last criterion.
//
// Wire forms: manage_resource's action, filename, display_name, path,
// description, content and content_type are strings, each sent as the one JSON
// form it admits.

const (
	rows3564 = 200_000
	// window3564 is how long claims are counted over.
	window3564 = 20 * time.Second
	// newFile3564 bounds how long a file added beside the backlog waits for its
	// tile. Behind the backlog it would wait for all of it.
	newFile3564 = 45 * time.Second
	settle3564  = 60 * time.Second
)

// seed3564 writes the backlog, due an hour ago, and ten files among it of a
// type nothing draws.
func seed3564(t *testing.T, db *sql.DB) string {
	t.Helper()
	top := "acc-3564-" + unique1579()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	t.Cleanup(func() { issue2837Remove(top) })
	_, err := db.ExecContext(ctx, `
		INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type,
		                       size_bytes, s3_key, uri, uploader_sub, index_policy, thumbnail_due_at)
		SELECT $1 || '-' || g, 'global', NULL, $1, 'file' || g, 'file' || g, '',
		       CASE WHEN g <= 10 THEN 'application/octet-stream'
		            ELSE (ARRAY['text/html','image/png','application/pdf','text/csv','text/markdown'])[1 + g % 5] END,
		       1024, $1 || '/' || g, 'mcp://global/' || $1 || '/file' || g, 'acceptance-3564', 'none', now() - interval '1 hour'
		  FROM generate_series(1, $2) g`, top, rows3564+10)
	if err != nil {
		t.Fatalf("seeding the backlog: %v", err)
	}
	if _, err := db.ExecContext(ctx, `ANALYZE resources`); err != nil {
		t.Fatalf("analyzing: %v", err)
	}
	return top
}

// What is counted of the backlog, whose path is $1.
const (
	undrawable3564 = `SELECT count(*) FROM resources WHERE scope = 'global' AND path = $1
		AND mime_type = 'application/octet-stream' AND thumbnail_due_at IS NOT NULL`
	dropped3564 = `SELECT count(*) FROM resources WHERE scope = 'global' AND path = $1
		AND mime_type <> 'application/octet-stream' AND thumbnail_due_at IS NULL AND thumbnail_failed_at IS NULL`
	// A file the worker has been through carries an attempt or a failure.
	taken3564 = `SELECT count(*) FROM resources WHERE scope = 'global' AND path = $1
		AND (thumbnail_attempts > 0 OR thumbnail_failed_at IS NOT NULL)`
	due3564 = `SELECT count(*) FROM resources WHERE scope = 'global' AND path = $1 AND thumbnail_due_at IS NOT NULL`
)

// count3564 runs one of them.
func count3564(t *testing.T, db *sql.DB, top, query string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var n int
	if err := db.QueryRowContext(ctx, query, top).Scan(&n); err != nil {
		t.Fatalf("counting the backlog: %v", err)
	}
	return n
}

// TestIssue3564_ABacklogDoesNotHoldUpTheNextTile holds the ticket's four
// criteria against one backlog of 200,000 files.
func TestIssue3564_ABacklogDoesNotHoldUpTheNextTile(t *testing.T) {
	c := connectFor(t, 10*time.Minute)
	db := platformDB2539(t)
	top := seed3564(t, db)

	t.Run("a due file owed nothing leaves the due set", func(t *testing.T) {
		pollUntil(t, "the ten files nothing draws leave the due set", settle3564, func() (bool, string) {
			n := count3564(t, db, top, undrawable3564)
			return n == 0, fmt.Sprintf("%d still due", n)
		})
		if n := count3564(t, db, top, dropped3564); n != 0 {
			t.Errorf("%d files owed a tile left the due set without one", n)
		}
	})

	t.Run("the next claim follows within a second", func(t *testing.T) {
		before := count3564(t, db, top, taken3564)
		start := time.Now()
		time.Sleep(window3564)
		claims, took := count3564(t, db, top, taken3564)-before, time.Since(start)
		t.Logf("%d files claimed in %s", claims, took.Round(time.Millisecond))
		// Two replicas draw on the dev stack at most, so two claims a second is
		// one a second from each.
		if want := 2 * int(took/time.Second); claims < want {
			t.Errorf("%d files were claimed in %s; want at least %d, one a second from each replica", claims, took, want)
		}
	})

	t.Run("the pending gauge reports the backlog", func(t *testing.T) {
		// A sample that fails leaves its series out of the scrape and is what
		// logs `background queue sample failed`. A reading is kept for a minute,
		// so the first one here may be from before the seed.
		labels := map[string]string{"loop": "thumbnail_worker", "kind": "resource", "state": "pending"}
		var n float64
		pollUntil(t, "background_queue_items to count the backlog", 2*time.Minute, func() (bool, string) {
			n = metricSeries(scrapeRaw(t), "background_queue_items", labels)
			return n > rows3564/2, fmt.Sprintf("%v pending", n)
		})
		for range 3 {
			if n = metricSeries(scrapeRaw(t), "background_queue_items", labels); n < rows3564/2 {
				t.Errorf("a scrape reported %v pending while the backlog waits", n)
			}
			time.Sleep(time.Second)
		}
	})

	t.Run("a file added meanwhile is drawn first", func(t *testing.T) {
		name := top + "-new"
		out := c.call("manage_resource", map[string]any{
			"action": "create", "filename": name + ".csv", "display_name": name, "path": "acceptance-3564",
			"description":  "Acceptance #3564: a file added while a large import is being drawn.",
			"content":      "region,revenue\nwest,41208\neast,38112\n",
			"content_type": "text/csv",
		})
		id := asString(out["resource_id"])
		if id == "" {
			t.Fatalf("manage_resource create returned no resource_id: %v", out)
		}
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
		pollUntil(t, "the new file's tile", newFile3564, func() (bool, string) {
			_, row := c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
			return asString(row["thumbnail_captured_at"]) != "", fmt.Sprintf("failure %q", asString(row["thumbnail_failure"]))
		})
		if n := count3564(t, db, top, due3564); n < rows3564/4 {
			t.Errorf("only %d of the backlog was left when the new file was drawn, so this says nothing about order", n)
		}
	})
}
