package portalstore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/thumbdue"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// buildThumbnailClaim renders the statement that leases up to limit due assets
// the renderer owes a tile and returns them as listing rows.
//
// Only due rows are read (#2084): thumbnail_due_at is set by a trigger on
// every write the renderer did not make, and the partial index on it holds
// nothing else. The lease is written to thumbnail_due_at as well, so an asset
// whose replica died mid-render comes due again when the lease passes.
//
// An asset is skipped while another replica holds a lease on it, and while the
// renderer's last attempt at its current version failed: that failure stands
// until the content changes or the tile is asked for again, so a document the
// renderer cannot draw is not retried on every pass. SKIP LOCKED lets two
// replicas claim at once without waiting on each other or taking the same row.
//
// The owed predicate is built by squirrel so it is the one definition the
// store holds, and the statement around it is written out because squirrel
// has no form for an UPDATE whose target is a locking subquery.
func buildThumbnailClaim(renderer int, lease time.Duration, limit int) (stmt string, args []any, err error) {
	owed, owedArgs, err := sq.And{
		sq.Expr("thumbnail_due_at <= now()"),
		sq.Expr("(thumbnail_claimed_until IS NULL OR thumbnail_claimed_until < now())"),
		assetOwed(renderer, thumbdue.TypeIs),
	}.ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("building the thumbnail claim: %w", err)
	}
	stmt = dueAssetTypes() + `UPDATE portal_assets SET thumbnail_claimed_until = now() + make_interval(secs => ?),
		thumbnail_due_at = now() + make_interval(secs => ?),
		thumbnail_attempts = thumbnail_attempts + 1
		WHERE id IN (
			SELECT id FROM portal_assets WHERE ` + owed + `
			ORDER BY thumbnail_due_at DESC
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)
		RETURNING ` + strings.Join(assetListColumns(), ", ") + `, thumbnail_attempts`
	args = append([]any{lease.Seconds(), lease.Seconds()}, owedArgs...)
	args = append(args, limit)
	stmt, err = sq.Dollar.ReplacePlaceholders(stmt)
	if err != nil {
		return "", nil, fmt.Errorf("numbering the thumbnail claim: %w", err)
	}
	return stmt, args, nil
}

// dueAssetTypes opens a statement that tests a due asset's type.
func dueAssetTypes() string { return thumbdue.Assets.DueTypes("content_type") }

// assetOwed is when an asset is owed a tile, whoever holds it. A sweep is
// recorded under its text with thumbtypes.TypeILike, so a statement that tests
// the type another way (is) does not read as a changed rule.
func assetOwed(renderer int, is thumbtypes.TypeTest) sq.Sqlizer {
	return sq.And{
		sq.Expr("deleted_at IS NULL"),
		thumbnailOwedPredicate(renderer, is),
		sq.Expr("thumbnail_failed_version <> " + ServedVersionExpr),
	}
}

// buildThumbnailClear renders the statement that takes up to limit due assets
// the renderer owes nothing out of the due set (#2084).
func buildThumbnailClear(renderer, limit int) (stmt string, args []any, err error) {
	owed, args, err := assetOwed(renderer, thumbdue.TypeIs).ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("building the thumbnail clear: %w", err)
	}
	stmt, err = sq.Dollar.ReplacePlaceholders(dueAssetTypes() + `UPDATE portal_assets SET thumbnail_due_at = NULL
		WHERE id IN (
			SELECT id FROM portal_assets
			WHERE thumbnail_due_at <= now() AND ` + thumbdue.TypeKnown("content_type") + `
			  AND NOT COALESCE((` + owed + `), FALSE)
			ORDER BY thumbnail_due_at
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)`)
	if err != nil {
		return "", nil, fmt.Errorf("numbering the thumbnail clear: %w", err)
	}
	return stmt, append(args, limit), nil
}

// SweepThumbnailWork marks every asset due once per owed rule (#2084), at
// the first start after the rule changed, and returns how many it marked.
func (s *postgresAssetStore) SweepThumbnailWork(ctx context.Context, renderer int) (int64, error) {
	owed, args, err := assetOwed(renderer, thumbtypes.TypeILike).ToSql()
	if err != nil {
		return 0, fmt.Errorf("building the thumbnail rule: %w", err)
	}
	return thumbdue.Sweep(ctx, s.db, thumbdue.Assets, thumbdue.Rule(owed, args...))
}

