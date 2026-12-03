//nolint:revive // max-public-structs: one cohesive import (the fetched archive, the result of a check, the notice an owner is sent and the service that does it), not a heap of unrelated types.
package apiknowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Triggers a check records.
const (
	TriggerSchedule = "schedule"
	TriggerManual   = "manual"
)

// Change statuses.
const (
	ChangeApplied   = "applied"
	ChangePending   = "pending"
	ChangeDiscarded = "discarded"
)

// Item changes a report names.
const (
	Added   = "added"
	Changed = "changed"
	Removed = "removed"
)

// Fetched is an archive as its host answered.
type Fetched struct {
	Data        []byte
	ETag        string
	NotModified bool
}

// Fetcher reads the archive at url, sending etag as If-None-Match. Its error
// may hold the URL; the service never stores or shows it unscrubbed.
type Fetcher func(ctx context.Context, url, etag string) (*Fetched, error)

// Gate is why the platform's save gate refuses one vendor automation, ""
// when it saves. carried is the archive's recorded runs, and libs reads the
// archive's libraries before the stored ones.
type Gate func(ctx context.Context, catalog string, a Automation, carried map[string][]byte, libs scriptlib.Source) string

// Notice is what a check tells the deployment's channels.
type Notice struct {
	Key     string
	Catalog string
	Title   string
	Body    string
	// Owners is set when the catalog stopped being trusted: the automations
	// loading its libraries, by owner, each owner to be told.
	Owners Owners
}

// Backend is the knowledge tables a service reads and writes (*Store).
type Backend interface {
	Get(ctx context.Context, catalog string) (*Source, error)
	Sources(ctx context.Context) ([]Source, error)
	Due(ctx context.Context, now time.Time) ([]string, error)
	Record(ctx context.Context, catalog string, o Outcome) error
	ReplaceItems(ctx context.Context, catalog string, items []Item) error
	AddChange(ctx context.Context, c Change, pending *Archive, etag string) (string, error)
	Pending(ctx context.Context, catalog string) (*Change, error)
	Decide(ctx context.Context, id, status, by string) (bool, error)
	CurrentAutomations(ctx context.Context, catalogs []string) ([]VendorAutomation, error)
	Automation(ctx context.Context, catalog, name string, version int) (*VendorAutomation, error)
	PutAutomation(ctx context.Context, a VendorAutomation) error
	RetireAutomations(ctx context.Context, catalog string, kept []string) error
	VersionHash(ctx context.Context, catalog, name string, version int) (string, error)
	LatestVersion(ctx context.Context, catalog, name string) (int, error)
	LoaderOwners(ctx context.Context, catalog string) (Owners, error)
}

var _ Backend = (*Store)(nil)

// Service keeps catalogs' vendor knowledge current.
type Service struct {
	Store   Backend
	Pages   knowledgepage.VendorReconciler
	Checker Checker
	Gate    Gate
	// Trusted is each catalog's trusted connections as this replica serves
	// them now.
	Trusted func(ctx context.Context) map[string][]string
	Fetch   Fetcher
	Limits  Limits
	Notify  func(ctx context.Context, n Notice)
}

// Result is what one check did.
type Result struct {
	Result string  `json:"result"`
	Error  string  `json:"error,omitempty"`
	Report *Report `json:"report,omitempty"`
}

// ErrUntrusted refuses an Accept while no connection of the catalog is
// trusted.
var ErrUntrusted = errors.New("no connection of this catalog is trusted, so nothing is imported")

