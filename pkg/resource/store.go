package resource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/thumbdue/filetiles"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

// Store persists and queries resource metadata.
type Store interface {
	Insert(ctx context.Context, r Resource) error
	Get(ctx context.Context, id string) (*Resource, error)
	// GetByIDs returns the resources among ids that exist, keyed by id. An id
	// with no row is simply absent: the caller is reading a set of references
	// and a missing one is an answer, not a failure.
	//
	// It is the read a listing over records that POINT AT resources needs, so
	// a page costs one query rather than one per row.
	GetByIDs(ctx context.Context, ids []string) (map[string]*Resource, error)
	GetByURI(ctx context.Context, uri string) (*Resource, error)
	List(ctx context.Context, filter Filter) ([]Resource, int, error)
	// Folders returns every folder holding a resource the filter admits, with
	// the exact number filed under each at every depth.
	//
	// It exists because a folder is derived from the paths in use rather than
	// stored, and the portal used to derive it in the browser from the paged
	// listing: drawing four folder names cost a fetch of the whole library, the
	// counts read "25+" until the last page arrived, and the root offered a
	// Load-more control over rows it never displayed (#1555). One grouped query
	// answers it exactly and in one round trip.
	Folders(ctx context.Context, filter Filter) ([]Folder, error)
	// SetThumbnail records a capture: the object it was stored under and the
	// moment it was taken.
	//
	// It is not an Update. Update bumps updated_at and drops the stored
	// embedding, and a capture must do neither: bumping the timestamp would
	// mark the capture that just landed as older than the row it came from,
	// which is the definition of pending, so every capture would queue itself
	// again forever (#1554).
	SetThumbnail(ctx context.Context, id string, t ThumbnailCapture) error
	// ClearThumbnail forgets a tile and any failure recorded against it, which
	// is how a tile is asked to be drawn again.
	ClearThumbnail(ctx context.Context, id, variant string) error
	// Tags returns the distinct tags carried by the resources the filter
	// admits, so the tag facet offers what the library holds rather than what
	// one page of it happened to carry.
	Tags(ctx context.Context, filter Filter) ([]string, error)
	Update(ctx context.Context, id string, u Update) error
	// Move refiles resources, rewriting the four columns that say where each one
	// lives -- scope, scope_id, path and uri -- and recording the URI each used
	// to answer to so an already-written citation keeps resolving.
	//
	// It is separate from Update because it is not a metadata edit: it changes
	// who can see the file, it changes the resource's address, and the address
	// is UNIQUE, so it is the one write on this table that another resource can
	// refuse. A caller must be prepared for ErrURIConflict.
	//
	// It takes a batch because renaming a folder is one relocation per resource
	// beneath it and a half-renamed folder is not a state anyone should be able
	// to observe (#1529). Every element commits or none does, which is also what
	// makes the batch refusable as a whole.
	//
	// The blob is not touched. The S3 key embeds the scope only because
	// BuildS3Key composed it at creation; nothing re-derives it on read, so the
	// object stays where it is and the row keeps pointing at it.
	Move(ctx context.Context, moves []Move) error
	Delete(ctx context.Context, id string) error
}

// ErrURIConflict is returned by Move when the target library already holds a
// resource at the URI the moved resource would take. The caller names the
// collision from its own read; this is the store's report of the constraint
// the database enforced, which is what closes the gap between that read and
// the write.
var ErrURIConflict = errors.New("a resource already occupies that URI")

// ErrNoSuchResource marks a lookup that resolved to nothing the caller may see:
// the resource does not exist, or it exists in a scope they cannot reach. The
// two are deliberately one answer, because a caller who should not learn the
// resource exists must not be able to tell them apart.
//
// It lives here, in the domain package, rather than beside the writer that
// returns it, because the tool surface reads it: manage_resource answers a
// reference that names nothing as an absent file rather than as a failed call
// (#1690), and it makes that distinction without depending on which writer
// implementation is bound behind the interface. A read that FAILED is a
// different error and stays one.
var ErrNoSuchResource = errors.New("no such managed resource")

// IsNotFound reports whether an error from a Store read means the resource does
// not exist, as opposed to the read having failed.
//
// The Postgres store surfaces a missing row as a wrapped sql.ErrNoRows rather
// than as (nil, nil), so a caller that must distinguish "deleted" from "the
// database is down" cannot do it by nil-checking the result. Getting that
// distinction wrong is not cosmetic: a prompt attachment whose resource was
// deleted has to degrade to a flagged broken link, while a failed read has to
// fail closed.
func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

// S3Client abstracts blob storage operations for resources.
//
// There are two writes because there are two kinds of object. PutObjectStream
// carries a file somebody uploaded: it hands the bytes to the multipart
// uploader as they arrive, so neither the platform nor the storage backend
// ever sees the object whole, and it reports the size it wrote, which for a
// streamed body is the only place that number exists (#1631). PutObject
// carries an object the platform generated and is already holding -- a
// thumbnail -- where a reader around a slice would buy nothing.
type S3Client interface {
	PutObject(ctx context.Context, bucket, key string, data []byte, contentType string) error
	PutObjectStream(
		ctx context.Context, bucket, key string, body io.Reader, contentType string,
	) (written int64, err error)
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
	DeleteObject(ctx context.Context, bucket, key string) error
}

