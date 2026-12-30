// Package sitestore is the PostgreSQL store of sites, releases and domains
// (#2518).
package sitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/domainset"
	"github.com/txn2/mcp-data-platform/internal/site/jobstore"
	"github.com/txn2/mcp-data-platform/internal/site/servedsource"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant/grantstore"
)

const (
	uniqueViolation = "23505"
	defaultListing  = 100

	errListEnvironments = "list environments: %w"
	errReadAccess       = "read access: %w"
)

// Store is the PostgreSQL store.
type Store struct {
	db *sql.DB
	*jobstore.Jobs
	*domainset.Set
	*grantstore.Teams
	// KeepDefault is the deployment's release limit in force (#2602); nil is
	// siteconfig.DefaultKeepReleases.
	KeepDefault func() int
	// holds is the timing of holds on a site's stored objects; zero is the
	// defaults (holds.go).
	holds holdTiming
}

// New builds the store over db.
func New(db *sql.DB) *Store {
	return &Store{db: db, Jobs: jobstore.New(db), Set: domainset.New(db), Teams: grantstore.New(db)}
}

// keepDefault is the deployment's release limit in force.
func (s *Store) keepDefault() int {
	if s.KeepDefault == nil {
		return siteconfig.DefaultKeepReleases
	}
	return s.KeepDefault()
}

// NewSiteID is a site's id.
func NewSiteID() string { return "site_" + uuid.NewString() }

// NewReleaseID is a release's id.
func NewReleaseID() string { return "srel_" + uuid.NewString() }

func isUnique(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == uniqueViolation
}

func (s *Store) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// Create writes a site and the environments it names.
func (s *Store) Create(ctx context.Context, st *site.Site) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO sites (id, name, description, owner_email, created_by, main_environment) VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))
			RETURNING created_at, updated_at`, st.ID, st.Name, st.Description, st.OwnerEmail, st.CreatedBy, st.MainEnvironment,
		).Scan(&st.CreatedAt, &st.UpdatedAt)
		if isUnique(err) {
			return site.ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("create site: %w", err)
		}
		for i, env := range st.Environments {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO site_environments (site_id, name, requires_approval, internal_view, updated_by, position) VALUES ($1, $2, $3, $4, $5, $6)`,
				st.ID, env.Name, env.RequiresApproval, env.InternalView, st.CreatedBy, i); err != nil {
				return fmt.Errorf("create environment %s: %w", env.Name, err)
			}
		}
		return nil
	})
}

const siteColumns = `id, name, description, owner_email, COALESCE(main_environment, ''), created_by, created_at, updated_at, ` + branchColumn

func scanSite(row interface{ Scan(...any) error }) (*site.Site, error) {
	st := &site.Site{Environments: []site.Environment{}, Media: []site.Mount{}}
	var branch []byte
	err := row.Scan(&st.ID, &st.Name, &st.Description, &st.OwnerEmail, &st.MainEnvironment, &st.CreatedBy, &st.CreatedAt, &st.UpdatedAt, &branch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read site: %w", err)
	}
	if st.Branch, err = decodeBranch(branch); err != nil {
		return nil, err
	}
	return st, nil
}

// Get reads a site by id.
func (s *Store) Get(ctx context.Context, id string) (*site.Site, error) {
	return s.one(ctx, `SELECT `+siteColumns+` FROM sites WHERE id = $1`, id)
}

// GetByName reads a site by name.
func (s *Store) GetByName(ctx context.Context, name string) (*site.Site, error) {
	return s.one(ctx, `SELECT `+siteColumns+` FROM sites WHERE name = $1`, name)
}

func (s *Store) one(ctx context.Context, query, arg string) (*site.Site, error) {
	st, err := scanSite(s.db.QueryRowContext(ctx, query, arg))
	if err != nil {
		return nil, err
	}
	if st.Environments, err = s.environments(ctx, st.ID); err != nil {
		return nil, err
	}
	if st.Media, err = s.Media(ctx, st.ID); err != nil {
		return nil, err
	}
	for i := range st.Environments {
		st.Environments[i].Folders = st.FoldersOf(st.Environments[i].Name)
	}
	return st, nil
}

// windowOf is an environment e's window (#2602): the last distinct releases it
// pointed at, newest first, as many as its limit in force, every one for 0. $2
// is the deployment's default.
const windowOf = `
	SELECT d.to_release FROM site_deployments d
	 WHERE d.site_id = e.site_id AND d.environment = e.name AND d.removed_at IS NULL
	   AND d.action NOT IN ('offline', 'online', 'redirect', 'rename')
	 GROUP BY d.to_release ORDER BY MAX(d.id) DESC
	 LIMIT NULLIF(COALESCE(e.keep_releases, $2), 0)`

// servesContent is whether a folder environment e serves is content (#3162).
const servesContent = `EXISTS (SELECT 1 FROM site_media m
		          LEFT JOIN site_environment_media o ON o.site_id = m.site_id AND o.prefix = m.prefix AND o.environment = e.name
		         WHERE m.site_id = e.site_id AND COALESCE(o.content, m.content))`

// environmentColumns and environmentTables read an environment; $2 is the
// default release limit.
const environmentColumns = `
		SELECT e.name, COALESCE(e.release_number, 0), e.requires_approval, e.internal_view, e.updated_by, e.updated_at,
		       e.keep_releases, e.status, e.status_message, e.back_at, e.redirect_to, e.redirect_keep_path,
		       e.status_changed_by, e.status_changed_at, e.shared_cache_seconds, e.folders_changed_at,
		       COALESCE((SELECT json_agg(json_build_object('prefix', o.prefix, 'scope', o.scope, 'scope_id', o.scope_id, 'folder', o.folder, 'content', o.content,
		                                                    'created_by', o.created_by, 'created_at', o.created_at) ORDER BY o.prefix)
		                   FROM site_environment_media o WHERE o.site_id = e.site_id AND o.environment = e.name), '[]'),
		       CASE WHEN e.name = 'dev' THEN 'anyone' ELSE e.who_may_release END,
		       (SELECT COUNT(*) FROM (` + windowOf + `) w
		          JOIN site_releases r ON r.site_id = e.site_id AND r.number = w.to_release AND r.pruned_at IS NULL),
		       COALESCE((SELECT array_agg(d.hostname ORDER BY d.hostname) FROM site_domains d
		                  WHERE d.site_id = e.site_id AND d.environment = e.name AND d.public), '{}'),
		       COALESCE((SELECT t.failure FROM site_tiles t
		                  WHERE t.site_id = e.site_id AND t.environment = e.name AND t.drawn_release = e.release_number AND t.tile_key = ''), ''),
		       (SELECT t.drawn_at FROM site_tiles t
		         WHERE t.site_id = e.site_id AND t.environment = e.name AND t.drawn_release = e.release_number AND t.tile_key <> ''),
		       EXISTS (SELECT 1 FROM site_tiles t WHERE t.site_id = e.site_id AND t.environment = e.name AND t.asked_at IS NOT NULL),
		       COALESCE(a.id::text, ''), COALESCE(a.name, ''), e.access,
		       e.content_failures, e.content_rendered_at, COALESCE(n.records, 0), COALESCE(n.pages, 0),
		       e.render_id IS NOT NULL OR ` + servesContent + ``

