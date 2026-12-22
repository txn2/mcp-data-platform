//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// Issue #3241: a webhook source's view read the compacted table, and the raw
// segments of every window the compacted table's $partitions did not list. A
// query read the catalog twice, so a compaction registering a window's
// partition between the two reads made a count miss the window or count it
// twice. The view now holds a cutover in its text, which the compactor moves
// only after the partitions it moves a window onto are registered. These
// criteria count through trino_query, as a reader does, while the platform's
// own compactor compacts and compacts again, and time the view against the one
// it replaced.
//
// Wire forms: each event is posted as raw JSON bytes (application/json), one
// request per segment; the admin API takes one JSON object per route, with
// config.flush_max_events and config.compact_every_minutes as integers and
// config.event_id_path as a string; trino_query's and trino_execute's
// connection, sql and purpose are strings.
//
// The late segment and the thousand old windows cannot be produced by posting
// to the receiver; they are written as exactly what a receiver leaves behind
// (the segment in the store and the window row), as #1870's criteria do, for
// the platform's own compactor to process.

const (
	issue3241Secret = "whsec_3241"
	issue3241Events = 20
	// issue3241Windows is how many one-minute windows the timing reads.
	issue3241Windows = 1000
	// issue3241Rounds is how many counts each view is timed over.
	issue3241Rounds = 9
)

// issue3241Count is one count the reader took.
type issue3241Count struct {
	n   int
	err string
}

// issue3241Reader counts a source's view through trino_query without pause,
// on its own session, until stopped.
type issue3241Reader struct {
	mu     sync.Mutex
	counts []issue3241Count
	stop   chan struct{}
	done   chan struct{}
}

func issue3241StartReader(t *testing.T, source string) *issue3241Reader {
	t.Helper()
	c := connectFor(t, 30*time.Minute)
	r := &issue3241Reader{stop: make(chan struct{}), done: make(chan struct{})}
	sqlText := "SELECT count(*) FROM " + issue1870Table(source)
	go func() {
		defer close(r.done)
		for {
			select {
			case <-r.stop:
				return
			default:
			}
			got := issue3241TryCount(c, sqlText)
			r.mu.Lock()
			r.counts = append(r.counts, got)
			r.mu.Unlock()
		}
	}()
	t.Cleanup(r.halt)
	return r
}

// halt stops the reader and waits for its last count.
func (r *issue3241Reader) halt() {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	<-r.done
}

// taken is how many counts the reader has taken.
func (r *issue3241Reader) taken() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.counts)
}

// issue3241TryCount is issue1870Count returning a failure instead of ending
// the test, for the reader's goroutine.
func issue3241TryCount(c *client, sqlText string) issue3241Count {
	res, text, err := c.callRaw("trino_query", map[string]any{"connection": issue1870Conn, "purpose": issue1870Purpose, "sql": sqlText})
	switch {
	case err != nil:
		return issue3241Count{err: err.Error()}
	case res.IsError:
		return issue3241Count{err: text}
	}
	var out struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || len(out.Rows) != 1 {
		return issue3241Count{err: fmt.Sprintf("the count returned %q", text)}
	}
	for _, v := range out.Rows[0] {
		if n, ok := v.(float64); ok {
			return issue3241Count{n: int(n)}
		}
	}
	return issue3241Count{err: fmt.Sprintf("the count returned no number: %q", text)}
}

// issue3241Cutover reads the cutover the source's view was last written with.
func issue3241Cutover(t *testing.T, db *sql.DB, source string) (before time.Time, raw int) {
	t.Helper()
	err := db.QueryRow(`SELECT before_start, cardinality(raw_windows) FROM webhook_view_cutovers WHERE source = $1`, source).Scan(&before, &raw)
	if err != nil && err != sql.ErrNoRows {
		t.Fatalf("reading the view cutover of %s: %v", source, err)
	}
	return before.UTC(), raw
}

// issue3241AwaitCutover waits until the source's stored cutover satisfies ok.
func issue3241AwaitCutover(t *testing.T, db *sql.DB, source string, within time.Duration, ok func(before time.Time, raw int) bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		before, raw := issue3241Cutover(t, db, source)
		if ok(before, raw) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the view of %s holds cutover %s with %d windows named after %s", source, before, raw, within)
		}
		time.Sleep(time.Second)
	}
}

