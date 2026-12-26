package apiknowledge

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

var errDown = errors.New("db down")

// memBackend is a Backend over maps.
type memBackend struct {
	mu       sync.Mutex
	sources  map[string]*Source
	items    map[string][]Item
	changes  []Change
	pending  map[string]*Archive
	pendTag  map[string]string
	autos    []VendorAutomation
	owners   Owners
	recorded []Outcome
	fail     error
}

func newMem(catalogs ...string) *memBackend {
	m := &memBackend{sources: map[string]*Source{}, items: map[string][]Item{}, pending: map[string]*Archive{}, pendTag: map[string]string{}}
	for _, c := range catalogs {
		m.sources[c] = &Source{Catalog: c, URL: "https://kb.example/" + c + ".zip?key=sekret-123", Interval: 86400}
	}
	return m
}

func (m *memBackend) Get(_ context.Context, c string) (*Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	s, ok := m.sources[c]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (m *memBackend) Sources(context.Context) ([]Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := []Source{}
	for _, s := range m.sources {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Catalog < out[j].Catalog })
	return out, nil
}

func (m *memBackend) Due(context.Context, time.Time) ([]string, error) {
	out := slices.Sorted(maps.Keys(m.sources))
	return out, m.fail
}

func (m *memBackend) Record(_ context.Context, c string, o Outcome) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recorded = append(m.recorded, o)
	s := m.sources[c]
	s.LastResult, s.LastError = o.Result, o.Error
	if o.ETag != nil {
		s.ETag = *o.ETag
	}
	if o.Vendor != "" {
		s.Vendor = o.Vendor
	}
	if o.Entry != "" {
		s.Entry = o.Entry
	}
	if o.Applied {
		now := time.Now()
		s.LastAppliedAt = &now
	}
	return nil
}

func (m *memBackend) ReplaceItems(_ context.Context, c string, items []Item) error {
	m.items[c] = items
	return nil
}

func (m *memBackend) AddChange(_ context.Context, c Change, pending *Archive, etag string) (string, error) {
	c.ID = fmt.Sprintf("kc_%d", len(m.changes)+1)
	for i := range m.changes {
		if m.changes[i].Catalog == c.Catalog && m.changes[i].Status == ChangePending {
			m.changes[i].Status = "superseded"
		}
	}
	m.changes = append(m.changes, c)
	if pending != nil {
		m.pending[c.Catalog], m.pendTag[c.Catalog] = pending, etag
	}
	return c.ID, nil
}