// ClearThumbnailWork takes up to limit due assets the renderer owes nothing
// out of the due set and returns how many (#2084).
func (s *postgresAssetStore) ClearThumbnailWork(ctx context.Context, renderer, limit int) (int64, error) {
	query, args, err := buildThumbnailClear(renderer, limit)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, query, args...) // #nosec G701 -- assembled by buildThumbnailClear; every value is bound
	if err != nil {
		return 0, fmt.Errorf("clearing thumbnail work: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClaimThumbnailWork leases up to limit assets the renderer owes a tile for
// lease and returns them, each charged one attempt (#1868). The lease is
// released and the attempts cleared when the result is recorded with
// ReleaseThumbnailClaim set; the lease lapses on its own if the replica that
// took it dies mid-render, and the attempt stays charged.
func (s *postgresAssetStore) ClaimThumbnailWork(ctx context.Context, renderer int, lease time.Duration, limit int) ([]portaldomain.Asset, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, args, err := buildThumbnailClaim(renderer, lease, limit)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query, args...) // #nosec G701 -- assembled by buildThumbnailClaim; every value is bound
	if err != nil {
		return nil, fmt.Errorf("claiming thumbnail work: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only cursor

	var assets []portaldomain.Asset
	for rows.Next() {
		var a portaldomain.Asset
		var tags, summary []byte
		var deletedAt sql.NullTime
		var maxVersions sql.NullInt64
		if err := rows.Scan(append(assetScanDest(&a, &tags, &summary, &deletedAt, &maxVersions), &a.ThumbnailAttempts)...); err != nil {
			return nil, fmt.Errorf("scanning claimed asset: %w", err)
		}
		if err := finishScannedListAsset(&a, tags, summary, deletedAt, maxVersions); err != nil {
			return nil, err
		}
		assets = append(assets, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading claimed assets: %w", err)
	}
	return assets, nil
}

// holdAssetThumbnailQuery ends a claim: the asset stays out of the claim
// until the hold passes, when it comes due again, with the attempts counted
// against it. Like every thumbnail write it leaves updated_at alone (#1466).
const holdAssetThumbnailQuery = `UPDATE portal_assets
	SET thumbnail_claimed_until = now() + make_interval(secs => $1),
	    thumbnail_due_at = now() + make_interval(secs => $1),
	    thumbnail_attempts = $2
	WHERE id = $3`

// HoldThumbnailWork ends the renderer's claim on the asset without recording
// a result (#1868): it is not claimed again until hold has passed, and
// attempts is the count it carries into the next claim. An attempt that could
// not finish is held back and keeps its count; an asset claimed and never
// tried gets its attempt back.
func (s *postgresAssetStore) HoldThumbnailWork(ctx context.Context, id string, hold time.Duration, attempts int) error {
	if _, err := s.db.ExecContext(ctx, holdAssetThumbnailQuery, hold.Seconds(), attempts, id); err != nil {
		return fmt.Errorf("holding thumbnail work: %w", err)
	}
	return nil
}

// collectionMosaicTiles is how many member tiles a collection's mosaic is
// composed from.
const collectionMosaicTiles = 4

// buildCollectionThumbnailClaim renders the statement that leases up to limit
// due collections whose mosaic is out of date and returns each with the
// source it should be composed from.
//
// A collection's source names the member tiles its mosaic is drawn from: the
// first collectionMosaicTiles members, in section and item order, that have a
// tile, each with the versions of its light and dark tiles and the renderer
// generation that drew them. The dark version is there because the collection
// has a dark mosaic composed from the members' dark tiles (#1789). A mosaic
// is owed when its recorded source differs -- a member was added or removed,
// or a member's tile was redrawn -- including when no member has a tile any
// more and a mosaic is still held, which is cleared. A mosaic that could not
// be composed from a source is not owed again until the source changes
// (#1868).
//
// Sources are computed for due collections only (#2084): a collection comes
// due when it, one of its sections or items, or a member's tile changes
// (migration 000189), so an unchanged library costs an empty index probe.
//
// The lease and the limit are bound as $1 and $2 by the caller.
func buildCollectionThumbnailClaim() string {
	return collectionMosaicSources(dueNow) + `,
		owed AS (
			SELECT c.id FROM portal_collections c
			LEFT JOIN sources g ON g.collection_id = c.id
			WHERE c.thumbnail_due_at <= now()
			  AND (c.thumbnail_claimed_until IS NULL OR c.thumbnail_claimed_until < now())
			  AND ` + collectionMosaicOwed + `
			ORDER BY c.thumbnail_due_at DESC
			LIMIT $2
			FOR UPDATE OF c SKIP LOCKED
		)
		UPDATE portal_collections c
		SET thumbnail_claimed_until = now() + make_interval(secs => $1),
		    thumbnail_due_at = now() + make_interval(secs => $1),
		    thumbnail_attempts = c.thumbnail_attempts + 1
		FROM owed LEFT JOIN sources g ON g.collection_id = owed.id
		WHERE c.id = owed.id
		RETURNING c.id, c.thumbnail_s3_key, COALESCE(g.source, ''), c.thumbnail_attempts`
}

// buildCollectionThumbnailClear renders the statement that takes up to $1 due
// collections whose mosaic is current out of the due set (#2084).
//
// The sources are read from the statement's snapshot, and a member write that
// commits after it but before the row lock is taken is not in them. Every
// member write writes the collection row (thumbnail_mark_collections_due), so
// a row whose version is not the one the snapshot saw is left due: the lock
// re-checks the row against seen, and the next pass reads the new members
// (#2900).
func buildCollectionThumbnailClear() string {
	return collectionMosaicSources(dueNow) + `,
		seen AS (
			SELECT id, xmin AS row_version FROM portal_collections WHERE ` + dueNow + `
		),
		current AS (
			SELECT c.id FROM portal_collections c
			JOIN seen ON seen.id = c.id AND seen.row_version = c.xmin
			LEFT JOIN sources g ON g.collection_id = c.id
			WHERE c.thumbnail_due_at <= now()
			  AND NOT COALESCE((` + collectionMosaicOwed + `), FALSE)
			ORDER BY c.thumbnail_due_at
			LIMIT $1
			FOR UPDATE OF c SKIP LOCKED
		)
		UPDATE portal_collections c SET thumbnail_due_at = NULL
		FROM current WHERE c.id = current.id`
}

// Which collections a statement computes mosaic sources for: the ones due
// now (a claim or a clear), or every one in the due set (the backlog).
const (
	dueNow = "thumbnail_due_at <= now()"
	dueAny = "thumbnail_due_at IS NOT NULL"
)

// collectionMosaicSources opens the WITH clause naming the mosaic source (the
// member tiles it is composed from) of each collection matching due, for the
// claim, the clear and the backlog count to read the same thing.
func collectionMosaicSources(due string) string {
	return `
		WITH member_tiles AS (
			SELECT s.collection_id, pa.id AS asset_id, pa.thumbnail_version, pa.thumbnail_dark_version, pa.thumbnail_renderer,
			       row_number() OVER (PARTITION BY s.collection_id ORDER BY s.position, ci.position) AS n
			FROM portal_collection_sections s
			JOIN portal_collection_items ci ON ci.section_id = s.id
			JOIN portal_assets pa ON pa.id = ci.asset_id AND pa.deleted_at IS NULL AND pa.thumbnail_s3_key <> ''
			WHERE s.collection_id IN (SELECT id FROM portal_collections WHERE ` + due + `)
		),
		sources AS (
			SELECT collection_id,
			       string_agg(asset_id || ':' || thumbnail_version || ':' || thumbnail_dark_version || ':' || thumbnail_renderer, ',' ORDER BY n) AS source
			FROM member_tiles WHERE n <= ` + fmt.Sprint(collectionMosaicTiles) + `
			GROUP BY collection_id
		)`
}

// collectionMosaicOwed is when a collection c, joined to its source g, is owed
// a mosaic, whoever holds it.
const collectionMosaicOwed = `c.deleted_at IS NULL
			  AND COALESCE(g.source, '') <> c.thumbnail_source
			  AND (COALESCE(g.source, '') <> '' OR c.thumbnail_s3_key <> '')
			  AND (c.thumbnail_failure = '' OR COALESCE(g.source, '') <> c.thumbnail_failed_source)`

// collectionRule is the fingerprint of the mosaic rule, which a sweep is
// recorded under.
var collectionRule = thumbdue.Rule(collectionMosaicSources(dueNow) + collectionMosaicOwed)

// SweepCollectionThumbnailWork marks every collection due once per mosaic
// rule (#2084) and returns how many it marked.
func (s *postgresCollectionStore) SweepCollectionThumbnailWork(ctx context.Context) (int64, error) {
	return thumbdue.Sweep(ctx, s.db, thumbdue.Collections, collectionRule)
}

// ClearCollectionThumbnailWork takes up to limit due collections whose mosaic
// is current out of the due set and returns how many (#2084).
func (s *postgresCollectionStore) ClearCollectionThumbnailWork(ctx context.Context, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx, buildCollectionThumbnailClear(), limit)
	if err != nil {
		return 0, fmt.Errorf("clearing collection thumbnail work: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClaimCollectionThumbnailWork leases up to limit collections whose mosaic is
// out of date and returns them with the source each should be composed from.
func (s *postgresCollectionStore) ClaimCollectionThumbnailWork(ctx context.Context, lease time.Duration, limit int) ([]portaldomain.CollectionThumbnailWork, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, buildCollectionThumbnailClaim(), lease.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("claiming collection thumbnail work: %w", err)
	}
	defer rows.Close() //nolint:errcheck // read-only cursor

	var out []portaldomain.CollectionThumbnailWork
	for rows.Next() {
		var w portaldomain.CollectionThumbnailWork
		if err := rows.Scan(&w.ID, &w.ThumbnailS3Key, &w.Source, &w.Attempts); err != nil {
			return nil, fmt.Errorf("scanning claimed collection: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading claimed collections: %w", err)
	}
	return out, nil
}

// recordCollectionThumbnailQuery records a composed mosaic and the source it
// was composed from, ends the lease, and clears the attempts and any failure.
// It leaves updated_at alone: a mosaic is platform state, and re-dating a
// collection each time one of its members is redrawn would reorder the
// collection list for nothing (#1466).
const recordCollectionThumbnailQuery = `UPDATE portal_collections
	SET thumbnail_s3_key = $1, thumbnail_source = $2, thumbnail_claimed_until = NULL,
	    thumbnail_attempts = 0, thumbnail_failure = '', thumbnail_failed_source = ''
	WHERE id = $3 AND deleted_at IS NULL`

// recordCollectionThumbnailFailureQuery records that a mosaic could not be
// composed from a source, which holds until the source changes, and ends the
// lease.
const recordCollectionThumbnailFailureQuery = `UPDATE portal_collections
	SET thumbnail_failure = $1, thumbnail_failed_source = $2, thumbnail_claimed_until = NULL,
	    thumbnail_attempts = 0
	WHERE id = $3 AND deleted_at IS NULL`

// holdCollectionThumbnailQuery is holdAssetThumbnailQuery for a collection.
const holdCollectionThumbnailQuery = `UPDATE portal_collections
	SET thumbnail_claimed_until = now() + make_interval(secs => $1),
	    thumbnail_due_at = now() + make_interval(secs => $1),
	    thumbnail_attempts = $2
	WHERE id = $3`

// RecordCollectionThumbnailFailure records why the mosaic of source could not
// be composed (#1868). The collection is not owed again until its source
// changes.
func (s *postgresCollectionStore) RecordCollectionThumbnailFailure(ctx context.Context, id, source, reason string) error {
	res, err := s.db.ExecContext(ctx, recordCollectionThumbnailFailureQuery, reason, source, id)
	if err != nil {
		return fmt.Errorf("recording collection thumbnail failure: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("collection not found or deleted: %s", id)
	}
	return nil
}

// HoldCollectionThumbnailWork is HoldThumbnailWork for a collection.
func (s *postgresCollectionStore) HoldCollectionThumbnailWork(ctx context.Context, id string, hold time.Duration, attempts int) error {
	if _, err := s.db.ExecContext(ctx, holdCollectionThumbnailQuery, hold.Seconds(), attempts, id); err != nil {
		return fmt.Errorf("holding collection thumbnail work: %w", err)
	}
	return nil
}

// RecordCollectionThumbnail records the mosaic stored at key, composed from
// source; an empty key clears the collection's tile. The dark mosaic is stored
// beside key and is not recorded (portaldomain.CollectionThumbnailKey).
func (s *postgresCollectionStore) RecordCollectionThumbnail(ctx context.Context, id, key, source string) error {
	res, err := s.db.ExecContext(ctx, recordCollectionThumbnailQuery, key, source, id)
	if err != nil {
		return fmt.Errorf("recording collection thumbnail: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("collection not found or deleted: %s", id)
	}
	return nil
}