const environmentTables = `
		  FROM site_environments e
		  JOIN sites s ON s.id = e.site_id
		  LEFT JOIN application_parts p ON p.kind = 'site' AND p.part_id = s.name || '/' || e.name
		  LEFT JOIN applications a ON a.id = p.application_id
		  LEFT JOIN site_renders n ON n.id = e.render_id
		 `

func (s *Store) environments(ctx context.Context, siteID string) ([]site.Environment, error) {
	rows, err := s.db.QueryContext(ctx, environmentColumns+environmentTables+`WHERE e.site_id = $1 ORDER BY e.position, e.name`, siteID, s.keepDefault())
	if err != nil {
		return nil, fmt.Errorf(errListEnvironments, err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Environment{}
	for rows.Next() {
		e, err := s.scanEnvironment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errListEnvironments, err)
	}
	return out, nil
}

// everyEnvironment is the environments of every site, by the site's id.
func (s *Store) everyEnvironment(ctx context.Context) (map[string][]site.Environment, error) {
	rows, err := s.db.QueryContext(ctx, environmentColumns+`, e.site_id`+environmentTables+`WHERE e.site_id <> $1 ORDER BY e.site_id, e.position, e.name`, "", s.keepDefault())
	if err != nil {
		return nil, fmt.Errorf(errListEnvironments, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]site.Environment{}
	for rows.Next() {
		var id string
		e, err := s.scanEnvironment(rows, &id)
		if err != nil {
			return nil, err
		}
		out[id] = append(out[id], e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errListEnvironments, err)
	}
	return out, nil
}

// scanEnvironment reads one row of environmentColumns, and what the query adds
// to them into more.
func (s *Store) scanEnvironment(row interface{ Scan(dest ...any) error }, more ...any) (site.Environment, error) {
	var e site.Environment
	var keep sql.NullInt64
	e.PublicDomains = []string{}
	var backAt, changedAt, foldersAt, tileAt, renderedAt sql.NullTime
	var media, failures []byte
	var hasContent bool
	content := &site.ContentStatus{}
	var appID, appName string
	if err := row.Scan(append([]any{
		&e.Name, &e.Release, &e.RequiresApproval, &e.InternalView, &e.UpdatedBy, &e.UpdatedAt,
		&keep, &e.Status, &e.StatusMessage, &backAt, &e.RedirectTo, &e.RedirectKeepPath,
		&e.StatusChangedBy, &changedAt, &e.SharedCacheSeconds, &foldersAt, &media, &e.WhoMayRelease, &e.Kept, pq.Array(&e.PublicDomains), &e.TileFailure, &tileAt, &e.TileAsked,
		&appID, &appName, &e.Access, &failures, &renderedAt, &content.Records, &content.Pages, &hasContent,
	}, more...)...); err != nil {
		return e, fmt.Errorf("read environment: %w", err)
	}
	if appID != "" {
		e.Application = &site.EnvironmentApplication{ID: appID, Name: appName}
	}
	e.BackAt, e.StatusChangedAt, e.FoldersChangedAt, e.TileDrawnAt = timePtr(backAt), timePtr(changedAt), timePtr(foldersAt), timePtr(tileAt)
	if err := json.Unmarshal(media, &e.Media); err != nil {
		return e, fmt.Errorf("read an environment's folders: %w", err)
	}
	if hasContent {
		content.RenderedAt = timePtr(renderedAt)
		if err := json.Unmarshal(failures, &content.Failures); err != nil {
			return e, fmt.Errorf("read an environment's content: %w", err)
		}
		e.Content = content
	}
	e.Keep, e.KeepDefault = s.keepDefault(), !keep.Valid
	if keep.Valid {
		n := int(keep.Int64)
		e.KeepReleases, e.Keep = &n, n
	}
	return e, nil
}

// List reads every site with its environments.
func (s *Store) List(ctx context.Context) ([]site.Site, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+siteColumns+` FROM sites ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list sites: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Site{}
	for rows.Next() {
		st, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sites: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}
	envs, err := s.everyEnvironment(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Environments = envs[out[i].ID]; out[i].Environments == nil {
			out[i].Environments = []site.Environment{}
		}
	}
	return out, nil
}

// Update writes the description and the owner.
func (s *Store) Update(ctx context.Context, st *site.Site) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if site.Compares(ctx, site.OfSite) {
			var now site.Site
			var at time.Time
			err := tx.QueryRowContext(ctx, `SELECT description, owner_email, COALESCE(main_environment, ''), updated_at FROM sites WHERE id = $1 FOR UPDATE`, st.ID).
				Scan(&now.Description, &now.OwnerEmail, &now.MainEnvironment, &at)
			if err != nil {
				return fmt.Errorf("lock site: %w", err)
			}
			if err := basedon.Check(ctx, now.Version(), "", at); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE sites SET description = $2, owner_email = $3, updated_at = NOW() WHERE id = $1`,
			st.ID, st.Description, st.OwnerEmail)
		if err != nil {
			return fmt.Errorf("update site: %w", err)
		}
		return oneRow(res, site.ErrNotFound)
	})
}

// unchanged refuses to change an environment that is no longer as the change
// found it, and keeps other changes out until the transaction ends.
func (s *Store) unchanged(ctx context.Context, tx *sql.Tx, siteID, name string) error {
	if !site.Compares(ctx, site.OfEnvironment) {
		return nil
	}
	e, err := s.scanEnvironment(tx.QueryRowContext(ctx, environmentColumns+environmentTables+`WHERE e.site_id = $1 AND e.name = $3 FOR UPDATE OF e`, siteID, s.keepDefault(), name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil // a new one
	}
	if err != nil {
		return err
	}
	return basedon.Check(ctx, e.Version(), e.UpdatedBy, e.UpdatedAt)
}

func oneRow(res sql.Result, none error) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return none
	}
	return nil
}

