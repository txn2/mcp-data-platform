package compactor

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/tableparquet"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

var (
	ctx     = context.Background()
	window  = time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	now     = window.Add(3 * time.Hour)
	errBoom = errors.New("boom")
	esp     = whsource.Source{Name: "esp", Enabled: true, Connection: "scratch"}
	tgESP   = whtable.Target{Connection: "scratch", Catalog: "scratch_resources", Schema: "uploads"}
)

// fakeWindows is an in-memory WindowStore that follows the real store's rules for
// generations, claims and retention.
type fakeWindows struct {
	mu       sync.Mutex
	rows     map[string]*windowRow
	failures []string
	err      map[string]error
	pruned   bool
	// expiredBefore is the cutoff the last DeleteExpired was given.
	expiredBefore time.Time
	// now is the database's clock, the rig's.
	now func() time.Time
	// afterReleasable runs once RawReleasable has chosen its windows, and
	// afterDeletable once RawDeletable has, before retention lists any of
	// them: the moment a writer can land a segment.
	afterReleasable, afterDeletable func()
	// runs are the compaction runs recorded; rolledUp the last rollup's
	// cutoff and prunedBefore the last prune's.
	runs         []whstore.CompactionRun
	rolledUp     time.Time
	prunedBefore time.Time
	// cutovers is each source's stored view cutover (#3241).
	cutovers map[string]whstore.ViewCutover
}

type windowRow struct {
	whstore.Window
	compactedGen int64
	compacted    bool
	compaction   whstore.Compaction
	// lastSegment is when the window's last segment was written; zero reads
	// as the window's start.
	lastSegment time.Time
	// The retention steps taken, each zero until it is.
	rawUnregistered, rawDeleted, unregistered, expired time.Time
}

// last is when the window's last segment was written.
func (r *windowRow) last() time.Time {
	if r.lastSegment.IsZero() {
		return r.Start
	}
	return r.lastSegment
}

// segmentRecorded is what MarkSegment does to the row.
func (r *windowRow) segmentRecorded(at time.Time) { r.Generation, r.lastSegment = r.Generation+1, at }

func newWindows() *fakeWindows {
	return &fakeWindows{rows: map[string]*windowRow{}, err: map[string]error{}, cutovers: map[string]whstore.ViewCutover{}}
}

func (f *fakeWindows) add(source string, h time.Time, gen int64) *windowRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := &windowRow{Window: whstore.Window{Source: source, Start: h, Length: time.Hour, Generation: gen}}
	f.rows[source+h.String()] = r
	return r
}

func (f *fakeWindows) row(h whstore.Window) *windowRow { return f.rows[h.Source+h.Start.String()] }

