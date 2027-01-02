package knowledgepage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
)

// VendorAccess is which API catalogs' vendor pages a caller may read (#2880):
// every catalog, or the listed ones. A vendor page is seen only by a caller
// whose persona reaches a trusted connection of its catalog.
type VendorAccess struct {
	All      bool
	Catalogs []string
}

// vendorScope decides, per request, which vendor pages the caller sees. It is
// one process-wide decision, installed once at startup, because every store
// instance the platform builds serves the same callers.
//
// One process-wide decision, like the outbound recorder.
var vendorScope atomic.Pointer[func(context.Context) VendorAccess]

// SetVendorScope installs the per-request decision every page read applies.
// Until one is installed, every read sees every page: with no decision there
// are no vendor pages, since the feature that writes them installs it first.
func SetVendorScope(fn func(context.Context) VendorAccess) {
	vendorScope.Store(&fn)
}

func vendorAccessFor(ctx context.Context) VendorAccess {
	fn := vendorScope.Load()
	if fn == nil || *fn == nil {
		return VendorAccess{All: true}
	}
	return (*fn)(ctx)
}

// ProjectAccess is which projects' pages a caller may read (#2892): every
// project's, or the listed ones. A project's page is read only by those who
// see the project, and changed only by those who change it: its Leads and
// Members, never a Viewer (#2991).
type ProjectAccess struct {
	All      bool
	Projects []string
	// Writes is the projects whose pages the caller changes; ignored when
	// All is set.
	Writes []string
	// Leads is the projects the caller leads; ignored when All is set.
	Leads []string
	// Person is the address of a caller who signed in with their account and asks
	// themselves, "" for a key, a tool and an automation. What is a person's alone,
	// a chat between people (#3603), is shown to nobody else.
	Person string
	// Chats is set where the portal shows the caller chats: what has to ask it for
	// General, which everyone who has them is in (#3611).
	Chats bool
	// Err is why the caller's projects could not be read. None is listed then,
	// which hides their pages and says nothing of whose they are.
	Err error
}

// projectScope decides, per request, which projects' pages the caller sees,
// installed once at startup like vendorScope.
//
// One process-wide decision, like vendorScope.
var projectScope atomic.Pointer[func(context.Context) ProjectAccess]

// OrdinaryPages keeps out the pages that are a project's epics and work items
// (#3259): a Knowledge list, a count and every knowledge search leave them out.
// They are read by id, which is how their own page and editor open them.
const OrdinaryPages = "work_kind IS NULL"

// SetProjectScope installs the per-request decision every page read applies
// to project pages. Until one is installed every read sees every page: there
// are no project pages then, since the projects feature that writes them
// installs it at startup, before the platform serves.
func SetProjectScope(fn func(context.Context) ProjectAccess) {
	projectScope.Store(&fn)
}

func projectAccessFor(ctx context.Context) ProjectAccess {
	fn := projectScope.Load()
	if fn == nil || *fn == nil {
		return ProjectAccess{All: true}
	}
	return (*fn)(ctx)
}

// Projects is which projects the caller reads, for a statement that reads
// something kept of one beside its pages.
func Projects(ctx context.Context) ProjectAccess { return projectAccessFor(ctx) }

// MayChange reports whether the caller may change a page of the project named:
// one of its Leads and Members, and anyone who writes knowledge for a page of
// no project.
func MayChange(ctx context.Context, projectID string) bool {
	if projectID == "" {
		return true
	}
	p := projectAccessFor(ctx)
	return p.All || slices.Contains(p.Writes, projectID)
}

// vendorFilter narrows a builder query to the pages the caller may read: the
// vendor pages of catalogs they reach and the pages of projects they see.
func vendorFilter(ctx context.Context, qb sq.SelectBuilder) sq.SelectBuilder {
	if a := vendorAccessFor(ctx); !a.All {
		qb = qb.Where(sq.Or{sq.Expr("vendor_catalog IS NULL"), sq.Expr("vendor_catalog = ANY(?)", pq.Array(a.Catalogs))})
	}
	if p := projectAccessFor(ctx); !p.All {
		qb = qb.Where(sq.Or{sq.Expr("project_id IS NULL"), sq.Expr("project_id = ANY(?)", pq.Array(p.Projects))})
	}
	return qb
}