// Delete removes a site, its releases, environments and domains.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sites WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete site: %w", err)
	}
	return oneRow(res, site.ErrNotFound)
}

// SetEnvironment creates an environment or changes its settings. A nil
// setting keeps what the environment has, or false on a new one. A nil Keep
// keeps the limit, or the deployment's default on a new environment, and
// KeepDefault returns to it. A new environment, or one given a Place, is put
// in the site's order under the site's row lock, so two changes to one site's
// order cannot interleave (#2617).
func (s *Store) SetEnvironment(ctx context.Context, siteID, name string, set site.EnvironmentSettings, actor string) error {
	var keep sql.NullInt64
	if set.Keep != nil {
		keep = sql.NullInt64{Int64: int64(*set.Keep), Valid: true}
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockSite(ctx, tx, siteID); err != nil {
			return err
		}
		if err := s.unchanged(ctx, tx, siteID, name); err != nil {
			return err
		}
		var created bool
		err := tx.QueryRowContext(ctx, `
			INSERT INTO site_environments (site_id, name, requires_approval, internal_view, updated_by, keep_releases, who_may_release, access, shared_cache_seconds)
			VALUES ($1, $2, COALESCE($3, FALSE), COALESCE($4, FALSE), $5, $6::int, COALESCE($8, 'people'), COALESCE($9, 'platform'), COALESCE($10, 0))
			ON CONFLICT (site_id, name) DO UPDATE
			   SET requires_approval = COALESCE($3, site_environments.requires_approval),
			       internal_view = COALESCE($4, site_environments.internal_view),
			       access = COALESCE($9, site_environments.access),
			       shared_cache_seconds = COALESCE($10, site_environments.shared_cache_seconds),
			       who_may_release = COALESCE($8, site_environments.who_may_release),
			       keep_releases = CASE WHEN $7 THEN NULL ELSE COALESCE($6::int, site_environments.keep_releases) END,
			       updated_by = EXCLUDED.updated_by, updated_at = NOW()
			RETURNING xmax = 0`,
			siteID, name, set.RequiresApproval, set.InternalView, actor, keep, set.KeepDefault, set.WhoMayRelease, set.Access, set.SharedCacheSeconds).Scan(&created)
		if err != nil {
			return fmt.Errorf("set environment: %w", err)
		}
		if !created && set.Place == nil {
			return nil
		}
		return placeEnvironment(ctx, tx, siteID, name, set.Place)
	})
}

// lockSite takes the site's row for the transaction, ErrNotFound for none.
func lockSite(ctx context.Context, tx *sql.Tx, siteID string) error {
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM sites WHERE id = $1 FOR UPDATE`, siteID).Scan(new(int)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return site.ErrNotFound
		}
		return fmt.Errorf("lock site: %w", err)
	}
	return nil
}

// placeEnvironment puts name at p in the site's order and numbers every
// environment of the site by it.
func placeEnvironment(ctx context.Context, tx *sql.Tx, siteID, name string, p *site.Place) error {
	order, err := orderOn(ctx, tx, siteID, name)
	if err != nil {
		return err
	}
	placed, err := site.Placed(order, name, p)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE site_environments e SET position = o.ord - 1
		  FROM unnest($2::text[]) WITH ORDINALITY AS o(name, ord)
		 WHERE e.site_id = $1 AND e.name = o.name`, siteID, pq.Array(placed)); err != nil {
		return fmt.Errorf("write order: %w", err)
	}
	return nil
}

// orderOn is the site's environments in order, but the one named except.
func orderOn(ctx context.Context, tx *sql.Tx, siteID, except string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM site_environments WHERE site_id = $1 AND name <> $2 ORDER BY position, name`, siteID, except)
	if err != nil {
		return nil, fmt.Errorf("read order: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var order []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("read order: %w", err)
		}
		order = append(order, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read order: %w", err)
	}
	return order, nil
}

// SetMainEnvironment gives the main address to an environment of the site, or
// to none with env "".
func (s *Store) SetMainEnvironment(ctx context.Context, siteID, env string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE sites SET main_environment = NULLIF($2, ''), updated_at = NOW()
		 WHERE id = $1 AND ($2 = '' OR EXISTS (SELECT 1 FROM site_environments e WHERE e.site_id = $1 AND e.name = $2))`,
		siteID, env)
	if err != nil {
		return fmt.Errorf("set main environment: %w", err)
	}
	return oneRow(res, site.ErrNoEnvironment)
}

// RecordRelease writes a release and its files, numbering it next under the
// site's row lock so two publishes get two numbers. A move points the
// environment at the release in the same transaction.
func (s *Store) RecordRelease(ctx context.Context, r *site.Release, move *site.Pointer) error {
	return s.withTx(ctx, func(tx *sql.Tx) error { return recordOn(ctx, tx, r, move) })
}

// recordOn is RecordRelease in a transaction the caller holds.
func recordOn(ctx context.Context, tx *sql.Tx, r *site.Release, move *site.Pointer) error {
	redirects, err := json.Marshal(r.Redirects)
	if err != nil {
		return fmt.Errorf("encode redirects: %w", err)
	}
	if r.Headers == nil {
		r.Headers = []site.HeaderRule{}
	}
	headers, err := json.Marshal(r.Headers)
	if err != nil {
		return fmt.Errorf("encode headers: %w", err)
	}
	if err := writeRelease(ctx, tx, r, redirects, headers); err != nil {
		return err
	}
	if err := checkHold(ctx, tx); err != nil {
		return err
	}
	if err := insertFiles(ctx, tx, r); err != nil {
		return err
	}
	if err := recordChanges(ctx, tx, r); err != nil {
		return err
	}
	if move == nil {
		return nil
	}
	move.To = r.Number
	return point(ctx, tx, *move)
}

