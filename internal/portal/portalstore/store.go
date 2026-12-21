// Package portalstore holds the portal's PostgreSQL stores: assets, shares and
// collections, together with the ranked-search queries over them.
//
// The three sit together because they share one statement builder, one set of
// column constants and one family of row scanners; asset version history has
// none of that in common and lives in internal/portal/portalversions, and the
// no-database implementations of the same contracts in internal/portal/portalnoop.
package portalstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/portal/assetsources"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareaccess"
)

// psq is the PostgreSQL statement builder with dollar placeholders.
var psq = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// SQL column-name constants shared by the store's query builders. Reusing one
// constant per column avoids duplicate literals (goconst).
const (
	colOwnerID     = "owner_id"
	colOwnerEmail  = "owner_email"
	colName        = "name"
	colDescription = "description"
	colContentType = "content_type"

	// Target columns on portal_shares, interpolated into the aggregate the
	// asset and collection summary queries share.
	colAssetID      = "asset_id"
	colCollectionID = "collection_id"
)

// nullString maps an empty string to SQL NULL, which is how the share table
// records "this share does not target that kind of object" and "no recipient".
func nullString(v string) sql.NullString {
	return sql.NullString{String: v, Valid: v != ""}
}

// --- PostgreSQL AssetStore ---

type postgresAssetStore struct {
	db *sql.DB
	// index receives a write-path index-job enqueue after an asset write
	// commits, so a saved or renamed asset enters ranked search in roughly
	// the time one embed takes rather than on the reconciler's next sweep
	// (#1256). Nil when no queue is wired; every call on it is nil-safe.
	index *indexjobs.Producer
	// producers records what wrote each asset (#1569). Insert is the funnel
	// every asset's creation passes through -- save_asset, manage_asset, the
	// exports, the managed-script output writer -- so the producer is noted
	// here rather than at each of them. Nil on a deployment with no store,
	// where the note is skipped and the write is unaffected.
	producers producedby.Store
}

// NewPostgresAssetStore creates a new PostgreSQL asset store. producers records
// what produced each asset and may be nil, which records nothing. Pass
// indexjobs.WithProducer to have asset writes enqueue their own index job;
// without it, assets are indexed on the reconciler's next sweep.
func NewPostgresAssetStore(db *sql.DB, producers producedby.Store, opts ...indexjobs.StoreOption) portaldomain.AssetStore {
	return &postgresAssetStore{
		db:        db,
		index:     indexjobs.ResolveStoreOptions(opts).Producer,
		producers: producers,
	}
}

func (s *postgresAssetStore) Insert(ctx context.Context, asset portaldomain.Asset) error { //nolint:revive // interface impl
	// Normalize nil to empty slice so the column never holds JSON
	// `null`. A nil tags slice serialized as JSON null is what blanked
	// the portal: the React asset list does `asset.tags.slice(...)`
	// and one null row kills the entire render tree.
	if asset.Tags == nil {
		asset.Tags = []string{}
	}
	tags, err := json.Marshal(asset.Tags)
	if err != nil {
		return fmt.Errorf("marshaling tags: %w", err)
	}
	// CapturesTotal is set by a read that bounded the captures it returned, and
	// an asset built from such a read (a copy, an export adapter) carries it.
	// It describes a response, not the row, and is cleared before the write so
	// it cannot be stored as part of the asset's own provenance (#1623).
	stored := asset.Provenance
	stored.CapturesTotal = 0
	prov, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("marshaling provenance: %w", err)
	}

	// Zero is the correct initial value — CreateVersion increments it to 1.
	currentVersion := asset.CurrentVersion

	// Use NULL for empty idempotency keys so the partial unique index works correctly.
	var idempotencyKey *string
	if asset.IdempotencyKey != "" {
		idempotencyKey = &asset.IdempotencyKey
	}

	query := `
		INSERT INTO portal_assets
		(id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, size_bytes, tags, provenance, session_id, current_version, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
	`
	_, err = s.db.ExecContext(ctx, query,
		asset.ID, asset.OwnerID, asset.OwnerEmail, asset.Name, asset.Description,
		asset.ContentType, asset.S3Bucket, asset.S3Key, asset.SizeBytes,
		tags, prov, asset.SessionID, currentVersion, idempotencyKey,
	)
	if err != nil {
		return fmt.Errorf("inserting asset: %w", err)
	}
	// After the write, never before: a job claimed while the row still holds its
	// pre-write text would have the worker stamp that snapshot as current.
	s.index.NotifyWrite(ctx, asset.ID)
	assetsources.Note(ctx, s.db, asset.ID, asset.Provenance.Captures, true) // what a view filters by (#2505)
	// The create, recorded against whatever produced it. The first version's
	// content is written straight after this by CreateVersion, which does not
	// count that version again: one save is one write, not two.
	producedby.Note(ctx, s.producers, producedby.Write{
		TargetKind: producedby.TargetAsset,
		TargetID:   asset.ID,
		Created:    true,
		Version:    currentVersion,
	})
	return nil
}

func (s *postgresAssetStore) Get(ctx context.Context, id string) (*portaldomain.Asset, error) { //nolint:revive // interface impl
	query := `
		SELECT id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key,
		       thumbnail_s3_key, thumbnail_dark_s3_key, thumbnail_version, thumbnail_dark_version,
		       thumbnail_renderer, thumbnail_failure, thumbnail_failed_version,
		       size_bytes, tags, provenance, session_id, current_version,
		       created_at, updated_at, deleted_at, COALESCE(idempotency_key, ''), max_versions, COALESCE(released_version, 0), COALESCE(published_version, 0),
		       ` + assetMarkColumns + `
		FROM portal_assets WHERE id = $1
	`
	var asset portaldomain.Asset
	var tags, prov []byte
	var deletedAt sql.NullTime
	var maxVersions sql.NullInt64

	err := s.db.QueryRowContext(ctx, query, id).Scan(
		assetScanDest(&asset, &tags, &prov, &deletedAt, &maxVersions)...,
	)
	if err != nil {
		return nil, fmt.Errorf("querying asset: %w", err)
	}

	if err := finishScannedAsset(&asset, tags, prov, deletedAt, maxVersions); err != nil {
		return nil, err
	}
	servedAt(ctx, &asset)

	return &asset, nil
}

func (s *postgresAssetStore) GetByIdempotencyKey(ctx context.Context, ownerID, key string) (*portaldomain.Asset, error) { //nolint:revive // interface impl
	query := `
		SELECT id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key,
		       thumbnail_s3_key, thumbnail_dark_s3_key, thumbnail_version, thumbnail_dark_version,
		       thumbnail_renderer, thumbnail_failure, thumbnail_failed_version,
		       size_bytes, tags, provenance, session_id, current_version,
		       created_at, updated_at, deleted_at, COALESCE(idempotency_key, ''), max_versions, COALESCE(released_version, 0), COALESCE(published_version, 0),
		       ` + assetMarkColumns + `
		FROM portal_assets
		WHERE owner_id = $1 AND idempotency_key = $2 AND deleted_at IS NULL
	`
	var asset portaldomain.Asset
	var tags, prov []byte
	var deletedAt sql.NullTime
	var maxVersions sql.NullInt64

	err := s.db.QueryRowContext(ctx, query, ownerID, key).Scan(
		assetScanDest(&asset, &tags, &prov, &deletedAt, &maxVersions)...,
	)
	if err != nil {
		return nil, fmt.Errorf("querying asset by idempotency key: %w", err)
	}

	if err := finishScannedAsset(&asset, tags, prov, deletedAt, maxVersions); err != nil {
		return nil, err
	}
	servedAt(ctx, &asset)

	return &asset, nil
}