// Check fetches the catalog's archive and applies it, holds it, or records
// why it could not.
func (s *Service) Check(ctx context.Context, catalog, trigger, author string) (Result, error) {
	src, err := s.Store.Get(ctx, catalog)
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	if !s.trusted(ctx, catalog) {
		return s.record(ctx, catalog, Outcome{Result: ResultUntrusted}, Result{Result: ResultUntrusted})
	}
	f, err := s.Fetch(ctx, src.URL, sendTag(src.ETag))
	if err != nil {
		return s.failed(ctx, catalog, Scrub(fetchReason(err), src.URL))
	}
	tag, changed := archiveTag(f, src.ETag)
	if !changed {
		return s.record(ctx, catalog, Outcome{Result: ResultUnchanged}, Result{Result: ResultUnchanged})
	}
	arc, err := Read(ctx, f.Data, s.Limits)
	if err != nil {
		return s.readFailed(ctx, catalog, src.URL, err)
	}
	p, err := s.plan(ctx, catalog, arc)
	if err != nil {
		return Result{}, err
	}
	first := src.LastAppliedAt == nil
	p.report.First = first
	if src.Hold && !p.report.Empty() {
		return s.hold(ctx, catalog, trigger, author, arc, p, tag)
	}
	return s.apply(ctx, catalog, trigger, author, arc, p, tag)
}

// hashTag marks a stored ETag the platform computed from an archive whose
// host sent none; it is never sent as If-None-Match.
const hashTag = "sha256:"

// sendTag is the ETag sent as If-None-Match for the stored one: none for one
// the platform computed.
func sendTag(stored string) string {
	if strings.HasPrefix(stored, hashTag) {
		return ""
	}
	return stored
}

// archiveTag is the fetched archive's ETag, computed from its bytes when its
// host sent none, and whether it differs from the stored one.
func archiveTag(f *Fetched, stored string) (tag string, changed bool) {
	if f.NotModified {
		return stored, false
	}
	tag = f.ETag
	if tag == "" {
		sum := sha256.Sum256(f.Data)
		tag = hashTag + hex.EncodeToString(sum[:])
	}
	return tag, tag != stored
}

// readFailed records an archive that could not be read: a refusal in an
// administrator's words, anything else returned.
func (s *Service) readFailed(ctx context.Context, catalog, url string, err error) (Result, error) {
	if re, ok := errors.AsType[*RefusedError](err); ok {
		return s.failed(ctx, catalog, Scrub(re.Reason, url))
	}
	return Result{}, err
}

func (s *Service) trusted(ctx context.Context, catalog string) bool {
	return s.Trusted != nil && len(s.Trusted(ctx)[catalog]) > 0
}

func (s *Service) failed(ctx context.Context, catalog, reason string) (Result, error) {
	return s.record(ctx, catalog, Outcome{Result: ResultFailed, Error: reason}, Result{Result: ResultFailed, Error: reason})
}