// writeRelease numbers a release under the site's row lock and inserts it.
func writeRelease(ctx context.Context, tx *sql.Tx, r *site.Release, redirects, headers []byte) error {
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM sites WHERE id = $1 FOR UPDATE`, r.SiteID).Scan(new(int)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return site.ErrNotFound
		}
		return fmt.Errorf("lock site: %w", err)
	}
	if err := takesReleases(ctx, tx, r.SiteID); err != nil {
		return err
	}
	expected := r.Number
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM site_releases WHERE site_id = $1`, r.SiteID).Scan(&r.Number); err != nil {
		return fmt.Errorf("number release: %w", err)
	}
	if expected != 0 && expected != r.Number {
		// The release was compiled to read its number (import.meta.site,
		// #2784), and another release took it first.
		return site.ErrStale
	}
	err := tx.QueryRowContext(ctx, `
		INSERT INTO site_releases (id, site_id, number, source, note, file_count, total_bytes, manifest_sha256, redirects, created_by,
		                           base_number, manifest_parent, manifest_depth, rendered, headers, contract, private_maps)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF($12, ''), $13, $14, $15, $16, $17) RETURNING created_at`,
		r.ID, r.SiteID, r.Number, r.Source, r.Note, r.FileCount, r.TotalBytes, r.ManifestSHA256, redirects, r.CreatedBy,
		r.Base, r.ManifestParent, r.ManifestDepth, r.Rendered, headers, contractText(r.Contract), r.PrivateMaps,
	).Scan(&r.CreatedAt)
	if isUnique(err) {
		return site.ErrStale
	}
	if err != nil {
		return fmt.Errorf("record release: %w", err)
	}
	return nil
}

// nullChanges is a release's stored change counts, each NULL when the release
// had nothing to compare against.
type nullChanges struct {
	added, changed, removed sql.NullInt32
	bytes                   sql.NullInt64
}

func (n nullChanges) value() *site.ReleaseChanges {
	if !n.added.Valid {
		return nil
	}
	return &site.ReleaseChanges{
		Added: int(n.added.Int32), Changed: int(n.changed.Int32), Removed: int(n.removed.Int32), SizeChange: n.bytes.Int64,
	}
}

// recordChanges stores what a release changed from the one before it (#2895),
// counted by site_release_changes from the two manifests in the transaction
// that wrote it, so a list never compares manifests per row.
func recordChanges(ctx context.Context, tx *sql.Tx, r *site.Release) error {
	var n nullChanges
	err := tx.QueryRowContext(ctx, `
		UPDATE site_releases r
		   SET (changes_added, changes_changed, changes_removed, bytes_change) =
		       (SELECT c.added, c.changed, c.removed, c.bytes FROM site_release_changes(r.id) c)
		 WHERE r.id = $1
		RETURNING changes_added, changes_changed, changes_removed, bytes_change`, r.ID).
		Scan(&n.added, &n.changed, &n.removed, &n.bytes)
	if err != nil {
		return fmt.Errorf("record release changes: %w", err)
	}
	r.Changes = n.value()
	return nil
}

// fileRows are the columns of site_release_files, one slice each.
type fileRows struct {
	trees, paths, digests, types, stored []string
	sizes, gzips, brotlis                []int64
	removed                              []bool
}

func (w *fileRows) add(tree string, f site.File, removed bool) {
	w.trees, w.paths, w.digests = append(w.trees, tree), append(w.paths, f.Path), append(w.digests, f.SHA256)
	w.types, w.stored = append(w.types, f.ContentType), append(w.stored, f.StoredIn)
	w.sizes, w.gzips, w.brotlis = append(w.sizes, f.Size), append(w.gzips, f.GzipSize), append(w.brotlis, f.BrotliSize)
	w.removed = append(w.removed, removed)
}

func (w *fileRows) addTree(tree string, files []site.File, gone []string) {
	for _, f := range files {
		w.add(tree, f, false)
	}
	for _, p := range gone {
		w.add(tree, site.File{Path: p}, true)
	}
}

// insertFiles writes a release's rows in one statement, whatever their number:
// a whole file set can be 20,000 of them.
func insertFiles(ctx context.Context, tx *sql.Tx, r *site.Release) error {
	rows := &fileRows{}
	rows.addTree(site.TreeOutput, r.Files, r.Removed)
	rows.addTree(site.TreeSource, r.SourceFiles, r.SourceRemoved)
	if r.RenderIndex != nil {
		rows.add(site.TreeRender, *r.RenderIndex, false)
	}
	return insertRows(ctx, tx, r.ID, rows)
}