// selectColumns is the column list every read shares, in the order resourceScan
// expects them.
const selectColumns = `id, scope, scope_id, path, filename, display_name, description,
		       mime_type, size_bytes, s3_key, uri, tags, uploader_sub, uploader_email,
		       created_at, updated_at, last_read_at,
		       thumbnail_s3_key, thumbnail_dark_s3_key,
		       thumbnail_captured_at, thumbnail_dark_captured_at,
		       thumbnail_renderer, thumbnail_failure, thumbnail_failed_at,
		       index_policy, index_policy_explicit, original_filename,
		       visible_from, visible_until`

// selectResource opens every read with that column list, so the projection is
// written once rather than at each of the five call sites.
const selectResource = `SELECT ` + selectColumns

const (
	// DefaultListLimit is used when no limit is specified in a list query.
	DefaultListLimit = 100
	// MaxListLimit caps a client-supplied page size so a single list request
	// cannot pull an unbounded window.
	MaxListLimit = 200
)

// --- PostgreSQL Store ---

type postgresStore struct {
	db *sql.DB
	// index receives a write-path index-job enqueue after a resource write
	// commits, so an uploaded or re-described resource enters ranked search in
	// roughly the time one embed takes rather than on the reconciler's next
	// sweep (#1256). Nil when no queue is wired; every call on it is nil-safe.
	index *indexjobs.Producer
	// folderIndex receives the enqueue for a folder's one search entry when a
	// file that is not indexed itself is written, moved or removed (#2111).
	folderIndex *indexjobs.Producer
}

// NewPostgresStore creates a resource store backed by PostgreSQL. Pass
// indexjobs.WithProducer to have resource writes enqueue their own index job;
// without it, resources are indexed on the reconciler's next sweep.
//
// Every notify fires after the write commits, never before: a job claimed while
// the row still holds its pre-write text (or its previous blob) would have the
// worker stamp that snapshot as current.
func NewPostgresStore(db *sql.DB, opts ...indexjobs.StoreOption) Store {
	resolved := indexjobs.ResolveStoreOptions(opts)
	return &postgresStore{db: db, index: resolved.Producer, folderIndex: resolved.For(FolderIndexKind)}
}

func (s *postgresStore) Insert(ctx context.Context, r Resource) error { //nolint:revive // interface impl
	query := `
		INSERT INTO resources
		(id, scope, scope_id, path, filename, display_name, description,
		 mime_type, size_bytes, s3_key, uri, tags, uploader_sub, uploader_email,
		 index_policy, index_policy_explicit, original_filename, visible_from, visible_until)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
	`
	scopeID := sql.NullString{String: r.ScopeID, Valid: r.ScopeID != ""}
	// Normalize nil tags to empty: pq.Array(nil) binds SQL NULL, which violates
	// the NOT NULL constraint on the tags TEXT[] column (the column DEFAULT '{}'
	// does not apply once the INSERT supplies an explicit value). A caller that
	// omits tags would otherwise fail with error 23502.
	if r.Tags == nil {
		r.Tags = []string{}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, query,
		r.ID, string(r.Scope), scopeID, r.Path, r.Filename, r.DisplayName,
		r.Description, r.MIMEType, r.SizeBytes, r.S3Key, r.URI,
		pq.Array(r.Tags), r.UploaderSub, r.UploaderEmail,
		indexPolicyOrFull(r.IndexPolicy), r.IndexPolicyExplicit, r.OriginalFilename,
		nullTime(r.VisibleFrom), nullTime(r.VisibleUntil),
	)
	if err != nil {
		return fmt.Errorf("inserting resource: %w", err)
	}
	// The folder is recorded with the file, so it stays when the file moves
	// out or is deleted (#1872).
	lib := ScopeFilter{Scope: r.Scope, ScopeID: r.ScopeID}
	if err := recordFolderChain(ctx, tx, lib, r.Path, r.UploaderEmail); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing insert: %w", err)
	}
	s.notifyIndex(ctx, false, indexTarget{id: r.ID, policy: indexPolicyOrFull(r.IndexPolicy), lib: lib, path: r.Path})
	return nil
}

func (s *postgresStore) Get(ctx context.Context, id string) (*Resource, error) { //nolint:revive // interface impl
	query := selectResource + `
		FROM resources WHERE id = $1 AND deleted_at IS NULL
	`
	return s.scanOne(ctx, s.db.QueryRowContext(ctx, query, id))
}

func (s *postgresStore) GetByIDs(ctx context.Context, ids []string) (map[string]*Resource, error) { //nolint:revive // interface impl
	if len(ids) == 0 {
		return map[string]*Resource{}, nil
	}
	query := selectResource + `
		FROM resources WHERE id = ANY($1) AND deleted_at IS NULL
	`
	rows, err := s.db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading resources by id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]*Resource, len(ids))
	for rows.Next() {
		r, err := s.scanRow(ctx, rows)
		if err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating resources by id: %w", err)
	}
	return out, nil
}