func (f *fakeWindows) ClaimOwed(_ context.Context, endedBy time.Time, _ time.Duration, limit int) ([]whstore.Window, error) {
	if err := f.err["claim"]; err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []whstore.Window
	for _, r := range f.rows {
		if r.Generation != r.compactedGen && r.expired.IsZero() && r.unregistered.IsZero() && !r.Start.Add(r.Length).After(endedBy) && len(out) < limit {
			r.Attempts++
			out = append(out, r.Window)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (f *fakeWindows) RecordLocation(_ context.Context, h whstore.Window, id, loc string) error {
	if err := f.err["location"]; err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.row(h).ResourceID, f.row(h).Location = id, loc
	return nil
}

func (f *fakeWindows) RecordCompacted(_ context.Context, h whstore.Window, c whstore.Compaction) error {
	if err := f.err["compacted"]; err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.row(h)
	r.compactedGen, r.compacted, r.compaction, r.Attempts = h.Generation, true, c, 0
	r.ResourceID, r.Location = c.ResourceID, c.Location
	return nil
}

func (f *fakeWindows) RecordFailure(_ context.Context, _ whstore.Window, reason string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, reason)
	return f.err["failure"]
}

// pick returns the windows of source keep admits, oldest first, or the error
// set under key.
func (f *fakeWindows) pick(key, source string, keep func(*windowRow) bool) ([]whstore.Window, error) {
	if err := f.err[key]; err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []whstore.Window
	for _, r := range f.rows {
		if r.Source == source && keep(r) {
			out = append(out, r.Window)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// run calls hook once, when there is one.
func run(hook *func()) {
	if h := *hook; h != nil {
		*hook = nil
		h()
	}
}

func (f *fakeWindows) RawReleasable(_ context.Context, source string, cutoff time.Time) ([]whstore.Window, error) {
	f.mu.Lock()
	cut, stored := f.cutovers[source]
	f.mu.Unlock()
	out, err := f.pick("rawreleasable", source, func(r *windowRow) bool {
		return r.expired.IsZero() && r.unregistered.IsZero() && r.compacted && r.Generation == r.compactedGen &&
			!r.last().After(cutoff) && r.rawDeleted.Before(r.last()) && r.rawUnregistered.Before(r.last()) &&
			stored && r.Start.Before(cut.Before) && !cut.Names(r.Start)
	})
	run(&f.afterReleasable)
	return out, err
}

func (f *fakeWindows) RawDeletable(_ context.Context, source string, delay time.Duration) ([]whstore.Window, error) {
	out, err := f.pick("rawdeletable", source, func(r *windowRow) bool {
		return r.expired.IsZero() && r.unregistered.IsZero() && r.Generation == r.compactedGen &&
			!r.rawUnregistered.Before(r.last()) && !r.rawUnregistered.After(f.now().Add(-delay)) &&
			r.rawDeleted.Before(r.rawUnregistered)
	})
	run(&f.afterDeletable)
	return out, err
}

func (f *fakeWindows) ExpiryRawReleasable(_ context.Context, source string, cutoff time.Time) ([]whstore.Window, error) {
	return f.pick("expiryraw", source, func(r *windowRow) bool {
		return !r.Start.Add(r.Length).After(cutoff) && r.expired.IsZero() && r.unregistered.IsZero() &&
			r.compacted && r.rawUnregistered.Before(r.last())
	})
}

func (f *fakeWindows) Expirable(_ context.Context, source string, cutoff time.Time, delay time.Duration) ([]whstore.Window, error) {
	return f.pick("expirable", source, func(r *windowRow) bool {
		begun := !r.unregistered.IsZero() && r.expired.IsZero()
		return (begun || !r.Start.Add(r.Length).After(cutoff)) &&
			r.expired.Before(r.last()) && r.unregistered.Before(r.last()) &&
			(!r.compacted || begun || (!r.rawUnregistered.Before(r.last()) && !r.rawUnregistered.After(f.now().Add(-delay))))
	})
}

func (f *fakeWindows) ExpiryDeletable(_ context.Context, source string, delay time.Duration) ([]whstore.Window, error) {
	return f.pick("expirydeletable", source, func(r *windowRow) bool {
		return !r.unregistered.Before(r.last()) && !r.unregistered.After(f.now().Add(-delay)) && r.expired.Before(r.unregistered)
	})
}

func (f *fakeWindows) Live(_ context.Context, source string) ([]whstore.Window, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []whstore.Window
	for _, r := range f.rows {
		if r.Source == source && r.expired.IsZero() {
			out = append(out, r.Window)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (f *fakeWindows) RawRegistrable(_ context.Context, source string, since time.Time) ([]whstore.Window, error) {
	return f.pick("rawregistrable", source, func(r *windowRow) bool {
		return r.expired.IsZero() && r.unregistered.IsZero() && !r.last().Before(since) &&
			r.rawDeleted.Before(r.last()) && r.rawUnregistered.Before(r.last())
	})
}

func (f *fakeWindows) CompactedDigest(_ context.Context, h whstore.Window) (sum string, current bool, err error) {
	if failed := f.err["digest"]; failed != nil {
		return "", false, failed
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.row(h)
	return r.compaction.Digest, r.compacted && r.Generation == r.compactedGen, nil
}

// stamp applies set to h's row, refusing one a segment was recorded against
// since h was read, or the error set under key.
func (f *fakeWindows) stamp(key string, h whstore.Window, set func(*windowRow)) error {
	if err := f.err[key]; err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.row(h)
	if r.Generation != h.Generation {
		return whstore.ErrChanged
	}
	set(r)
	return nil
}

func (f *fakeWindows) OweCompaction(_ context.Context, h whstore.Window) error {
	return f.stamp("owe", h, func(r *windowRow) { r.Generation++ })
}

func (f *fakeWindows) MarkRawUnregistered(_ context.Context, h whstore.Window) error {
	return f.stamp("rawunregistered", h, func(r *windowRow) { r.rawUnregistered = f.now() })
}

func (f *fakeWindows) MarkRawDeleted(_ context.Context, h whstore.Window) error {
	return f.stamp("rawdeleted", h, func(r *windowRow) { r.rawDeleted = f.now() })
}

func (f *fakeWindows) MarkUnregistered(_ context.Context, h whstore.Window) error {
	return f.stamp("unregistered", h, func(r *windowRow) { r.unregistered = f.now() })
}

func (f *fakeWindows) MarkExpired(_ context.Context, h whstore.Window) error {
	return f.stamp("expired", h, func(r *windowRow) { r.expired, r.ResourceID, r.Location = f.now(), "", "" })
}

func (f *fakeWindows) PruneCounts(_ context.Context, before time.Time) error {
	f.pruned, f.prunedBefore = true, before
	return f.err["prune"]
}

func (f *fakeWindows) RollupTelemetry(_ context.Context, before time.Time) error {
	f.rolledUp = before
	return f.err["rollup"]
}

func (f *fakeWindows) RecordCompactionRun(_ context.Context, run whstore.CompactionRun) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, run)
	return f.err["run"]
}

func (f *fakeWindows) DeleteExpired(_ context.Context, before time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expiredBefore = before
	return 0, f.err["delete_expired"]
}

type fakeSources struct {
	list []whsource.Source
	err  error
}

func (f *fakeSources) Get(_ context.Context, name string) (whsource.Source, error) {
	if f.err != nil {
		return whsource.Source{}, f.err
	}
	for _, s := range f.list {
		if s.Name == name {
			return s, nil
		}
	}
	return whsource.Source{}, whsource.ErrNotFound
}

func (f *fakeSources) List(context.Context) ([]whsource.Source, error) { return f.list, f.err }

type fakeObjects struct {
	mu      sync.Mutex
	objects map[string][]byte
	err     map[string]error
}

func newObjects() *fakeObjects {
	return &fakeObjects{objects: map[string][]byte{}, err: map[string]error{}}
}

func (f *fakeObjects) ListKeys(_ context.Context, _, prefix string) ([]string, error) {
	if err := f.err["list"]; err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (f *fakeObjects) GetObject(_ context.Context, _, key string) ([]byte, error) {
	if err := f.err["get"]; err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.objects[key]
	if !ok {
		return nil, errors.New("no such key")
	}
	return d, nil
}

func (f *fakeObjects) DeleteObject(_ context.Context, _, key string) error {
	if err := f.err["delete"]; err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	return nil
}

func (f *fakeObjects) put(key string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = data
}

type fakeTables struct {
	registered map[string]string
	// raw is the raw partitions registered, by source and window start.
	raw map[string]bool
	// views is the sources whose view was rewritten, in order, and cuts the
	// cutover each was written with.
	views []string
	cuts  []whtable.Cutover
	// afterUnregister runs once a window's compacted partition is
	// unregistered, before the step is recorded, and beforeRegister once a
	// window's compacted partition is about to be registered.
	afterUnregister, beforeRegister func()
	err                             map[string]error
}

func newTables() *fakeTables {
	return &fakeTables{registered: map[string]string{}, raw: map[string]bool{}, err: map[string]error{}}
}

func (f *fakeTables) TargetFor(string) (whtable.Target, error) {
	if err := f.err["target"]; err != nil {
		return whtable.Target{}, err
	}
	return tgESP, nil
}

func (*fakeTables) S3Location(prefix string) string { return "s3://managed-resources/" + prefix }

func (f *fakeTables) RegisterWindow(_ context.Context, _ whtable.Target, src whsource.Source, h time.Time, loc string) error {
	if err := f.err["register"]; err != nil {
		return err
	}
	run(&f.beforeRegister)
	f.registered[src.Name+h.String()] = loc
	return nil
}

func (f *fakeTables) UnregisterWindow(_ context.Context, _ whtable.Target, src whsource.Source, h time.Time) error {
	if err := f.err["unregister"]; err != nil {
		return err
	}
	delete(f.registered, src.Name+h.String())
	run(&f.afterUnregister)
	return nil
}

func (f *fakeTables) RegisterRawWindow(_ context.Context, _ whtable.Target, src whsource.Source, h time.Time) error {
	if err := f.err["registerraw"]; err != nil {
		return err
	}
	f.raw[src.Name+h.String()] = true
	return nil
}

func (f *fakeTables) UnregisterRawWindow(_ context.Context, _ whtable.Target, src whsource.Source, h time.Time) error {
	if err := f.err["unregisterraw"]; err != nil {
		return err
	}
	delete(f.raw, src.Name+h.String())
	return nil
}

// ReplaceView records each source whose view was rewritten, and the cutover.
func (f *fakeTables) ReplaceView(_ context.Context, _ whtable.Target, src whsource.Source, cut whtable.Cutover) error {
	if err := f.err["view"]; err != nil {
		return err
	}
	f.views = append(f.views, src.Name)
	f.cuts = append(f.cuts, cut)
	return nil
}

// fakeResources keeps each resource's file in the fake object store, under a
// fresh directory per version, the way the resource store does.
type fakeResources struct {
	objects *fakeObjects
	seq     int
	keys    map[string]string
	err     map[string]error
}

func (f *fakeResources) Put(_ context.Context, src whsource.Source, h time.Time, existing string, content []byte) (StoredWindow, error) {
	source := src.Name
	if err := f.err["put"]; err != nil {
		return StoredWindow{}, err
	}
	f.seq++
	id := existing
	if _, ok := f.keys[id]; !ok {
		id = "res-" + source + "-" + h.Format("15")
	}
	key := "resources/global/global/" + id + "/v" + strconv.Itoa(f.seq) + "/" + h.Format("15") + ".parquet"
	f.keys[id] = key
	f.objects.put(key, content)
	return StoredWindow{ResourceID: id, Key: key}, nil
}

func (f *fakeResources) Key(_ context.Context, id string) (key string, ok bool, err error) {
	err = f.err["key"]
	if err != nil {
		return "", false, err
	}
	key, ok = f.keys[id]
	return key, ok, nil
}

func (f *fakeResources) Delete(_ context.Context, id string) error {
	if err := f.err["delete"]; err != nil {
		return err
	}
	delete(f.keys, id)
	return nil
}

type fakeMetrics struct {
	runs    int
	results map[string]int
	dropped int64
}

func (m *fakeMetrics) WebhookCompaction(_ context.Context, _, result string) { m.results[result]++ }

func (m *fakeMetrics) WebhookCompactionRun(context.Context, string, time.Duration, time.Duration, int64) {
	m.runs++
}

func (m *fakeMetrics) WebhookDuplicatesDropped(_ context.Context, _ string, n int64) {
	m.dropped += n
}

type rig struct {
	w         *Worker
	windows   *fakeWindows
	sources   *fakeSources
	objects   *fakeObjects
	tables    *fakeTables
	resources *fakeResources
	metrics   *fakeMetrics
	clock     time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{
		windows: newWindows(), sources: &fakeSources{list: []whsource.Source{esp}},
		objects: newObjects(), tables: newTables(), metrics: &fakeMetrics{results: map[string]int{}},
		clock: now,
	}
	r.windows.now = func() time.Time { return r.clock }
	r.resources = &fakeResources{objects: r.objects, keys: map[string]string{}, err: map[string]error{}}
	r.w = New(Tuning{RetentionEvery: time.Hour, ViewSettle: -1}, Deps{
		Windows: r.windows, Sources: r.sources, Objects: r.objects, Bucket: "managed-resources",
		Tables: r.tables, Resources: r.resources, Metrics: r.metrics,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return r.clock },
	})
	require.NotNil(t, r.w)
	return r
}

// segAt names one raw segment: the replica that wrote it, its sequence number,
// and the offset in seconds into the window its events were received at.
type segAt struct {
	writer string
	seq    uint64
	offset int
}

// segment writes a raw segment for window holding events with the given ids,
// received at at.offset seconds into the window.
func (r *rig) segment(t *testing.T, h time.Time, at segAt, ids ...string) {
	t.Helper()
	evs := make([]whevent.Event, 0, len(ids))
	for i, id := range ids {
		evs = append(evs, whevent.Event{
			ReceivedAt: h.Add(time.Duration(at.offset+i) * time.Second), EventID: id,
			Payload: []byte(`{"id":"` + id + `"}`), Replica: at.writer,
		})
	}
	data, err := whevent.EncodeSegment(evs, h.Add(time.Duration(at.offset)*time.Second))
	require.NoError(t, err)
	r.objects.put(whlayout.SegmentKey("esp", h, at.writer, at.seq), data)
}

// compactedOver records row as compacted at generation 1 over the segments its
// window holds now, as a compaction that read them would.
func (r *rig) compactedOver(row *windowRow) {
	keys, _ := r.objects.ListKeys(ctx, "", whlayout.WindowPrefix(row.Source, row.Start))
	row.compacted, row.compactedGen = true, 1
	row.compaction.Digest = digest(eventKeys(keys))
}

// retain runs a pass, waits out the delete delay, and runs another: the two
// steps a window's files go in.
func (r *rig) retain(t *testing.T) {
	t.Helper()
	require.NoError(t, r.w.Retention(ctx))
	r.clock = r.clock.Add(DefaultDeleteDelay)
	require.NoError(t, r.w.Retention(ctx))
}

// expire runs the pass that unregisters an old compacted window's raw
// partition and waits out the delay its compacted one is kept for, so the next
// pass takes the window out of the table.
func (r *rig) expire(t *testing.T) {
	t.Helper()
	require.NoError(t, r.w.Retention(ctx))
	r.clock = r.clock.Add(DefaultDeleteDelay)
}

// rawKeys is the raw segments a window of esp holds.
func (r *rig) rawKeys(h time.Time) []string {
	keys, _ := r.objects.ListKeys(ctx, "", whlayout.WindowPrefix("esp", h))
	return keys
}

// compactedWindow is a window of esp that ended age ago, compacted over one
// segment holding ids, with both of its partitions registered.
func (r *rig) compactedWindow(t *testing.T, age time.Duration, ids ...string) *windowRow {
	t.Helper()
	start := window.Add(-age)
	row := r.windows.add("esp", start, 1)
	r.segment(t, start, segAt{"a", 1, 0}, ids...)
	r.clock = start.Add(3 * time.Hour)
	require.True(t, r.w.Pass(ctx))
	require.True(t, row.compacted)
	r.tables.raw["esp"+start.String()] = true
	r.clock = now
	return row
}

func (r *rig) parquetIDs(t *testing.T, id string) []string {
	t.Helper()
	key := r.resources.keys[id]
	data, err := r.objects.GetObject(ctx, "", key)
	require.NoError(t, err)
	evs, err := decodeWindow(data)
	require.NoError(t, err)
	ids := make([]string, 0, len(evs))
	for _, e := range evs {
		ids = append(ids, e.EventID)
	}
	return ids
}

func TestCompactDedupsAcrossReplicas(t *testing.T) {
	r := newRig(t)
	r.windows.add("esp", window, 3)
	r.segment(t, window, segAt{"replica-a", 1, 0}, "a", "b", "c")
	r.segment(t, window, segAt{"replica-b", 1, 10}, "b", "d")

	assert.True(t, r.w.Pass(ctx))
	row := r.windows.row(whstore.Window{Source: "esp", Start: window})
	require.True(t, row.compacted)
	assert.Equal(t, int64(3), row.compactedGen)
	assert.Equal(t, 2, row.compaction.Segments)
	assert.Equal(t, int64(4), row.compaction.Events)
	assert.Equal(t, int64(1), row.compaction.Duplicates)
	assert.Len(t, row.compaction.Digest, 64)
	assert.Equal(t, []string{"a", "b", "c", "d"}, r.parquetIDs(t, row.ResourceID))
	assert.Equal(t, "s3://managed-resources/"+dirOf(r.resources.keys[row.ResourceID]), r.tables.registered["esp"+window.String()],
		"the window's partition is registered at its resource's directory")
	assert.Equal(t, 1, r.metrics.results[ResultCompacted])
	assert.Equal(t, int64(1), r.metrics.dropped)
}

// TestWindowEventsReadsWhatCompactionKeeps: a window's events as the
// attachment repair reads them (#2836) are its last Parquet file and its raw
// segments since, one per event id, the earliest; Live lists the windows.
func TestWindowEventsReadsWhatCompactionKeeps(t *testing.T) {
	r := newRig(t)
	row := r.windows.add("esp", window, 1)
	r.segment(t, window, segAt{"a", 1, 0}, "a", "b")
	r.w.Pass(ctx)
	require.True(t, row.compacted)
	r.segment(t, window, segAt{"b", 1, 30}, "b", "c")

	live, err := r.w.Live(ctx, "esp")
	require.NoError(t, err)
	require.Len(t, live, 1)
	evs, err := r.w.WindowEvents(ctx, esp, live[0])
	require.NoError(t, err)
	ids := make([]string, 0, len(evs))
	for _, e := range evs {
		ids = append(ids, e.EventID)
	}
	assert.Equal(t, []string{"a", "b", "c"}, ids, "the compacted events and the later segment, each id once")

	r.objects.err["list"] = errBoom
	_, err = r.w.WindowEvents(ctx, esp, live[0])
	require.ErrorIs(t, err, errBoom)
}

// TestRetentionLeavesAttachments states what compacted retention does to the
// files an imap source saved (#2836): nothing. An expired window's own file
// goes; an attachment its events named stays in the library until someone
// deletes it or the source is deleted, as docs/server/webhooks.md says.
func TestRetentionLeavesAttachments(t *testing.T) {
	r := newRig(t)
	old := window.Add(-500 * 24 * time.Hour)
	row := r.windows.add("esp", old, 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.clock = old.Add(3 * time.Hour)
	r.w.Pass(ctx)
	require.True(t, row.compacted)
	r.resources.keys["attachment-1"] = "resources/attachment-1/minutes.pdf"
	r.clock = now

	r.expire(t)
	r.retain(t)
	assert.False(t, row.expired.IsZero())
	assert.Equal(t, map[string]string{"attachment-1": "resources/attachment-1/minutes.pdf"}, r.resources.keys,
		"the window's file is gone and the attachment is kept")
}

func TestDedupKeepsEarliest(t *testing.T) {
	late := whevent.Stored{Event: whevent.Event{EventID: "x", ReceivedAt: window.Add(time.Minute), Replica: "b"}}
	early := whevent.Stored{Event: whevent.Event{EventID: "x", ReceivedAt: window, Replica: "a"}}
	tie := whevent.Stored{Event: whevent.Event{EventID: "y", ReceivedAt: window}, LandedAt: window.Add(2 * time.Second)}
	tieEarly := whevent.Stored{Event: whevent.Event{EventID: "y", ReceivedAt: window, Replica: "first"}, LandedAt: window.Add(time.Second)}
	kept, dropped := dedup([]whevent.Stored{late, early, tie, tieEarly})
	assert.Equal(t, int64(2), dropped)
	require.Len(t, kept, 2)
	assert.Equal(t, "a", kept[0].Replica)
	assert.Equal(t, "first", kept[1].Replica)
}

func TestLateSegmentRecompactsFromEverything(t *testing.T) {
	r := newRig(t)
	row := r.windows.add("esp", window, 1)
	r.segment(t, window, segAt{"a", 1, 0}, "a", "b")
	r.w.Pass(ctx)
	require.True(t, row.compacted)
	firstKey := r.resources.keys[row.ResourceID]

	// Retention releases the raw segments, then a late segment lands.
	for k := range r.objects.objects {
		if strings.HasPrefix(k, "webhooks/") {
			delete(r.objects.objects, k)
		}
	}
	r.segment(t, window, segAt{"b", 1, 30}, "b", "c")
	row.Generation = 2

	r.w.Pass(ctx)
	assert.Equal(t, int64(2), row.compactedGen)
	assert.Equal(t, []string{"a", "b", "c"}, r.parquetIDs(t, row.ResourceID),
		"events whose segments retention deleted are kept from the previous file")
	assert.NotEqual(t, firstKey, r.resources.keys[row.ResourceID], "a recompaction is a new version")
	assert.Equal(t, int64(1), row.compaction.Duplicates)
}

func TestCompactFailuresAreRecorded(t *testing.T) {
	cases := map[string]func(*rig){
		"target":      func(r *rig) { r.tables.err["target"] = errBoom },
		"list":        func(r *rig) { r.objects.err["list"] = errBoom },
		"get":         func(r *rig) { r.objects.err["get"] = errBoom },
		"put":         func(r *rig) { r.resources.err["put"] = errBoom },
		"location":    func(r *rig) { r.windows.err["location"] = errBoom },
		"register":    func(r *rig) { r.tables.err["register"] = errBoom },
		"compacted":   func(r *rig) { r.windows.err["compacted"] = errBoom },
		"source":      func(r *rig) { r.sources.err = errBoom },
		"failure too": func(r *rig) { r.tables.err["target"] = errBoom; r.windows.err["failure"] = errBoom },
		"bad segment": func(r *rig) { r.objects.put(whlayout.WindowPrefix("esp", window)+"x.jsonl.gz", []byte("junk")) },
		"previous key": func(r *rig) {
			r.windows.row(whstore.Window{Source: "esp", Start: window}).ResourceID = "gone"
			r.resources.err["key"] = errBoom
		},
		"previous corrupt": func(r *rig) {
			r.resources.keys["old"] = "old.parquet"
			r.objects.put("old.parquet", []byte("x"))
			r.windows.row(whstore.Window{Source: "esp", Start: window}).ResourceID = "old"
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.windows.add("esp", window, 1)
			r.segment(t, window, segAt{"a", 1, 0}, "a")
			breakIt(r)
			r.w.Pass(ctx)
			row := r.windows.row(whstore.Window{Source: "esp", Start: window})
			assert.False(t, row.compacted)
			assert.Len(t, r.windows.failures, 1)
			assert.Equal(t, 1, r.metrics.results[ResultFailed])
		})
	}
}

func TestDeletedSourceIsSkipped(t *testing.T) {
	r := newRig(t)
	r.windows.add("gone", window, 1)
	r.w.Pass(ctx)
	assert.Empty(t, r.windows.failures)
}

func TestNothingOwedWhileTheWindowRuns(t *testing.T) {
	r := newRig(t)
	current := r.clock.Truncate(time.Hour)
	r.windows.add("esp", current, 1)
	assert.False(t, r.w.Pass(ctx), "the window events are still landing in is never compacted")
	r.clock = current.Add(time.Hour + time.Minute)
	assert.False(t, r.w.Pass(ctx), "nor during the grace period after it ends")
	r.clock = current.Add(time.Hour + DefaultGrace)
	r.segment(t, current, segAt{"a", 1, 0}, "a")
	assert.True(t, r.w.Pass(ctx))
}

func TestOneMinuteWindow(t *testing.T) {
	r := newRig(t)
	start := r.clock.Truncate(time.Hour).Add(7 * time.Minute)
	row := r.windows.add("esp", start, 1)
	row.Length = time.Minute
	r.segment(t, start, segAt{"a", 1, 0}, "a", "b")
	r.clock = start.Add(time.Minute + DefaultGrace - time.Second)
	assert.False(t, r.w.Pass(ctx), "a one-minute window waits out its grace like any other")
	r.clock = start.Add(time.Minute + DefaultGrace)
	assert.True(t, r.w.Pass(ctx), "and is compacted once its minute and the grace have passed, not its hour")
	assert.True(t, row.compacted)
	assert.Equal(t, int64(2), row.compaction.Events)
	assert.Contains(t, r.tables.registered, "esp"+start.String())
}

func TestClaimFailure(t *testing.T) {
	r := newRig(t)
	r.windows.err["claim"] = errBoom
	assert.False(t, r.w.Pass(ctx))
}

func TestRawRetention(t *testing.T) {
	r := newRig(t)
	old := window.Add(-10 * 24 * time.Hour)
	compacted := r.windows.add("esp", old, 1)
	dirty := r.windows.add("esp", old.Add(time.Hour), 2)
	pending := r.windows.add("esp", old.Add(2*time.Hour), 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.segment(t, old.Add(time.Hour), segAt{"a", 2, 0}, "b")
	r.segment(t, old.Add(2*time.Hour), segAt{"a", 3, 0}, "c")
	r.compactedOver(compacted)
	r.compactedOver(dirty)

	r.retain(t)
	assert.False(t, compacted.rawDeleted.IsZero())
	assert.True(t, dirty.rawDeleted.IsZero(), "a dirty window's segments are never deleted")
	assert.True(t, pending.rawDeleted.IsZero(), "an uncompacted window's segments are never deleted")
	keys, _ := r.objects.ListKeys(ctx, "", "webhooks/esp/raw/")
	assert.Len(t, keys, 2)
	assert.True(t, r.windows.pruned)
}

// TestRetentionUnregistersBeforeItDeletes covers #3037: a window leaves the
// tables in one pass, and its files stay until a pass that runs the delete
// delay later, whichever of the two settings it passed.
func TestRetentionUnregistersBeforeItDeletes(t *testing.T) {
	t.Run("raw", func(t *testing.T) {
		r := newRig(t)
		row := r.compactedWindow(t, 10*24*time.Hour, "a", "b")
		at := "esp" + row.Start.String()

		require.NoError(t, r.w.Retention(ctx))
		assert.NotContains(t, r.tables.raw, at, "a query planned from here on does not read the raw segments")
		assert.Contains(t, r.tables.registered, at, "the window is still served from its file")
		assert.Len(t, r.rawKeys(row.Start), 1, "a query already running still finds its segment")

		r.clock = r.clock.Add(DefaultDeleteDelay - time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.Len(t, r.rawKeys(row.Start), 1, "until the delay has passed")

		r.clock = r.clock.Add(time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.Empty(t, r.rawKeys(row.Start))
		assert.False(t, row.rawDeleted.IsZero())
		assert.Equal(t, []string{"a", "b"}, r.parquetIDs(t, row.ResourceID))
	})
	t.Run("compacted", func(t *testing.T) {
		r := newRig(t)
		row := r.compactedWindow(t, 500*24*time.Hour, "a")

		at := "esp" + row.Start.String()
		require.NoError(t, r.w.Retention(ctx))
		assert.Empty(t, r.tables.raw)
		assert.Contains(t, r.tables.registered, at, "a query that listed the raw partition must not find the window uncompacted (#3240)")

		r.clock = r.clock.Add(DefaultDeleteDelay - time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.Contains(t, r.tables.registered, at, "until every such query has finished")

		r.clock = r.clock.Add(time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.Empty(t, r.tables.registered, "the whole window leaves the table")
		assert.Contains(t, r.resources.keys, row.ResourceID, "a query already running still finds its file")

		r.clock = r.clock.Add(DefaultDeleteDelay - time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.Contains(t, r.resources.keys, row.ResourceID)

		r.clock = r.clock.Add(time.Second)
		require.NoError(t, r.w.Retention(ctx))
		assert.False(t, row.expired.IsZero())
		assert.Empty(t, r.resources.keys)
		assert.Empty(t, r.rawKeys(row.Start))
	})
}

// TestExpiryFinishesWhenRetentionIsLengthened: a window the table has stopped
// serving is finished even when compacted retention was raised in between.
func TestExpiryFinishesWhenRetentionIsLengthened(t *testing.T) {
	r := newRig(t)
	row := r.compactedWindow(t, 500*24*time.Hour, "a")
	r.expire(t)
	require.NoError(t, r.w.Retention(ctx))

	longer, src := 5000, esp
	src.Config.CompactedRetentionDays = &longer
	r.sources.list = []whsource.Source{src}
	r.clock = r.clock.Add(DefaultDeleteDelay)
	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, row.expired.IsZero())
	assert.Empty(t, r.resources.keys)
}

// TestRawRetentionKeepsASegmentWrittenAfterTheWindowWasChosen covers #2151:
// a drain backlog lands a segment in a window raw retention has just chosen,
// to unregister or to delete. Its events were acknowledged and are in no
// Parquet file, so retention keeps the window's segments, and the compaction
// the window is then owed holds them. Both orders of the writer's put and its
// record are covered: the record lands after the listing, or before it.
func TestRawRetentionKeepsASegmentWrittenAfterTheWindowWasChosen(t *testing.T) {
	for _, step := range []string{"unregister", "delete"} {
		for _, markBeforeListing := range []bool{false, true} {
			name := step + map[bool]string{false: ", recorded after the listing", true: ", recorded before the listing"}[markBeforeListing]
			t.Run(name, func(t *testing.T) {
				r := newRig(t)
				row := r.compactedWindow(t, 10*24*time.Hour, "a", "b")
				old := row.Start

				land := func() {
					r.segment(t, old, segAt{"spool", 7, 40}, "late-1", "late-2")
					if markBeforeListing {
						row.segmentRecorded(r.clock)
					}
				}
				if step == "unregister" {
					r.windows.afterReleasable = land
				} else {
					require.NoError(t, r.w.Retention(ctx))
					r.clock = r.clock.Add(DefaultDeleteDelay)
					r.windows.afterDeletable = land
				}
				require.NoError(t, r.w.Retention(ctx))
				assert.True(t, row.rawDeleted.IsZero(), "the window's segments are no longer the set its compaction read")
				assert.Len(t, r.rawKeys(old), 2, "no segment of the window is deleted")
				if !markBeforeListing {
					row.segmentRecorded(r.clock)
				}

				require.True(t, r.w.Pass(ctx), "the window is owed a compaction")
				assert.Equal(t, []string{"a", "b", "late-1", "late-2"}, r.parquetIDs(t, row.ResourceID))

				// Once compacted over everything, and its last segment past raw
				// retention again, it is released.
				r.clock = r.clock.Add(10 * 24 * time.Hour)
				r.retain(t)
				assert.False(t, row.rawDeleted.IsZero())
				assert.Empty(t, r.rawKeys(old))
			})
		}
	}
}

// TestInterruptedRawDeletionLeavesNothing covers #3037: a pass stopped after
// deleting some of a window's segments leaves a listing its compaction's digest
// never matches. The window is compacted again over what is left, which writes
// nothing and moves no partition, and the rest goes with the next release.
func TestInterruptedRawDeletionLeavesNothing(t *testing.T) {
	r := newRig(t)
	old := window.Add(-10 * 24 * time.Hour)
	row := r.windows.add("esp", old, 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.segment(t, old, segAt{"b", 1, 5}, "b")
	r.clock = old.Add(3 * time.Hour)
	require.True(t, r.w.Pass(ctx))
	file := r.resources.keys[row.ResourceID]
	r.clock = now

	require.NoError(t, r.w.Retention(ctx))
	require.NoError(t, r.objects.DeleteObject(ctx, "", r.rawKeys(old)[0]))
	r.clock = r.clock.Add(DefaultDeleteDelay)
	require.NoError(t, r.w.Retention(ctx))
	assert.Len(t, r.rawKeys(old), 1, "what is left is not deleted unread")

	r.tables.err["register"] = errBoom
	require.True(t, r.w.Pass(ctx), "the window is owed a compaction")
	assert.Empty(t, r.windows.failures, "which registers nothing")
	assert.Equal(t, file, r.resources.keys[row.ResourceID], "and writes nothing")

	r.retain(t)
	assert.Empty(t, r.rawKeys(old))
	assert.Equal(t, []string{"a", "b"}, r.parquetIDs(t, row.ResourceID), "no event is lost")
}

// TestRawDeletionStoppedBeforeItWasRecorded: every segment is gone and the
// window does not say so; the next pass records it, with no compaction.
func TestRawDeletionStoppedBeforeItWasRecorded(t *testing.T) {
	r := newRig(t)
	row := r.compactedWindow(t, 10*24*time.Hour, "a")
	r.windows.err["rawdeleted"] = errBoom
	require.NoError(t, r.w.Retention(ctx))
	r.clock = r.clock.Add(DefaultDeleteDelay)
	require.Error(t, r.w.Retention(ctx))
	require.Empty(t, r.rawKeys(row.Start))

	delete(r.windows.err, "rawdeleted")
	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, row.rawDeleted.IsZero())
	assert.Equal(t, int64(1), row.Generation)
}

// TestRecompactionThatFailedWritesAgain: an attempt that wrote the file and
// did not register it is not mistaken for one with nothing to do.
func TestRecompactionThatFailedWritesAgain(t *testing.T) {
	r := newRig(t)
	row := r.compactedWindow(t, 24*time.Hour, "a")
	r.segment(t, row.Start, segAt{"b", 1, 5}, "b")
	row.segmentRecorded(r.clock)
	r.tables.err["register"] = errBoom
	r.w.Pass(ctx)
	require.Len(t, r.windows.failures, 1)

	delete(r.tables.err, "register")
	require.True(t, r.w.Pass(ctx))
	assert.Equal(t, "s3://managed-resources/"+dirOf(r.resources.keys[row.ResourceID]), r.tables.registered["esp"+row.Start.String()])
	assert.Equal(t, []string{"a", "b"}, r.parquetIDs(t, row.ResourceID))
}

// TestRetentionLeavesAWindowThatChanged: a segment landing in an expiring
// window between its unregistering and the record of it sends the window back
// to the start, and does not stop the pass.
func TestRetentionLeavesAWindowThatChanged(t *testing.T) {
	r := newRig(t)
	row := r.compactedWindow(t, 500*24*time.Hour, "a")
	r.tables.afterUnregister = func() { row.segmentRecorded(r.clock) }
	r.expire(t)
	require.NoError(t, r.w.Retention(ctx))
	assert.True(t, row.unregistered.IsZero())

	r.expire(t)
	r.retain(t)
	assert.False(t, row.expired.IsZero())
}

// TestRetentionKeepsRawPartitionsByName covers #2133: a pass unregisters the
// raw partition of each window past raw retention and registers the
// raw partition of each window a segment landed in since the previous pass,
// by name, with no listing of the table's location; a window untouched since
// is left as it is.
func TestRetentionKeepsRawPartitionsByName(t *testing.T) {
	r := newRig(t)
	old := window.Add(-10 * 24 * time.Hour)
	released := r.windows.add("esp", old, 1)
	r.tables.raw["esp"+old.String()] = true
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.compactedOver(released)

	recent := now.Add(-30 * time.Minute).Truncate(time.Hour)
	fresh := r.windows.add("esp", recent, 1)
	fresh.lastSegment = now.Add(-10 * time.Minute)

	quiet := r.windows.add("esp", now.Add(-5*time.Hour).Truncate(time.Hour), 1)
	quiet.lastSegment = now.Add(-5 * time.Hour)

	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, released.rawUnregistered.IsZero())
	assert.NotContains(t, r.tables.raw, "esp"+old.String(), "the released window's raw partition is unregistered")
	assert.Contains(t, r.tables.raw, "esp"+recent.String(), "a window written since the last pass is registered")
	assert.NotContains(t, r.tables.raw, "esp"+quiet.Start.String(), "a window nothing changed is not touched")
}

// TestRetentionRawPartitionFailures: a failure to read, register or
// unregister a raw partition fails the source's pass and names the step.
func TestRetentionRawPartitionFailures(t *testing.T) {
	for key, want := range map[string]string{
		"rawregistrable": "reading the windows to register",
		"registerraw":    "registering the raw window",
		"unregisterraw":  "unregistering the raw window",
	} {
		t.Run(key, func(t *testing.T) {
			r := newRig(t)
			old := window.Add(-10 * 24 * time.Hour)
			released := r.windows.add("esp", old, 1)
			fresh := r.windows.add("esp", now.Truncate(time.Hour), 1)
			fresh.lastSegment = now
			r.segment(t, old, segAt{"a", 1, 0}, "a")
			r.compactedOver(released)
			if key == "rawregistrable" {
				r.windows.err[key] = errBoom
			} else {
				r.tables.err[key] = errBoom
			}
			err := r.w.Retention(ctx)
			require.Error(t, err)
			assert.Contains(t, err.Error(), want)
		})
	}
}

// TestExpireUnregistersTheRawWindow: an expired window's raw partition goes
// with it, and a failure to remove it stops the window short of expired.
func TestExpireUnregistersTheRawWindow(t *testing.T) {
	r := newRig(t)
	old := window.Add(-500 * 24 * time.Hour)
	row := r.windows.add("esp", old, 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.clock = old.Add(3 * time.Hour)
	require.True(t, r.w.Pass(ctx))
	r.tables.raw["esp"+old.String()] = true
	r.clock = now

	r.tables.err["unregisterraw"] = errBoom
	err := r.w.Retention(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unregistering the raw window")
	assert.True(t, row.unregistered.IsZero())

	delete(r.tables.err, "unregisterraw")
	r.expire(t)
	r.retain(t)
	assert.False(t, row.expired.IsZero())
	assert.NotContains(t, r.tables.raw, "esp"+old.String())
}

// TestRawLookback is two retention intervals.
func TestRawLookback(t *testing.T) {
	w := &Worker{tuning: Tuning{RetentionEvery: 10 * time.Minute}}
	assert.Equal(t, 20*time.Minute, w.rawLookback())
}

func TestCompactedRetentionResumes(t *testing.T) {
	r := newRig(t)
	old := window.Add(-500 * 24 * time.Hour)
	row := r.windows.add("esp", old, 1)
	r.segment(t, old, segAt{"a", 1, 0}, "a")
	r.windows.err["claim"] = nil
	r.clock = old.Add(3 * time.Hour)
	r.w.Pass(ctx)
	require.True(t, row.compacted)
	require.NotEmpty(t, r.tables.registered)
	r.clock = now

	// The pass stops between unregistering and deleting.
	r.resources.err["delete"] = errBoom
	r.expire(t)
	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, row.unregistered.IsZero())
	assert.Empty(t, r.tables.registered, "the view stops serving the window first")
	r.clock = r.clock.Add(DefaultDeleteDelay)
	require.ErrorIs(t, r.w.Retention(ctx), errBoom)
	assert.True(t, row.expired.IsZero())

	delete(r.resources.err, "delete")
	require.NoError(t, r.w.Retention(ctx))
	assert.False(t, row.expired.IsZero(), "the next pass finishes the job")
	assert.Empty(t, r.resources.keys)
	keys, _ := r.objects.ListKeys(ctx, "", "webhooks/")
	assert.Empty(t, keys)
}

// TestRetentionDeletesExpiredWindowRecords covers #1904: the record of an
// expired window is removed once it is older than the configured age, 90 days
// unless configured, and a negative age keeps them.
func TestRetentionDeletesExpiredWindowRecords(t *testing.T) {
	r := newRig(t)
	_ = r.w.Retention(ctx)
	assert.Equal(t, now.Add(-DefaultExpiredWindowsKept), r.windows.expiredBefore)

	r.windows.err["delete_expired"] = errBoom
	_ = r.w.Retention(ctx) // a failure is logged and does not stop the pass

	kept := newRig(t)
	kept.w.tuning.ExpiredWindowsKept = -1
	_ = kept.w.Retention(ctx)
	assert.True(t, kept.windows.expiredBefore.IsZero(), "a negative age keeps every record")
}

func TestRetentionForeverKeepsHours(t *testing.T) {
	r := newRig(t)
	zero := 0
	src := esp
	src.Config.CompactedRetentionDays = &zero
	r.sources.list = []whsource.Source{src}
	row := r.windows.add("esp", window.Add(-5000*24*time.Hour), 1)
	r.retain(t)
	assert.True(t, row.unregistered.IsZero())
}

// TestRetentionFailures: each step's failure is returned, and no window is
// recorded as gone on the strength of a step that failed.
func TestRetentionFailures(t *testing.T) {
	cases := map[string]func(*rig){
		"sources":         func(r *rig) { r.sources.err = errBoom },
		"target":          func(r *rig) { r.tables.err["target"] = errBoom },
		"expiryraw":       func(r *rig) { r.windows.err["expiryraw"] = errBoom },
		"expirable":       func(r *rig) { r.windows.err["expirable"] = errBoom },
		"expirydeletable": func(r *rig) { r.windows.err["expirydeletable"] = errBoom },
		"unregister":      func(r *rig) { r.tables.err["unregister"] = errBoom },
		"unregistered":    func(r *rig) { r.windows.err["unregistered"] = errBoom },
		"expired":         func(r *rig) { r.windows.err["expired"] = errBoom },
		"list":            func(r *rig) { r.objects.err["list"] = errBoom },
		"delete":          func(r *rig) { r.objects.err["delete"] = errBoom },
		"rawreleasable":   func(r *rig) { r.windows.err["rawreleasable"] = errBoom },
		"rawunregistered": func(r *rig) { r.windows.err["rawunregistered"] = errBoom },
		"rawdeletable":    func(r *rig) { r.windows.err["rawdeletable"] = errBoom },
		"rawdeleted":      func(r *rig) { r.windows.err["rawdeleted"] = errBoom },
		"digest":          func(r *rig) { r.windows.err["digest"] = errBoom },
		"owe": func(r *rig) {
			r.windows.err["owe"] = errBoom
			r.objects.put(whlayout.SegmentKey("esp", window.Add(-10*24*time.Hour), "stray", 9), []byte("x"))
		},
		"prune":  func(r *rig) { r.windows.err["prune"] = errBoom },
		"rollup": func(r *rig) { r.windows.err["rollup"] = errBoom },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			raw := r.compactedWindow(t, 10*24*time.Hour, "a")
			exp := r.compactedWindow(t, 500*24*time.Hour, "b")
			breakIt(r)
			first := r.w.Retention(ctx)
			r.clock = r.clock.Add(DefaultDeleteDelay)
			second := r.w.Retention(ctx)
			r.clock = r.clock.Add(DefaultDeleteDelay)
			third := r.w.Retention(ctx)
			require.ErrorIs(t, errors.Join(first, second, third), errBoom)
			if len(r.rawKeys(raw.Start)) > 0 {
				assert.True(t, raw.rawDeleted.IsZero())
			}
			if len(r.rawKeys(exp.Start)) > 0 {
				assert.True(t, exp.expired.IsZero())
			}
		})
	}
}

func TestLifecycle(t *testing.T) {
	assert.Nil(t, New(Tuning{}, Deps{}))
	var nilWorker *Worker
	nilWorker.Start(ctx)
	nilWorker.Stop()

	r := newRig(t)
	r.w.tuning.Poll = time.Millisecond
	r.w.Start(ctx)
	r.w.Stop()
	r.w.Stop()

	cctx, cancel := context.WithCancel(ctx)
	r2 := newRig(t)
	r2.w.Start(cctx)
	cancel()
	<-r2.w.done

	tn := Tuning{}.withDefaults()
	assert.Equal(t, DefaultPoll, tn.Poll)
	assert.Equal(t, DefaultBatch, tn.Batch)
	assert.Equal(t, "", dirOf("flat"))
}

func TestParquetRoundTrip(t *testing.T) {
	in := []whevent.Stored{{
		Event: whevent.Event{
			ReceivedAt: window.Add(123456 * time.Microsecond), EventID: "e", EventType: "t", Key: "k",
			ContentHash: "h", Replica: "r", Payload: []byte(`{"a":1}`),
		},
		LandedAt: window.Add(time.Second),
	}, {Event: whevent.Event{EventID: "empty", ReceivedAt: window}, LandedAt: window}}
	data, err := encodeWindow(in)
	require.NoError(t, err)
	out, err := decodeWindow(data)
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, in[0].ReceivedAt, out[0].ReceivedAt)
	assert.Equal(t, in[0].LandedAt, out[0].LandedAt)
	assert.Equal(t, in[0].Payload, out[0].Payload)
	assert.Equal(t, "k", out[0].Key)
	assert.Equal(t, "empty", out[1].EventID)

	_, err = decodeWindow([]byte("not parquet"))
	assert.Error(t, err)
}

func TestDecodeHourRefusesAFileWithoutTheColumns(t *testing.T) {
	typ, err := tabletype.Parse("varchar")
	require.NoError(t, err)
	other, err := tableparquet.Write([]tabletype.Column{{Name: "something_else", Type: typ}}, [][]any{{"x"}})
	require.NoError(t, err)
	_, err = decodeWindow(other)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has no column received_at")
}

func TestDecodeHourReadsNullsAsEmpty(t *testing.T) {
	data, err := tableparquet.Write(windowColumns, [][]any{{nil, nil, "id", nil, nil, nil, nil, nil}})
	require.NoError(t, err)
	out, err := decodeWindow(data)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, "id", out[0].EventID)
	assert.True(t, out[0].ReceivedAt.IsZero())
	assert.Empty(t, out[0].Key)
}

func TestParquetRoundTripAcrossReadBatches(t *testing.T) {
	in := make([]whevent.Stored, 600)
	for i := range in {
		in[i] = whevent.Stored{Event: whevent.Event{EventID: strconv.Itoa(i), ReceivedAt: window}, LandedAt: window}
	}
	data, err := encodeWindow(in)
	require.NoError(t, err)
	out, err := decodeWindow(data)
	require.NoError(t, err)
	require.Len(t, out, 600, "every row is read, however many read batches it takes")
	assert.Equal(t, "599", out[599].EventID)
}

// Pass compacts one batch of owed windows, applies retention when it is due, and
// reports whether it found windows to compact, which is the caller's cue to run
// again without waiting.
func (w *Worker) Pass(ctx context.Context) bool {
	busy, _ := w.compactPass(ctx)
	return busy
}

// TestCompactionRunIsRecorded covers #2150: each compaction keeps how long it
// took, how far behind its window's end it ran, and its sizes read, held and
// written, and reports them as metrics; a failure to keep them does not fail
// the compaction.
func TestCompactionRunIsRecorded(t *testing.T) {
	r := newRig(t)
	row := r.windows.add("esp", window, 1)
	r.segment(t, window, segAt{"a", 1, 0}, "a", "b")
	r.segment(t, window, segAt{"b", 1, 5}, "c")
	r.windows.err["run"] = errBoom
	require.True(t, r.w.Pass(ctx))
	require.True(t, row.compacted, "a run that could not be kept leaves the window compacted")

	require.Len(t, r.windows.runs, 1)
	run := r.windows.runs[0]
	assert.Equal(t, "esp", run.Source)
	assert.Equal(t, window, run.WindowStart)
	assert.Equal(t, 2, run.Segments)
	assert.Equal(t, int64(3), run.Events)
	assert.Positive(t, run.InputBytes)
	assert.Positive(t, run.DecodedBytes)
	assert.Positive(t, run.OutputBytes)
	assert.Equal(t, run.OutputBytes, row.compaction.Bytes, "the window records its file's size")
	assert.Equal(t, int64(r.clock.Sub(window.Add(time.Hour)).Seconds()), run.LagSeconds)
	assert.Equal(t, 1, r.metrics.runs)
}

// TestRetentionRollsUpAndPrunesTheHistory: a pass folds the history older
// than 48 hours into hours and drops what is older than the retention.
func TestRetentionRollsUpAndPrunesTheHistory(t *testing.T) {
	r := newRig(t)
	require.NoError(t, r.w.Retention(ctx))
	assert.Equal(t, r.clock.Add(-48*time.Hour), r.windows.rolledUp)
	assert.Equal(t, r.clock.Add(-DefaultTelemetryKept), r.windows.prunedBefore)
	assert.Equal(t, 14*24*time.Hour, Tuning{}.withDefaults().TelemetryKept)
	assert.Equal(t, time.Hour, Tuning{TelemetryKept: time.Hour}.withDefaults().TelemetryKept)
}

func TestHeldBytes(t *testing.T) {
	ev := whevent.Stored{Event: whevent.Event{EventID: "id", Payload: []byte(`{"a":1}`)}}
	assert.Equal(t, int64(2+7+128), heldBytes([]whevent.Stored{ev}))
	assert.Zero(t, heldBytes(nil))
}

// SyncCutover follows the real store (whstore.SyncCutover): the cutover the
// live windows give, never below the stored one, written through write and
// stored only once it succeeds.
func (f *fakeWindows) SyncCutover(_ context.Context, source string, force bool, write func(whstore.ViewCutover) error) (whstore.CutoverSync, error) {
	var c whstore.CutoverSync
	if err := f.err["cutover"]; err != nil {
		return c, err
	}
	f.mu.Lock()
	c.Prev = f.cutovers[source]
	c.Next = f.computeCutover(source, c.Prev.Before)
	f.mu.Unlock()
	if !force && c.Prev.Same(c.Next) {
		c.Next.WrittenAt = c.Prev.WrittenAt
		return c, nil
	}
	if err := write(c.Next); err != nil {
		return c, err
	}
	c.Wrote = true
	c.Next.WrittenAt = f.now()
	f.mu.Lock()
	f.cutovers[source] = c.Next
	f.mu.Unlock()
	return c, nil
}

// computeCutover is cutoverQuery over the fake's rows.
func (f *fakeWindows) computeCutover(source string, floor time.Time) whstore.ViewCutover {
	live := f.liveRows(source)
	before := cutoverBefore(live)
	if floor.After(before) {
		before = floor
	}
	c := whstore.ViewCutover{Before: before, Raw: []time.Time{}}
	for _, r := range live {
		if r.Start.Before(before) && r.Generation != r.compactedGen && r.rawUnregistered.IsZero() && r.rawDeleted.IsZero() {
			c.Raw = append(c.Raw, r.Start)
		}
	}
	return c
}

// liveRows is a source's windows neither expired nor unregistered, earliest
// first.
func (f *fakeWindows) liveRows(source string) []*windowRow {
	var live []*windowRow
	for _, r := range f.rows {
		if r.Source == source && r.expired.IsZero() && r.unregistered.IsZero() {
			live = append(live, r)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Start.Before(live[j].Start) })
	return live
}

// cutoverBefore is the start of the earliest window never compacted, else the
// end of the latest.
func cutoverBefore(live []*windowRow) time.Time {
	var before time.Time
	for _, r := range live {
		if !r.compacted {
			return r.Start
		}
		if end := r.Start.Add(r.Length); end.After(before) {
			before = end
		}
	}
	return before
}