// insertRows writes one release's rows in one statement.
func insertRows(ctx context.Context, tx *sql.Tx, releaseID string, rows *fileRows) error {
	if len(rows.paths) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO site_release_files (release_id, tree, path, sha256, content_type, size, gzip_size, brotli_size, stored_in, removed)
		SELECT $1, f.* FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::bigint[], $7::bigint[], $8::bigint[], $9::text[], $10::boolean[]) AS f`,
		releaseID, pq.Array(rows.trees), pq.Array(rows.paths), pq.Array(rows.digests), pq.Array(rows.types), pq.Array(rows.sizes),
		pq.Array(rows.gzips), pq.Array(rows.brotlis), pq.Array(rows.stored), pq.Array(rows.removed),
	); err != nil {
		return fmt.Errorf("record files: %w", err)
	}
	return nil
}

const releaseColumns = `id, site_id, number, source, note, file_count, total_bytes, manifest_sha256, redirects, created_by, created_at, base_number, COALESCE(manifest_parent, ''), manifest_depth, rendered, pruned_at, headers, contract, private_maps, changes_added, changes_changed, changes_removed, bytes_change`

// contractText is a release's contract as stored, "" for none (#2679).
func contractText(c *site.Contract) string {
	if c == nil {
		return ""
	}
	return c.Render()
}

func scanRelease(row interface{ Scan(...any) error }) (*site.Release, error) {
	r := &site.Release{}
	var redirects, headers []byte
	var pruned sql.NullTime
	var contract string
	var changes nullChanges
	err := row.Scan(&r.ID, &r.SiteID, &r.Number, &r.Source, &r.Note, &r.FileCount, &r.TotalBytes, &r.ManifestSHA256,
		&redirects, &r.CreatedBy, &r.CreatedAt, &r.Base, &r.ManifestParent, &r.ManifestDepth, &r.Rendered, &pruned, &headers, &contract, &r.PrivateMaps,
		&changes.added, &changes.changed, &changes.removed, &changes.bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNoRelease
	}
	if err != nil {
		return nil, fmt.Errorf("read release: %w", err)
	}
	if pruned.Valid {
		at := pruned.Time
		r.Pruned, r.PrunedAt = true, &at
	}
	r.Changes = changes.value()
	r.Redirects = []site.Redirect{}
	if err := json.Unmarshal(redirects, &r.Redirects); err != nil {
		return nil, fmt.Errorf("decode redirects: %w", err)
	}
	r.Headers = []site.HeaderRule{}
	if err := json.Unmarshal(headers, &r.Headers); err != nil {
		return nil, fmt.Errorf("decode headers: %w", err)
	}
	if r.Contract, err = site.ParseContract(contract); err != nil {
		return nil, fmt.Errorf("decode contract: %w", err)
	}
	return r, nil
}

// Release reads a release by its number.
func (s *Store) Release(ctx context.Context, siteID string, number int) (*site.Release, error) {
	return scanRelease(s.db.QueryRowContext(ctx,
		`SELECT `+releaseColumns+` FROM site_releases WHERE site_id = $1 AND number = $2`, siteID, number))
}

// ReleaseByID reads a release by its id.
func (s *Store) ReleaseByID(ctx context.Context, id string) (*site.Release, error) {
	return scanRelease(s.db.QueryRowContext(ctx, `SELECT `+releaseColumns+` FROM site_releases WHERE id = $1`, id))
}

// Releases lists a site's releases, newest first.
func (s *Store) Releases(ctx context.Context, siteID string) ([]site.Release, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+releaseColumns+` FROM site_releases WHERE site_id = $1 ORDER BY number DESC`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Release{}
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list releases: %w", err)
	}
	return out, nil
}

// Files is what a release serves, in path order.
func (s *Store) Files(ctx context.Context, releaseID string) ([]site.File, error) {
	return s.Tree(ctx, releaseID, site.TreeOutput)
}

// Tree is one tree of a release in path order: for each path, the row of the
// nearest release in its chain, unless that row removes the path.
func (s *Store) Tree(ctx context.Context, releaseID, tree string) ([]site.File, error) {
	return treeOn(ctx, s.db, releaseID, tree)
}

func treeOn(ctx context.Context, q querier, releaseID, tree string) ([]site.File, error) {
	rows, err := q.QueryContext(ctx, `
		WITH RECURSIVE chain AS (
			SELECT id, manifest_parent, 0 AS depth FROM site_releases WHERE id = $1
			UNION ALL
			SELECT r.id, r.manifest_parent, c.depth + 1
			  FROM site_releases r JOIN chain c ON r.id = c.manifest_parent
		)
		SELECT path, sha256, content_type, size, gzip_size, brotli_size, stored_in FROM (
			SELECT DISTINCT ON (f.path) f.path, f.sha256, f.content_type, f.size, f.gzip_size, f.brotli_size, f.stored_in, f.removed
			  FROM site_release_files f JOIN chain c ON f.release_id = c.id
			 WHERE f.tree = $2
			 ORDER BY f.path, c.depth
		) nearest
		WHERE NOT removed ORDER BY path`, releaseID, tree)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	return scanFiles(rows)
}

// StoredFiles lists what a site holds in object storage, each object once: a
// digest shared by a thousand releases is one object, and a file stored under
// a release of its own is one object per path.
func (s *Store) StoredFiles(ctx context.Context, siteID string) ([]site.File, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT CASE WHEN f.stored_in = '' THEN '' ELSE f.path END, f.sha256, '', 0::bigint, f.gzip_size, f.brotli_size, f.stored_in
		  FROM site_release_files f JOIN site_releases r ON r.id = f.release_id
		 WHERE r.site_id = $1 AND NOT f.removed`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list stored files: %w", err)
	}
	return scanFiles(rows)
}

func scanFiles(rows *sql.Rows) ([]site.File, error) {
	defer func() { _ = rows.Close() }()
	out := []site.File{}
	for rows.Next() {
		var f site.File
		if err := rows.Scan(&f.Path, &f.SHA256, &f.ContentType, &f.Size, &f.GzipSize, &f.BrotliSize, &f.StoredIn); err != nil {
			return nil, fmt.Errorf("read file: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	return out, nil
}

// Point moves an environment's pointer and records the deployment, in one
// transaction under a compare-and-set on the release the move was decided
// against.
func (s *Store) Point(ctx context.Context, p site.Pointer) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		return point(ctx, tx, p)
	})
}

// point moves an environment to a release. The site's row is locked shared
// first: a release sweep holds it exclusively while it decides what to prune,
// so a move waits out a sweep in flight and then sees what it pruned, and a
// sweep that starts after waits for the move and keeps its release.
func point(ctx context.Context, tx *sql.Tx, p site.Pointer) error {
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM sites WHERE id = $1 FOR SHARE`, p.SiteID).Scan(new(int)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return site.ErrNotFound
		}
		return fmt.Errorf("lock site: %w", err)
	}
	if err := takesReleases(ctx, tx, p.SiteID); err != nil {
		return err
	}
	var current sql.NullInt64
	var pruned bool
	err := tx.QueryRowContext(ctx, `
		SELECT e.release_number,
		       EXISTS (SELECT 1 FROM site_releases r WHERE r.site_id = e.site_id AND r.number = $3 AND r.pruned_at IS NOT NULL)
		  FROM site_environments e WHERE e.site_id = $1 AND e.name = $2 FOR UPDATE OF e`,
		p.SiteID, p.Environment, p.To).Scan(&current, &pruned)
	if errors.Is(err, sql.ErrNoRows) {
		return site.ErrNoEnvironment
	}
	if err != nil {
		return fmt.Errorf("lock environment: %w", err)
	}
	if int(current.Int64) != p.After {
		return site.ErrStale
	}
	if pruned {
		return site.ErrPruned
	}
	if err := servedsource.Check(ctx, tx, p); err != nil {
		return err
	}
	failures, err := encodeFailures(p.Render.Failures)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE site_environments SET release_number = $3, updated_by = $4, updated_at = NOW(),
		       render_id = NULLIF($5, ''), content_stamp = $6, content_failures = `+failuresSince+`,
		       content_rendered_at = CASE WHEN $5 = '' THEN NULL ELSE NOW() END, content_next_at = $8
		 WHERE site_id = $1 AND name = $2`, p.SiteID, p.Environment, p.To, p.Actor, p.Render.ID, p.Render.Stamp, failures, timeArg(p.Render.Next)); err != nil {
		return fmt.Errorf("move environment: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO site_deployments (site_id, environment, action, from_release, to_release, actor, decided_by, detail, by_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, p.SiteID, p.Environment, p.Action, p.After, p.To, p.Actor, p.DecidedBy, p.Detail, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("record deployment: %w", err)
	}
	return nil
}