// GetByURI resolves a resource by the address it is cited under, falling back to
// the addresses it used to answer to.
//
// A live URI always wins. The alias table records every URI a resource has
// vacated by being moved (#1502), and consulting it second is what keeps an
// alias from shadowing whichever resource occupies that address now -- a person
// who moves a file out of their library and uploads another under the same name
// must reach the new one by its own URI.
func (s *postgresStore) GetByURI(ctx context.Context, uri string) (*Resource, error) {
	query := selectResource + `
		FROM resources WHERE uri = $1
	`
	res, err := s.scanOne(ctx, s.db.QueryRowContext(ctx, query, uri))
	if err == nil || !IsNotFound(err) {
		return res, err
	}
	// The alias table is read as a subquery rather than joined. Both tables have
	// a uri column, so a join puts two of them in scope and PostgreSQL rejects
	// the unqualified selectColumns projection as ambiguous (#1506). Reading
	// from resources alone keeps that column list usable here, as it is in every
	// other read in this file.
	aliased := selectResource + `
		FROM resources
		WHERE id = (SELECT resource_id FROM resource_uri_aliases WHERE uri = $1) AND deleted_at IS NULL`
	return s.scanOne(ctx, s.db.QueryRowContext(ctx, aliased, uri))
}

// buildList renders the count and the page statements a listing runs, with the
// arguments the scope filter binds. The page statement takes two further
// arguments, the limit and offset listPageBounds returns, which are appended
// after the count has run.
//
// Both are assembled from the caller's scope filter and sort, so neither exists
// in the source; they are built here so a test can hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildList(filter Filter) (countQuery, selectQuery string, args []any) {
	where, args := buildScopeWhere(filter)
	countQuery = "SELECT COUNT(*) FROM resources WHERE " + where
	// #nosec G202 -- dynamic scope filter requires concatenation; the ORDER BY
	// comes from Filter.orderBy, a closed set of constant strings.
	selectQuery = selectResource + `
		FROM resources WHERE ` + where + `
		ORDER BY ` + filter.orderBy() + `
		LIMIT $` + fmt.Sprintf("%d", len(args)+1) + ` OFFSET $` + fmt.Sprintf("%d", len(args)+2)
	return countQuery, selectQuery, args
}

// listPageBounds returns the limit and offset the page statement binds, with
// the limit clamped into the listing bounds.
func listPageBounds(filter Filter) []any {
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}
	return []any{limit, filter.Offset}
}