func (s *postgresAssetStore) GetByIDs(ctx context.Context, ids []string) (map[string]*portaldomain.Asset, error) { //nolint:revive // interface impl
	if len(ids) == 0 {
		return map[string]*portaldomain.Asset{}, nil
	}

	query := `
		SELECT id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key,
		       thumbnail_s3_key, thumbnail_dark_s3_key, thumbnail_version, thumbnail_dark_version,
		       thumbnail_renderer, thumbnail_failure, thumbnail_failed_version,
		       size_bytes, tags, provenance, session_id, current_version,
		       created_at, updated_at, deleted_at, COALESCE(idempotency_key, ''), max_versions, COALESCE(released_version, 0), COALESCE(published_version, 0),
		       ` + assetMarkColumns + `
		FROM portal_assets WHERE id = ANY($1) AND deleted_at IS NULL
	`
	rows, err := s.db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("querying assets by IDs: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	result := make(map[string]*portaldomain.Asset, len(ids))
	for rows.Next() {
		var asset portaldomain.Asset
		var tags, prov []byte
		var deletedAt sql.NullTime
		var maxVersions sql.NullInt64

		if err := rows.Scan(
			assetScanDest(&asset, &tags, &prov, &deletedAt, &maxVersions)...,
		); err != nil {
			return nil, fmt.Errorf("scanning asset row: %w", err)
		}

		if err := finishScannedAsset(&asset, tags, prov, deletedAt, maxVersions); err != nil {
			return nil, err
		}
		servedAt(ctx, &asset)

		a := asset
		result[a.ID] = &a
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating asset rows: %w", err)
	}

	return result, nil
}

func (s *postgresAssetStore) List(ctx context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, int, error) { //nolint:revive // interface impl
	total, err := s.countAssets(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	assets, err := s.listedAssets(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	return assets, total, nil
}

// listedAssets reads the listing's page of rows, without counting the rows
// there are: a ranking has its own count, and its page is the ids it names.
func (s *postgresAssetStore) listedAssets(ctx context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, error) {
	assets, err := s.queryAssets(ctx, filter)
	if err != nil {
		return nil, err
	}

	// Populate collection associations for each asset.
	if err := s.populateCollections(ctx, assets); err != nil {
		return nil, fmt.Errorf("populating collections: %w", err)
	}
	return assets, nil
}

// buildAssetCount renders the listing's count statement. It is a function so a
// test can hand the statement a filter assembles to a real PostgreSQL to parse
// and plan (#1512): the ownership arm is built rather than written down, so
// nothing in the source reaches it otherwise.
func buildAssetCount(filter portaldomain.AssetFilter) (query string, args []any, err error) {
	qb := applyAssetFilter(psq.Select("COUNT(*)").From("portal_assets"), filter).
		Where("deleted_at IS NULL")
	return qb.ToSql() //nolint:wrapcheck // rendered by the caller, which wraps
}

// assetListColumns is the listing's projection, in assetScanDest order, with
// the provenance summary in place of the provenance itself (#1623). The page
// statement and the thumbnail claim both return listing rows, so both read
// this one definition.
func assetListColumns() []string {
	return []string{
		"id", "owner_id", "owner_email", "name", "description", "content_type", "s3_bucket", "s3_key",
		"thumbnail_s3_key", "thumbnail_dark_s3_key", "thumbnail_version", "thumbnail_dark_version",
		"thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_version",
		"size_bytes", "tags", provenanceSummaryExpr("provenance"), "session_id", "current_version",
		"created_at", "updated_at", "deleted_at", "COALESCE(idempotency_key, '')", "max_versions", "COALESCE(released_version, 0)", "COALESCE(published_version, 0)",
		assetStatusColumn, assetVerificationColumn,
	}
}

// assetStatusColumn and assetVerificationColumn read an asset's status and its
// unexpired verification (#2502, #2503) as JSON beside its row, so every read
// that scans an asset carries both. A verification past its expiry reads as
// none: that is the badge being removed when the date passes.
const (
	assetStatusColumn = `(SELECT json_build_object('value', st.status, 'note', st.note, 'set_by', st.set_by, 'set_at', st.set_at)` +
		` FROM portal_asset_status st WHERE st.asset_id = portal_assets.id)`
	assetVerificationColumn = `(SELECT json_build_object('verified_by', v.verified_by, 'verified_at', v.verified_at,` +
		` 'verified_version', v.verified_version, 'note', v.note, 'expires_at', v.expires_at)` +
		` FROM portal_asset_verifications v WHERE v.asset_id = portal_assets.id AND (v.expires_at IS NULL OR v.expires_at > NOW()))`
	assetMarkColumns = assetStatusColumn + ", " + assetVerificationColumn
)

// buildAssetSelect renders the listing's page statement, for the same reason.
func buildAssetSelect(filter portaldomain.AssetFilter) (query string, args []any, err error) {
	qb := applyAssetFilter(psq.Select(assetListColumns()...).From("portal_assets"), filter).
		Where("deleted_at IS NULL").
		OrderBy(filter.Order()...)
	if limit := filter.EffectiveLimit(); limit > 0 {
		qb = qb.Limit(uint64(limit)) //nolint:gosec // validated positive
	}
	if filter.Offset > 0 {
		qb = qb.Offset(uint64(filter.Offset)) //nolint:gosec // validated positive
	}
	return qb.ToSql() //nolint:wrapcheck // rendered by the caller, which wraps
}

func (s *postgresAssetStore) countAssets(ctx context.Context, filter portaldomain.AssetFilter) (int, error) {
	countQuery, countArgs, err := buildAssetCount(filter)
	if err != nil {
		return 0, fmt.Errorf("building count query: %w", err)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return 0, fmt.Errorf("counting assets: %w", err)
	}
	return total, nil
}

func (s *postgresAssetStore) queryAssets(ctx context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, error) {
	selectQuery, selectArgs, err := buildAssetSelect(filter)
	if err != nil {
		return nil, fmt.Errorf("building select query: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, selectArgs...) //nolint:gosec // builder-generated query
	if err != nil {
		return nil, fmt.Errorf("querying assets: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var assets []portaldomain.Asset
	for rows.Next() {
		asset, scanErr := scanAssetRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		servedAt(ctx, &asset)
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating asset rows: %w", err)
	}

	return assets, nil
}

// populateCollections fetches collection associations for a batch of assets in one query.
func (s *postgresAssetStore) populateCollections(ctx context.Context, assets []portaldomain.Asset) error {
	if len(assets) == 0 {
		return nil
	}

	ids := make([]string, len(assets))
	for i, a := range assets {
		ids[i] = a.ID
	}

	query := `
		SELECT ci.asset_id, pc.id, pc.name
		FROM portal_collection_items ci
		JOIN portal_collection_sections cs ON cs.id = ci.section_id
		JOIN portal_collections pc ON pc.id = cs.collection_id AND pc.deleted_at IS NULL
		WHERE ci.asset_id = ANY($1)
		ORDER BY pc.name
	`
	collRows, err := s.db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("querying asset collections: %w", err)
	}
	defer collRows.Close() //nolint:errcheck // best-effort cleanup

	collMap := make(map[string][]portaldomain.AssetCollectionRef)
	for collRows.Next() {
		var assetID, collID, collName string
		if err := collRows.Scan(&assetID, &collID, &collName); err != nil {
			return fmt.Errorf("scanning collection ref: %w", err)
		}
		collMap[assetID] = append(collMap[assetID], portaldomain.AssetCollectionRef{ID: collID, Name: collName})
	}
	if err := collRows.Err(); err != nil {
		return fmt.Errorf("iterating collection refs: %w", err)
	}

	// Deduplicate (an asset can appear in multiple sections of the same collection)
	for i := range assets {
		refs := collMap[assets[i].ID]
		seen := make(map[string]bool)
		var deduped []portaldomain.AssetCollectionRef
		for _, ref := range refs {
			if !seen[ref.ID] {
				seen[ref.ID] = true
				deduped = append(deduped, ref)
			}
		}
		assets[i].Collections = deduped
	}
	return nil
}

// capturesArrayExpr renders the asset's captures as an array whatever the
// column holds. A row whose provenance is JSON null, or whose captures key is
// absent (every asset saved before #1320 carries tool_calls and no captures),
// reads as the empty array rather than as SQL NULL, so the expressions built
// on it answer with zeros instead of nothing.
func capturesArrayExpr(col string) string {
	return `CASE WHEN jsonb_typeof(` + col + ` -> 'captures') = 'array'
			THEN ` + col + ` -> 'captures' ELSE '[]'::jsonb END`
}

// provenanceSummaryExpr renders a listing row's provenance summary: how many
// captures the asset holds, how many calls they record between them, when the
// first and last were taken, and who took the last one.
//
// It replaces the provenance column in every listing projection (#1623).
// Nothing bounds how many captures an asset accumulates -- one is appended per
// content write, so an asset a scheduled script refreshes hourly gains one an
// hour -- and a listing that carried them was larger than the assets it named.
// The summary is computed rather than materialized so it cannot drift from the
// column it describes: there is no second copy to maintain across the append,
// the prune, and the sweep that trims history.
func provenanceSummaryExpr(col string) string {
	captures := capturesArrayExpr(col)
	return `jsonb_build_object(
			'captures', jsonb_array_length(` + captures + `),
			'calls', (
				SELECT COALESCE(SUM(jsonb_array_length(
					CASE WHEN jsonb_typeof(c -> 'calls') = 'array' THEN c -> 'calls' ELSE '[]'::jsonb END
				)), 0)
				FROM jsonb_array_elements(` + captures + `) AS c
			),
			'first_captured_at', (` + captures + `) -> 0 ->> 'captured_at',
			'last_captured_at', (` + captures + `) -> -1 ->> 'captured_at',
			'last_tool', (` + captures + `) -> -1 ->> 'tool',
			'last_session_id', (` + captures + `) -> -1 ->> 'session_id'
		)`
}

// appendProvenanceCaptureSQL appends one capture to portal_assets.provenance.
//
// The append is done in the statement rather than read-modify-write in Go so
// two writes to the same asset cannot lose a capture: every reference to
// provenance on the right-hand side reads the pre-update row under the same
// row lock. The jsonb_typeof guards keep a row whose provenance is JSON null,
// or whose captures key holds something other than an array, from silently
// swallowing the append — pre-#1320 rows carry tool_calls and no captures key,
// and the COALESCE arm is what starts the list for them.
const appendProvenanceCaptureSQL = `
	UPDATE portal_assets
	SET provenance = jsonb_set(
			CASE WHEN jsonb_typeof(provenance) = 'object' THEN provenance ELSE '{}'::jsonb END,
			'{captures}',
			CASE WHEN jsonb_typeof(provenance -> 'captures') = 'array'
				THEN provenance -> 'captures' ELSE '[]'::jsonb END || $1::jsonb
		)
	WHERE id = $2 AND deleted_at IS NULL
`

// AppendProvenanceCapture records one more capture on an asset without
// touching the captures already there or the asset's updated_at: what fed a
// write is recorded by the write, not by a later edit of the row.
func (s *postgresAssetStore) AppendProvenanceCapture(ctx context.Context, id string, capture portaldomain.ProvenanceCapture) error { //nolint:revive // interface impl
	payload, err := json.Marshal([]portaldomain.ProvenanceCapture{capture})
	if err != nil {
		return fmt.Errorf("marshaling provenance capture: %w", err)
	}
	result, err := s.db.ExecContext(ctx, appendProvenanceCaptureSQL, payload, id)
	if err != nil {
		return fmt.Errorf("appending provenance capture: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("asset not found or deleted: %s", id)
	}
	assetsources.Note(ctx, s.db, id, []portaldomain.ProvenanceCapture{capture}, false)
	return nil
}

// listProvenanceCapturesSQL reads one page of an asset's captures, newest
// first, alongside how many the asset holds.
//
// The page is cut in the statement rather than by loading the array into Go:
// the read exists because an asset's captures grow without bound (#1623), so
// the one thing it must not do is materialize all of them to return twenty.
// WITH ORDINALITY carries each capture's position in the stored array, which
// is the write order, so ordering by it descending is newest first.
const listProvenanceCapturesSQL = `
	WITH src AS (
		SELECT CASE WHEN jsonb_typeof(provenance -> 'captures') = 'array'
			THEN provenance -> 'captures' ELSE '[]'::jsonb END AS captures
		FROM portal_assets
		WHERE id = $1 AND deleted_at IS NULL
	)
	SELECT jsonb_array_length(src.captures),
	       COALESCE((
	           SELECT jsonb_agg(page.capture ORDER BY page.ord DESC)
	           FROM (
	               SELECT c.capture, c.ord
	               FROM jsonb_array_elements(src.captures) WITH ORDINALITY AS c(capture, ord)
	               ORDER BY c.ord DESC
	               OFFSET $2 LIMIT $3
	           ) AS page
	       ), '[]'::jsonb)
	FROM src
`

// ListProvenanceCaptures returns one page of an asset's captures, newest
// first, and how many the asset holds in total.
func (s *postgresAssetStore) ListProvenanceCaptures(ctx context.Context, id string, offset, limit int) ([]portaldomain.ProvenanceCapture, int, error) { //nolint:revive // interface impl
	offset, limit = portaldomain.ClampProvenancePage(offset, limit)

	var total int
	var page []byte
	err := s.db.QueryRowContext(ctx, listProvenanceCapturesSQL, id, offset, limit).Scan(&total, &page)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, fmt.Errorf("asset not found or deleted: %s", id)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("reading provenance captures: %w", err)
	}

	captures := []portaldomain.ProvenanceCapture{}
	if err := json.Unmarshal(page, &captures); err != nil {
		return nil, 0, fmt.Errorf("unmarshaling provenance captures: %w", err)
	}
	return captures, total, nil
}

func (s *postgresAssetStore) Update(ctx context.Context, id string, updates portaldomain.AssetUpdate) error { //nolint:revive // interface impl
	qb, err := applyUpdateFields(psq.Update("portal_assets"), updates)
	if err != nil {
		return err
	}

	// A capture of an asset's thumbnail is platform state, not a change the
	// owner made, so it leaves updated_at where it is (#1466). That column is
	// what the portal's Updated sort orders by and what every asset card shows,
	// and a pass that re-captures a library's pending thumbnails would
	// otherwise re-date every asset in it to the day the pass ran.
	if !updates.IsThumbnailOnly() {
		qb = qb.Set("updated_at", time.Now())
	}
	qb = qb.Where(sq.Eq{"id": id}).Where("deleted_at IS NULL")

	query, args, err := qb.ToSql()
	if err != nil {
		return fmt.Errorf("building update query: %w", err)
	}

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("updating asset: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("asset not found or deleted: %s", id)
	}

	if assetIndexTextChanged(updates) {
		s.index.NotifyWrite(ctx, id)
	}
	return nil
}

// applyScalarUpdates sets the non-indexed scalar columns (content type, storage
// keys, size, and the light/dark thumbnail keys) that do not affect the search
// embedding. Returns the builder and whether any column was set.
func applyScalarUpdates(qb sq.UpdateBuilder, updates portaldomain.AssetUpdate) (sq.UpdateBuilder, bool) {
	changed := false
	if updates.ContentType != "" {
		qb = qb.Set("content_type", updates.ContentType)
		changed = true
	}
	if updates.S3Key != "" {
		qb = qb.Set("s3_key", updates.S3Key)
		changed = true
	}
	if updates.HasContent {
		// The renderer's attempts were spent on the old content (#1868).
		qb = qb.Set("size_bytes", updates.SizeBytes).Set("thumbnail_attempts", 0)
		changed = true
	}
	qb, thumbnailChanged := applyThumbnailUpdates(qb, updates)
	changed = changed || thumbnailChanged
	// Clearing wins over setting: an update that says both "inherit the
	// platform default" and "keep N" is contradictory, and inheriting is the
	// state a caller can always get back out of.
	switch {
	case updates.ClearMaxVersions:
		qb = qb.Set("max_versions", nil)
		changed = true
	case updates.MaxVersions != nil:
		qb = qb.Set("max_versions", *updates.MaxVersions)
		changed = true
	}
	return qb, changed
}

// applyThumbnailUpdates sets the columns that record an asset's tile: the
// stored keys, the versions they were drawn from, the renderer generation, and
// a recorded failure (#1787). Every one of them is platform state, which is
// why an update carrying only these leaves updated_at alone.
func applyThumbnailUpdates(qb sq.UpdateBuilder, updates portaldomain.AssetUpdate) (sq.UpdateBuilder, bool) {
	sets := []struct {
		column string
		set    bool
		value  any
	}{
		{"thumbnail_s3_key", updates.ThumbnailS3Key != nil, deref(updates.ThumbnailS3Key)},
		{"thumbnail_dark_s3_key", updates.ThumbnailDarkS3Key != nil, deref(updates.ThumbnailDarkS3Key)},
		{"thumbnail_version", updates.ThumbnailVersion != nil, deref(updates.ThumbnailVersion)},
		{"thumbnail_dark_version", updates.ThumbnailDarkVersion != nil, deref(updates.ThumbnailDarkVersion)},
		{"thumbnail_renderer", updates.ThumbnailRenderer != nil, deref(updates.ThumbnailRenderer)},
		{"thumbnail_failure", updates.ThumbnailFailure != nil, deref(updates.ThumbnailFailure)},
		{"thumbnail_failed_version", updates.ThumbnailFailedVersion != nil, deref(updates.ThumbnailFailedVersion)},
	}
	changed := false
	for _, s := range sets {
		if s.set {
			qb = qb.Set(s.column, s.value)
			changed = true
		}
	}
	if updates.ReleaseThumbnailClaim {
		qb = qb.Set("thumbnail_claimed_until", nil)
	}
	if updates.ReleaseThumbnailClaim || updates.ResetThumbnailAttempts {
		qb = qb.Set("thumbnail_attempts", 0)
		changed = true
	}
	return qb, changed
}

// deref is *p, or the zero value when p is nil; the caller tests nil itself.
func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// assetIndexTextChanged reports whether an update touches a field
// portal.AssetIndexText composes, which is both the signal to drop the stored
// vector and the signal to enqueue the row's re-embed. One definition so the
// clear and the enqueue cannot disagree about what "the indexed text moved"
// means.
func assetIndexTextChanged(updates portaldomain.AssetUpdate) bool {
	return updates.Name != nil || updates.Description != nil || updates.Tags != nil
}

func applyUpdateFields(qb sq.UpdateBuilder, updates portaldomain.AssetUpdate) (sq.UpdateBuilder, error) {
	hasUpdates := false
	if updates.Name != nil {
		qb = qb.Set("name", *updates.Name)
		hasUpdates = true
	}
	if updates.Description != nil {
		qb = qb.Set("description", *updates.Description)
		hasUpdates = true
	}
	if updates.Tags != nil {
		tags, err := json.Marshal(updates.Tags)
		if err != nil {
			return qb, fmt.Errorf("marshaling tags: %w", err)
		}
		qb = qb.Set("tags", tags)
		hasUpdates = true
	}
	var scalarChanged bool
	qb, scalarChanged = applyScalarUpdates(qb, updates)
	if scalarChanged {
		hasUpdates = true
	}
	if !hasUpdates {
		return qb, errors.New("no fields to update")
	}
	// When an indexed field (name, description, tags) changes, drop the
	// embedding; the write path then enqueues the row's own index job, so the
	// re-embed happens off the request path but within one embed rather than on
	// the reconciler's next sweep. A content-only or thumbnail edit leaves the
	// vector intact.
	// The embedding columns are added by migration 000063, which (like all
	// migrations) runs at startup before any request is served, so they always
	// exist when this code path executes.
	if assetIndexTextChanged(updates) {
		// Use literal NULL (not a bound nil parameter) for the vector and hash
		// columns so the clear matches the collection and prompt stores and never
		// relies on the driver inferring a parameter type for the vector column.
		qb = qb.Set("embedding", sq.Expr("NULL")).
			Set("embedding_model", "").
			Set("embedding_text_hash", sq.Expr("NULL"))
	}
	return qb, nil
}

func (s *postgresAssetStore) SoftDelete(ctx context.Context, id string) error { //nolint:revive // interface impl
	query := `UPDATE portal_assets SET deleted_at = $1 WHERE id = $2 AND deleted_at IS NULL`
	result, err := s.db.ExecContext(ctx, query, time.Now(), id)
	if err != nil {
		return fmt.Errorf("soft-deleting asset: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("asset not found or already deleted: %s", id)
	}

	return nil
}

// --- PostgreSQL ShareStore ---

type postgresShareStore struct {
	db *sql.DB
}

// NewPostgresShareStore creates a new PostgreSQL share store.
func NewPostgresShareStore(db *sql.DB) portaldomain.ShareStore {
	return &postgresShareStore{db: db}
}

func (s *postgresShareStore) Insert(ctx context.Context, share *portaldomain.Share) error { //nolint:revive // interface impl
	// created_at is left to the column default and read back, so the row and
	// the value the caller renders carry one timestamp from one clock (#1511).
	query := `
		INSERT INTO portal_shares
		(id, asset_id, collection_id, prompt_id, token, created_by, expires_at, shared_with_user_id, shared_with_email, hide_expiration, notice_text, permission, origin, access_mode, posted_to, shared_with_persona)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		RETURNING created_at
	`

	assetID := nullString(share.AssetID)
	collectionID := nullString(share.CollectionID)
	promptID := nullString(share.PromptID)
	sharedWith := nullString(share.SharedWithUserID)
	sharedEmail := nullString(share.SharedWithEmail)

	var expiresAt sql.NullTime
	if share.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: *share.ExpiresAt, Valid: true}
	}

	perm := share.Permission
	if perm == "" {
		perm = portaldomain.PermissionViewer
	}

	origin := share.Origin
	if origin == "" {
		origin = portaldomain.OriginExplicit
	}

	// A share with no explicit mode falls back to the safest one its shape
	// supports: restricted when it names a recipient, authenticated otherwise.
	// Anonymous access is never implied (#999).
	mode := share.AccessMode
	if mode == "" {
		mode = shareaccess.Default(share.SharedWithUserID != "" || share.SharedWithEmail != "" || share.SharedWithPersona != "")
	}

	var createdAt time.Time
	err := s.db.QueryRowContext(ctx, query,
		share.ID, assetID, collectionID, promptID, share.Token, share.CreatedBy, expiresAt, sharedWith, sharedEmail, share.HideExpiration, share.NoticeText, string(perm), string(origin), string(mode), share.PostedTo, share.SharedWithPersona,
	).Scan(&createdAt)
	if err != nil {
		return fmt.Errorf("inserting share: %w", err)
	}
	share.CreatedAt = createdAt
	return nil
}

func (s *postgresShareStore) GetByID(ctx context.Context, id string) (*portaldomain.Share, error) { //nolint:revive // interface impl
	query := `
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares WHERE id = $1
	`
	return s.scanShare(ctx, query, id)
}

func (s *postgresShareStore) GetByToken(ctx context.Context, token string) (*portaldomain.Share, error) { //nolint:revive // interface impl
	query := `
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares WHERE token = $1
	`
	return s.scanShare(ctx, query, token)
}

func (s *postgresShareStore) ListByAsset(ctx context.Context, assetID string) ([]portaldomain.Share, error) { //nolint:revive // interface impl
	query := `
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares WHERE asset_id = $1 ORDER BY created_at DESC
	`
	return s.listShares(ctx, query, assetID)
}

func (s *postgresShareStore) ListByCollection(ctx context.Context, collectionID string) ([]portaldomain.Share, error) { //nolint:revive // interface impl
	query := `
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares WHERE collection_id = $1 ORDER BY created_at DESC
	`
	return s.listShares(ctx, query, collectionID)
}

func (s *postgresShareStore) ListByPrompt(ctx context.Context, promptID string) ([]portaldomain.Share, error) { //nolint:revive // interface impl
	query := `
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares WHERE prompt_id = $1 ORDER BY created_at DESC
	`
	return s.listShares(ctx, query, promptID)
}

// ListSharedPromptsWithUser returns active (non-revoked, unexpired) prompt
// shares targeting the given user id or email, most recent first. Only share
// references are returned; the prompt bodies are fetched from the prompt store.
func (s *postgresShareStore) ListSharedPromptsWithUser(ctx context.Context, userID, email string) ([]portaldomain.SharedPromptRef, error) { //nolint:revive // interface impl
	query := `
		SELECT prompt_id, id, created_by, created_at, permission, shared_with_persona
		FROM portal_shares
		WHERE prompt_id IS NOT NULL AND revoked = FALSE
		  AND (expires_at IS NULL OR expires_at > NOW())
		  AND ( ($1 <> '' AND shared_with_user_id = $1) OR ($2 <> '' AND LOWER(shared_with_email) = LOWER($2))
		     OR ($3 <> '' AND shared_with_persona = ANY(string_to_array($3, '+'))) )
		ORDER BY created_at DESC
	`
	rows, err := s.db.QueryContext(ctx, query, userID, email, portaldomain.CallerPersona(ctx))
	if err != nil {
		return nil, fmt.Errorf("querying shared prompts: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var refs []portaldomain.SharedPromptRef
	for rows.Next() {
		var r portaldomain.SharedPromptRef
		if err := rows.Scan(&r.PromptID, &r.ShareID, &r.SharedBy, &r.SharedAt, &r.Permission, &r.ViaPersona); err != nil {
			return nil, fmt.Errorf("scanning shared prompt: %w", err)
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating shared prompt rows: %w", err)
	}
	return refs, nil
}

// ListSharedWithUserSince returns the active share grants naming this user,
// across all three artifact kinds, created after since. portal_shares is one
// polymorphic table, so a single query serves every kind rather than three
// per-kind round trips; the target tables are joined only for the display name
// and to drop a grant whose artifact has since been deleted.
//
// Who shared it is the person who made the grant (ps.created_by), not the
// artifact's owner: an editor may share someone else's asset, and naming the
// owner would tell the recipient it came from a person who did nothing. The
// owner is the fallback for a legacy row with no recorded creator. The id
// tiebreaker on the ordering keeps a page stable when two grants land in the
// same instant.
func (s *postgresShareStore) ListSharedWithUserSince(ctx context.Context, userID, email string, since time.Time, limit int) ([]portaldomain.SharedTargetRef, error) { //nolint:revive // interface impl
	if limit <= 0 {
		limit = portaldomain.DefaultLimit
	}
	if limit > portaldomain.MaxLimit {
		limit = portaldomain.MaxLimit
	}
	query := `
		SELECT ps.id,
		       CASE WHEN ps.asset_id IS NOT NULL THEN 'asset'
		            WHEN ps.collection_id IS NOT NULL THEN 'collection'
		            ELSE 'prompt' END,
		       COALESCE(ps.asset_id, ps.collection_id, ps.prompt_id::text),
		       COALESCE(pa.name, pc.name, NULLIF(pr.display_name, ''), pr.name, ''),
		       COALESCE(NULLIF(ps.created_by, ''), NULLIF(pa.owner_email, ''),
		                NULLIF(pc.owner_email, ''), pr.owner_email, ''),
		       ps.created_at, ps.permission
		FROM portal_shares ps
		LEFT JOIN portal_assets pa      ON ps.asset_id = pa.id      AND pa.deleted_at IS NULL
		LEFT JOIN portal_collections pc ON ps.collection_id = pc.id AND pc.deleted_at IS NULL
		LEFT JOIN prompts pr            ON ps.prompt_id = pr.id
		WHERE ( ($1 <> '' AND ps.shared_with_user_id = $1)
		     OR ($2 <> '' AND LOWER(ps.shared_with_email) = LOWER($2))
		     OR ($5 <> '' AND ps.shared_with_persona = ANY(string_to_array($5, '+'))) )
		  AND ps.revoked = FALSE
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
		  AND ps.created_at > $3
		  AND COALESCE(pa.id, pc.id, pr.id::text) IS NOT NULL
		ORDER BY ps.created_at DESC, ps.id DESC
		LIMIT $4
	`
	rows, err := s.db.QueryContext(ctx, query, userID, email, since, limit, portaldomain.CallerPersona(ctx))
	if err != nil {
		return nil, fmt.Errorf("querying shares since: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var refs []portaldomain.SharedTargetRef
	for rows.Next() {
		var r portaldomain.SharedTargetRef
		if err := rows.Scan(&r.ShareID, &r.TargetType, &r.TargetID, &r.TargetName,
			&r.SharedBy, &r.SharedAt, &r.Permission); err != nil {
			return nil, fmt.Errorf("scanning share since row: %w", err)
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating share since rows: %w", err)
	}
	return refs, nil
}

func (s *postgresShareStore) GetUserCollectionPermission(ctx context.Context, collectionID, userID, email string) (portaldomain.SharePermission, error) { //nolint:revive // interface impl
	query := `
		SELECT permission FROM portal_shares
		WHERE collection_id = $1
		  AND revoked = FALSE
		  AND (expires_at IS NULL OR expires_at > NOW())
		  AND (shared_with_user_id = $2 OR ($3 != '' AND LOWER(shared_with_email) = LOWER($3))
		       OR ($4 <> '' AND shared_with_persona = ANY(string_to_array($4, '+'))))
		ORDER BY CASE permission WHEN 'editor' THEN 0 ELSE 1 END
		LIMIT 1
	`
	var perm string
	err := s.db.QueryRowContext(ctx, query, collectionID, userID, email, portaldomain.CallerPersona(ctx)).Scan(&perm)
	if err != nil {
		return "", fmt.Errorf("querying user collection permission: %w", err)
	}
	return portaldomain.SharePermission(perm), nil
}

// GetUserCollectionPermissions is the caller's highest live share permission
// on each of collectionIDs that grants them one, read in one statement: a
// listing of collections asked one query per row before (#2740). The same
// grants count as for one collection: a share to the caller's id, address or
// persona, not revoked and not expired.
func (s *postgresShareStore) GetUserCollectionPermissions(ctx context.Context, collectionIDs []string, userID, email string) (map[string]portaldomain.SharePermission, error) { //nolint:revive // interface impl
	out := map[string]portaldomain.SharePermission{}
	if len(collectionIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT ON (collection_id) collection_id, permission FROM portal_shares
		WHERE collection_id = ANY($1)
		  AND revoked = FALSE
		  AND (expires_at IS NULL OR expires_at > NOW())
		  AND (($2 <> '' AND shared_with_user_id = $2) OR ($3 <> '' AND LOWER(shared_with_email) = LOWER($3))
		       OR ($4 <> '' AND shared_with_persona = ANY(string_to_array($4, '+'))))
		ORDER BY collection_id, CASE permission WHEN 'editor' THEN 0 ELSE 1 END`,
		pq.Array(collectionIDs), userID, email, portaldomain.CallerPersona(ctx))
	if err != nil {
		return nil, fmt.Errorf("querying user collection permissions: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	for rows.Next() {
		var id, perm string
		if err := rows.Scan(&id, &perm); err != nil {
			return nil, fmt.Errorf("scanning user collection permission: %w", err)
		}
		out[id] = portaldomain.SharePermission(perm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating user collection permissions: %w", err)
	}
	return out, nil
}

// buildActiveShareForTarget renders the active-share lookup for one target
// column. The column is chosen by target kind, so the statement exists only at
// run time; it is a function so a test can hand a rendering to a real
// PostgreSQL to parse and plan (#1512).
func buildActiveShareForTarget(column string) string {
	// #nosec G201 -- column is one of two package-chosen names, never caller input.
	return fmt.Sprintf(`
		SELECT id, asset_id, collection_id, prompt_id, token, created_by, shared_with_user_id, shared_with_email,
		       expires_at, revoked, hide_expiration, notice_text, access_count, last_accessed_at, created_at, permission, origin, access_mode, posted_to, shared_with_persona
		FROM portal_shares
		WHERE %s = $1
		  AND revoked = FALSE
		  AND (expires_at IS NULL OR expires_at > NOW())
		  AND (($2 <> '' AND shared_with_user_id = $2) OR ($3 <> '' AND LOWER(shared_with_email) = LOWER($3))
		       OR ($4 <> '' AND shared_with_persona = ANY(string_to_array($4, '+'))))
		ORDER BY CASE permission WHEN 'editor' THEN 0 ELSE 1 END, created_at DESC
		LIMIT 1
	`, column)
}

// GetActiveShareForTarget returns the caller's most-permissive active
// (non-revoked, unexpired) share for the given asset or collection target,
// or nil if none exists. Used by the public-link auto-promote path to decide
// whether to derive a viewer share — an existing editor must never be
// downgraded, so editor shares sort first. targetType must be "asset" or
// "collection"; any other value yields nil.
func (s *postgresShareStore) GetActiveShareForTarget(ctx context.Context, targetType, targetID, userID, email string) (*portaldomain.Share, error) { //nolint:revive // interface impl
	var column string
	switch targetType {
	case portaldomain.TargetTypeAsset:
		column = "asset_id"
	case portaldomain.TargetTypeCollection:
		column = "collection_id"
	default:
		return nil, nil //nolint:nilnil // unsupported target type → no share
	}

	share, err := s.scanShare(ctx, buildActiveShareForTarget(column), targetID, userID, email, portaldomain.CallerPersona(ctx))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no active share for this user/target
	}
	if err != nil {
		return nil, err
	}
	return share, nil
}

func (s *postgresShareStore) listShares(ctx context.Context, query, id string) ([]portaldomain.Share, error) {
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		return nil, fmt.Errorf("querying shares: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var shares []portaldomain.Share
	for rows.Next() {
		share, scanErr := scanShareRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		shares = append(shares, share)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating share rows: %w", err)
	}

	return shares, nil
}

// buildSharedWithUserSelect renders the page statement behind the
// shared-with-me listing. It is a function because the projection carries the
// provenance summary, which is assembled rather than written down (#1623), so
// nothing in the source reaches the statement otherwise -- SQLSamples renders
// it for the gate that hands store SQL to a real PostgreSQL (#1512).
func buildSharedWithUserSelect() string {
	return `
		SELECT pa.id, pa.owner_id, pa.owner_email, pa.name, pa.description, pa.content_type,
		       pa.s3_bucket, pa.s3_key, pa.thumbnail_s3_key, pa.thumbnail_dark_s3_key,
		       pa.thumbnail_version, pa.thumbnail_dark_version,
		       pa.thumbnail_renderer, pa.thumbnail_failure, pa.thumbnail_failed_version, pa.size_bytes, pa.tags, ` +
		provenanceSummaryExpr("pa.provenance") + `,
		       pa.session_id, pa.current_version, pa.created_at, pa.updated_at, pa.deleted_at,
		       COALESCE(pa.idempotency_key, ''),
		       ps.id, COALESCE(NULLIF(pa.owner_email, ''), ps.created_by), ps.created_at, ps.permission, ps.shared_with_persona
		FROM portal_shares ps
		JOIN portal_assets pa ON ps.asset_id = pa.id
		WHERE (ps.shared_with_user_id = $1 OR ($2 != '' AND LOWER(ps.shared_with_email) = LOWER($2))
		       OR ($5 <> '' AND ps.shared_with_persona = ANY(string_to_array($5, '+'))))
		  AND ps.revoked = FALSE AND pa.deleted_at IS NULL
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
		ORDER BY ps.created_at DESC
		LIMIT $3 OFFSET $4
	`
}

func (s *postgresShareStore) ListSharedWithUser(ctx context.Context, userID, email string, limit, offset int) ([]portaldomain.SharedAsset, int, error) { //nolint:revive // interface impl
	countQuery := `
		SELECT COUNT(*)
		FROM portal_shares ps
		JOIN portal_assets pa ON ps.asset_id = pa.id
		WHERE (ps.shared_with_user_id = $1 OR ($2 != '' AND LOWER(ps.shared_with_email) = LOWER($2))
		       OR ($3 <> '' AND ps.shared_with_persona = ANY(string_to_array($3, '+'))))
		  AND ps.revoked = FALSE AND pa.deleted_at IS NULL
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
	`
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, userID, email, portaldomain.CallerPersona(ctx)).Scan(&total); err != nil { //nolint:gosec // query is a constant with parameterized placeholders
		return nil, 0, fmt.Errorf("counting shared assets: %w", err)
	}

	if limit <= 0 {
		limit = portaldomain.DefaultLimit
	}
	if limit > portaldomain.MaxLimit {
		limit = portaldomain.MaxLimit
	}

	rows, err := s.db.QueryContext(ctx, buildSharedWithUserSelect(), userID, email, limit, offset, portaldomain.CallerPersona(ctx)) //nolint:gosec // assembled from constants with parameterized placeholders
	if err != nil {
		return nil, 0, fmt.Errorf("querying shared assets: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var results []portaldomain.SharedAsset
	for rows.Next() {
		var sa portaldomain.SharedAsset
		var tags, summary []byte
		var deletedAt sql.NullTime

		if err := rows.Scan(
			&sa.Asset.ID, &sa.Asset.OwnerID, &sa.Asset.OwnerEmail, &sa.Asset.Name, &sa.Asset.Description,
			&sa.Asset.ContentType, &sa.Asset.S3Bucket, &sa.Asset.S3Key, &sa.Asset.ThumbnailS3Key, &sa.Asset.ThumbnailDarkS3Key,
			&sa.Asset.ThumbnailVersion, &sa.Asset.ThumbnailDarkVersion,
			&sa.Asset.ThumbnailRenderer, &sa.Asset.ThumbnailFailure, &sa.Asset.ThumbnailFailedVersion, &sa.Asset.SizeBytes,
			&tags, &summary, &sa.Asset.SessionID, &sa.Asset.CurrentVersion,
			&sa.Asset.CreatedAt, &sa.Asset.UpdatedAt, &deletedAt, &sa.Asset.IdempotencyKey,
			&sa.ShareID, &sa.SharedBy, &sa.SharedAt, &sa.Permission, &sa.ViaPersona,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning shared asset row: %w", err)
		}

		if deletedAt.Valid {
			sa.Asset.DeletedAt = &deletedAt.Time
		}
		applyThumbnailSkip(&sa.Asset)
		if err := unmarshalAssetSummaryJSON(&sa.Asset, tags, summary); err != nil {
			return nil, 0, err
		}
		servedAt(ctx, &sa.Asset)
		results = append(results, sa)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating shared asset rows: %w", err)
	}

	return results, total, nil
}

func (s *postgresShareStore) ListActiveShareSummaries(ctx context.Context, assetIDs []string) (map[string]portaldomain.ShareSummary, error) { //nolint:revive // interface impl
	return s.shareSummariesByTarget(ctx, portaldomain.TargetTypeAsset, assetIDs)
}

func (s *postgresShareStore) ListSharedCollectionsWithUser(ctx context.Context, userID, email string, limit, offset int) ([]portaldomain.SharedCollection, int, error) { //nolint:revive // interface impl
	countQuery := `
		SELECT COUNT(*)
		FROM portal_shares ps
		JOIN portal_collections pc ON ps.collection_id = pc.id
		WHERE (ps.shared_with_user_id = $1 OR ($2 != '' AND LOWER(ps.shared_with_email) = LOWER($2))
		       OR ($3 <> '' AND ps.shared_with_persona = ANY(string_to_array($3, '+'))))
		  AND ps.revoked = FALSE AND pc.deleted_at IS NULL
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
	`
	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, userID, email, portaldomain.CallerPersona(ctx)).Scan(&total); err != nil { //nolint:gosec // constant query
		return nil, 0, fmt.Errorf("counting shared collections: %w", err)
	}

	if limit <= 0 {
		limit = portaldomain.DefaultLimit
	}
	if limit > portaldomain.MaxLimit {
		limit = portaldomain.MaxLimit
	}

	selectQuery := `
		SELECT pc.id, pc.owner_id, pc.owner_email, pc.name, pc.description,
		       pc.thumbnail_s3_key, pc.config, pc.created_at, pc.updated_at, pc.deleted_at,
		       ps.id, COALESCE(NULLIF(pc.owner_email, ''), ps.created_by), ps.created_at, ps.permission, ps.shared_with_persona
		FROM portal_shares ps
		JOIN portal_collections pc ON ps.collection_id = pc.id
		WHERE (ps.shared_with_user_id = $1 OR ($2 != '' AND LOWER(ps.shared_with_email) = LOWER($2))
		       OR ($5 <> '' AND ps.shared_with_persona = ANY(string_to_array($5, '+'))))
		  AND ps.revoked = FALSE AND pc.deleted_at IS NULL
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
		ORDER BY ps.created_at DESC
		LIMIT $3 OFFSET $4
	`

	rows, err := s.db.QueryContext(ctx, selectQuery, userID, email, limit, offset, portaldomain.CallerPersona(ctx)) //nolint:gosec // constant query
	if err != nil {
		return nil, 0, fmt.Errorf("querying shared collections: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var results []portaldomain.SharedCollection
	for rows.Next() {
		var sc portaldomain.SharedCollection
		var deletedAt sql.NullTime
		var configJSON []byte

		if err := rows.Scan(
			&sc.Collection.ID, &sc.Collection.OwnerID, &sc.Collection.OwnerEmail,
			&sc.Collection.Name, &sc.Collection.Description, &sc.Collection.ThumbnailS3Key, &configJSON,
			&sc.Collection.CreatedAt, &sc.Collection.UpdatedAt, &deletedAt,
			&sc.ShareID, &sc.SharedBy, &sc.SharedAt, &sc.Permission, &sc.ViaPersona,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning shared collection row: %w", err)
		}

		if deletedAt.Valid {
			sc.Collection.DeletedAt = &deletedAt.Time
		}
		if len(configJSON) > 0 {
			_ = json.Unmarshal(configJSON, &sc.Collection.Config)
		}
		results = append(results, sc)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating shared collection rows: %w", err)
	}

	return results, total, nil
}

func (s *postgresShareStore) ListActiveCollectionShareSummaries(ctx context.Context, collectionIDs []string) (map[string]portaldomain.ShareSummary, error) { //nolint:revive // interface impl
	return s.shareSummariesByTarget(ctx, portaldomain.TargetTypeCollection, collectionIDs)
}

// buildShareSummaries renders the per-target share summary for one target
// column, a function for the same reason buildActiveShareForTarget is.
func buildShareSummaries(column string) string {
	// #nosec G201 -- column is one of two package constants, never caller input.
	return fmt.Sprintf(`
		SELECT %[1]s,
		       BOOL_OR(shared_with_user_id IS NOT NULL OR shared_with_email IS NOT NULL),
		       BOOL_OR(shared_with_user_id IS NULL AND shared_with_email IS NULL)
		FROM portal_shares
		WHERE %[1]s = ANY($1)
		  AND revoked = FALSE
		  AND (expires_at IS NULL OR expires_at > NOW())
		GROUP BY %[1]s
	`, column)
}

// shareSummariesByTarget reports, per target id, whether a live share names a
// recipient and whether one is an anonymous public link. Assets and collections
// differ only in the target column, so both go through here rather than through
// two copies of the same aggregate.
//
// targetType selects the column from this package's own constants; nothing a
// caller supplies reaches the query text.
func (s *postgresShareStore) shareSummariesByTarget(ctx context.Context, targetType string, ids []string) (map[string]portaldomain.ShareSummary, error) {
	if len(ids) == 0 {
		return map[string]portaldomain.ShareSummary{}, nil
	}

	column := colAssetID
	if targetType == portaldomain.TargetTypeCollection {
		column = colCollectionID
	}

	rows, err := s.db.QueryContext(ctx, buildShareSummaries(column), pq.Array(ids)) //nolint:gosec // column is a package constant; ids are parameterized
	if err != nil {
		return nil, fmt.Errorf("querying %s share summaries: %w", targetType, err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	result := make(map[string]portaldomain.ShareSummary)
	for rows.Next() {
		var id string
		var summary portaldomain.ShareSummary
		if err := rows.Scan(&id, &summary.HasUserShare, &summary.HasPublicLink); err != nil {
			return nil, fmt.Errorf("scanning %s share summary row: %w", targetType, err)
		}
		result[id] = summary
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating %s share summary rows: %w", targetType, err)
	}

	return result, nil
}

// collectionSharesHolding is the active collection shares addressed to a
// person ($2 user id, $3 address, $4 persona) whose live collection holds the
// asset $1: what a collection share opens an asset to. The permission lookup
// and the collection item sweep (#2752) both read it, so the collections the
// sweep follows are the ones a read is granted through.
const collectionSharesHolding = `
		FROM portal_shares ps
		JOIN portal_collections pc ON pc.id = ps.collection_id AND pc.deleted_at IS NULL
		JOIN portal_collection_sections cs ON cs.collection_id = ps.collection_id
		JOIN portal_collection_items ci ON ci.section_id = cs.id
		WHERE ci.asset_id = $1
		  AND ps.collection_id IS NOT NULL
		  AND ps.revoked = FALSE
		  AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
		  AND (ps.shared_with_user_id = $2 OR ($3 != '' AND LOWER(ps.shared_with_email) = LOWER($3))
		       OR ($4 <> '' AND ps.shared_with_persona = ANY(string_to_array($4, '+'))))`

// CollectionsGrantingAsset returns the collections whose share opens the asset
// to the person: the collections GetUserAssetPermissionViaCollection grants
// through, each once.
func (s *postgresShareStore) CollectionsGrantingAsset(ctx context.Context, assetID, userID, email string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT ps.collection_id `+collectionSharesHolding+` ORDER BY ps.collection_id`,
		assetID, userID, email, portaldomain.CallerPersona(ctx))
	if err != nil {
		return nil, fmt.Errorf("querying collections granting an asset: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning a collection granting an asset: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading collections granting an asset: %w", err)
	}
	return out, nil
}

func (s *postgresShareStore) GetUserAssetPermissionViaCollection(ctx context.Context, assetID, userID, email string) (portaldomain.SharePermission, error) { //nolint:revive // interface impl
	query := `SELECT ps.permission ` + collectionSharesHolding + `
		ORDER BY CASE ps.permission WHEN 'editor' THEN 0 ELSE 1 END
		LIMIT 1
	`
	var perm string
	err := s.db.QueryRowContext(ctx, query, assetID, userID, email, portaldomain.CallerPersona(ctx)).Scan(&perm)
	if err != nil {
		return "", fmt.Errorf("querying asset permission via collection: %w", err)
	}
	return portaldomain.SharePermission(perm), nil
}

func (s *postgresShareStore) Revoke(ctx context.Context, id string) error { //nolint:revive // interface impl
	query := `UPDATE portal_shares SET revoked = TRUE WHERE id = $1`
	_, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("revoking share: %w", err)
	}
	return nil
}

func (s *postgresShareStore) SetPermission(ctx context.Context, id string, perm portaldomain.SharePermission) error { //nolint:revive // interface impl
	if _, err := s.db.ExecContext(ctx, `UPDATE portal_shares SET permission = $2 WHERE id = $1`, id, string(perm)); err != nil {
		return fmt.Errorf("setting share permission: %w", err)
	}
	return nil
}

func (s *postgresShareStore) UpdateLink(ctx context.Context, id string, u portaldomain.LinkUpdate) error { //nolint:revive // interface impl
	var expiresAt sql.NullTime
	if u.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: *u.ExpiresAt, Valid: true}
	}
	query := `UPDATE portal_shares SET access_mode = $2, expires_at = $3, notice_text = $4, hide_expiration = $5 WHERE id = $1`
	if _, err := s.db.ExecContext(ctx, query, id, string(u.AccessMode), expiresAt, u.NoticeText, u.HideExpiration); err != nil {
		return fmt.Errorf("updating link share: %w", err)
	}
	return nil
}

func (s *postgresShareStore) IncrementAccess(ctx context.Context, id string) error { //nolint:revive // interface impl
	query := `UPDATE portal_shares SET access_count = access_count + 1, last_accessed_at = $1 WHERE id = $2`
	_, err := s.db.ExecContext(ctx, query, time.Now(), id)
	if err != nil {
		return fmt.Errorf("incrementing access count: %w", err)
	}
	return nil
}

func (s *postgresShareStore) scanShare(ctx context.Context, query string, args ...any) (*portaldomain.Share, error) {
	var share portaldomain.Share
	var assetID, collectionID, promptID sql.NullString
	var expiresAt, lastAccessed sql.NullTime
	var sharedWith, sharedEmail sql.NullString

	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&share.ID, &assetID, &collectionID, &promptID, &share.Token, &share.CreatedBy,
		&sharedWith, &sharedEmail, &expiresAt, &share.Revoked,
		&share.HideExpiration, &share.NoticeText, &share.AccessCount, &lastAccessed, &share.CreatedAt, &share.Permission, &share.Origin, &share.AccessMode, &share.PostedTo, &share.SharedWithPersona,
	)
	if err != nil {
		return nil, fmt.Errorf("querying share: %w", err)
	}

	if assetID.Valid {
		share.AssetID = assetID.String
	}
	if collectionID.Valid {
		share.CollectionID = collectionID.String
	}
	if promptID.Valid {
		share.PromptID = promptID.String
	}
	if sharedWith.Valid {
		share.SharedWithUserID = sharedWith.String
	}
	if sharedEmail.Valid {
		share.SharedWithEmail = sharedEmail.String
	}
	if expiresAt.Valid {
		share.ExpiresAt = &expiresAt.Time
	}
	if lastAccessed.Valid {
		share.LastAccessedAt = &lastAccessed.Time
	}

	return &share, nil
}

// --- Helpers ---

func unmarshalAssetJSON(asset *portaldomain.Asset, tags, prov []byte) error {
	if err := unmarshalAssetTags(asset, tags); err != nil {
		return err
	}
	if err := json.Unmarshal(prov, &asset.Provenance); err != nil {
		return fmt.Errorf("unmarshaling provenance: %w", err)
	}
	return nil
}

// unmarshalAssetSummaryJSON fills a listing row, whose projection carries the
// provenance summary in place of the provenance itself (#1623).
func unmarshalAssetSummaryJSON(asset *portaldomain.Asset, tags, summary []byte) error {
	if err := unmarshalAssetTags(asset, tags); err != nil {
		return err
	}
	var s portaldomain.ProvenanceSummary
	if err := json.Unmarshal(summary, &s); err != nil {
		return fmt.Errorf("unmarshaling provenance summary: %w", err)
	}
	asset.ProvenanceSummary = &s
	return nil
}

func unmarshalAssetTags(asset *portaldomain.Asset, tags []byte) error {
	if err := json.Unmarshal(tags, &asset.Tags); err != nil {
		return fmt.Errorf("unmarshaling tags: %w", err)
	}
	// Existing rows persisted from before the Insert normalization may
	// hold literal JSON `null`. Always hand a concrete slice to the
	// portal API so the JSON response is `[]`, never `null`.
	if asset.Tags == nil {
		asset.Tags = []string{}
	}
	return nil
}

// AssetHasProducer reports whether this asset carries a producer row naming
// this producer (content_producers, migration 000135).
//
// It is the point read behind a single asset, beside the producedByPredicate
// arm that scopes a listing, and it exists so a managed-script run can
// dereference a reference to its own output: neither identifier on the row
// names one script, so the discovery surface scopes a run by its producer and
// has to judge one asset the same way (#1579).
//
// It matches only the producer that CREATED the asset, for the reason
// producedByPredicate does: fetch has to admit exactly what the search returns.
//
// It is not on portaldomain.AssetStore. Federation asserts it off the store as
// an optional capability, so a store that keeps no producer record is not
// obliged to answer.
func (s *postgresAssetStore) AssetHasProducer(ctx context.Context, assetID, producerKind, producerID string) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1 FROM content_producers
			WHERE target_kind = $1 AND target_id = $2
			  AND producer_kind = $3 AND producer_id = $4
			  AND created
		)`
	var has bool
	err := s.db.QueryRowContext(ctx, query,
		producedby.TargetAsset, assetID, producerKind, producerID).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("reading the producers of asset %s: %w", assetID, err)
	}
	return has, nil
}

// producedByPredicate renders the arm that limits a listing to what one
// producer wrote: a row of content_producers naming this target and this
// producer (migration 000135, #1569).
//
// It is an EXISTS rather than a join because the relation is many-to-many -- one
// file is written by many producers over its life -- so a join would return the
// same row once per producer and every caller would have to dedupe it. The
// subquery is index-backed by the table's primary key, whose leading columns are
// (target_kind, target_id).
//
// idColumn is qualified because the outer statement's FROM and this subquery
// both have an id: an unqualified one binds to content_producers and the
// predicate would compare a producer's target to itself.
//
// It matches only the producer that CREATED the row, not every producer that
// has since written to it. A producer row is recorded for each version too
// (portalversions), so without cp.created a script that wrote one version over
// somebody else's asset -- which an administrator's script may -- would carry
// that asset in its own inventory from then on. "What this script produced" is
// what the listing says it is.
func producedByPredicate(targetKind, idColumn string, p portaldomain.ContentProducer) sq.Sqlizer {
	// #nosec G201 -- targetKind and idColumn are package constants chosen by
	// the caller, never caller input; the producer's own values are bound.
	return sq.Expr(
		"EXISTS (SELECT 1 FROM content_producers cp WHERE cp.target_kind = ? AND cp.target_id = "+
			idColumn+" AND cp.producer_kind = ? AND cp.producer_id = ? AND cp.created)",
		targetKind, p.Kind, p.ID)
}

// assetOwnerPredicate renders the ownership arm of an asset query from the
// comparison the identity says it is matched by (portaldomain.OwnerArms): the
// row's owner id, the address it records for the person it belongs to, or both
// together.
//
// The address arm is what makes a managed script's output belong to the person
// who owns the script rather than to the principal the run authenticated as
// (#1551). Each identifier is bound only when it is an arm, so the anonymous
// sentinel never reaches a parameter, an unattributed row is never matched by an
// unauthenticated caller, and a script principal -- which is unique only within
// its owner -- is never bound alone (#1579). The comparison is case-folded
// because addresses reach the platform from several identity providers, and it
// is index-backed by idx_portal_assets_owner_email_lower (migration 000133).
func assetOwnerPredicate(owner portaldomain.AssetOwner) sq.Sqlizer {
	return reachstore.OwnerPredicate(owner)
}

// filterTags is every tag a listing names: the single tag and the repeated
// ones, without blanks.
func filterTags(filter portaldomain.AssetFilter) []string {
	var tags []string
	for _, t := range append([]string{filter.Tag}, filter.Tags...) {
		if t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

func applyAssetFilter(qb sq.SelectBuilder, filter portaldomain.AssetFilter) sq.SelectBuilder {
	switch {
	case filter.Reach != nil:
		// A reach replaces the owner scope: its mine scope is the owner
		// scope, and an unidentified reach matches nothing rather than
		// falling through to the administrator's every-owner listing.
		qb = qb.Where(reachstore.AssetPredicate(filter.Reach))
	case filter.Owner.Identified():
		qb = qb.Where(assetOwnerPredicate(filter.Owner))
	}
	if len(filter.Owners) > 0 {
		qb = qb.Where(reachstore.OwnersPredicate(colOwnerEmail, filter.Owners))
	}
	if filter.IDs != nil {
		qb = qb.Where(sq.Expr("portal_assets.id = ANY(?)", pq.Array(filter.IDs)))
	}
	if filter.ProducedBy.Named() {
		qb = qb.Where(producedByPredicate(producedby.TargetAsset, "portal_assets.id", filter.ProducedBy))
	}
	if filter.ContentType != "" {
		qb = qb.Where(sq.Eq{colContentType: filter.ContentType})
	}
	if tags := filterTags(filter); len(tags) > 0 {
		// Containment is AND: every tag named must be on the asset (#1848).
		tagJSON, _ := json.Marshal(tags)
		qb = qb.Where(sq.Expr("tags @> ?::jsonb", string(tagJSON)))
	}
	if len(filter.Metadata) > 0 {
		metaJSON, _ := json.Marshal(filter.Metadata)
		qb = qb.Where(sq.Expr("portal_assets.metadata @> ?::jsonb", string(metaJSON)))
	}
	qb = applyMarkFilter(qb, filter)
	for _, cond := range reachstore.NarrowPredicates(filter.Reach, filter.Narrow) {
		qb = qb.Where(cond)
	}
	if filter.Search != "" {
		like := "%" + filter.Search + "%"
		qb = qb.Where(sq.Or{
			sq.ILike{colName: like},
			sq.ILike{colDescription: like},
			sq.ILike{colOwnerEmail: like},
			sq.Expr("tags::text ILIKE ?", like),
		})
	}
	return qb
}

// applyMarkFilter narrows to a status (or to no status) and to verified
// assets (#2502, #2503).
func applyMarkFilter(qb sq.SelectBuilder, filter portaldomain.AssetFilter) sq.SelectBuilder {
	switch {
	case filter.Status == portaldomain.StatusNone:
		qb = qb.Where("NOT EXISTS (SELECT 1 FROM portal_asset_status st WHERE st.asset_id = portal_assets.id)")
	case portaldomain.ValidStatus(filter.Status):
		qb = qb.Where(sq.Expr("EXISTS (SELECT 1 FROM portal_asset_status st WHERE st.asset_id = portal_assets.id AND st.status = ?)", filter.Status))
	}
	if filter.Verified {
		qb = qb.Where(verifiedPredicate)
	}
	if filter.StarredBy != "" {
		qb = qb.Where(sq.Expr(starredPredicate, filter.StarredBy))
	}
	return qb
}

// starredPredicate matches an asset the person with the bound library key
// starred (#3073).
const starredPredicate = "EXISTS (SELECT 1 FROM portal_favorites fav WHERE fav.target_type = 'asset'" +
	" AND fav.target_id = portal_assets.id AND fav.user_id = ?)"

// StarredAmong returns the ids among ids the person with this library key
// starred (#3073): one read of the favorites' primary key for a page.
func (s *postgresAssetStore) StarredAmong(ctx context.Context, starredBy string, ids []string) ([]string, error) { //nolint:revive // interface impl
	out := []string{}
	if starredBy == "" || len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT target_id FROM portal_favorites WHERE user_id = $1 AND target_type = 'asset' AND target_id = ANY($2)`,
		starredBy, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading stars: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading stars: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading stars: %w", err)
	}
	return out, nil
}

// verifiedPredicate matches an asset carrying an unexpired verification.
const verifiedPredicate = "EXISTS (SELECT 1 FROM portal_asset_verifications v WHERE v.asset_id = portal_assets.id" +
	" AND (v.expires_at IS NULL OR v.expires_at > NOW()))"

// thumbnailOwedPredicate matches the assets the renderer owes a tile: one it
// can draw, small enough to be worth drawing twice, and carrying a tile that
// is missing, behind the current version, written under the pre-rename
// filename, or drawn by a renderer generation older than renderer (#1787).
//
// The three reasons are one condition because they have one remedy. A missing
// capture and a capture left behind by a version write are the same request to
// the same capturer, and an asset thumbnailed under the old visible filename
// has to be re-captured before it can be registered as a table at all (#1327),
// so it is offered even though it has an image that serves.
//
// Light and dark are asked separately, and dark only of the types that carry
// one: an HTML asset stores a single image and serves it in both modes, so
// reading its empty dark key as "pending" would offer it forever.
//
// The size bound is per family (thumbtypes.SourceLimitExpr) and is applied
// here so a document the renderer will not take is never leased.
func thumbnailOwedPredicate(renderer int) sq.Sqlizer {
	return sq.And{
		sq.Expr("content_type ILIKE ANY(?)", pq.Array(thumbtypes.Patterns(thumbtypes.Capturable))),
		sq.Expr(thumbtypes.SourceLimitExpr("size_bytes", "content_type", "?"),
			pq.Array(thumbtypes.Patterns(thumbtypes.LargeSourceFamilies))),
		sq.Or{
			variantPendingPredicate(portaldomain.ThumbnailVariantLight),
			sq.And{
				sq.Expr("content_type ILIKE ANY(?)", pq.Array(thumbtypes.Patterns(thumbtypes.Themeable))),
				// image/svg+xml ends in "+xml" and is still an SVG, which is
				// drawn once: without this every SVG is owed a dark tile nothing
				// draws, and is claimed forever.
				sq.Expr("NOT (content_type ILIKE ANY(?))", pq.Array(thumbtypes.Patterns(thumbtypes.ThemeableShadows()))),
				variantPendingPredicate(portaldomain.ThumbnailVariantDark),
			},
			sq.Lt{"thumbnail_renderer": renderer},
		},
	}
}

// ServedVersionExpr is portaldomain.Asset.ServedVersion in SQL over a
// portal_assets row: a release's pin, else a published version older than the
// newest, else the newest (#2411, #2510). A tile is drawn from the version
// readers are served, so a tile recorded from any other version is owed.
const ServedVersionExpr = `(CASE WHEN COALESCE(released_version, 0) > 0 THEN released_version` +
	` WHEN COALESCE(published_version, 0) > 0 AND published_version < current_version THEN published_version` +
	` ELSE current_version END)`

// variantPendingPredicate is the per-variant half of the condition above: no
// key recorded, a key recorded from another version than the one served, or a key under the
// superseded filename.
//
// The filename test extracts the basename with the same rule
// portaldomain.IsLegacyThumbnailKey applies in Go -- everything after the last
// slash, or the whole key when it holds none -- rather than matching a suffix,
// so a key that ends in the current hidden name is not read as the visible one
// it is a dot away from.
func variantPendingPredicate(variant string) sq.Sqlizer {
	keyCol, versionCol := "thumbnail_s3_key", "thumbnail_version"
	if variant == portaldomain.ThumbnailVariantDark {
		keyCol, versionCol = "thumbnail_dark_s3_key", "thumbnail_dark_version"
	}
	return sq.Or{
		sq.Eq{keyCol: ""},
		sq.Expr(versionCol + " <> " + ServedVersionExpr),
		sq.Expr("substring("+keyCol+" from '[^/]*$') = ?", portaldomain.LegacyThumbnailFilenameFor(variant)),
	}
}

// assetScanDest returns the scan destinations for one asset row in the column
// order shared by the point reads, the list query (queryAssets) and the
// ranked-search queries (which append their score columns). It is the single
// definition of that order, so the scan cannot drift from the projection across
// call sites.
//
// The provenance destination takes whichever JSON that projection put there:
// the provenance column for a point read, the summary built over it for a
// listing (#1623). Which one a caller scanned is what picks the finisher.
func assetScanDest(a *portaldomain.Asset, tags, prov *[]byte, deletedAt *sql.NullTime, maxVersions *sql.NullInt64) []any {
	return []any{
		&a.ID, &a.OwnerID, &a.OwnerEmail, &a.Name, &a.Description,
		&a.ContentType, &a.S3Bucket, &a.S3Key, &a.ThumbnailS3Key, &a.ThumbnailDarkS3Key,
		&a.ThumbnailVersion, &a.ThumbnailDarkVersion,
		&a.ThumbnailRenderer, &a.ThumbnailFailure, &a.ThumbnailFailedVersion, &a.SizeBytes,
		tags, prov, &a.SessionID, &a.CurrentVersion, &a.CreatedAt, &a.UpdatedAt, deletedAt,
		&a.IdempotencyKey, maxVersions, &a.ReleasedVersion, &a.PublishedVersion,
		jsonInto{&a.Status},
		jsonInto{&a.Verification},
	}
}

// jsonInto scans a nullable JSON column into the pointer it holds: NULL leaves
// it nil.
type jsonInto struct{ dest any }

// Scan implements sql.Scanner.
func (j jsonInto) Scan(src any) error {
	var raw []byte
	switch v := src.(type) {
	case nil:
		return nil
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("scanning JSON column: unexpected %T", src)
	}
	if err := json.Unmarshal(raw, j.dest); err != nil {
		return fmt.Errorf("decoding JSON column: %w", err)
	}
	return nil
}

// finishScannedAsset applies the nullable deleted_at and unmarshals the tags +
// provenance JSON for a freshly scanned asset. Used by the point reads, whose
// projection carries the provenance column itself.
func finishScannedAsset(asset *portaldomain.Asset, tags, prov []byte, deletedAt sql.NullTime, maxVersions sql.NullInt64) error {
	applyScannedNullables(asset, deletedAt, maxVersions)
	return unmarshalAssetJSON(asset, tags, prov)
}

// servedAt shows a script run held to a version of the asset (#2439) the asset
// at that version. Every read that answers a caller with an asset's row passes
// it through here, a listing as much as a read of one.
func servedAt(ctx context.Context, asset *portaldomain.Asset) {
	if v, ok := producedby.RunOf(ctx).Held(producedby.TargetAsset, asset.ID); ok {
		asset.ShowVersion(&portaldomain.AssetVersion{
			Version: v.Version, SizeBytes: v.SizeBytes, ContentType: v.ContentType, S3Bucket: v.Bucket, S3Key: v.Key,
		})
	}
}

// finishScannedListAsset does the same for a listing row, whose projection
// carries the provenance summary in that column's place (#1623). Shared by
// scanAssetRow and the ranked-search scanners.
func finishScannedListAsset(asset *portaldomain.Asset, tags, summary []byte, deletedAt sql.NullTime, maxVersions sql.NullInt64) error {
	applyScannedNullables(asset, deletedAt, maxVersions)
	return unmarshalAssetSummaryJSON(asset, tags, summary)
}

func applyScannedNullables(asset *portaldomain.Asset, deletedAt sql.NullTime, maxVersions sql.NullInt64) {
	asset.FinishMarks()
	applyThumbnailSkip(asset)
	if deletedAt.Valid {
		asset.DeletedAt = &deletedAt.Time
	}
	if maxVersions.Valid {
		n := int(maxVersions.Int64)
		asset.MaxVersions = &n
	}
}

// applyThumbnailSkip fills the derived reason an asset is never given a tile
// (#2072) on every read that scans one.
func applyThumbnailSkip(asset *portaldomain.Asset) {
	asset.ThumbnailSkipped, asset.ThumbnailSourceLimit = thumbtypes.Skipped(asset.ContentType, asset.SizeBytes)
}

func scanAssetRow(rows *sql.Rows) (portaldomain.Asset, error) {
	var asset portaldomain.Asset
	var tags, summary []byte
	var deletedAt sql.NullTime
	var maxVersions sql.NullInt64

	if err := rows.Scan(assetScanDest(&asset, &tags, &summary, &deletedAt, &maxVersions)...); err != nil {
		return asset, fmt.Errorf("scanning asset row: %w", err)
	}
	if err := finishScannedListAsset(&asset, tags, summary, deletedAt, maxVersions); err != nil {
		return asset, err
	}
	return asset, nil
}

func scanShareRow(rows *sql.Rows) (portaldomain.Share, error) {
	var share portaldomain.Share
	var assetID, collectionID, promptID sql.NullString
	var expiresAt, lastAccessed sql.NullTime
	var sharedWith, sharedEmail sql.NullString

	if err := rows.Scan(
		&share.ID, &assetID, &collectionID, &promptID, &share.Token, &share.CreatedBy,
		&sharedWith, &sharedEmail, &expiresAt, &share.Revoked,
		&share.HideExpiration, &share.NoticeText, &share.AccessCount, &lastAccessed, &share.CreatedAt, &share.Permission, &share.Origin, &share.AccessMode, &share.PostedTo, &share.SharedWithPersona,
	); err != nil {
		return share, fmt.Errorf("scanning share row: %w", err)
	}

	if assetID.Valid {
		share.AssetID = assetID.String
	}
	if collectionID.Valid {
		share.CollectionID = collectionID.String
	}
	if promptID.Valid {
		share.PromptID = promptID.String
	}
	if sharedWith.Valid {
		share.SharedWithUserID = sharedWith.String
	}
	if sharedEmail.Valid {
		share.SharedWithEmail = sharedEmail.String
	}
	if expiresAt.Valid {
		share.ExpiresAt = &expiresAt.Time
	}
	if lastAccessed.Valid {
		share.LastAccessedAt = &lastAccessed.Time
	}

	return share, nil
}

// Verify interface compliance.
var (
	_ portaldomain.AssetStore = (*postgresAssetStore)(nil)
	_ portaldomain.ShareStore = (*postgresShareStore)(nil)
)