// SetStatus changes what an environment answers (#2631, #2632) and records
// the change in its history, in one transaction. The release pointer is not
// touched.
func (s *Store) SetStatus(ctx context.Context, siteID, env string, st site.EnvironmentStatus, actor string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := s.unchanged(ctx, tx, siteID, env); err != nil {
			return err
		}
		var release int
		err := tx.QueryRowContext(ctx, `
			UPDATE site_environments
			   SET status = $3, status_message = $4, back_at = $5, redirect_to = $6, redirect_keep_path = $7,
			       status_changed_by = $8, status_changed_at = NOW()
			 WHERE site_id = $1 AND name = $2
			RETURNING COALESCE(release_number, 0)`,
			siteID, env, st.Status, st.Message, st.BackAt, st.RedirectTo, st.KeepPath, actor).Scan(&release)
		if errors.Is(err, sql.ErrNoRows) {
			return site.ErrNoEnvironment
		}
		if err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		detail := st.Message
		if st.Status == site.StatusRedirect {
			detail = st.RedirectTo
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO site_deployments (site_id, environment, action, from_release, to_release, actor, detail, by_agent)
			VALUES ($1, $2, $3, $4, $4, $5, $6, $7)`, siteID, env, st.Status, release, actor, detail, producedby.ByAgent(ctx)); err != nil {
			return fmt.Errorf("record status change: %w", err)
		}
		return nil
	})
}

// timePtr is a nullable time as a pointer.
func timePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// Deployments lists an environment's moves, newest first; limit 0 is the
// default bound.
func (s *Store) Deployments(ctx context.Context, siteID, environment string, limit int) ([]site.Deployment, error) {
	if limit <= 0 {
		limit = defaultListing
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT environment, action, from_release, to_release, actor, detail, decided_by, removed_at IS NOT NULL, created_at
		  FROM site_deployments
		 WHERE site_id = $1 AND ($2 = '' OR (environment = $2 AND removed_at IS NULL)) ORDER BY id DESC LIMIT $3`, siteID, environment, limit)
	if err != nil {
		return nil, fmt.Errorf("list deployments: %w", err)
	}
	return scanDeployments(rows)
}

// scanDeployments reads the rows of a deployments query.
func scanDeployments(rows *sql.Rows) ([]site.Deployment, error) {
	defer func() { _ = rows.Close() }()
	out := []site.Deployment{}
	for rows.Next() {
		var d site.Deployment
		if err := rows.Scan(&d.Environment, &d.Action, &d.From, &d.To, &d.Actor, &d.Detail, &d.DecidedBy, &d.Removed, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("read deployment: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list deployments: %w", err)
	}
	return out, nil
}

// releaseMovesLimit bounds a release's history: the moves of one release
// past it are older than anyone reads on its page.
const releaseMovesLimit = 500

// ReleaseDeployments is every move that put a release into an environment or
// took it out, in every environment, newest first (#2895).
func (s *Store) ReleaseDeployments(ctx context.Context, siteID string, number int) ([]site.Deployment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT environment, action, from_release, to_release, actor, detail, decided_by, removed_at IS NOT NULL, created_at
		  FROM site_deployments
		 WHERE site_id = $1 AND (from_release = $2 OR to_release = $2) ORDER BY id DESC LIMIT $3`, siteID, number, releaseMovesLimit)
	if err != nil {
		return nil, fmt.Errorf("list release deployments: %w", err)
	}
	return scanDeployments(rows)
}

// FindReleases is the numbers of a site's releases whose note, or a path of
// the output files the release itself wrote (a whole release's every file, an
// amending release's changes), holds text, ignoring case (#2895). A removed
// release matches by its note alone: its file rows are gone.
func (s *Store) FindReleases(ctx context.Context, siteID, text string) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.number FROM site_releases r
		 WHERE r.site_id = $1
		   AND (strpos(lower(r.note), lower($2)) > 0
		        OR EXISTS (SELECT 1 FROM site_release_files f
		                    WHERE f.release_id = r.id AND f.tree = 'output' AND strpos(lower(f.path), lower($2)) > 0))
		 ORDER BY r.number DESC`, siteID, text)
	if err != nil {
		return nil, fmt.Errorf("find releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []int{}
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("find releases: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find releases: %w", err)
	}
	return out, nil
}

// AddDomain records a hostname, which routes at once.
func (s *Store) AddDomain(ctx context.Context, d *site.Domain) error {
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO site_domains (hostname, site_id, environment, application_id, created_by, public, is_primary, mode)
		VALUES ($1, NULLIF($2, ''), $3, NULLIF($4, ''), $5, $6, $7, COALESCE(NULLIF($8, ''), 'serve')) RETURNING created_at`,
		d.Hostname, d.SiteID, d.Environment, d.ApplicationID, d.CreatedBy, d.Public, d.Primary, d.Mode).Scan(&d.CreatedAt)
	if isUnique(err) {
		return site.ErrDomainTaken
	}
	if err != nil {
		return fmt.Errorf("add domain: %w", err)
	}
	return nil
}

const domainSelect = `
	SELECT d.hostname, COALESCE(d.site_id, ''), COALESCE(s.name, ''), d.environment, COALESCE(d.application_id, ''),
	       COALESCE(a.name, ''), d.created_by, d.created_at, d.public, d.access_changed_at, d.is_primary, d.mode,
	       COALESCE(p.hostname, ''), COALESCE(p.public, FALSE)
	  FROM site_domains d
	  LEFT JOIN sites s ON s.id = d.site_id
	  LEFT JOIN applications a ON a.id = d.application_id
	  LEFT JOIN site_domains p ON d.mode = 'redirect' AND p.site_id = d.site_id AND p.environment = d.environment AND p.is_primary`

func scanDomain(row interface{ Scan(...any) error }) (*site.Domain, error) {
	d := &site.Domain{}
	var primaryPublic bool
	err := row.Scan(&d.Hostname, &d.SiteID, &d.Site, &d.Environment, &d.ApplicationID, &d.Application, &d.CreatedBy, &d.CreatedAt,
		&d.Public, &d.AccessChangedAt, &d.Primary, &d.Mode, &d.RedirectsTo, &primaryPublic)
	d.SetPrimaryAccess(primaryPublic)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNoDomain
	}
	if err != nil {
		return nil, fmt.Errorf("read domain: %w", err)
	}
	return d, nil
}

// Domain reads one hostname's mapping.
func (s *Store) Domain(ctx context.Context, hostname string) (*site.Domain, error) {
	return scanDomain(s.db.QueryRowContext(ctx, domainSelect+` WHERE d.hostname = $1`, hostname))
}

// Domains lists every mapping.
func (s *Store) Domains(ctx context.Context) ([]site.Domain, error) {
	return s.listDomains(ctx, domainSelect+` ORDER BY d.hostname`)
}

// SiteDomains lists the hostnames added to one site.
func (s *Store) SiteDomains(ctx context.Context, siteID string) ([]site.Domain, error) {
	return s.listDomains(ctx, domainSelect+` WHERE d.site_id = $1 ORDER BY d.hostname`, siteID)
}

func (s *Store) listDomains(ctx context.Context, query string, args ...any) ([]site.Domain, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Domain{}
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	return out, nil
}

// SetDomainPublic makes a site's domain public or private, stamping when its
// access changed (#2619). An application's domain has no such setting.
func (s *Store) SetDomainPublic(ctx context.Context, hostname string, public bool) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE site_domains SET public = $2,
		       access_changed_at = CASE WHEN public <> $2 THEN NOW() ELSE access_changed_at END
		 WHERE hostname = $1 AND site_id IS NOT NULL`, hostname, public)
	if err != nil {
		return fmt.Errorf("set domain access: %w", err)
	}
	return oneRow(res, site.ErrNoDomain)
}