func (s *postgresStore) List(ctx context.Context, filter Filter) ([]Resource, int, error) { //nolint:revive // interface impl
	// No scopes and no unrestricted listing is a caller who named a library
	// they may not read: no rows, and no statement, since an empty scope set
	// builds no predicate to run.
	if len(filter.Scopes) == 0 && !filter.AllScopes {
		return nil, 0, nil
	}

	countQuery, selectQuery, args := buildList(filter)

	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting resources: %w", err)
	}
	if total == 0 {
		return nil, 0, nil
	}
	args = append(args, listPageBounds(filter)...)

	rows, err := s.db.QueryContext(ctx, selectQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing resources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var resources []Resource
	for rows.Next() {
		r, err := s.scanRow(ctx, rows)
		if err != nil {
			return nil, 0, err
		}
		resources = append(resources, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating resource rows: %w", err)
	}
	return resources, total, nil
}

// buildUpdate renders the UPDATE for a metadata edit and its arguments. The SET
// list is assembled from whichever fields the caller supplied, so the statement
// exists only at run time; it is a function so a test can hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
//
// Every mutable field (display name, description, tags) is part of the indexed
// text, so a metadata edit invalidates the stored vector. Clearing
// the embedding columns here makes the row a gap, which Update hands straight
// to the index worker instead of waiting for a reconciler sweep, exactly as the
// portal asset store does (#1012, #1256); leaving them would rank the resource
// on its pre-edit text forever.
func buildUpdate(id, by string, u Update) (query string, args []any) {
	// updated_at is the database's clock, as the insert's default is: a
	// thumbnail failure is compared with it, and a platform clock behind the
	// database's would make an edit read as older than the failure it clears.
	setClauses, args := []string{"updated_at = now()", "updated_by = $1"}, []any{by}
	if !u.Times.Named() || u.reindexes() {
		setClauses = append(setClauses, "embedding = NULL", "embedding_model = ''", "embedding_text_hash = NULL")
	}
	idx := 2

	if u.DisplayName != nil {
		setClauses = append(setClauses, fmt.Sprintf("display_name = $%d", idx))
		args = append(args, *u.DisplayName)
		idx++
	}
	if u.Description != nil {
		setClauses = append(setClauses, fmt.Sprintf("description = $%d", idx))
		args = append(args, *u.Description)
		idx++
	}
	if u.Tags != nil {
		setClauses = append(setClauses, fmt.Sprintf("tags = $%d", idx))
		args = append(args, pq.Array(u.Tags))
		idx++
	}
	if u.Index != nil {
		// A policy that reads no content keeps none: the stored prefix is
		// cleared with the change, and a full policy re-opens the content pass
		// the index worker settles (#2111).
		setClauses = append(setClauses, fmt.Sprintf("index_policy = $%d", idx),
			"index_policy_explicit = TRUE", "content_text = ''", "content_indexed_at = NULL")
		args = append(args, *u.Index)
		idx++
	}
	if u.MIMEType != nil {
		setClauses = append(setClauses, fmt.Sprintf("mime_type = $%d", idx))
		args = append(args, *u.MIMEType)
		idx++
	}
	if u.Times.Named() {
		set, at := u.Times.setClauses(idx)
		setClauses, args = append(setClauses, set...), append(args, at...)
		idx += len(at)
	}
	query = fmt.Sprintf("UPDATE resources SET %s WHERE id = $%d AND deleted_at IS NULL"+ // #nosec G201 -- dynamic SET clause with parameterized values
		" RETURNING index_policy, scope, COALESCE(scope_id, ''), path",
		strings.Join(setClauses, ", "), idx)
	return query, append(args, id)
}

// ThumbnailVariantLight and ThumbnailVariantDark name the two captures a
// resource can carry. A content type that brings its own colors stores only
// the light one and serves it in both modes.
const (
	ThumbnailVariantLight = "light"
	ThumbnailVariantDark  = "dark"
)

// ThumbnailCapture is one stored capture: which of the two it is, the object it
// was written to, and when it was taken.
type ThumbnailCapture struct {
	Variant    string
	S3Key      string
	CapturedAt time.Time
	// Renderer is the generation of the renderer that drew it.
	Renderer int
}

// thumbnailColumns names the pair a variant writes.
func thumbnailColumns(variant string) (keyCol, atCol string) {
	if variant == ThumbnailVariantDark {
		return "thumbnail_dark_s3_key", "thumbnail_dark_captured_at"
	}
	return "thumbnail_s3_key", "thumbnail_captured_at"
}

// setThumbnailQuery records a tile of one variant. A drawn tile also clears
// any failure recorded against the file (#1787). It leaves the renderer's
// claim alone: a file has a tile per variant, and the claim ends once every
// variant is drawn or one could not be, through HoldThumbnailWork (#1868).
func setThumbnailQuery(variant string) string {
	keyCol, atCol := thumbnailColumns(variant)
	// #nosec G201 -- the column names come from thumbnailColumns, a closed set
	// of constants; the values are bound.
	return fmt.Sprintf(`UPDATE resources SET %s = $1, %s = $2, thumbnail_renderer = $3,
		thumbnail_failure = '', thumbnail_failed_at = NULL
		WHERE id = $4`, keyCol, atCol)
}

// clearThumbnailQuery forgets a tile of one variant, any failure recorded
// against the file and the attempts that led to it, which puts it back in the
// renderer's claim. The lease is left alone: a worker may be drawing it now.
func clearThumbnailQuery(variant string) string {
	keyCol, atCol := thumbnailColumns(variant)
	// #nosec G201 -- closed set of column names, as above.
	return fmt.Sprintf(`UPDATE resources SET %s = '', %s = NULL,
		thumbnail_failure = '', thumbnail_failed_at = NULL,
		thumbnail_attempts = 0 WHERE id = $1`, keyCol, atCol)
}

// SetThumbnail records a capture against the resource.
func (s *postgresStore) SetThumbnail(ctx context.Context, id string, t ThumbnailCapture) error {
	res, err := s.db.ExecContext(ctx, setThumbnailQuery(t.Variant), t.S3Key, t.CapturedAt, t.Renderer, id)
	if err != nil {
		return fmt.Errorf("recording thumbnail: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return goneError{id: id}
	}
	return nil
}

// ClearThumbnail forgets a capture, leaving the resource pending again.
func (s *postgresStore) ClearThumbnail(ctx context.Context, id, variant string) error {
	res, err := s.db.ExecContext(ctx, clearThumbnailQuery(variant), id)
	if err != nil {
		return fmt.Errorf("clearing thumbnail: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("resource not found: %s", id)
	}
	return nil
}

// buildFolders renders the statement Folders runs, with the arguments its
// visibility predicate binds.
//
// A folder's count is everything beneath it at EVERY depth, so a resource at
// "a/b/c" counts toward "a", "a/b" and "a/b/c". That is what the lateral
// expansion does: each row is turned into its own chain of ancestor paths, and
// the chain is what is grouped. Doing it in SQL rather than over a fetched page
// is the whole point -- the browser used to derive this from the listing and
// could only ever report what had arrived (#1555).
//
// It is assembled here rather than written as a constant because the visibility
// predicate is built from the caller's scopes, so a test hands a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildFolders(filter Filter) (query string, args []any) {
	where, args := buildScopeWhere(filter)
	// The stored folders (#1872) are read under the same library predicate,
	// numbered on from the resources' own bindings. They count nothing: a
	// folder's count is the files beneath it, and a stored row is what keeps
	// an emptied folder on the list.
	stored, storedArgs, _ := storedFolderVisibility(filter, len(args)+1)
	args = append(args, storedArgs...)
	// generate_subscripts walks the path's segments; array_to_string rebuilds
	// the prefix ending at each one. A path is validated to at most 8 segments,
	// so the expansion is bounded.
	// #nosec G202 -- the only interpolation is the scope predicates above,
	// whose values are bound as parameters.
	query = `
		SELECT folder, SUM(n) AS count, MAX(changed) AS updated_at FROM (
			SELECT chain.folder, 1 AS n, r.updated_at AS changed
			FROM resources r
			CROSS JOIN LATERAL (
				SELECT array_to_string(parts[1:i], '/') AS folder
				FROM (SELECT string_to_array(r.path, '/') AS parts) AS p,
				     generate_subscripts(p.parts, 1) AS i
			) AS chain
			WHERE ` + where + `
			UNION ALL
			SELECT chain.folder, 0, f.created_at
			FROM resource_folders f
			CROSS JOIN LATERAL (
				SELECT array_to_string(parts[1:i], '/') AS folder
				FROM (SELECT string_to_array(f.path, '/') AS parts) AS p,
				     generate_subscripts(p.parts, 1) AS i
			) AS chain
			WHERE ` + stored + `
		) AS held
		GROUP BY folder
		ORDER BY folder`
	return query, args
}

// storedFolderVisibility is the library predicate over resource_folders. A
// listing narrowed by tag or text names files, and a stored folder carries
// neither, so a narrowed facet reads the resources alone.
func storedFolderVisibility(filter Filter, start int) (where string, args []any, next int) {
	if filter.Tag != "" || filter.Query != "" {
		return "FALSE", nil, start
	}
	if filter.AllScopes {
		return unrestrictedVisibility, nil, start
	}
	return scopeVisibilityWhere(filter.Scopes, start)
}

// Folders returns every folder the filter admits, with the exact number of
// resources filed under each at every depth.
func (s *postgresStore) Folders(ctx context.Context, filter Filter) ([]Folder, error) {
	// The same guard List applies: no scopes and no unrestricted listing is a
	// caller who named a library they may not read, which has no folders.
	if len(filter.Scopes) == 0 && !filter.AllScopes {
		return nil, nil
	}

	query, args := buildFolders(filter)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing folders: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var folders []Folder
	for rows.Next() {
		var f Folder
		var changed sql.NullTime
		if err := rows.Scan(&f.Path, &f.Count, &changed); err != nil {
			return nil, fmt.Errorf("scanning folder row: %w", err)
		}
		// A resource with an empty path has no folder to report. Validation
		// refuses one, so this is a guard against a row that predates it
		// rather than an expected shape.
		if f.Path == "" {
			continue
		}
		if changed.Valid {
			t := changed.Time
			f.UpdatedAt = &t
		}
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating folder rows: %w", err)
	}
	return folders, nil
}

func (s *postgresStore) Update(ctx context.Context, id string, u Update) error { //nolint:revive // interface impl
	query, args := buildUpdate(id, savedat.Actor(ctx), u)

	t := indexTarget{id: id}
	err := savedat.Save(ctx, s.db, savedat.Files, id, func(on savedat.DB) error {
		return on.QueryRowContext(ctx, query, args...).Scan(&t.policy, &t.lib.Scope, &t.lib.ScopeID, &t.path)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("resource not found: %s", id)
	}
	if err != nil {
		return timesError(fmt.Errorf("updating resource: %w", err))
	}
	if !u.Times.Named() || u.reindexes() {
		s.notifyIndex(ctx, u.Index != nil, t)
	}
	return nil
}

// Move rewrites where resources are filed and records the addresses they leave.
//
// Every write is one transaction. A row's new address and the alias for its old
// one are the same fact stated twice: a commit that carried only the first would
// leave every citation of the old URI dangling, and one that carried only the
// second would advertise an address the resource does not have. A folder rename
// is many of those pairs and takes the same transaction, because a half-renamed
// folder is not a state anyone should be able to observe.
//
// Nothing happens for an empty batch; the caller checks first whether the
// destination is where the resource already is, and this is the second door on
// it.
func (s *postgresStore) Move(ctx context.Context, moves []Move) error {
	if len(moves) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning move: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := applyMoves(ctx, tx, moves); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		if isUniqueViolation(err) {
			return ErrURIConflict
		}
		return fmt.Errorf("committing move: %w", err)
	}
	// The folder path is part of IndexText, so a resource that changed folders
	// is ranked on text that is now stale; applyMove drops its vector, and this
	// hands the row to the index worker rather than waiting for a reconciler
	// sweep. A library-only move changed no indexed text, and the worker dedups
	// by text hash, so the notify costs a hash compare and no embed call.
	s.notifyMoved(ctx, moves)
	return nil
}

// applyMoves relocates each resource of a batch and records the folder each
// now sits in, so the folder outlives the file if it later moves on (#1872).
func applyMoves(ctx context.Context, tx *sql.Tx, moves []Move) error {
	if err := parkAddresses(ctx, tx, moves); err != nil {
		return err
	}
	for _, m := range moves {
		if err := applyMove(ctx, tx, m); err != nil {
			return err
		}
		lib := ScopeFilter{Scope: m.Scope, ScopeID: m.ScopeID}
		if err := recordFolderChain(ctx, tx, lib, m.Path, ""); err != nil {
			return err
		}
	}
	return nil
}

// parkAddresses moves every row in a multi-row batch off its current URI before
// any of them takes a new one.
//
// Renaming a folder up its own tree hands one resource an address another
// resource in the same batch is still holding: renaming a/b to a turns
// a/b/x.csv into a/x.csv and a/b/b/x.csv into a/b/x.csv, and whichever of those
// two is written first collides with the row that has not moved yet. The
// collision is transient and the UNIQUE constraint is not deferrable, so the
// batch vacates every address first and the ordering stops mattering.
//
// The parked value is derived from the row's own primary key, so it is unique,
// and it carries a unit separator, which no resource URI contains: a scheme, a
// library and validated path segments have no control characters in them. A
// single-row batch is left alone -- one row cannot collide with itself, and the
// extra statement would be paid on every ordinary move.
func parkAddresses(ctx context.Context, tx *sql.Tx, moves []Move) error {
	if len(moves) < 2 {
		return nil
	}
	ids := make([]string, 0, len(moves))
	for _, m := range moves {
		ids = append(ids, m.ID)
	}
	const park = `UPDATE resources SET uri = $1 || id WHERE id = ANY($2) AND deleted_at IS NULL`
	if _, err := tx.ExecContext(ctx, park, parkedURIPrefix, pq.Array(ids)); err != nil {
		return fmt.Errorf("vacating resource addresses: %w", err)
	}
	return nil
}

// parkedURIPrefix marks an address held only for the duration of a multi-row
// move. See parkAddresses.
const parkedURIPrefix = "\x1frelocating:"

// applyMove writes one relocation and its aliases inside the batch transaction.
//
// The embedding is dropped only when the folder path actually changes. The path
// is part of IndexText and the library is not, so clearing it on a library-only
// move would re-embed a row whose indexed text is identical. The comparison is
// made by the database against the row's stored value, which is the only place
// that knows what the path was.
func applyMove(ctx context.Context, tx *sql.Tx, m Move) error {
	scopeID := sql.NullString{String: m.ScopeID, Valid: m.ScopeID != ""}
	const update = `
		UPDATE resources SET
			scope = $2, scope_id = $3, path = $4, uri = $5, updated_at = now(),
			embedding           = CASE WHEN path = $4 THEN embedding           ELSE NULL END,
			embedding_model     = CASE WHEN path = $4 THEN embedding_model     ELSE '' END,
			embedding_text_hash = CASE WHEN path = $4 THEN embedding_text_hash ELSE NULL END
		WHERE id = $1 AND deleted_at IS NULL`
	res, err := tx.ExecContext(ctx, update, m.ID, string(m.Scope), scopeID, m.Path, m.URI)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrURIConflict
		}
		return fmt.Errorf("moving resource: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("resource not found: %s", m.ID)
	}
	if err := m.Times.write(ctx, tx, m.ID); err != nil {
		return timesError(fmt.Errorf("moving resource: %w", err))
	}
	return readdressAliases(ctx, tx, m)
}

// readdressAliases records the address a move vacates and clears the one it
// takes, inside the move's own transaction.
//
// The vacated address becomes an alias so an already-written citation keeps
// resolving; ON CONFLICT hands it to the resource that vacated it most recently,
// which is the only reading available once two resources have both left the same
// address. The address the resource now holds stops being an alias of anything:
// moving a file back to where it came from would otherwise leave a row claiming
// the resource's own current URI, which GetByURI never reaches and a later move
// would resurrect as a stale pointer.
func readdressAliases(ctx context.Context, tx *sql.Tx, m Move) error {
	if m.FromURI != "" && m.FromURI != m.URI {
		const alias = `
			INSERT INTO resource_uri_aliases (uri, resource_id) VALUES ($1, $2)
			ON CONFLICT (uri) DO UPDATE SET resource_id = EXCLUDED.resource_id, created_at = NOW()`
		if _, err := tx.ExecContext(ctx, alias, m.FromURI, m.ID); err != nil {
			return fmt.Errorf("recording previous resource uri: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM resource_uri_aliases WHERE uri = $1`, m.URI); err != nil {
		return fmt.Errorf("clearing resource uri alias: %w", err)
	}
	return nil
}

// isUniqueViolation reports whether a database error is a unique-constraint
// rejection. The resources table has exactly one such constraint, on uri, so a
// violation from the move path is always the address being taken.
func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Code == uniqueViolationCode
	}
	// A driver that does not surface a *pq.Error still reports the constraint
	// in its message; CreateResource already reads it that way on insert.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "unique constraint")
}

// uniqueViolationCode is PostgreSQL's SQLSTATE for a unique-constraint
// violation. Untyped so it compares against pq.Error.Code without naming the
// deprecated pq.ErrorCode.
const uniqueViolationCode = "23505"

func (s *postgresStore) Delete(ctx context.Context, id string) error { //nolint:revive // interface impl
	t := indexTarget{id: id}
	err := s.db.QueryRowContext(ctx,
		`DELETE FROM resources WHERE id = $1 RETURNING index_policy, scope, COALESCE(scope_id, ''), path`, id,
	).Scan(&t.policy, &t.lib.Scope, &t.lib.ScopeID, &t.path)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("resource not found: %s", id)
	}
	if err != nil {
		return fmt.Errorf("deleting resource: %w", err)
	}
	// An indexed file takes its vector with its row; one that was not indexed
	// leaves its folder's summary a file short (#2111).
	if !indexpolicy.Policy(t.policy).Indexed() {
		s.folderIndex.NotifyWrite(ctx, FolderKey(t.lib, t.path))
	}
	return nil
}

