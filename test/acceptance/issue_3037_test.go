//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
)

// Acceptance for #3037: retention no longer fails a query that is reading a
// window. A window's partition is unregistered first, and its files are deleted
// by a pass that runs webhooks.compactor.delete_delay later.
//
// Wire forms: trino_query and trino_execute take connection, sql and purpose as
// strings; the admin API takes one JSON object per route, with
// config.compacted_retention_days as an integer.
//
// There is nothing to see in the portal: delete_delay is a setting of the
// deployment's configuration file, beside retention_every, and what a person
// sees of it is that a query does not fail.
//
// Retention really runs: the local stack's compactor makes a pass every 30
// seconds with a delete_delay of 20 (dev/platform.yaml). Hours days old are
// written as the segments and the window rows a receiver leaves, as #1870's are,
// and compacted by the platform. Retention counts days, so a window is put past
// raw retention by moving its last segment's time back.

const (
	purpose3037 = "Acceptance for #3037: a query that runs while retention does."
	// delay3037 is the local stack's webhooks.compactor.delete_delay: a query
	// that runs longer than it is one the setting does not cover.
	delay3037 = 20 * time.Second
	// wait3037 bounds every retention step these criteria wait for.
	wait3037 = 5 * time.Minute
	// slow3037 is about how long a slow query runs: long enough that one is
	// always reading when a window is unregistered, well under delay3037.
	slow3037 = 6 * time.Second
)

// sizes3037 are the events of each old window. Each is twice the one before, so
// a count is some whole windows or it is not.
var sizes3037 = []int{100, 200, 400}

// window3037 writes an hour of a source as segments of the given sizes, and
// waits for the platform to compact it.
func window3037(t *testing.T, db *sql.DB, store *s3client.Client, source string, hour time.Time, segments ...int) {
	t.Helper()
	for i, n := range segments {
		ids := make([]string, n)
		for j := range ids {
			ids[j] = fmt.Sprintf("%s-%d-%d", hour.Format("0215"), i, j)
		}
		replica := fmt.Sprintf("acceptance-3037-%d", i)
		issue1870Put(t, store, whlayout.SegmentKey(source, hour, replica, 1), issue1870Segment(t, ids, hour, replica))
	}
	issue1870MarkSegment(t, db, source, hour, time.Hour)
}

// source3037 is a source with an old window of each of sizes3037 and one of 50
// events a few hours old, all compacted.
func source3037(t *testing.T, c *client, db *sql.DB, store *s3client.Client, prefix string) (name string, old []time.Time, total int) {
	t.Helper()
	name = issue1870Name(prefix)
	issue1870Create(t, c, issue1870HMAC(name, "whsec_3037", map[string]any{"compacted_retention_days": 0}))
	now := time.Now().UTC().Truncate(time.Hour)
	for i, n := range sizes3037 {
		hour := now.Add(-time.Duration(72+i) * time.Hour)
		window3037(t, db, store, name, hour, n)
		old, total = append(old, hour), total+n
	}
	window3037(t, db, store, name, now.Add(-3*time.Hour), kept3037)
	issue1870WaitAllCompacted(t, db, name, wait3037)
	total += kept3037
	issue1870AwaitRows(t, c, name, "", total)
	return name, old, total
}

// kept3037 is the events of the window no retention reaches.
const kept3037 = 50

// read3037 is one count a client took, timed by the database's clock, which is
// the one retention records its steps by.
type read3037 struct {
	loop       int
	start, end time.Time
	n          int
	err        string
}

// clock3037 is the database's time.
func clock3037(ctx context.Context, db *sql.DB) (now time.Time, err error) {
	err = db.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now, err
}