// TestIssue3241_AReaderNeverMissesOrRepeatsAWindow: a reader counting a
// source's view without pause, across the first compaction of its window and a
// second compaction after a late segment, counts the twenty events posted,
// then the thirty the late segment brings the window to, and nothing else: no
// count leaves the window out, counts it twice, fails, or goes back.
func TestIssue3241_AReaderNeverMissesOrRepeatsAWindow(t *testing.T) {
	issue2132AwayFromTheHour()
	c := connectFor(t, 30*time.Minute)
	db := issue1870DB(t)
	store := issue1870S3(t)
	name := issue1870Name("acc3241r")
	issue1870Create(t, c, issue1870HMAC(name, issue3241Secret, map[string]any{
		"flush_max_events": 1, "event_id_path": "$.id", "compact_every_minutes": 1,
	}))

	ids := issue3241Post(t, name)
	issue1870AwaitRows(t, c, name, "", issue3241Events)
	windows := issue1870Windows(t, db, name)
	if len(windows) != 1 {
		t.Fatalf("the events landed in %d windows, not one", len(windows))
	}
	start := windows[0].start

	reader := issue3241StartReader(t, name)

	// The first compaction: the window's partition is registered, then the
	// view moves past it.
	issue1870WaitAllCompacted(t, db, name, 3*time.Minute)
	issue3241AwaitCutover(t, db, name, 2*time.Minute, func(before time.Time, _ int) bool { return before.After(start) })

	// A late segment: ten new events and five already posted. The view reads
	// the window raw from the next pass, then it is compacted again.
	issue1870WriteLateSegment(t, db, store, name, start, ids[:issue1870LateDupes])
	want := issue3241Events + issue1870LateNew
	issue1870AwaitRows(t, c, name, "", want)
	issue1870WaitAllCompacted(t, db, name, 3*time.Minute)
	issue3241AwaitCutover(t, db, name, 2*time.Minute, func(_ time.Time, raw int) bool { return raw == 0 })
	issue1870AwaitRows(t, c, name, "", want)

	// A few counts past the end, so the last view rewrite is read across.
	after := reader.taken() + 5
	for reader.taken() < after {
		time.Sleep(200 * time.Millisecond)
	}
	reader.halt()

	issue3241CheckCounts(t, reader, want)
}

// TestIssue3241_TheCutoverViewCountsAsFastAsTheOldView: over a source of a
// thousand compacted one-minute windows, the median time of a count through
// the view grows no more than 10% against the view it replaced, created beside
// it from the old statement, and both count the same.
func TestIssue3241_TheCutoverViewCountsAsFastAsTheOldView(t *testing.T) {
	c := connectFor(t, 45*time.Minute)
	db := issue1870DB(t)
	store := issue1870S3(t)
	name := issue1870Name("acc3241t")
	issue1870Create(t, c, issue1870HMAC(name, issue3241Secret, map[string]any{
		"flush_max_events": 1, "event_id_path": "$.id", "compact_every_minutes": 1,
	}))

	first := time.Now().UTC().Truncate(time.Hour).Add(-24 * time.Hour)
	issue3241WriteWindows(t, db, store, name, first)
	issue1870WaitAllCompacted(t, db, name, 30*time.Minute)
	issue3241AwaitCutover(t, db, name, 2*time.Minute, func(before time.Time, raw int) bool {
		return !before.Before(first.Add(issue3241Windows*time.Minute)) && raw == 0
	})
	issue1870AwaitRows(t, c, name, "", issue3241Windows)

	src := whsource.Source{Name: name}
	catalog, schema, _ := strings.Cut(issue1870Schema, ".")
	baseline := issue1870Schema + ".webhook_" + strings.ReplaceAll(name, "-", "_") + "_baseline"
	c.call("trino_execute", map[string]any{
		"connection": issue1870Conn, "purpose": issue1870Purpose,
		"sql": issue3241OldView(catalog, schema, src, baseline),
	})
	t.Cleanup(func() {
		c.call("trino_execute", map[string]any{"connection": issue1870Conn, "purpose": issue1870Purpose, "sql": "DROP VIEW IF EXISTS " + baseline})
	})

	view := "SELECT count(*) FROM " + issue1870Table(name)
	old := "SELECT count(*) FROM " + baseline
	if n := issue1870Count(t, c, old); n != issue3241Windows {
		t.Fatalf("the old view counts %d events over %d windows of one", n, issue3241Windows)
	}
	timed := func(sqlText string) time.Duration {
		began := time.Now()
		if n := issue1870Count(t, c, sqlText); n != issue3241Windows {
			t.Fatalf("%s counted %d, not %d", sqlText, n, issue3241Windows)
		}
		return time.Since(began)
	}
	timed(view)
	timed(old)
	var cur, prev []time.Duration
	for range issue3241Rounds {
		cur = append(cur, timed(view))
		prev = append(prev, timed(old))
	}
	mc, mp := issue3241Median(cur), issue3241Median(prev)
	t.Logf("median count over %d windows: cutover view %s, old view %s", issue3241Windows, mc, mp)
	if float64(mc) > 1.10*float64(mp) {
		t.Fatalf("a count through the cutover view takes %s at the median, more than 10%% over the old view's %s", mc, mp)
	}
}