// --- helpers ---

// resourceScan holds the landing spots for the nullable columns of a resource
// row. One value carries them all so adding a nullable column touches this type
// and nothing else at the call sites.
type resourceScan struct {
	scopeID     sql.NullString
	tags        []string
	lastRead    sql.NullTime
	captured    sql.NullTime
	darkCapture sql.NullTime
	failedAt    sql.NullTime
	from, until sql.NullTime
}

// dest returns the scan destinations for a resource row, in the column order
// every resource SELECT projects (the list path, the by-id/by-uri reads, and the
// ranked search). Declared once so a column added to one query cannot silently
// misalign another's scan. The ranked-search callers append their score columns
// to the returned slice.
func (s *resourceScan) dest(r *Resource) []any {
	return []any{
		&r.ID, &r.Scope, &s.scopeID, &r.Path, &r.Filename, &r.DisplayName,
		&r.Description, &r.MIMEType, &r.SizeBytes, &r.S3Key, &r.URI,
		pq.Array(&s.tags), &r.UploaderSub, &r.UploaderEmail,
		&r.CreatedAt, &r.UpdatedAt, &s.lastRead,
		&r.ThumbnailS3Key, &r.ThumbnailDarkS3Key, &s.captured, &s.darkCapture,
		&r.ThumbnailRenderer, &r.ThumbnailFailure, &s.failedAt,
		&r.IndexPolicy, &r.IndexPolicyExplicit, &r.OriginalFilename,
		&s.from, &s.until,
	}
}