// errSetDomainRole is how a failure to set a domain's role is stated.
const errSetDomainRole = "set domain role: %w"

// SetDomainRole makes a site's domain its environment's primary or not, and
// sets whether it serves or redirects (#2687), in one transaction: a new
// primary takes the mark from the environment's previous one.
func (s *Store) SetDomainRole(ctx context.Context, hostname string, primary bool, mode string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if primary {
			if _, err := tx.ExecContext(ctx, `
				UPDATE site_domains o SET is_primary = FALSE
				  FROM site_domains d
				 WHERE d.hostname = $1 AND o.site_id = d.site_id AND o.environment = d.environment
				   AND o.hostname <> d.hostname AND o.is_primary`, hostname); err != nil {
				return fmt.Errorf(errSetDomainRole, err)
			}
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE site_domains SET is_primary = $2, mode = $3 WHERE hostname = $1 AND site_id IS NOT NULL`,
			hostname, primary, mode)
		if err != nil {
			return fmt.Errorf(errSetDomainRole, err)
		}
		return oneRow(res, site.ErrNoDomain)
	})
}

// RemoveDomain deletes a mapping. The domains that redirect to it open the site
// themselves from then on (#3453).
func (s *Store) RemoveDomain(ctx context.Context, hostname string) error {
	res, err := s.db.ExecContext(ctx, `
		WITH serving AS (
			UPDATE site_domains d SET mode = 'serve' FROM site_domains gone
			 WHERE gone.hostname = $1 AND gone.is_primary AND d.site_id = gone.site_id AND d.environment = gone.environment
			   AND d.hostname <> $1 AND d.mode = 'redirect')
		DELETE FROM site_domains WHERE hostname = $1`, hostname)
	if err != nil {
		return fmt.Errorf("remove domain: %w", err)
	}
	return oneRow(res, site.ErrNoDomain)
}

// routeSelect reads an environment, the release it serves, whether the host
// is private ($1, decided by the caller), the application it is a part of and
// that application's environment of the same name (#2709), which its
// endpoints run in.
const routeSelect = `
	SELECT s.id, s.name, e.name, COALESCE(e.release_number, 0), $1::boolean, COALESCE(a.name, ''),
	       COALESCE(ae.name, ''),
	       e.status, e.status_message, e.back_at, e.redirect_to, e.redirect_keep_path,
	       COALESCE(a.id, ''), e.access = 'application', e.shared_cache_seconds, COALESCE(e.render_id, ''),
	       EXTRACT(EPOCH FROM e.content_next_at - now())::float8
	  FROM site_environments e JOIN sites s ON s.id = e.site_id
	  LEFT JOIN application_parts p ON p.kind = 'site' AND p.part_id = s.name || '/' || e.name
	  LEFT JOIN applications a ON a.id = p.application_id
	  LEFT JOIN application_environments ae ON ae.application_id = a.id AND ae.name = e.name`

// RouteHost is what an added hostname serves.
func (s *Store) RouteHost(ctx context.Context, hostname string) (*site.Route, error) {
	d, err := s.Domain(ctx, hostname)
	if err != nil {
		return nil, err
	}
	if d.ApplicationID != "" {
		return &site.Route{Application: d.Application, Hostname: d.Hostname}, nil
	}
	if d.Mode == site.DomainRedirect && d.RedirectsTo != "" {
		return d.RedirectRoute(), nil
	}
	r, err := s.routeOf(ctx, routeSelect+` WHERE s.id = $2 AND e.name = $3`, !d.Public, d.SiteID, d.Environment)
	if err != nil {
		return nil, err
	}
	r.Hostname = d.Hostname
	return r, nil
}

// RouteOwn is what a site's main address serves: the environment it is given
// to, ErrNoDomain when it is given to none. An address on the pages domain is
// always private (#2619).
func (s *Store) RouteOwn(ctx context.Context, siteName string) (*site.Route, error) {
	return s.routeOf(ctx, routeSelect+` WHERE s.name = $2 AND e.name = s.main_environment`, true, siteName)
}

// RouteEnv is what <site>--<env> serves, always private (#2619).
func (s *Store) RouteEnv(ctx context.Context, siteName, env string) (*site.Route, error) {
	return s.routeOf(ctx, routeSelect+` WHERE s.name = $2 AND e.name = $3`, true, siteName, env)
}

func (s *Store) routeOf(ctx context.Context, query string, args ...any) (*site.Route, error) {
	r := &site.Route{}
	var number int
	var render string
	var backAt sql.NullTime
	var next sql.NullFloat64
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&r.SiteID, &r.Site, &r.Environment, &number, &r.Private, &r.PartOf, &r.PartOfEnvironment,
		&r.Status.Status, &r.Status.Message, &backAt, &r.Status.RedirectTo, &r.Status.KeepPath, &r.PartOfID, &r.ApplicationAccess, &r.SharedCacheSeconds, &render, &next)
	r.Status.BackAt = timePtr(backAt)
	if next.Valid {
		r.ContentUntil = time.Now().Add(time.Duration(next.Float64 * float64(time.Second)))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNoDomain
	}
	if err != nil {
		return nil, fmt.Errorf("read route: %w", err)
	}
	if number > 0 {
		if r.Release, err = s.Release(ctx, r.SiteID, number); err != nil {
			return nil, err
		}
		r.Release.RenderID = render
	}
	return r, nil
}

// Hosts lists every hostname that routes.
func (s *Store) Hosts(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT hostname FROM site_domains`)
	if err != nil {
		return nil, fmt.Errorf("list hostnames: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, fmt.Errorf("read hostname: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list hostnames: %w", err)
	}
	return out, nil
}

// ApplicationHosts lists the hostnames of the site environments an
// application holds as parts: each added domain, and the site's own address
// under pagesDomain where the part is its default environment.
func (s *Store) ApplicationHosts(ctx context.Context, applicationID, pagesDomain string) ([]string, error) {
	byEnv, err := s.ApplicationHostsByEnvironment(ctx, applicationID, pagesDomain)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, env := range slices.Sorted(maps.Keys(byEnv)) {
		out = append(out, byEnv[env]...)
	}
	return out, nil
}

// ApplicationHostsByEnvironment is ApplicationHosts by the site environment's
// name, which is the application environment each host runs (#2709, #2822).
func (s *Store) ApplicationHostsByEnvironment(ctx context.Context, applicationID, pagesDomain string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT split_part(p.part_id, '/', 2), d.hostname
		  FROM application_parts p
		  JOIN sites st ON st.name = split_part(p.part_id, '/', 1)
		  JOIN site_domains d ON d.site_id = st.id AND d.environment = split_part(p.part_id, '/', 2)
		 WHERE p.application_id = $1 AND p.kind = 'site'
		UNION ALL
		SELECT split_part(p.part_id, '/', 2), split_part(p.part_id, '/', 1) || '--' || split_part(p.part_id, '/', 2) || '.' || $2
		  FROM application_parts p
		 WHERE p.application_id = $1 AND p.kind = 'site' AND $2 <> ''
		UNION ALL
		SELECT split_part(p.part_id, '/', 2), st.name || '.' || $2
		  FROM application_parts p
		  JOIN sites st ON st.name = split_part(p.part_id, '/', 1) AND st.main_environment = split_part(p.part_id, '/', 2)
		 WHERE p.application_id = $1 AND p.kind = 'site' AND $2 <> ''`, applicationID, pagesDomain)
	if err != nil {
		return nil, fmt.Errorf("list application hosts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var env, h string
		if err := rows.Scan(&env, &h); err != nil {
			return nil, fmt.Errorf("read hostname: %w", err)
		}
		out[env] = append(out[env], h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list application hosts: %w", err)
	}
	return out, nil
}

// ExpireHandoffs removes the used codes past their expiry.
func (s *Store) ExpireHandoffs(ctx context.Context, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM page_handoffs WHERE expires_at < $1`, now); err != nil {
		return fmt.Errorf("expire handoffs: %w", err)
	}
	return nil
}