// vendorPredicate is vendorFilter for a hand-written statement: the clause to
// AND in, its first placeholder $n, and its arguments. Empty when the caller
// reads every page.
func vendorPredicate(ctx context.Context, n int) (clause string, args []any) {
	if a := vendorAccessFor(ctx); !a.All {
		clause += " AND (vendor_catalog IS NULL OR vendor_catalog = ANY($" + strconv.Itoa(n+len(args)) + "))"
		args = append(args, pq.Array(a.Catalogs))
	}
	if p := projectAccessFor(ctx); !p.All {
		clause += " AND (project_id IS NULL OR project_id = ANY($" + strconv.Itoa(n+len(args)) + "))"
		args = append(args, pq.Array(p.Projects))
	}
	return clause, args
}

// ReadableJoined is vendorPredicate for a statement that reads something kept
// on a page: whether the page idColumn names is one the caller may read, or nil
// when they read every page. A null idColumn, which names no page, passes.
// idColumn is a column name the calling store writes, never caller input.
func ReadableJoined(ctx context.Context, idColumn string) sq.Sqlizer {
	qb := sq.Select("1").From("portal_knowledge_pages").Where("portal_knowledge_pages.id = " + idColumn)
	if vendorAccessFor(ctx).All && projectAccessFor(ctx).All {
		return nil
	}
	return sq.Or{sq.Expr(idColumn + " IS NULL"), sq.Expr("EXISTS (?)", vendorFilter(ctx, qb))}
}

// InOpenedProject is the projects' part of vendorPredicate for a statement that
// reads something kept on a project itself (#3597): whether the project
// idColumn names is one the caller may read, or nil when they read every
// project. A null idColumn, which names no project, passes. idColumn is a column
// name the calling store writes, never caller input.
func InOpenedProject(ctx context.Context, idColumn string) sq.Sqlizer {
	p := projectAccessFor(ctx)
	if p.All {
		return nil
	}
	return sq.Or{sq.Expr(idColumn + " IS NULL"), sq.Expr(idColumn+" = ANY(?)", pq.Array(p.Projects))}
}

// VendorAuthor is the author a vendor page's versions carry: the catalog it
// came from.
func VendorAuthor(catalog string) string { return "catalog:" + catalog }

// VendorSlug is a vendor page's slug: the catalog, then the vendor's own. The
// slash keeps it from ever being a platform or deployment page's slug.
func VendorSlug(catalog, slug string) string { return catalog + "/" + slug }

// VendorPage is one page of a vendor's archive, keyed by its slug in the
// archive.
type VendorPage struct {
	Slug    string
	Title   string
	Summary string
	Body    string
	Tags    []string
}

// VendorReconcileStats is what one vendor import did to the catalog's pages.
type VendorReconcileStats struct {
	Created []string `json:"created"`
	Updated []string `json:"updated"`
	Removed []string `json:"removed"`
}

// VendorReconciler is the store capability behind a vendor import. Only the
// postgres store holds vendor pages, so callers type-assert it.
type VendorReconciler interface {
	// ReconcileVendor makes the catalog's live vendor pages the given set: a
	// page that changed becomes a new version authored by the catalog, a new
	// page is inserted, and a page the set no longer holds leaves search and
	// fetch with its history kept. A page an administrator hid stays hidden,
	// and a slug a live page of another kind holds is left to that page.
	ReconcileVendor(ctx context.Context, catalog string, pages []VendorPage) (VendorReconcileStats, error)
	// HideVendorPage hides one vendor page; RestoreVendorPage brings it back.
	// Each reports whether it changed anything.
	HideVendorPage(ctx context.Context, catalog, slug string) (bool, error)
	RestoreVendorPage(ctx context.Context, catalog, slug string) (bool, error)
	// VendorPages lists the catalog's pages, hidden ones included.
	VendorPages(ctx context.Context, catalog string) ([]VendorPageState, error)
}

// VendorPageState is one of a catalog's vendor pages as an administrator sees
// it on the catalog page.
type VendorPageState struct {
	ID      string   `json:"id"`
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Version int      `json:"version"`
	Hidden  bool     `json:"hidden"`
	Summary string   `json:"-"`
	Body    string   `json:"-"`
	Tags    []string `json:"-"`
}