// finish applies the nullable-column conventions after a scan: a NULL scope_id
// reads as the empty string (global resources), nil tags read as an empty slice
// so the JSON encoding is [] rather than null, and a NULL last_read_at leaves
// the pointer nil, which is how "never read" is distinguished from "read at the
// zero time".
func (s *resourceScan) finish(r *Resource) {
	r.ScopeID = s.scopeID.String
	if s.tags != nil {
		r.Tags = s.tags
	} else {
		r.Tags = []string{}
	}
	if s.lastRead.Valid {
		t := s.lastRead.Time
		r.LastReadAt = &t
	}
	// A NULL capture time leaves the pointer nil, which is how "never captured"
	// is told apart from a capture taken at the zero time (#1554).
	if s.captured.Valid {
		t := s.captured.Time
		r.ThumbnailCapturedAt = &t
	}
	if s.darkCapture.Valid {
		t := s.darkCapture.Time
		r.ThumbnailDarkCapturedAt = &t
	}
	if s.failedAt.Valid {
		t := s.failedAt.Time
		r.ThumbnailFailedAt = &t
	}
	r.VisibleFrom, r.VisibleUntil = utcTime(s.from), utcTime(s.until)
	r.ThumbnailSkipped, r.ThumbnailSourceLimit = filetiles.Skipped(r.MIMEType, r.SizeBytes)
}

