package knowledgepage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

// NewID returns a unique id for a knowledge page ("kp_<uuid>").
func NewID() string { return "kp_" + uuid.New().String() }

// NewVersionID returns a unique id for a page version ("kpv_<uuid>").
func NewVersionID() string { return "kpv_" + uuid.New().String() }

// Page is a canonical unit of business/domain knowledge: a markdown
// page in the platform's internal knowledge store (the sibling of the catalog). It
// is org-shared, not owner-scoped: every caller can read it, and personas with
// apply_knowledge access edit it. The markdown body is stored inline (not in S3)
// so page CONTENT is directly embeddable and full-text searchable.
type Page struct {
	ID             string   `json:"id" example:"kp_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Slug           string   `json:"slug,omitempty" example:"fiscal-calendar"`
	Title          string   `json:"title" example:"Fiscal Calendar"`
	Summary        string   `json:"summary,omitempty" example:"How the company defines fiscal quarters."`
	Body           string   `json:"body" example:"# Fiscal Calendar\n\nQ1 begins..."`
	Tags           []string `json:"tags"`
	CreatedBy      string   `json:"created_by,omitempty" example:"alice@example.com"`
	CreatedEmail   string   `json:"created_email,omitempty" example:"alice@example.com"`
	UpdatedBy      string   `json:"updated_by,omitempty" example:"bob@example.com"`
	CurrentVersion int      `json:"current_version" example:"3"`
	// Builtin marks a page the platform ships in its binary and reconciles at
	// startup (#1390). Content edits are refused (ErrBuiltinReadOnly) because
	// the next release would overwrite them; SoftDelete stays available and is
	// the operator's way to hide the page — the reconcile respects the
	// tombstone instead of resurrecting it.
	Builtin bool `json:"builtin,omitempty"`
	// VendorCatalog names the API catalog whose vendor wrote the page (#2880).
	// Such a page is also Builtin: read-only, hidden rather than deleted.
	VendorCatalog string `json:"vendor_catalog,omitempty" example:"vectorline"`
	// Vendor is the vendor's name its archive gives, else the catalog's id.
	Vendor string `json:"vendor,omitempty" example:"Vectorline"`
	// ProjectID names the project that owns the page (#2892): only those
	// who see the project read it. ParentPageID places it under another of
	// the project's pages.
	ProjectID    string     `json:"project_id,omitempty" example:"prj_7c1f..."`
	ParentPageID string     `json:"parent_page_id,omitempty" example:"kp_51b2..."`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty"`
}