// count3037 counts through trino_query. It returns the refusal rather than
// failing, since it runs beside the test's own goroutine.
func count3037(c *client, sqlText string) (int, string) {
	res, text, err := c.callRaw("trino_query", map[string]any{"connection": issue1870Conn, "purpose": purpose3037, "sql": sqlText})
	if err != nil {
		return 0, err.Error()
	}
	if res.IsError {
		return 0, text
	}
	var out struct {
		Rows []map[string]float64 `json:"rows"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || len(out.Rows) != 1 {
		return 0, fmt.Sprintf("the count answered %s (%v)", text, err)
	}
	return int(out.Rows[0]["n"]), ""
}

// work3037 is a subquery of one row that takes time to compute and reads no
// table: rows times ten thousand sines.
func work3037(rows int) string {
	return fmt.Sprintf("(SELECT count(*) AS k FROM UNNEST(sequence(1, %d)) a(x) CROSS JOIN UNNEST(sequence(1, 10000)) b(y) WHERE sin(x * y) > -2)", rows)
}

// slowCount3037 is a count over a source joined to work measured on this
// machine to take about slow3037.
func slowCount3037(t *testing.T, c *client, source string) string {
	t.Helper()
	const probe = 1000
	start := time.Now()
	if _, refused := count3037(c, "SELECT s.k AS n FROM "+work3037(probe)+" s"); refused != "" {
		t.Fatalf("measuring the slow query: %s", refused)
	}
	rows := int(probe * float64(slow3037) / float64(time.Since(start)))
	return "SELECT count(*) AS n FROM " + issue1870Table(source) + " w CROSS JOIN " + work3037(min(max(rows, 1), 10000)) + " s WHERE s.k > 0"
}

// readWhile3037 counts a source over and over, with a short query and with two
// slow ones at once, until done, and returns every count taken.
func readWhile3037(t *testing.T, c *client, db *sql.DB, source string, done func() (bool, string)) []read3037 {
	t.Helper()
	slow := slowCount3037(t, c, source)
	fast := "SELECT count(*) AS n FROM " + issue1870Table(source)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var (
		mu    sync.Mutex
		reads []read3037
		wg    sync.WaitGroup
	)
	for loop, sqlText := range []string{fast, slow, slow} {
		wg.Go(func() {
			for ctx.Err() == nil {
				r := read3037{loop: loop}
				var err error
				if r.start, err = clock3037(t.Context(), db); err == nil {
					r.n, r.err = count3037(c, sqlText)
					r.end, err = clock3037(t.Context(), db)
				}
				if err != nil {
					r.err = err.Error()
				}
				mu.Lock()
				reads = append(reads, r)
				mu.Unlock()
			}
		})
	}
	deadline, last, ok := time.Now().Add(wait3037), "", false
	for !ok && time.Now().Before(deadline) {
		time.Sleep(time.Second)
		ok, last = done()
	}
	stop()
	wg.Wait()
	if !ok {
		t.Fatalf("retention did not finish within %s: %s", wait3037, last)
	}
	return reads
}

// released3037 is when each of the given windows of a source was unregistered,
// as retention recorded it in column.
func released3037(t *testing.T, db *sql.DB, column, source string, hours []time.Time) []time.Time {
	t.Helper()
	out := make([]time.Time, 0, len(hours))
	for _, hour := range hours {
		var at time.Time
		if err := db.QueryRow(`SELECT `+column+` FROM webhook_windows WHERE source = $1 AND window_start = $2`, source, hour).Scan(&at); err != nil {
			t.Fatal(err)
		}
		out = append(out, at)
	}
	return out
}

// answered3037 fails on every query that failed, and unless one that answered
// was running as a window was unregistered; it returns the ones that answered.
// A query that began before a window was unregistered and was still running
// delay3037 after it is one the setting does not cover, which a machine under
// load can make of these; its failure is logged.
func answered3037(t *testing.T, reads []read3037, released []time.Time) []read3037 {
	t.Helper()
	var out []read3037
	spanned := 0
	for _, r := range reads {
		outlived := false
		for _, at := range released {
			if r.start.After(at) || r.end.Before(at) {
				continue
			}
			outlived = outlived || r.end.After(at.Add(delay3037))
			if r.err == "" {
				spanned++
			}
		}
		at := r.start.Format(time.TimeOnly) + " to " + r.end.Format(time.TimeOnly)
		switch {
		case r.err == "":
			out = append(out, r)
		case outlived:
			t.Logf("a query from %s, still running %s after a window was unregistered, failed: %s", at, delay3037, r.err)
		default:
			t.Errorf("a query from %s failed: %s", at, r.err)
		}
	}
	if spanned == 0 {
		t.Fatalf("no query that answered was running as a window was unregistered; %d of %d answered", len(out), len(reads))
	}
	t.Logf("%d of %d queries answered; %d times one was running as a window was unregistered", len(out), len(reads), spanned)
	return out
}

// rawKeys3037 is how many raw segments the given hours of a source hold.
func rawKeys3037(t *testing.T, store *s3client.Client, source string, hours []time.Time) int {
	t.Helper()
	n := 0
	for _, hour := range hours {
		n += len(issue1870Keys(t, store, whlayout.WindowPrefix(source, hour)))
	}
	return n
}

// TestIssue3037_QueriesAnswerWhileRawSegmentsGo is the first and third
// criteria: while retention releases and deletes the raw segments of compacted
// windows, every count answers, and answers the same, the ones planned before a
// partition was unregistered and still running after it among them.
func TestIssue3037_QueriesAnswerWhileRawSegmentsGo(t *testing.T) {
	c, db, store := connectFor(t, 20*time.Minute), issue1870DB(t), issue1870S3(t)
	name, old, total := source3037(t, c, db, store, "acc3037-raw")

	var once sync.Once
	reads := readWhile3037(t, c, db, name, func() (bool, string) {
		once.Do(func() {
			if _, err := db.Exec(`UPDATE webhook_windows SET last_segment_at = NOW() - INTERVAL '8 days'
				WHERE source = $1 AND window_start < NOW() - INTERVAL '1 day'`, name); err != nil {
				t.Fatal(err)
			}
		})
		n := rawKeys3037(t, store, name, old)
		return n == 0, fmt.Sprintf("%d raw segments remain", n)
	})

	answered := answered3037(t, reads, released3037(t, db, "raw_unregistered_at", name, old))
	for _, r := range answered {
		if r.n != total {
			t.Errorf("a query from %s to %s counted %d events, want %d", r.start.Format(time.TimeOnly), r.end.Format(time.TimeOnly), r.n, total)
		}
	}
	if n := issue1870Rows(t, c, name, ""); n != total {
		t.Errorf("with the raw segments gone the source counts %d events, want %d", n, total)
	}
}

// TestIssue3037_QueriesAnswerWhileWindowsExpire is the second and third
// criteria: while windows pass compacted_retention_days every count answers,
// and each reader's counts only ever fall, by whole windows, to the one kept.
func TestIssue3037_QueriesAnswerWhileWindowsExpire(t *testing.T) {
	c, db, store := connectFor(t, 20*time.Minute), issue1870DB(t), issue1870S3(t)
	name, old, total := source3037(t, c, db, store, "acc3037-exp")

	var once sync.Once
	reads := readWhile3037(t, c, db, name, func() (bool, string) {
		once.Do(func() {
			status, out := c.rest(http.MethodPut, "/api/v1/admin/webhooks/sources/"+name, jsonBody(t, map[string]any{
				"auth":   map[string]any{"mode": "hmac", "signature_header": "X-Signature", "prefix": "sha256="},
				"config": map[string]any{"compacted_retention_days": 1},
			}))
			if status != http.StatusOK {
				t.Fatalf("shortening retention: %d %v", status, out)
			}
		})
		var left int
		if err := db.QueryRow(`SELECT count(*) FROM webhook_windows WHERE source = $1 AND expired_at IS NULL`, name).Scan(&left); err != nil {
			t.Fatal(err)
		}
		return left == 1, fmt.Sprintf("%d windows are not expired", left)
	})

	answered := answered3037(t, reads, released3037(t, db, "unregistered_at", name, old))
	last := map[int]int{0: total, 1: total, 2: total}
	for _, r := range answered {
		if r.n < kept3037 || (r.n-kept3037)%sizes3037[0] != 0 {
			t.Errorf("a query from %s to %s counted %d events, which is part of a window", r.start.Format(time.TimeOnly), r.end.Format(time.TimeOnly), r.n)
		}
		if r.n > last[r.loop] {
			t.Errorf("a reader counted %d events after it counted %d", r.n, last[r.loop])
		}
		last[r.loop] = r.n
	}
	if n := issue1870Rows(t, c, name, ""); n != kept3037 {
		t.Errorf("with the old windows expired the source counts %d events, want %d", n, kept3037)
	}
	if n := rawKeys3037(t, store, name, old); n != 0 {
		t.Errorf("the expired windows left %d raw segments", n)
	}
}

// unregister3037 takes a window's partition out of one of a source's tables, as
// a pass does before it records the step.
func unregister3037(t *testing.T, c *client, source, table string, hour time.Time) {
	t.Helper()
	dt, hh, mm := whlayout.PartitionValues(hour)
	c.call("trino_execute", map[string]any{
		"connection": issue1870Conn, "purpose": purpose3037,
		"sql": fmt.Sprintf("CALL scratch_resources.system.unregister_partition('uploads', '%s', ARRAY['dt', 'hour', 'minute'], ARRAY['%s', '%s', '%s'])",
			"webhook_"+strings.ReplaceAll(source, "-", "_")+"_"+table, dt, hh, mm),
	})
}

// TestIssue3037_AnInterruptedPassLeavesNothingBehind is the fourth criterion,
// at each place a pass can stop: after a raw partition is unregistered and
// before that is recorded; part-way through deleting a window's segments; and
// after a window's expiry has begun and before anything is deleted. The passes
// that follow delete what is left, no event of a window that is kept is lost,
// and another source's files are not touched.
func TestIssue3037_AnInterruptedPassLeavesNothingBehind(t *testing.T) {
	c, db, store := connectFor(t, 20*time.Minute), issue1870DB(t), issue1870S3(t)
	name, other := issue1870Name("acc3037-stop"), issue1870Name("acc3037-other")
	for _, s := range []string{name, other} {
		issue1870Create(t, c, issue1870HMAC(s, "whsec_3037", map[string]any{"compacted_retention_days": 0}))
	}
	now := time.Now().UTC().Truncate(time.Hour)
	unrecorded, partly, expiring := now.Add(-72*time.Hour), now.Add(-73*time.Hour), now.Add(-74*time.Hour)
	hours := []time.Time{unrecorded, partly, expiring}
	for _, hour := range hours {
		window3037(t, db, store, name, hour, 10, 20)
	}
	window3037(t, db, store, other, unrecorded, 10, 20)
	issue1870WaitAllCompacted(t, db, name, wait3037)
	issue1870WaitAllCompacted(t, db, other, wait3037)
	issue1870AwaitRows(t, c, name, "", 90)
	resource := issue1870ResourceOf(t, db, name, expiring)
	// A pass registers the raw partitions of windows recorded since the last.
	pollUntil(t, "the raw partitions registered", wait3037, func() (bool, string) {
		out := c.call("trino_query", map[string]any{
			"connection": issue1870Conn, "purpose": purpose3037,
			"sql": fmt.Sprintf(`SELECT count(*) AS n FROM %s."webhook_%s_raw$partitions"`, issue1870Schema, strings.ReplaceAll(name, "-", "_")),
		})
		rows, _ := out["rows"].([]any)
		return strings.Contains(asJSON(rows), fmt.Sprint(len(hours))), asJSON(rows)
	})

	set := func(hour time.Time, columns string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE webhook_windows SET `+columns+` WHERE source = $1 AND window_start = $2`, name, hour); err != nil {
			t.Fatal(err)
		}
	}
	const old = `last_segment_at = NOW() - INTERVAL '8 days'`
	unregister3037(t, c, name, "raw", unrecorded)
	set(unrecorded, old)

	// These two are recorded first: until a window's last segment is old, a pass
	// registers its raw partition again.
	set(partly, old+`, raw_unregistered_at = NOW()`)
	unregister3037(t, c, name, "raw", partly)
	segments := issue1870Keys(t, store, whlayout.WindowPrefix(name, partly))
	if len(segments) != 2 {
		t.Fatalf("the window holds %v, want two segments", segments)
	}
	if err := store.DeleteObject(t.Context(), issue1870Bucket, segments[0]); err != nil {
		t.Fatal(err)
	}

	set(expiring, old+`, unregistered_at = NOW()`)
	unregister3037(t, c, name, "raw", expiring)
	unregister3037(t, c, name, "compacted", expiring)

	deadline := time.Now().Add(wait3037)
	for {
		n := rawKeys3037(t, store, name, hours)
		status, _ := c.rest(http.MethodGet, "/api/v1/resources/"+resource, http.NoBody)
		if n == 0 && status == http.StatusNotFound {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after %s the interrupted windows hold %d raw segments and the expired one's file answers %d", wait3037, n, status)
		}
		time.Sleep(2 * time.Second)
	}
	if n := issue1870Rows(t, c, name, ""); n != 60 {
		t.Errorf("the source counts %d events, want the 60 of its two windows that are kept", n)
	}
	if n := rawKeys3037(t, store, other, hours); n != 2 {
		t.Errorf("another source's window holds %d raw segments, want its 2", n)
	}
	if n := issue1870Rows(t, c, other, ""); n != 30 {
		t.Errorf("another source counts %d events, want 30", n)
	}
}