func (s *Service) record(ctx context.Context, catalog string, o Outcome, r Result) (Result, error) {
	if err := s.Store.Record(ctx, catalog, o); err != nil {
		return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	return r, nil
}

// fetchReason is a failed fetch in an administrator's words. An archive the
// fetcher refused as too large is a RefusedError naming the limit's key.
func fetchReason(err error) string {
	if re, ok := errors.AsType[*RefusedError](err); ok {
		return re.Error()
	}
	return "the archive could not be fetched: " + err.Error()
}

// plan is what applying an archive would do, and what it is planned from.
type plan struct {
	report  Report
	pages   []knowledgepage.VendorPage
	autos   []VendorAutomation
	kept    []string
	items   []Item
	current map[string]knowledgepage.VendorPageState

	catalog string
	arc     *Archive
	held    map[string]string
	libs    scriptlib.Source
}

func (s *Service) plan(ctx context.Context, catalog string, arc *Archive) (*plan, error) {
	held, err := s.Checker.Check(ctx, arc)
	if err != nil {
		return nil, err
	}
	current, err := s.Pages.VendorPages(ctx, catalog)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's error names what it was reading
	}
	p := &plan{
		report:  Report{Pages: []ItemChange{}, Automations: []ItemChange{}, Held: held, Skipped: []Finding{}},
		current: map[string]knowledgepage.VendorPageState{},
		catalog: catalog, arc: arc, held: map[string]string{},
		libs: &overlay{catalog: catalog, store: s.Store, archive: arc},
	}
	for _, f := range held {
		p.held[itemKey(f.Kind, f.Name)] = f.Reason
	}
	for _, c := range current {
		p.current[c.Slug] = c
	}
	p.planPages()
	if err := s.planAutomations(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *plan) planPages() {
	inArchive := map[string]bool{}
	for _, pg := range p.arc.Pages {
		inArchive[pg.Slug] = true
		p.planPage(pg)
	}
	for slug, cur := range p.current {
		if !inArchive[slug] && !cur.Hidden {
			p.report.Pages = append(p.report.Pages, ItemChange{Name: slug, Change: Removed, Before: cur.Body})
		}
	}
	slices.SortFunc(p.report.Pages, func(a, b ItemChange) int { return strings.Compare(a.Name, b.Name) })
}

// planPage plans one page of the archive: a held page keeps what serves.
func (p *plan) planPage(pg Page) {
	cur, exists := p.current[pg.Slug]
	if reason, ok := p.held[itemKey(KindPage, pg.Slug)]; ok {
		p.items = append(p.items, Item{Kind: KindPage, Name: pg.Slug, Status: StatusHeld, Reason: reason})
		if exists {
			p.pages = append(p.pages, knowledgepage.VendorPage{Slug: cur.Slug, Title: cur.Title, Summary: cur.Summary, Body: cur.Body, Tags: cur.Tags})
		}
		return
	}
	p.items = append(p.items, Item{Kind: KindPage, Name: pg.Slug, Status: StatusServing})
	p.pages = append(p.pages, knowledgepage.VendorPage{Slug: pg.Slug, Title: pg.Title, Summary: pg.Summary, Body: pg.Body, Tags: pg.Tags})
	switch {
	case !exists:
		p.report.Pages = append(p.report.Pages, ItemChange{Name: pg.Slug, Change: Added, After: pg.Body})
	case cur.Title != pg.Title || cur.Summary != pg.Summary || cur.Body != pg.Body || !slices.Equal(cur.Tags, nonNil(pg.Tags)):
		p.report.Pages = append(p.report.Pages, ItemChange{Name: pg.Slug, Change: Changed, Before: cur.Body, After: pg.Body})
	}
}

func nonNil(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}

func (s *Service) planAutomations(ctx context.Context, p *plan) error {
	cur, err := s.Store.CurrentAutomations(ctx, []string{p.catalog})
	if err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	currentNames := map[string]int{}
	for _, a := range cur {
		currentNames[a.Name] = a.Version
	}
	for _, a := range p.arc.Automations {
		p.kept = append(p.kept, a.Name)
		if err := s.planOne(ctx, p, a, currentNames[a.Name]); err != nil {
			return err
		}
	}
	for name := range currentNames {
		if !slices.Contains(p.kept, name) {
			p.report.Automations = append(p.report.Automations, ItemChange{Name: name, Change: Removed})
		}
	}
	slices.SortFunc(p.report.Automations, func(a, b ItemChange) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// planOne plans one automation of the archive: held, skipped with the reason
// the version rules or the save gate gave, or served.
func (s *Service) planOne(ctx context.Context, p *plan, a Automation, current int) error {
	if reason, ok := p.held[itemKey(KindAutomation, a.Name)]; ok {
		p.items = append(p.items, Item{Kind: KindAutomation, Name: a.Name, Status: StatusHeld, Reason: reason})
		return nil
	}
	ap, err := s.planAutomation(ctx, p.catalog, a, current)
	if err != nil {
		return err
	}
	if ap.skip == "" && s.Gate != nil {
		ap.skip = s.Gate(ctx, p.catalog, a, p.arc.Recordings, p.libs)
	}
	if ap.skip != "" {
		p.items = append(p.items, Item{Kind: KindAutomation, Name: a.Name, Status: StatusSkipped, Reason: ap.skip})
		p.report.Skipped = append(p.report.Skipped, Finding{Kind: KindAutomation, Name: a.Name, Reason: ap.skip})
		return nil
	}
	p.items = append(p.items, Item{Kind: KindAutomation, Name: a.Name, Status: StatusServing})
	p.autos = append(p.autos, ap.va)
	if ap.change != nil {
		ap.change.Kind = ap.va.Kind
		p.report.Automations = append(p.report.Automations, *ap.change)
	}
	return nil
}

// automationPlan is the version an automation would be stored as and the
// change it is, or why it is skipped.
type automationPlan struct {
	va     VendorAutomation
	change *ItemChange
	skip   string
}

func (s *Service) planAutomation(ctx context.Context, catalog string, a Automation, current int) (automationPlan, error) {
	va := VendorAutomation{
		Catalog: catalog, Name: a.Name, Kind: KindTemplate, Description: a.Description,
		Source: a.Source, Params: a.Params,
	}
	if scriptlib.SourceIsLibrary(a.Source) {
		va.Kind = KindLibrary
		return s.planLibrary(ctx, va, a, current)
	}
	if current > 0 {
		existing, err := s.Store.Automation(ctx, catalog, a.Name, current)
		if err != nil {
			return automationPlan{}, err //nolint:wrapcheck // the store's error names what it was reading
		}
		if existing.Source == a.Source {
			va.Version = current
			return automationPlan{va: va}, nil
		}
	}
	latest, err := s.Store.LatestVersion(ctx, catalog, a.Name)
	if err != nil {
		return automationPlan{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	va.Version = latest + 1
	return automationPlan{va: va, change: versionChange(a.Name, va.Version, current)}, nil
}

// planLibrary plans a library: the version its manifest names, published
// once with one source.
func (s *Service) planLibrary(ctx context.Context, va VendorAutomation, a Automation, current int) (automationPlan, error) {
	if a.Version <= 0 {
		return automationPlan{va: va, skip: "A library names its version in manifest.yaml (automations." + a.Name + ".version)"}, nil
	}
	va.Version = a.Version
	hash, err := s.Store.VersionHash(ctx, va.Catalog, a.Name, a.Version)
	if err != nil {
		return automationPlan{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	switch {
	case hash != "" && hash != SourceHash(a.Source):
		return automationPlan{va: va, skip: fmt.Sprintf("Version %d is already published with other code; publish the change as version %d",
			a.Version, a.Version+1)}, nil
	case a.Version == current:
		return automationPlan{va: va}, nil
	}
	return automationPlan{va: va, change: versionChange(a.Name, a.Version, current)}, nil
}

func versionChange(name string, version, from int) *ItemChange {
	if from == 0 {
		return &ItemChange{Name: name, Change: Added, Version: version}
	}
	return &ItemChange{Name: name, Change: Changed, Version: version, From: from}
}

func (s *Service) hold(ctx context.Context, catalog, trigger, author string, arc *Archive, p *plan, tag string) (Result, error) {
	id, err := s.Store.AddChange(ctx, Change{Catalog: catalog, Status: ChangePending, Trigger: trigger, Report: p.report, CreatedBy: author}, arc, tag)
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	s.notify(ctx, Notice{
		Key: "api_knowledge:" + id, Catalog: catalog, Title: "Knowledge update waiting for review: " + arc.Vendor,
		Body: Summary(p.report),
	})
	return s.record(ctx, catalog, Outcome{Result: ResultHeld, ETag: &tag, Vendor: arc.Vendor, Entry: arc.Entry},
		Result{Result: ResultHeld, Report: &p.report})
}

func (s *Service) apply(ctx context.Context, catalog, trigger, author string, arc *Archive, p *plan, tag string) (Result, error) {
	if err := s.write(ctx, catalog, p); err != nil {
		return Result{}, err
	}
	if !p.report.Empty() || len(p.report.Held) > 0 || len(p.report.Skipped) > 0 {
		id, err := s.Store.AddChange(ctx, Change{Catalog: catalog, Status: ChangeApplied, Trigger: trigger, Report: p.report, CreatedBy: author}, nil, "")
		if err != nil {
			return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
		}
		if !p.report.Empty() {
			s.notify(ctx, Notice{Key: "api_knowledge:" + id, Catalog: catalog, Title: "Knowledge updated: " + arc.Vendor, Body: Summary(p.report)})
		}
	}
	return s.record(ctx, catalog, Outcome{Result: ResultApplied, ETag: &tag, Vendor: arc.Vendor, Entry: arc.Entry, Applied: true},
		Result{Result: ResultApplied, Report: &p.report})
}

// write applies a plan: pages, automations, items.
func (s *Service) write(ctx context.Context, catalog string, p *plan) error {
	if _, err := s.Pages.ReconcileVendor(ctx, catalog, p.pages); err != nil {
		return err //nolint:wrapcheck // the store names the catalog
	}
	for _, a := range p.autos {
		if err := s.Store.PutAutomation(ctx, a); err != nil {
			return err //nolint:wrapcheck // the store's error names what it was reading
		}
	}
	if err := s.Store.RetireAutomations(ctx, catalog, p.kept); err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	return s.Store.ReplaceItems(ctx, catalog, p.items) //nolint:wrapcheck // the store's error names what it was reading
}

// Accept applies the catalog's held update.
func (s *Service) Accept(ctx context.Context, catalog, by string) (Result, error) {
	c, err := s.Store.Pending(ctx, catalog)
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	arc, tag := c.Held, c.HeldETag
	if !s.trusted(ctx, catalog) {
		return Result{}, ErrUntrusted
	}
	p, err := s.plan(ctx, catalog, arc)
	if err != nil {
		return Result{}, err
	}
	if err := s.write(ctx, catalog, p); err != nil {
		return Result{}, err
	}
	if _, err := s.Store.Decide(ctx, c.ID, ChangeApplied, by); err != nil {
		return Result{}, err //nolint:wrapcheck // the store's error names what it was reading
	}
	return s.record(ctx, catalog, Outcome{Result: ResultApplied, ETag: &tag, Vendor: arc.Vendor, Entry: arc.Entry, Applied: true},
		Result{Result: ResultApplied, Report: &p.report})
}

// Discard drops the catalog's held update; what serves stays.
func (s *Service) Discard(ctx context.Context, catalog, by string) error {
	c, err := s.Store.Pending(ctx, catalog)
	if err != nil {
		return err //nolint:wrapcheck // the store's error names what it was reading
	}
	_, err = s.Store.Decide(ctx, c.ID, ChangeDiscarded, by)
	return err //nolint:wrapcheck // the store's error names what it was reading
}

func (s *Service) notify(ctx context.Context, n Notice) {
	if s.Notify != nil {
		s.Notify(ctx, n)
	}
}

// Summary is a report in one paragraph.
func Summary(r Report) string {
	var parts []string
	count := func(items []ItemChange, change, noun string) {
		n := 0
		for _, it := range items {
			if it.Change == change {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s %s", n, noun, change))
		}
	}
	for _, c := range []string{Added, Changed, Removed} {
		count(r.Pages, c, "pages")
		count(r.Automations, c, "automations")
	}
	if len(r.Held) > 0 {
		parts = append(parts, fmt.Sprintf("%d held for review", len(r.Held)))
	}
	if len(r.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("%d automations skipped", len(r.Skipped)))
	}
	if len(parts) == 0 {
		return "No change."
	}
	return strings.Join(parts, ", ") + "."
}

// overlay reads the archive's libraries at the versions they name, then the
// stored ones, so an archive's templates are checked against the libraries
// shipped beside them.
type overlay struct {
	catalog string
	store   Backend
	archive *Archive
}

func (o *overlay) LibrarySource(ctx context.Context, name string, version int) (string, error) {
	catalog, lib, ok := strings.Cut(name, "/")
	if !ok || catalog != o.catalog {
		return "", scriptlib.ErrNotFound
	}
	if src, ok := o.archived(lib, version); ok {
		return src, nil
	}
	va, err := o.store.Automation(ctx, catalog, lib, version)
	if errors.Is(err, ErrNotFound) || (err == nil && va.Kind != KindLibrary) {
		return "", scriptlib.ErrNotFound
	}
	if err != nil {
		return "", err //nolint:wrapcheck // the store's error names what it was reading
	}
	return va.Source, nil
}

// archived is the source of the library version the archive carries.
func (o *overlay) archived(lib string, version int) (string, bool) {
	for _, a := range o.archive.Automations {
		if a.Name == lib && a.Version == version && scriptlib.SourceIsLibrary(a.Source) {
			return a.Source, true
		}
	}
	return "", false
}

func logWarn(ctx context.Context, msg, catalog string, err error) {
	slog.WarnContext(ctx, msg, "catalog_id", logsan.SanitizeForLog(catalog), "error", logsan.SanitizeForLog(err.Error()))
}