// UseHandoff records a handoff code's hash, reporting false when it was used
// before.
func (s *Store) UseHandoff(ctx context.Context, codeHash string, expires time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO page_handoffs (code_hash, expires_at) VALUES ($1, $2) ON CONFLICT (code_hash) DO NOTHING`, codeHash, expires)
	if err != nil {
		return false, fmt.Errorf("record handoff: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("record handoff: %w", err)
	}
	return n == 1, nil
}

// Certificates reads the certificate state of each named hostname that has
// been checked (#3114), keyed by hostname.
func (s *Store) Certificates(ctx context.Context, hosts []string) (map[string]*site.Certificate, error) {
	out := map[string]*site.Certificate{}
	if len(hosts) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT hostname, state, issuer, not_after, last_error, addresses, expected, checked_at, requested_at
		  FROM site_domain_certificates WHERE hostname = ANY($1)`, pq.Array(hosts))
	if err != nil {
		return nil, fmt.Errorf("read certificates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var host string
		c := &site.Certificate{}
		var notAfter, requested sql.NullTime
		if err := rows.Scan(&host, &c.State, &c.Issuer, &notAfter, &c.LastError, pq.Array(&c.Addresses),
			pq.Array(&c.Expected), &c.CheckedAt, &requested); err != nil {
			return nil, fmt.Errorf("read certificates: %w", err)
		}
		c.NotAfter, c.RequestedAt = timePtr(notAfter), timePtr(requested)
		out[host] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read certificates: %w", err)
	}
	return out, nil
}

// PutCertificate records a check of host. A new expiry clears the notice
// last sent, so a renewed certificate is warned about again when it nears
// its own. A domain removed meanwhile records nothing.
func (s *Store) PutCertificate(ctx context.Context, host string, c site.Certificate) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO site_domain_certificates (hostname, state, issuer, not_after, last_error, addresses, expected, checked_at, requested_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9 WHERE EXISTS (SELECT 1 FROM site_domains WHERE hostname = $1)
		ON CONFLICT (hostname) DO UPDATE SET
		       state = EXCLUDED.state, issuer = EXCLUDED.issuer, not_after = EXCLUDED.not_after,
		       last_error = EXCLUDED.last_error, addresses = EXCLUDED.addresses, expected = EXCLUDED.expected,
		       checked_at = EXCLUDED.checked_at,
		       requested_at = COALESCE(EXCLUDED.requested_at, site_domain_certificates.requested_at),
		       warned_days = CASE WHEN site_domain_certificates.not_after IS NOT DISTINCT FROM EXCLUDED.not_after
		                          THEN site_domain_certificates.warned_days END`,
		host, c.State, c.Issuer, c.NotAfter, c.LastError, pq.Array(nonNilStrings(c.Addresses)),
		pq.Array(nonNilStrings(c.Expected)), c.CheckedAt, c.RequestedAt)
	if err != nil {
		return fmt.Errorf("record certificate: %w", err)
	}
	return nil
}

// nonNilStrings is s, or an empty list for nil: the columns are NOT NULL.
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// DueCertificates is up to limit hostnames whose certificate was last read
// before cutoff, or never, the longest waiting first.
func (s *Store) DueCertificates(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	out, err := s.queryStrings(ctx, `
		SELECT d.hostname FROM site_domains d
		  LEFT JOIN site_domain_certificates c ON c.hostname = d.hostname
		 WHERE c.checked_at IS NULL OR c.checked_at < $1
		 ORDER BY c.checked_at NULLS FIRST, d.hostname LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, fmt.Errorf("due certificates: %w", err)
	}
	return out, nil
}

// ClaimCertificateWarning records that the notice for days before expiry was
// sent for host's certificate expiring at notAfter, true only for the one
// caller that records it: a notice is sent once, by one replica.
func (s *Store) ClaimCertificateWarning(ctx context.Context, host string, notAfter time.Time, days int) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE site_domain_certificates SET warned_days = $3
		 WHERE hostname = $1 AND not_after = $2 AND (warned_days IS NULL OR warned_days > $3)`, host, notAfter, days)
	if err != nil {
		return false, fmt.Errorf("claim certificate warning: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim certificate warning: %w", err)
	}
	return n == 1, nil
}