// Version records a single saved version of a page's content. The
// body is stored inline (pages are text-first and bounded), unlike asset
// versions which reference S3 keys.
type Version struct {
	ID            string    `json:"id" example:"kpv_01HK7R9A"`
	PageID        string    `json:"page_id" example:"kp_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Version       int       `json:"version" example:"2"`
	Title         string    `json:"title" example:"Fiscal Calendar"`
	Summary       string    `json:"summary,omitempty"`
	Body          string    `json:"body"`
	Tags          []string  `json:"tags"`
	CreatedBy     string    `json:"created_by,omitempty" example:"bob@example.com"`
	ChangeSummary string    `json:"change_summary,omitempty" example:"Clarified Q1 start"`
	CreatedAt     time.Time `json:"created_at"`
}

// Filter narrows a knowledge page listing. Tag filters to pages
// carrying the tag; Query is a substring match on title for the browse UI. Only
// non-deleted pages are ever returned.
type Filter struct {
	// ProjectID lists one project's pages (#2892).
	ProjectID string
	Tag       string
	Query     string
	Limit     int
	Offset    int
}

// Update carries the editable fields of a page. A nil pointer means
// "leave unchanged"; a non-nil pointer (including empty string) sets the field.
// Whenever Title, Body, or Tags change, the store clears the embedding columns and
// enqueues the page's own index job, so the new content is re-embedded off the
// request path within one embed rather than on the reconciler's next sweep.
type Update struct {
	Slug          *string
	Title         *string
	Summary       *string
	Body          *string
	Tags          *[]string
	UpdatedBy     string
	ChangeSummary string
	// BaseVersion, when not 0, is the version the update was made against: one
	// that has moved past it is refused with ErrVersionMoved.
	BaseVersion int
}

// ErrVersionMoved is returned by Update for a page saved since the version the
// update was made against.
var ErrVersionMoved = errors.New("knowledge page was changed by another save")

// Store persists and queries canonical knowledge pages.
type Store interface {
	Insert(ctx context.Context, page Page) error
	Get(ctx context.Context, id string) (*Page, error)
	GetBySlug(ctx context.Context, slug string) (*Page, error)
	List(ctx context.Context, filter Filter) ([]Page, int, error)
	Update(ctx context.Context, id string, updates Update) error
	SoftDelete(ctx context.Context, id string) error
	ListVersions(ctx context.Context, pageID string, limit, offset int) ([]Version, int, error)
	GetVersion(ctx context.Context, pageID string, version int) (*Version, error)
	// Entity references (#664): the entities a page provides knowledge about.
	ListEntityRefs(ctx context.Context, pageID string) ([]EntityRef, error)
	// ValidateRefTargets checks each FK-backed reference target exists, so a
	// citation to a missing entity is rejected before the page is written (#690).
	ValidateRefTargets(ctx context.Context, refs []EntityRef) error
	// FilterExistingRefTargets returns the subset of refs whose target exists,
	// dropping stale references carried from a source insight (#690).
	FilterExistingRefTargets(ctx context.Context, refs []EntityRef) ([]EntityRef, error)
	AddEntityRefs(ctx context.Context, pageID string, refs []EntityRef) error
	ReplaceEntityRefs(ctx context.Context, pageID string, refs []EntityRef) error
	ReplaceEntityRefsBySource(ctx context.Context, pageID, source string, refs []EntityRef) error
	// ListPagesReferencing is the reverse lookup: the pages that reference a target.
	ListPagesReferencing(ctx context.Context, ref EntityRef) ([]PageRef, error)
}

// ErrNotFound is returned when a page id/slug does not resolve to a
// live page.
var ErrNotFound = errors.New("knowledge page not found")

// ErrSlugTaken is returned by Insert and Update when another live page has the
// slug, which may be one that the caller cannot open.
var ErrSlugTaken = errors.New("another knowledge page has this slug already; choose another one")

// slugIndex keeps two live pages from having one slug.
const slugIndex = "idx_portal_knowledge_pages_slug"

func asSlugTaken(err error) error {
	if pg, ok := errors.AsType[*pq.Error](err); ok && pg.Constraint == slugIndex {
		return ErrSlugTaken
	}
	return err
}

// ErrBuiltinReadOnly is returned by Update for a page carrying the builtin
// marker: its content is the platform's own documentation, owned by the
// release and reconciled at startup, so an edit would be overwritten by the
// next start. Hide the page (SoftDelete) and write your own instead.
var ErrBuiltinReadOnly = errors.New("knowledge page is built-in platform documentation and read-only; hide it and create your own page instead")

// ErrProjectReadOnly is returned by Update and SoftDelete for a page of a
// project the caller only reads: a project's pages are changed by its Leads
// and Members (#2991).
var ErrProjectReadOnly = errors.New("this page belongs to a project, whose pages are changed by its Leads and Members")

// ErrWorkPage refuses a knowledge-page write to an epic or a work item, whose
// title, text and life are changed only through the project's work, where its
// version, its checks and its history are kept (#3259). It wraps
// ErrProjectReadOnly, so every surface answers it as a page it may not change.
var ErrWorkPage = fmt.Errorf("this page is an epic or a work item: change it on its project's Work tab or with manage_project work_update: %w", ErrProjectReadOnly)

// IndexText composes the text a page is embedded and lexically
// indexed on: its title, body, and tags. The indexjobs knowledge-pages consumer
// and the request-path search MUST agree on this composition so a stored
// embedding lives in the same space as the query; portal_knowledge_page_fts
// (migration 000070) composes the same corpus from the same columns. Empty
// fields are skipped so a sparse page does not pad the text.
func IndexText(title, body string, tags []string) string {
	parts := make([]string, 0, 3)
	if title != "" {
		parts = append(parts, title)
	}
	if body != "" {
		parts = append(parts, body)
	}
	if len(tags) > 0 {
		parts = append(parts, strings.Join(tags, " "))
	}
	return strings.Join(parts, "\n")
}

// pageColumns is the projection every page read uses, in
// scanPage order so the scan cannot drift from the query.
const pageColumns = `id, COALESCE(slug, ''), title, summary, body, tags, ` +
	`created_by, created_email, updated_by, current_version, builtin, COALESCE(vendor_catalog, ''), ` +
	`COALESCE((SELECT NULLIF(k.vendor_name, '') FROM api_catalog_knowledge k WHERE k.catalog_id = vendor_catalog), vendor_catalog, ''), ` +
	`created_at, updated_at, deleted_at, COALESCE(project_id, ''), COALESCE(parent_page_id, '')`

type postgresStore struct {
	db sharedtx.DB
	// index receives a write-path index-job enqueue after a page write
	// commits, so a new or edited page enters ranked search in roughly the
	// time one embed takes rather than on the reconciler's next sweep
	// (#1256). Nil when no queue is wired, which leaves the reconciler as
	// the only path; every call on it is nil-safe.
	index *indexjobs.Producer
}

// NewPostgresStore creates a PostgreSQL knowledge page store. Pass
// indexjobs.WithProducer to have page writes enqueue their own index job;
// without it, pages are indexed on the reconciler's next sweep.
func NewPostgresStore(db *sql.DB, opts ...indexjobs.StoreOption) Store {
	return buildStore(db, opts)
}

// buildStore is the shared constructor behind NewPostgresStore and
// NewPostgresStoreSearcher, so both entry points resolve options identically.
func buildStore(db *sql.DB, opts []indexjobs.StoreOption) *postgresStore {
	resolved := indexjobs.ResolveStoreOptions(opts)
	return &postgresStore{db: sharedtx.Over(db), index: resolved.Producer}
}

// StoreSearcher is a Store that also ranks pages by relevance (Searcher) and by
// pure cosine for the dedup gate (DuplicateProber). The postgres store implements
// all three; the knowledge apply path needs them to write a page and run the
// create-time duplicate probe (#705), so it takes this combined capability rather
// than asserting the optional interfaces off a bare Store at runtime.
type StoreSearcher interface {
	Store
	Searcher
	DuplicateProber
}

// NewPostgresStoreSearcher is NewPostgresStore typed as a StoreSearcher, for the
// apply path which needs Search (the dedup gate) alongside the write methods.
func NewPostgresStoreSearcher(db *sql.DB, opts ...indexjobs.StoreOption) StoreSearcher {
	return buildStore(db, opts)
}

// Compile-time checks.
var (
	_ Store    = (*postgresStore)(nil)
	_ Searcher = (*postgresStore)(nil)
)

// Insert creates a page at version 1 and snapshots that initial version, in one
// transaction. The embedding columns are left NULL and the page's index job is
// enqueued once the transaction commits, so a new page becomes searchable in
// roughly the time one embed takes.
func (s *postgresStore) Insert(ctx context.Context, page Page) error {
	if page.Tags == nil {
		page.Tags = []string{}
	}
	tags, err := json.Marshal(page.Tags)
	if err != nil {
		return fmt.Errorf("marshaling tags: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success

	const insertPage = `
		INSERT INTO portal_knowledge_pages
		(id, slug, title, summary, body, tags, created_by, created_email, updated_by, current_version, project_id, parent_page_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1, NULLIF($10, ''), NULLIF($11, ''))`
	if _, err := tx.ExecContext(ctx, insertPage,
		page.ID, nullableSlug(page.Slug), page.Title, page.Summary, page.Body, tags,
		page.CreatedBy, page.CreatedEmail, page.CreatedBy, page.ProjectID, page.ParentPageID,
	); err != nil {
		return fmt.Errorf("inserting knowledge page: %w", asSlugTaken(err))
	}

	if err := insertPageVersion(ctx, tx.Tx, pageVersionRow{
		pageID:        page.ID,
		version:       1,
		content:       pageContent{title: page.Title, summary: page.Summary, body: page.Body, tagsJSON: tags},
		createdBy:     page.CreatedBy,
		changeSummary: "Initial version",
	}); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing knowledge page insert: %w", err)
	}
	// After the commit, not inside the transaction: a job enqueued before the
	// commit could be claimed while the page still holds its pre-write text, and
	// the worker would then stamp that snapshot as current.
	s.db.AfterCommit(ctx, func() { s.index.NotifyWrite(ctx, page.ID) })
	return nil
}

// Get returns a page by id (including a soft-deleted one, so callers can inspect
// it); use the DeletedAt field to tell. Returns ErrNotFound when no
// row exists.
func (s *postgresStore) Get(ctx context.Context, id string) (*Page, error) {
	query, args, err := vendorFilter(ctx, psq.Select(pageColumns).
		From("portal_knowledge_pages").Where(sq.Eq{"id": id})).ToSql()
	if err != nil {
		return nil, fmt.Errorf("building get query: %w", err)
	}
	page, err := scanPage(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying knowledge page: %w", err)
	}
	return page, nil
}

// GetBySlug returns the live page for a slug, or ErrNotFound. Used
// by apply_knowledge promotion to find-or-create by topic.
func (s *postgresStore) GetBySlug(ctx context.Context, slug string) (*Page, error) {
	query, args, err := vendorFilter(ctx, psq.Select(pageColumns).
		From("portal_knowledge_pages").
		Where(sq.Eq{"slug": slug}).Where("deleted_at IS NULL")).ToSql()
	if err != nil {
		return nil, fmt.Errorf("building get-by-slug query: %w", err)
	}
	page, err := scanPage(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying knowledge page by slug: %w", err)
	}
	return page, nil
}

// List returns non-deleted pages matching the filter, plus the total count
// (for pagination). Ordered by most-recently-updated, with the unique id as a
// tiebreaker so the order is a deterministic TOTAL order: pages that share an
// updated_at timestamp (e.g. a bulk import) keep a stable relative position across
// separate paginated queries, so an offset/limit sweep neither skips nor
// double-returns a page.
func (s *postgresStore) List(ctx context.Context, filter Filter) ([]Page, int, error) {
	total, err := s.countPages(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	qb := vendorFilter(ctx, applyFilter(psq.Select(pageColumns).From("portal_knowledge_pages"), filter)).
		Where("deleted_at IS NULL").Where(OrdinaryPages).
		OrderBy("updated_at DESC", "id ASC").
		Limit(uint64(clampSearchLimit(filter.Limit))) // #nosec G115 -- clampSearchLimit bounds to [1, MaxHonoredLimit]
	if filter.Offset > 0 {
		qb = qb.Offset(uint64(filter.Offset)) // #nosec G115 -- offset guarded > 0
	}
	query, args, err := qb.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building list query: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, query, args...) // #nosec G701 -- builder-generated query
	if err != nil {
		return nil, 0, fmt.Errorf("listing knowledge pages: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var pages []Page
	for rows.Next() {
		page, err := scanPage(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning knowledge page row: %w", err)
		}
		pages = append(pages, *page)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating knowledge page rows: %w", err)
	}
	return pages, total, nil
}

func (s *postgresStore) countPages(ctx context.Context, filter Filter) (int, error) {
	qb := vendorFilter(ctx, applyFilter(psq.Select("COUNT(*)").From("portal_knowledge_pages"), filter)).
		Where("deleted_at IS NULL").Where(OrdinaryPages)
	query, args, err := qb.ToSql()
	if err != nil {
		return 0, fmt.Errorf("building count query: %w", err)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("counting knowledge pages: %w", err)
	}
	return total, nil
}

// Update applies the changed fields, snapshots the new content as the next
// version, and (when the indexed text changes) clears the embedding and enqueues
// the page's re-embed. The writes are one transaction; the enqueue follows its
// commit. Returns ErrNotFound if the page is missing or already deleted.
func (s *postgresStore) Update(ctx context.Context, id string, updates Update) error { //nolint:revive // interface impl
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success

	locked, err := lockPageContent(ctx, tx.Tx, id)
	if err != nil {
		return err
	}
	// Refused under the same row lock the write would take, so the check and
	// the write cannot interleave with a concurrent reconcile. Every content
	// write path (portal handler, apply_knowledge promotion, rollback) funnels
	// through Update, which makes this the one enforcement point; the startup
	// reconcile writes builtin rows through its own path (builtin.go).
	if locked.builtin {
		return ErrBuiltinReadOnly
	}
	if locked.work {
		return ErrWorkPage
	}
	if !MayChange(ctx, locked.project) {
		return ErrProjectReadOnly
	}
	if updates.BaseVersion != 0 && updates.BaseVersion != locked.version {
		return ErrVersionMoved
	}
	if err := basedon.Check(ctx, strconv.Itoa(locked.version), locked.by, locked.at); err != nil {
		return err
	}
	cur := locked.content
	indexedChanged, err := cur.merge(updates)
	if err != nil {
		return err
	}
	nextVersion := locked.version + 1

	if err := applyPageUpdate(ctx, tx.Tx, pageUpdateRow{
		id: id, content: cur, slug: updates.Slug, updatedBy: updates.UpdatedBy,
		nextVersion: nextVersion, indexedChanged: indexedChanged,
	}); err != nil {
		return err
	}
	if err := insertPageVersion(ctx, tx.Tx, pageVersionRow{
		pageID: id, version: nextVersion, content: cur,
		createdBy: updates.UpdatedBy, changeSummary: updates.ChangeSummary,
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing knowledge page update: %w", err)
	}
	// Only when the indexed text moved: that is the same condition under which
	// the update cleared the page's index marker, so the enqueue and the
	// invalidation cannot disagree about which edits owe a re-embed.
	if indexedChanged {
		s.db.AfterCommit(ctx, func() { s.index.NotifyWrite(ctx, id) })
	}
	return nil
}

// lockedPage is what lockPageContent read under the row lock: the page's
// current content, its version, and its builtin marker.
type lockedPage struct {
	content pageContent
	version int
	builtin bool
	project string
	work    bool
	// by and at are who made the version, and when.
	by string
	at time.Time
}

// lockPageContent locks the live page row FOR UPDATE and returns its current
// content, version, and builtin marker. Returns ErrNotFound when the page is
// missing or already deleted.
func lockPageContent(ctx context.Context, tx *sql.Tx, id string) (lockedPage, error) {
	const lockQuery = `SELECT title, summary, body, tags, current_version, builtin, COALESCE(project_id, ''), work_kind IS NOT NULL, updated_by, updated_at
		FROM portal_knowledge_pages WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`
	var lp lockedPage
	err := tx.QueryRowContext(ctx, lockQuery, id).Scan(
		&lp.content.title, &lp.content.summary, &lp.content.body, &lp.content.tagsJSON, &lp.version, &lp.builtin, &lp.project, &lp.work, &lp.by, &lp.at)
	if errors.Is(err, sql.ErrNoRows) {
		return lp, ErrNotFound
	}
	if err != nil {
		return lp, fmt.Errorf("locking knowledge page: %w", err)
	}
	if err := unmarshalTags(lp.content.tagsJSON, &lp.content.tags); err != nil {
		return lp, err
	}
	return lp, nil
}

// pageUpdateRow carries the merged fields applyPageUpdate writes back.
type pageUpdateRow struct {
	id             string
	content        pageContent
	slug           *string
	updatedBy      string
	nextVersion    int
	indexedChanged bool
}

// applyPageUpdate writes the merged content back to the page row and, when the
// indexed text changed, drops the page's embedding chunks and clears the
// set-level index marker so the page owes a fresh chunk set (which the caller's
// post-commit enqueue hands straight to the worker). Deleting the chunks in the
// SAME transaction as the content change is what keeps a stale vector from
// outliving the text it was computed from: until the re-embed lands the page
// ranks lexically, never semantically on its old content (#1242).
func applyPageUpdate(ctx context.Context, tx *sql.Tx, u pageUpdateRow) error {
	setQB := psq.Update("portal_knowledge_pages").
		Set("title", u.content.title).Set("summary", u.content.summary).Set("body", u.content.body).Set("tags", u.content.tagsJSON).
		Set("updated_by", u.updatedBy).Set("current_version", u.nextVersion).Set("updated_at", sq.Expr("NOW()"))
	if u.slug != nil {
		setQB = setQB.Set("slug", nullableSlug(*u.slug))
	}
	if u.indexedChanged {
		setQB = setQB.Set("embedding_model", "")
	}
	query, args, err := setQB.Where(sq.Eq{"id": u.id}).ToSql()
	if err != nil {
		return fmt.Errorf("building update query: %w", err)
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil { // #nosec G701 -- builder-generated query
		return fmt.Errorf("updating knowledge page: %w", asSlugTaken(err))
	}
	if !u.indexedChanged {
		return nil
	}
	const dropChunks = `DELETE FROM portal_knowledge_page_embedding_chunks WHERE page_id = $1`
	if _, err := tx.ExecContext(ctx, dropChunks, u.id); err != nil {
		return fmt.Errorf("clearing knowledge page embedding chunks: %w", err)
	}
	return nil
}

// pageContent is the mutable, per-version content of a knowledge page.
type pageContent struct {
	title, summary, body string
	tags                 []string
	tagsJSON             []byte
}

// merge applies the update onto the current content, re-marshals tags, and
// reports whether the indexed text (title/body/tags) changed (the signal to
// re-embed).
func (c *pageContent) merge(u Update) (bool, error) {
	indexedChanged := false
	if u.Title != nil && *u.Title != c.title {
		c.title, indexedChanged = *u.Title, true
	}
	if u.Body != nil && *u.Body != c.body {
		c.body, indexedChanged = *u.Body, true
	}
	if u.Tags != nil {
		c.tags, indexedChanged = *u.Tags, true
	}
	if u.Summary != nil {
		c.summary = *u.Summary
	}
	if c.tags == nil {
		c.tags = []string{}
	}
	tagsJSON, err := json.Marshal(c.tags)
	if err != nil {
		return false, fmt.Errorf("marshaling tags: %w", err)
	}
	c.tagsJSON = tagsJSON
	return indexedChanged, nil
}

// pageVersionRow carries the fields of one version snapshot.
type pageVersionRow struct {
	pageID        string
	version       int
	content       pageContent
	createdBy     string
	changeSummary string
}

// SoftDelete marks a page deleted. It stays in the version history but leaves
// search (deleted_at IS NULL) immediately. Returns ErrNotFound when
// no live row matches.
func (s *postgresStore) SoftDelete(ctx context.Context, id string) error {
	var (
		projectID string
		work      bool
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(project_id, ''), work_kind IS NOT NULL FROM portal_knowledge_pages WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&projectID, &work)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("reading knowledge page: %w", err)
	}
	if !MayChange(ctx, projectID) {
		return ErrProjectReadOnly
	}
	if work {
		return ErrWorkPage
	}
	// A page's project never changes, so the row read above is the row
	// deleted here; the predicate holds the two to one project regardless.
	const q = `UPDATE portal_knowledge_pages SET deleted_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND COALESCE(project_id, '') = $2`
	res, err := s.db.ExecContext(ctx, q, id, projectID)
	if err != nil {
		return fmt.Errorf("deleting knowledge page: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("knowledge page delete rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// versionsOf narrows qb to a page's versions, none for a page the caller may
// not read: an earlier text is no more open than the page is.
func versionsOf(ctx context.Context, qb sq.SelectBuilder, pageID string) sq.SelectBuilder {
	qb = qb.From("portal_knowledge_page_versions").Where(sq.Eq{"page_id": pageID})
	if readable := ReadableJoined(ctx, "portal_knowledge_page_versions.page_id"); readable != nil {
		qb = qb.Where(readable)
	}
	return qb
}

// notDeleted leaves out the versions of a deleted page.
const notDeleted = "EXISTS (SELECT 1 FROM portal_knowledge_pages live WHERE live.id = page_id AND live.deleted_at IS NULL)"

// ListVersions returns a page's version history (newest first) and the total
// count, nothing of a deleted page.
func (s *postgresStore) ListVersions(ctx context.Context, pageID string, limit, offset int) ([]Version, int, error) {
	query, args, err := versionsOf(ctx, psq.Select("COUNT(*)"), pageID).Where(notDeleted).ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building versions count: %w", err)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting knowledge page versions: %w", err)
	}

	qb := versionsOf(ctx, psq.Select("id, page_id, version, title, summary, body, tags, created_by, change_summary, created_at"), pageID).
		Where(notDeleted).OrderBy("version DESC").
		Limit(uint64(clampSearchLimit(limit))) // #nosec G115 -- clampSearchLimit bounds to [1, MaxHonoredLimit]
	if offset > 0 {
		qb = qb.Offset(uint64(offset)) // #nosec G115 -- offset guarded > 0
	}
	query, args, err = qb.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building versions query: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, query, args...) // #nosec G701 -- builder-generated query
	if err != nil {
		return nil, 0, fmt.Errorf("listing knowledge page versions: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var versions []Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, 0, err
		}
		versions = append(versions, *v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating knowledge page versions: %w", err)
	}
	return versions, total, nil
}

// GetVersion returns a single historical version of a page.
func (s *postgresStore) GetVersion(ctx context.Context, pageID string, version int) (*Version, error) {
	query, args, err := versionsOf(ctx, psq.Select("id, page_id, version, title, summary, body, tags, created_by, change_summary, created_at"), pageID).
		Where(sq.Eq{"version": version}).ToSql()
	if err != nil {
		return nil, fmt.Errorf("building get-version query: %w", err)
	}
	v, err := scanVersion(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("querying knowledge page version: %w", err)
	}
	return v, nil
}

// insertPageVersion snapshots one version row inside an open transaction.
func insertPageVersion(ctx context.Context, tx *sql.Tx, v pageVersionRow) error {
	const q = `INSERT INTO portal_knowledge_page_versions
		(id, page_id, version, title, summary, body, tags, created_by, change_summary, by_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	if _, err := tx.ExecContext(ctx, q,
		NewVersionID(), v.pageID, v.version, v.content.title, v.content.summary,
		v.content.body, v.content.tagsJSON, v.createdBy, v.changeSummary, producedby.ByAgent(ctx),
	); err != nil {
		return fmt.Errorf("inserting knowledge page version: %w", err)
	}
	return nil
}

// applyFilter adds the tag/query predicates shared by List and count.
func applyFilter(qb sq.SelectBuilder, filter Filter) sq.SelectBuilder {
	if filter.ProjectID != "" {
		qb = qb.Where(sq.Eq{"project_id": filter.ProjectID})
	}
	if filter.Tag != "" {
		tagJSON, _ := json.Marshal([]string{filter.Tag})
		qb = qb.Where(sq.Expr("tags @> ?::jsonb", tagJSON))
	}
	if filter.Query != "" {
		qb = qb.Where(sq.Expr("title ILIKE ?", "%"+filter.Query+"%"))
	}
	return qb
}

// scanDest returns the scan targets for a page row in
// pageColumns order, so the base read and the ranked-search read share
// one projection and cannot drift.
func scanDest(page *Page, tagsJSON *[]byte, deletedAt *sql.NullTime) []any {
	return []any{
		&page.ID, &page.Slug, &page.Title, &page.Summary, &page.Body, tagsJSON,
		&page.CreatedBy, &page.CreatedEmail, &page.UpdatedBy, &page.CurrentVersion,
		&page.Builtin, &page.VendorCatalog, &page.Vendor, &page.CreatedAt, &page.UpdatedAt, deletedAt,
		&page.ProjectID, &page.ParentPageID,
	}
}

// finishScannedPage applies the post-scan fixups (deleted_at, tags) shared by
// the base read and the ranked-search read.
func finishScannedPage(page *Page, tagsJSON []byte, deletedAt sql.NullTime) error {
	if deletedAt.Valid {
		page.DeletedAt = &deletedAt.Time
	}
	return unmarshalTags(tagsJSON, &page.Tags)
}

// scanPage scans one page row in pageColumns order.
func scanPage(row interface{ Scan(...any) error }) (*Page, error) {
	var (
		page      Page
		tagsJSON  []byte
		deletedAt sql.NullTime
	)
	if err := row.Scan(scanDest(&page, &tagsJSON, &deletedAt)...); err != nil {
		return nil, fmt.Errorf("scanning knowledge page: %w", err)
	}
	if err := finishScannedPage(&page, tagsJSON, deletedAt); err != nil {
		return nil, err
	}
	return &page, nil
}

func scanVersion(row interface{ Scan(...any) error }) (*Version, error) {
	var (
		v        Version
		tagsJSON []byte
	)
	if err := row.Scan(
		&v.ID, &v.PageID, &v.Version, &v.Title, &v.Summary, &v.Body, &tagsJSON, &v.CreatedBy, &v.ChangeSummary, &v.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("scanning knowledge page version: %w", err)
	}
	if err := unmarshalTags(tagsJSON, &v.Tags); err != nil {
		return nil, err
	}
	return &v, nil
}

// unmarshalTags decodes a JSONB tags array into a non-nil slice so the JSON
// surface and templates never see a null tags field.
func unmarshalTags(data []byte, out *[]string) error {
	if len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("unmarshaling tags: %w", err)
		}
	}
	if *out == nil {
		*out = []string{}
	}
	return nil
}

// nullableSlug maps an empty slug to SQL NULL so the partial unique index does
// not collide multiple slug-less pages.
func nullableSlug(slug string) any {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil
	}
	return slug
}