// servedAt shows a resource at the version the script run reading it is held to
// (#2439), whichever read named it.
func servedAt(ctx context.Context, r *Resource) {
	if v, ok := producedby.RunOf(ctx).Held(producedby.TargetResource, r.ID); ok {
		r.S3Key, r.SizeBytes, r.MIMEType = v.Key, v.SizeBytes, v.ContentType
	}
}

func (*postgresStore) scanOne(ctx context.Context, row *sql.Row) (*Resource, error) {
	var r Resource
	var sc resourceScan
	if err := row.Scan(sc.dest(&r)...); err != nil {
		return nil, fmt.Errorf("scanning resource: %w", err)
	}
	sc.finish(&r)
	servedAt(ctx, &r)
	return &r, nil
}

func (*postgresStore) scanRow(ctx context.Context, rows *sql.Rows) (*Resource, error) {
	var r Resource
	var sc resourceScan
	if err := rows.Scan(sc.dest(&r)...); err != nil {
		return nil, fmt.Errorf("scanning resource row: %w", err)
	}
	sc.finish(&r)
	servedAt(ctx, &r)
	return &r, nil
}

// scopeVisibilityWhere builds the parenthesized OR of scope-visibility
// conditions for the given scopes, binding placeholders from startIdx. It
// returns the clause, its arguments, and the next free placeholder index, so
// both the list path (placeholders from $1) and the ranked search path (which
// binds the query vector and text first) derive the same visibility predicate
// from one implementation.
func scopeVisibilityWhere(scopes []ScopeFilter, startIdx int) (where string, args []any, next int) {
	conds := make([]string, 0, len(scopes))
	idx := startIdx
	for _, sf := range scopes {
		if sf.Scope == ScopeGlobal {
			conds = append(conds, fmt.Sprintf("(scope = $%d AND scope_id IS NULL)", idx))
			args = append(args, string(ScopeGlobal))
			idx++
			continue
		}
		conds = append(conds, fmt.Sprintf("(scope = $%d AND scope_id = $%d)", idx, idx+1))
		args = append(args, string(sf.Scope), sf.ScopeID)
		idx += 2
	}
	return "(" + strings.Join(conds, " OR ") + ")", args, idx
}