func (m *memBackend) Pending(_ context.Context, catalog string) (*Change, error) {
	for i := range m.changes {
		if m.changes[i].Catalog == catalog && m.changes[i].Status == ChangePending {
			c := m.changes[i]
			c.Held, c.HeldETag = m.pending[catalog], m.pendTag[catalog]
			return &c, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memBackend) Decide(ctx context.Context, catalog, change string, d Verdict, apply func(c *Change) error) error {
	c, err := m.Pending(ctx, catalog)
	if err != nil {
		return err
	}
	if change != "" && change != c.ID {
		return &basedon.StaleError{Asked: change, Current: c.ID}
	}
	if apply != nil {
		if err := apply(c); err != nil {
			return err
		}
	}
	for i := range m.changes {
		if m.changes[i].ID == c.ID {
			m.changes[i].Status, m.changes[i].DecidedBy = d.Status, d.By
		}
	}
	return nil
}

func (m *memBackend) CurrentAutomations(_ context.Context, catalogs []string) ([]VendorAutomation, error) {
	out := []VendorAutomation{}
	for _, a := range m.autos {
		for _, c := range catalogs {
			if a.Current && a.Catalog == c {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

func (m *memBackend) Automation(_ context.Context, catalog, name string, version int) (*VendorAutomation, error) {
	for _, a := range m.autos {
		if a.Catalog == catalog && a.Name == name && ((version == 0 && a.Current) || a.Version == version) {
			cp := a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memBackend) PutAutomation(_ context.Context, a VendorAutomation) error {
	found := false
	for i := range m.autos {
		x := &m.autos[i]
		if x.Catalog != a.Catalog || x.Name != a.Name {
			continue
		}
		x.Current = x.Version == a.Version
		found = found || x.Version == a.Version
	}
	if !found {
		a.Current = true
		m.autos = append(m.autos, a)
	}
	return nil
}

func (m *memBackend) RetireAutomations(_ context.Context, catalog string, kept []string) error {
	for i := range m.autos {
		x := &m.autos[i]
		keep := false
		for _, k := range kept {
			keep = keep || k == x.Name
		}
		if x.Catalog == catalog && !keep {
			x.Current = false
		}
	}
	return nil
}

func (m *memBackend) VersionHash(_ context.Context, catalog, name string, version int) (string, error) {
	if a, err := m.Automation(context.Background(), catalog, name, version); err == nil && version > 0 {
		return SourceHash(a.Source), nil
	}
	return "", nil
}

func (m *memBackend) LatestVersion(_ context.Context, catalog, name string) (int, error) {
	n := 0
	for _, a := range m.autos {
		if a.Catalog == catalog && a.Name == name && a.Version > n {
			n = a.Version
		}
	}
	return n, nil
}

func (m *memBackend) LoaderOwners(context.Context, string) (Owners, error) { return m.owners, m.fail }

// memPages is a VendorReconciler over a map.
type memPages struct {
	pages map[string]map[string]knowledgepage.VendorPageState
}

func (p *memPages) ReconcileVendor(_ context.Context, catalog string, pages []knowledgepage.VendorPage) (knowledgepage.VendorReconcileStats, error) {
	if p.pages == nil {
		p.pages = map[string]map[string]knowledgepage.VendorPageState{}
	}
	old := p.pages[catalog]
	next := map[string]knowledgepage.VendorPageState{}
	for _, vp := range pages {
		st := old[vp.Slug]
		if st.Body != vp.Body || st.Title != vp.Title {
			st.Version++
		}
		st.Slug, st.Title, st.Summary, st.Body, st.Tags = vp.Slug, vp.Title, vp.Summary, vp.Body, nonNil(vp.Tags)
		next[vp.Slug] = st
	}
	p.pages[catalog] = next
	return knowledgepage.VendorReconcileStats{}, nil
}

func (*memPages) HideVendorPage(context.Context, string, string) (bool, error) { return true, nil }

func (*memPages) RestoreVendorPage(context.Context, string, string) (bool, error) { return true, nil }

func (p *memPages) VendorPages(_ context.Context, catalog string) ([]knowledgepage.VendorPageState, error) {
	out := make([]knowledgepage.VendorPageState, 0, len(p.pages[catalog]))
	for _, st := range p.pages[catalog] {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// harness is a service over memory with one archive host.
type harness struct {
	svc      *Service
	mem      *memBackend
	pages    *memPages
	files    map[string]string
	trusted  map[string][]string
	etag     string
	sent     []string
	fetchErr error
	notices  []Notice
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{mem: newMem("vectorline"), pages: &memPages{}, files: testFiles(), trusted: map[string][]string{"vectorline": {"vl-prod"}}}
	h.svc = &Service{
		Store: h.mem, Pages: h.pages, Checker: Checker{Registered: func() []string { return []string{"api_invoke_endpoint"} }},
		Trusted: func(context.Context) map[string][]string { return h.trusted },
		Fetch: func(_ context.Context, _, etag string) (*Fetched, error) {
			h.sent = append(h.sent, etag)
			if h.fetchErr != nil {
				return nil, h.fetchErr
			}
			if etag != "" && etag == h.etag {
				return &Fetched{NotModified: true}, nil
			}
			return &Fetched{Data: zipOf(t, h.files), ETag: h.etag}, nil
		},
		Notify: func(_ context.Context, n Notice) { h.notices = append(h.notices, n) },
	}
	return h
}

func (h *harness) check(t *testing.T) Result {
	t.Helper()
	res, err := h.svc.Check(context.Background(), "vectorline", TriggerManual, "ana@example.com")
	require.NoError(t, err)
	return res
}

func TestCheck_FirstImportAndUnchanged(t *testing.T) {
	h := newHarness(t)
	h.etag = `"v1"`
	res := h.check(t)
	require.Equal(t, ResultApplied, res.Result)
	assert.True(t, res.Report.First, "the first import says so")
	assert.Len(t, res.Report.Pages, 2)
	assert.Len(t, h.pages.pages["vectorline"], 2)
	require.Len(t, h.mem.autos, 1)
	assert.Equal(t, KindTemplate, h.mem.autos[0].Kind)
	assert.Equal(t, 1, h.mem.autos[0].Version, "a template's version is the platform's")
	assert.Equal(t, `"v1"`, h.mem.sources["vectorline"].ETag)
	assert.Equal(t, "Vectorline", h.mem.sources["vectorline"].Vendor)
	require.Len(t, h.notices, 1)
	assert.Equal(t, "Knowledge updated: Vectorline", h.notices[0].Title)

	res = h.check(t)
	assert.Equal(t, ResultUnchanged, res.Result, "a 304 writes nothing")
	assert.Equal(t, `"v1"`, h.sent[1], "the stored tag is sent")
	assert.Len(t, h.mem.changes, 1, "nothing recorded")
}

func TestCheck_HashTagIsNeverSent(t *testing.T) {
	h := newHarness(t)
	res := h.check(t)
	require.Equal(t, ResultApplied, res.Result)
	assert.True(t, strings.HasPrefix(h.mem.sources["vectorline"].ETag, hashTag), "no ETag from the host: the platform hashes")
	assert.Equal(t, ResultUnchanged, h.check(t).Result, "the same bytes are unchanged")
	assert.Empty(t, h.sent[1], "a computed hash is never sent as If-None-Match")
}

func TestCheck_Untrusted(t *testing.T) {
	h := newHarness(t)
	h.trusted = nil
	res := h.check(t)
	assert.Equal(t, ResultUntrusted, res.Result)
	assert.Empty(t, h.sent, "nothing is fetched while no connection is trusted")
}

func TestCheck_FailureIsScrubbed(t *testing.T) {
	h := newHarness(t)
	h.fetchErr = errors.New(`Get "https://kb.example/vectorline.zip?key=sekret-123": dial tcp: refused`)
	res := h.check(t)
	assert.Equal(t, ResultFailed, res.Result)
	assert.NotContains(t, res.Error, "sekret-123")
	assert.NotContains(t, h.mem.sources["vectorline"].LastError, "sekret-123")
	assert.Contains(t, res.Error, "https://kb.example/vectorline.zip")
}

// A download the fetcher refused as too large names the key that sets the
// limit, not the fetcher's own words.
func TestCheck_TooLargeNamesTheKey(t *testing.T) {
	h := newHarness(t)
	h.fetchErr = TooLarge(2 << 20)
	res := h.check(t)
	assert.Equal(t, ResultFailed, res.Result)
	assert.Equal(t, "the archive is over the 2 MiB limit (apigateway.catalog_fetch.knowledge.max_archive_bytes)", res.Error)
}

func TestCheck_RefusedArchive(t *testing.T) {
	h := newHarness(t)
	h.files["../escape.md"] = "x"
	res := h.check(t)
	assert.Equal(t, ResultFailed, res.Result)
	assert.NotEmpty(t, res.Error)
	assert.Empty(t, h.pages.pages, "a refused archive writes nothing")
}

func TestCheck_HoldAcceptDiscard(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.mem.sources["vectorline"].Hold = true
	res := h.check(t)
	require.Equal(t, ResultHeld, res.Result)
	assert.Empty(t, h.pages.pages, "a held update serves nothing")
	assert.Equal(t, "Knowledge update waiting for review: Vectorline", h.notices[0].Title)

	h.trusted = nil
	_, err := h.svc.Accept(ctx, "vectorline", "", "ana@example.com")
	require.ErrorIs(t, err, ErrUntrusted)

	h.trusted = map[string][]string{"vectorline": {"vl-prod"}}
	res, err = h.svc.Accept(ctx, "vectorline", "", "ana@example.com")
	require.NoError(t, err)
	assert.Equal(t, ResultApplied, res.Result)
	assert.Len(t, h.pages.pages["vectorline"], 2)
	assert.Equal(t, ChangeApplied, h.mem.changes[0].Status)
	assert.Equal(t, "ana@example.com", h.mem.changes[0].DecidedBy)

	h.files["pages/limits.md"] = page("Limits", "Up to 128 inputs.")
	h.etag = `"v2"`
	require.Equal(t, ResultHeld, h.check(t).Result)
	require.NoError(t, h.svc.Discard(ctx, "vectorline", "", "ana@example.com"))
	assert.Equal(t, "Up to 96 inputs.", h.pages.pages["vectorline"]["limits"].Body, "what serves stays")
	require.ErrorIs(t, h.svc.Discard(ctx, "vectorline", "", ""), ErrNotFound)
	_, err = h.svc.Accept(ctx, "vectorline", "", "")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestCheck_HeldPageKeepsItsContent(t *testing.T) {
	h := newHarness(t)
	require.Equal(t, ResultApplied, h.check(t).Result)
	h.files["pages/limits.md"] = page("Limits", "Call manage_widgets to raise it.")
	h.etag = `"v2"`
	res := h.check(t)
	require.Len(t, res.Report.Held, 1)
	assert.Contains(t, res.Report.Held[0].Reason, "manage_widgets")
	assert.Equal(t, "Up to 96 inputs.", h.pages.pages["vectorline"]["limits"].Body, "the held page keeps serving its last good version")
	assert.Contains(t, h.mem.items["vectorline"], Item{Kind: KindPage, Name: "limits", Status: StatusHeld, Reason: res.Report.Held[0].Reason})
}

func TestCheck_RemovedPage(t *testing.T) {
	h := newHarness(t)
	require.Equal(t, ResultApplied, h.check(t).Result)
	delete(h.files, "pages/limits.md")
	h.etag = `"v2"`
	res := h.check(t)
	assert.Contains(t, res.Report.Pages, ItemChange{Name: "limits", Title: "Limits", Change: Removed, Before: "Up to 96 inputs."})
}

const libSource = "def batch(rows):\n    \"\"\"Splits rows.\"\"\"\n    return rows\n"

func TestCheck_LibraryVersions(t *testing.T) {
	h := newHarness(t)
	h.files["automations/batching.star"] = libSource
	res := h.check(t)
	require.Len(t, res.Report.Skipped, 1)
	assert.Contains(t, res.Report.Skipped[0].Reason, "automations.batching.version", "a library names its version")

	h.files["manifest.yaml"] = testManifest + "automations:\n  batching:\n    version: 1\n    description: Batches rows.\n"
	h.etag = `"v2"`
	res = h.check(t)
	assert.Empty(t, res.Report.Skipped)
	lib, err := h.mem.Automation(context.Background(), "vectorline", "batching", 1)
	require.NoError(t, err)
	assert.Equal(t, KindLibrary, lib.Kind)

	h.files["automations/batching.star"] = libSource + "\ndef more():\n    \"\"\"More.\"\"\"\n    return 1\n"
	h.etag = `"v3"`
	res = h.check(t)
	require.Len(t, res.Report.Skipped, 1)
	assert.Contains(t, res.Report.Skipped[0].Reason, "has to publish this code as version 2", "a published version is immutable")

	h.files["manifest.yaml"] = testManifest + "automations:\n  batching:\n    version: 2\n"
	h.etag = `"v4"`
	res = h.check(t)
	assert.Contains(t, res.Report.Automations, ItemChange{Name: "batching", Kind: KindLibrary, Change: Changed, Version: 2, From: 1})
	old, err := h.mem.Automation(context.Background(), "vectorline", "batching", 1)
	require.NoError(t, err)
	assert.False(t, old.Current, "version 1 stays loadable, no longer current")
}

func TestCheck_TemplateVersionsAndGate(t *testing.T) {
	h := newHarness(t)
	require.Equal(t, ResultApplied, h.check(t).Result)
	h.files["automations/embed_table.star"] = "def main():\n    return 2\n"
	h.etag = `"v2"`
	res := h.check(t)
	assert.Contains(t, res.Report.Automations, ItemChange{Name: "embed_table", Kind: KindTemplate, Change: Changed, Version: 2, From: 1})

	var gotLibs scriptlib.Source
	h.svc.Gate = func(_ context.Context, _ string, _ Automation, _ map[string][]byte, libs scriptlib.Source) string {
		gotLibs = libs
		return "the tests failed: test_embed"
	}
	h.files["automations/embed_table.star"] = "def main():\n    return 3\n"
	h.etag = `"v3"`
	res = h.check(t)
	require.Len(t, res.Report.Skipped, 1)
	assert.Equal(t, "the tests failed: test_embed", res.Report.Skipped[0].Reason)
	cur, err := h.mem.Automation(context.Background(), "vectorline", "embed_table", 0)
	require.NoError(t, err)
	assert.Equal(t, 2, cur.Version, "a refused automation leaves the version that serves")
	ns, ok := gotLibs.(scriptlib.Namespaced)
	require.True(t, ok)
	assert.Empty(t, ns.Admit(context.Background(), "vectorline/batching"), "the archive's own libraries are admitted")

	delete(h.files, "automations/embed_table.star")
	h.svc.Gate = nil
	h.etag = `"v4"`
	res = h.check(t)
	assert.Contains(t, res.Report.Automations, ItemChange{Name: "embed_table", Change: Removed})
}

func TestOverlayReadsArchiveThenStore(t *testing.T) {
	ctx := context.Background()
	mem := newMem("vectorline")
	mem.autos = []VendorAutomation{{Catalog: "vectorline", Name: "old", Version: 1, Kind: KindLibrary, Source: libSource, Current: true}}
	o := &overlay{catalog: "vectorline", store: mem, archive: &Archive{Automations: []Automation{{Name: "batching", Version: 3, Source: libSource}}}}
	src, err := o.LibrarySource(ctx, "vectorline/batching", 3)
	require.NoError(t, err)
	assert.Equal(t, libSource, src)
	src, err = o.LibrarySource(ctx, "vectorline/old", 1)
	require.NoError(t, err)
	assert.Equal(t, libSource, src)
	_, err = o.LibrarySource(ctx, "other/batching", 3)
	require.ErrorIs(t, err, scriptlib.ErrNotFound)
	_, err = o.LibrarySource(ctx, "vectorline/missing", 1)
	require.ErrorIs(t, err, scriptlib.ErrNotFound)
}

func TestRevoked(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	require.Equal(t, ResultApplied, h.check(t).Result)
	h.notices = nil
	h.mem.owners = Owners{"dana@example.com": {{ID: "s1", Name: "nightly_embed", Owner: "dana@example.com"}}}

	require.NoError(t, h.svc.Revoked(ctx))
	assert.Empty(t, h.notices, "still trusted: nothing to tell")

	h.trusted = nil
	require.NoError(t, h.svc.Revoked(ctx))
	require.Len(t, h.notices, 1)
	n := h.notices[0]
	assert.Equal(t, "Knowledge no longer imported: Vectorline", n.Title)
	assert.Contains(t, n.Body, "1 automation loads its libraries")
	assert.Equal(t, h.mem.owners, n.Owners)
	assert.Equal(t, ResultUntrusted, h.mem.sources["vectorline"].LastResult)
	assert.NotContains(t, n.Body, "sekret-123")

	require.NoError(t, h.svc.Revoked(ctx))
	assert.Len(t, h.notices, 1, "told once")

	h.mem.fail = errDown
	require.ErrorIs(t, h.svc.Revoked(ctx), errDown)
}

func TestSummary(t *testing.T) {
	assert.Equal(t, "No change.", Summary(Report{}))
	assert.Equal(t, "2 pages added, 1 automations changed, 1 held for review, 1 automations skipped.", Summary(Report{
		Pages:       []ItemChange{{Change: Added}, {Change: Added}},
		Automations: []ItemChange{{Change: Changed}},
		Held:        []Finding{{}}, Skipped: []Finding{{}},
	}))
}

func TestLoop_RunOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h := newHarness(t)
	l := &Loop{Service: h.svc, DB: db}

	mock.ExpectQuery("pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(false))
	require.ErrorIs(t, l.RunOnce(t.Context()), bgloop.ErrSkipped, "another replica holds the pass")

	mock.ExpectQuery("pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(true))
	mock.ExpectExec("pg_advisory_unlock").WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, l.RunOnce(t.Context()))
	assert.Equal(t, ResultApplied, h.mem.sources["vectorline"].LastResult, "a due catalog is checked")

	h.mem.sources["vectorline"].LastResult = ResultUntrusted
	again, err := h.svc.TrustedAgain(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"vectorline"}, again, "a catalog that is trusted again is looked at now, not at its next look")
	h.mem.sources["vectorline"].Interval = 0
	again, err = h.svc.TrustedAgain(t.Context())
	require.NoError(t, err)
	assert.Empty(t, again, "a catalog that is never looked at stays so")

	var nilLoop *Loop
	nilLoop.Start(t.Context())
	nilLoop.Stop()
}

func TestLoop_StartStop(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	l := &Loop{Service: newHarness(t).svc, DB: db, poll: time.Millisecond}
	l.Start(t.Context())
	l.Start(t.Context())
	l.Stop()
	l.Stop()
}

// TestReadFailed_OnlyARefusalIsRecorded: an archive refused by its own
// content is recorded in an administrator's words with the URL's key
// scrubbed; any other failure is returned and records nothing.
func TestReadFailed_OnlyARefusalIsRecorded(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	url := "https://kb.example/vl.zip?key=s3cr3t-value"

	res, err := h.svc.readFailed(ctx, "vectorline", url, &RefusedError{Reason: "the archive at " + url + " is too large"})
	require.NoError(t, err)
	assert.Equal(t, ResultFailed, res.Result)
	assert.NotContains(t, res.Error, "s3cr3t-value", "the key never reaches the recorded reason")
	assert.Equal(t, ResultFailed, h.mem.sources["vectorline"].LastResult)

	h.mem.sources["vectorline"].LastResult = ""
	res, err = h.svc.readFailed(ctx, "vectorline", url, context.Canceled)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, res.Result)
	assert.Empty(t, h.mem.sources["vectorline"].LastResult, "a failure that is not the archive's records nothing")
}