var _ VendorReconciler = (*postgresStore)(nil)

// ReconcileVendor implements VendorReconciler.
func (s *postgresStore) ReconcileVendor(ctx context.Context, catalog string, pages []VendorPage) (VendorReconcileStats, error) {
	stats := VendorReconcileStats{Created: []string{}, Updated: []string{}, Removed: []string{}}
	slugs := make([]string, 0, len(pages))
	var errs []error
	for _, vp := range pages {
		p := BuiltinPage{Slug: VendorSlug(catalog, vp.Slug), Title: vp.Title, Summary: vp.Summary, Body: vp.Body, Tags: vp.Tags}
		slugs = append(slugs, p.Slug)
		outcome, err := s.reconcileVendorPage(ctx, catalog, p)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("vendor page %q: %w", vp.Slug, err))
		case outcome == builtinCreated:
			stats.Created = append(stats.Created, vp.Slug)
		case outcome == builtinUpdated:
			stats.Updated = append(stats.Updated, vp.Slug)
		}
	}
	removed, err := s.pruneVendorPages(ctx, catalog, slugs)
	if err != nil {
		errs = append(errs, err)
	}
	stats.Removed = removed
	if joined := errors.Join(errs...); joined != nil {
		return stats, fmt.Errorf("reconciling vendor pages of %q: %w", catalog, joined)
	}
	return stats, nil
}