// unrestrictedVisibility is the visibility clause of a listing that spans every
// library: a constant the planner folds away, rather than a predicate built
// from a scope set. Only a platform administrator's unnarrowed listing reaches
// it (see ListScopes).
const unrestrictedVisibility = "TRUE"

// notInTrash leaves out the files in Trash (#3349), which are in no person's
// library: a listing by library never meets one.
const notInTrash = "deleted_at IS NULL"

// listVisibilityWhere is the visibility clause a listing runs under: the
// caller's scopes, or every file outside Trash for a listing that spans every
// library.
//
// Separate from scopeVisibilityWhere because only the listing path can be
// unrestricted. The ranked search shares the scope predicate and is deliberately
// membership-scoped whoever asks: an administrator's authority over a management
// surface is not a widening of what an agent reads (see ListScopes).
func listVisibilityWhere(filter Filter) (where string, args []any, next int) {
	if filter.AllScopes {
		return notInTrash, nil, 1
	}
	return scopeVisibilityWhere(filter.Scopes, 1)
}

// likePrefix escapes a value so it matches literally inside a LIKE pattern. A
// folder name cannot contain % or _ today, but the pattern is built from a
// caller-supplied path and a filter that silently widened on a wildcard would
// list resources from folders the person did not open.
func likePrefix(v string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(v)
}

// buildScopeWhere builds a WHERE clause for scope visibility filtering,
// plus optional path, tag, and text search filters.
func buildScopeWhere(filter Filter) (where string, args []any) {
	where, args, idx := listVisibilityWhere(filter)

	switch {
	case filter.Path != "" && filter.Direct:
		// The folder's own files, and none of its subfolders'.
		where += fmt.Sprintf(" AND path = $%d", idx)
		args = append(args, filter.Path)
		idx++
	case filter.Path != "":
		// The folder itself and everything beneath it. Two bindings rather than
		// one so the LIKE pattern is built here instead of by the caller, and so
		// the equality arm can use the index on path without the planner having
		// to reason about a pattern that happens to have no wildcard.
		where += fmt.Sprintf(" AND (path = $%d OR path LIKE $%d)", idx, idx+1)
		args = append(args, filter.Path, likePrefix(filter.Path)+"/%")
		idx += 2
	}
	if filter.Tag != "" {
		where += fmt.Sprintf(" AND $%d = ANY(tags)", idx)
		args = append(args, filter.Tag)
		idx++
	}
	if filter.Query != "" {
		// The five fields a file is named by, the ones resource_fts ranks on
		// apart from its content: a pipeline's files carry the pipeline's name
		// in their folder, file name and tags more often than in their display
		// name (#2293).
		escaped := strings.NewReplacer("%", "\\%", "_", "\\_").Replace(filter.Query)
		where += fmt.Sprintf(" AND (display_name ILIKE $%[1]d OR description ILIKE $%[1]d OR path ILIKE $%[1]d"+
			" OR filename ILIKE $%[1]d OR array_to_string(tags, ' ') ILIKE $%[1]d)", idx)
		args = append(args, "%"+escaped+"%")
		idx++
	}
	if filter.IDs != nil {
		where += fmt.Sprintf(" AND id = ANY($%d)", idx)
		args = append(args, pq.Array(filter.IDs))
		idx++
	}
	if filter.AfterID != "" {
		where += fmt.Sprintf(" AND id > $%d", idx)
		args = append(args, filter.AfterID)
	}

	return where, args
}

// buildTags renders the statement Tags runs. The tags column is a text array,
// so the rollup unnests it and takes the distinct values.
func buildTags(filter Filter) (query string, args []any) {
	where, args := buildScopeWhere(filter)
	// #nosec G202 -- the only interpolation is the scope predicate above, whose
	// values are bound as parameters.
	query = `
		SELECT DISTINCT tag
		FROM resources r
		CROSS JOIN LATERAL unnest(r.tags) AS tag
		WHERE ` + where + `
		ORDER BY tag`
	return query, args
}

// Tags returns the distinct tags carried by the resources the filter admits.
func (s *postgresStore) Tags(ctx context.Context, filter Filter) ([]string, error) {
	if len(filter.Scopes) == 0 && !filter.AllScopes {
		return nil, nil
	}

	query, args := buildTags(filter)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tags []string
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, fmt.Errorf("scanning tag row: %w", err)
		}
		tags = append(tags, tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating tag rows: %w", err)
	}
	return tags, nil
}

// Verify interface compliance.
var _ Store = (*postgresStore)(nil)