// issue3241WriteWindows writes a thousand one-minute windows from first, one
// event in each, as segments in the store and window rows, as a receiver
// leaves them.
func issue3241WriteWindows(t *testing.T, db *sql.DB, store *s3client.Client, source string, first time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	starts := make(chan time.Time)
	errs := make(chan error, issue3241Windows)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for start := range starts {
				errs <- issue3241WriteWindow(ctx, store, source, start)
			}
		}()
	}
	for i := range issue3241Windows {
		starts <- first.Add(time.Duration(i) * time.Minute)
	}
	close(starts)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range issue3241Windows {
		issue1870MarkSegment(t, db, source, first.Add(time.Duration(i)*time.Minute), time.Minute)
	}
}

// issue3241WriteWindow writes one window's segment holding one event.
func issue3241WriteWindow(ctx context.Context, store *s3client.Client, source string, start time.Time) error {
	id := "w-" + start.Format("150405")
	data, err := whevent.EncodeSegment([]whevent.Event{{
		ReceivedAt: start.Add(time.Second), EventID: id, EventType: "timing", Replica: "acceptance-3241",
		Payload: []byte(fmt.Sprintf(`{"id":%q}`, id)), ContentHash: id,
	}}, time.Now())
	if err != nil {
		return err
	}
	key := whlayout.SegmentKey(source, start, "acceptance-3241", 1)
	if _, err := store.PutObject(ctx, &s3client.PutObjectInput{
		Bucket: issue1870Bucket, Key: key, Body: data, ContentType: "application/gzip",
	}); err != nil {
		return fmt.Errorf("writing %s: %w", key, err)
	}
	return nil
}

// issue3241OldView is the view statement #3241 replaced, copied from
// whtable.ViewStatement as v1.194.0 shipped it, writing the view named into.
func issue3241OldView(catalog, schema string, src whsource.Source, into string) string {
	q := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
	table := func(name string) string { return q(catalog) + "." + q(schema) + "." + q(name) }
	cols := make([]string, 0, len(whevent.Columns)+len(whtable.PartitionColumns))
	for _, c := range append(append([]string{}, whevent.Columns...), whtable.PartitionColumns...) {
		cols = append(cols, q(c))
	}
	list := strings.Join(cols, ", ")
	partitions := table(src.CompactedTableName() + "$partitions")
	first := `row_number() OVER (PARTITION BY "dt", "hour", "minute", "event_id" ORDER BY "received_at", "landed_at")`
	return "CREATE OR REPLACE VIEW " + into + " SECURITY INVOKER AS " +
		"SELECT " + list + " FROM " + table(src.CompactedTableName()) +
		" UNION ALL SELECT " + list + " FROM (SELECT " + list + ", " + first + " AS \"first\" FROM " + table(src.RawTableName()) + " r" +
		" WHERE NOT EXISTS (SELECT 1 FROM " + partitions + " p WHERE p.\"dt\" = r.\"dt\" AND p.\"hour\" = r.\"hour\" AND p.\"minute\" = r.\"minute\"))" +
		" WHERE \"first\" = 1"
}

// issue3241Median is the middle of the durations.
func issue3241Median(ds []time.Duration) time.Duration {
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

// issue3241Post posts the criterion's events into one window, one segment
// each, and returns their ids.
func issue3241Post(t *testing.T, name string) []string {
	t.Helper()
	issue1870StartEarlyInAMinute()
	ids := make([]string, 0, issue3241Events)
	for i := range issue3241Events {
		id := fmt.Sprintf("e%d-%s", i, name)
		ids = append(ids, id)
		body := fmt.Sprintf(`{"id":%q,"n":%d}`, id, i)
		if res, text := issue1870Signed(t, name, issue3241Secret, "application/json", []byte(body)); res.StatusCode != http.StatusAccepted {
			t.Fatalf("posting %s: status %d: %s", body, res.StatusCode, text)
		}
	}
	return ids
}

// issue3241CheckCounts holds the reader's counts to the criterion: each is
// the events posted, then the events after the late segment, never anything
// else, never a failure, and never back.
func issue3241CheckCounts(t *testing.T, reader *issue3241Reader, want int) {
	t.Helper()
	reader.mu.Lock()
	counts := append([]issue3241Count(nil), reader.counts...)
	reader.mu.Unlock()
	if len(counts) < 20 {
		t.Fatalf("the reader took %d counts across two compactions, too few to show anything", len(counts))
	}
	grown := false
	for i, got := range counts {
		switch {
		case got.err != "":
			t.Fatalf("count %d of %d failed: %s", i+1, len(counts), got.err)
		case got.n == want:
			grown = true
		case got.n == issue3241Events && !grown:
		case got.n == issue3241Events:
			t.Fatalf("count %d of %d went back to %d after the late events were counted", i+1, len(counts), got.n)
		default:
			t.Fatalf("count %d of %d is %d, neither the %d events posted nor the %d after the late segment: a window was missed or counted twice",
				i+1, len(counts), got.n, issue3241Events, want)
		}
	}
	if !grown {
		t.Fatalf("the reader never counted the late events")
	}
	t.Logf("%d counts across the first compaction and the second, every one %d or %d", len(counts), issue3241Events, want)
}