func (s *postgresStore) reconcileVendorPage(ctx context.Context, catalog string, p BuiltinPage) (builtinOutcome, error) {
	if p.Tags == nil {
		p.Tags = []string{}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return builtinSkipped, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success

	w, err := writeVendorPage(ctx, tx.Tx, catalog, p)
	if err != nil {
		return builtinSkipped, err
	}
	if err := tx.Commit(); err != nil {
		return builtinSkipped, fmt.Errorf("committing vendor page: %w", err)
	}
	if w.notify {
		s.index.NotifyWrite(ctx, w.pageID)
	}
	return w.outcome, nil
}

// writeVendorPage writes one vendor page in tx: the live row updated, else
// the page an administrator hid updated out of search, else a new row. A
// deployment page holding the slug wins and nothing is written.
func writeVendorPage(ctx context.Context, tx *sql.Tx, catalog string, p BuiltinPage) (builtinWrite, error) {
	origin := pageOrigin{
		author: VendorAuthor(catalog), vendor: catalog,
		updated: "Updated by the vendor", shipped: "Imported from the vendor",
	}
	live, err := lockLiveBySlug(ctx, tx, p.Slug)
	if err != nil {
		return builtinWrite{}, err
	}
	if live != nil {
		if !live.builtin {
			return builtinWrite{outcome: builtinSkipped}, nil
		}
		return updateOriginPage(ctx, tx, *live, p, origin)
	}
	hidden, err := lockHiddenVendorPage(ctx, tx, catalog, p.Slug)
	if err != nil {
		return builtinWrite{}, err
	}
	if hidden != nil {
		// A hidden page keeps taking the vendor's versions, out of search,
		// so Restore brings back what the vendor serves now rather than
		// what it served when the page was hidden.
		w, err := updateOriginPage(ctx, tx, *hidden, p, origin)
		w.notify = false
		return w, err
	}
	tagsJSON, err := json.Marshal(p.Tags)
	if err != nil {
		return builtinWrite{}, fmt.Errorf("marshaling tags: %w", err)
	}
	return insertOriginPage(ctx, tx, p, tagsJSON, origin)
}

// lockHiddenVendorPage locks the catalog's page an administrator hid under
// slug, nil when there is none.
func lockHiddenVendorPage(ctx context.Context, tx *sql.Tx, catalog, slug string) (*liveSlugRow, error) {
	const q = `SELECT id, builtin, title, summary, body, tags, current_version
		FROM portal_knowledge_pages WHERE slug = $1 AND builtin AND vendor_catalog = $2 AND deleted_at IS NOT NULL
		ORDER BY deleted_at DESC LIMIT 1 FOR UPDATE`
	var row liveSlugRow
	err := tx.QueryRowContext(ctx, q, slug, catalog).Scan(
		&row.id, &row.builtin, &row.content.title, &row.content.summary,
		&row.content.body, &row.content.tagsJSON, &row.version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no hidden page is a normal outcome, not an error
	}
	if err != nil {
		return nil, fmt.Errorf("locking hidden vendor page: %w", err)
	}
	return &row, nil
}

// pruneVendorPages retires the catalog's live pages the archive no longer
// holds, releasing the slug as a release's prune does, so the page leaves
// search and fetch and comes back as a new page if the vendor ships it again.
func (s *postgresStore) pruneVendorPages(ctx context.Context, catalog string, kept []string) ([]string, error) {
	const q = `UPDATE portal_knowledge_pages SET deleted_at = NOW(), updated_at = NOW(), slug = NULL
		WHERE builtin AND vendor_catalog = $1 AND deleted_at IS NULL AND (slug IS NULL OR slug <> ALL($2))
		RETURNING title`
	rows, err := s.db.QueryContext(ctx, q, catalog, pq.Array(kept))
	if err != nil {
		return nil, fmt.Errorf("removing vendor pages: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	removed := []string{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, fmt.Errorf("reading a removed vendor page: %w", err)
		}
		removed = append(removed, title)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("removing vendor pages: %w", err)
	}
	return removed, nil
}

// HideVendorPage implements VendorReconciler: the hide tombstone keeps the
// slug, so the next import leaves it hidden.
func (s *postgresStore) HideVendorPage(ctx context.Context, catalog, slug string) (bool, error) {
	const q = `UPDATE portal_knowledge_pages SET deleted_at = NOW(), updated_at = NOW()
		WHERE builtin AND vendor_catalog = $1 AND slug = $2 AND deleted_at IS NULL`
	return s.execChanged(ctx, "hiding", q, catalog, VendorSlug(catalog, slug))
}

// RestoreVendorPage implements VendorReconciler.
func (s *postgresStore) RestoreVendorPage(ctx context.Context, catalog, slug string) (bool, error) {
	const q = `UPDATE portal_knowledge_pages t SET deleted_at = NULL, updated_at = NOW()
		WHERE t.builtin AND t.vendor_catalog = $1 AND t.slug = $2 AND t.deleted_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM portal_knowledge_pages l WHERE l.slug = t.slug AND l.deleted_at IS NULL)`
	return s.execChanged(ctx, "restoring", q, catalog, VendorSlug(catalog, slug))
}

func (s *postgresStore) execChanged(ctx context.Context, what, q string, args ...any) (bool, error) {
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("vendor page %s: %w", what, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("vendor page %s: %w", what, err)
	}
	return n > 0, nil
}

// VendorPages implements VendorReconciler: the live pages and the hidden ones
// still holding their slug, in slug order.
func (s *postgresStore) VendorPages(ctx context.Context, catalog string) ([]VendorPageState, error) {
	const q = `SELECT id, slug, title, current_version, deleted_at IS NOT NULL, summary, body, tags
		FROM portal_knowledge_pages WHERE builtin AND vendor_catalog = $1 AND slug IS NOT NULL
		ORDER BY slug`
	rows, err := s.db.QueryContext(ctx, q, catalog)
	if err != nil {
		return nil, fmt.Errorf("listing vendor pages: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []VendorPageState{}
	prefix := VendorSlug(catalog, "")
	for rows.Next() {
		var p VendorPageState
		var tags []byte
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Version, &p.Hidden, &p.Summary, &p.Body, &tags); err != nil {
			return nil, fmt.Errorf("reading a vendor page: %w", err)
		}
		if err := unmarshalTags(tags, &p.Tags); err != nil {
			return nil, err
		}
		if len(p.Slug) > len(prefix) {
			p.Slug = p.Slug[len(prefix):]
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing vendor pages: %w", err)
	}
	return out, nil
}

// pageOrigin is who writes a page that is not a person's: a platform release,
// or a catalog's vendor. It is the author, the catalog, and the change
// summaries the page's versions carry.
type pageOrigin struct {
	author  string
	vendor  string
	updated string
	shipped string
}

// releaseOrigin is a platform release.
var releaseOrigin = pageOrigin{author: builtinAuthor, updated: "Updated by platform release", shipped: "Shipped with platform release"}

func nullIfEmpty(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
