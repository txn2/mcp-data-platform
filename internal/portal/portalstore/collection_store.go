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

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

// Sentinel errors for collection store operations.
var (
	errCollStoreNotFound    = errors.New("collection not found")
	errCollStoreNotFoundDel = errors.New("collection not found or already deleted")
)

// wrapRowsAffected wraps an error from RowsAffected with a standard prefix.
func wrapRowsAffected(err error) error {
	return fmt.Errorf("checking rows affected: %w", err)
}

// --- PostgreSQL CollectionStore ---

type postgresCollectionStore struct {
	db *sql.DB
	// producers records what created each collection (#1569's relation,
	// extended to collections by #1579). Insert is the funnel every create
	// passes through, so the note sits there. Nil in a deployment that keeps no
	// such record; producedby.Note is nil-safe.
	producers producedby.Store
	// index receives a write-path index-job enqueue after a write that moves
	// the collection's indexed text (name, description, section text), so a
	// curated collection enters ranked search in roughly the time one embed
	// takes rather than on the reconciler's next sweep (#1256). Nil when no
	// queue is wired; every call on it is nil-safe.
	index *indexjobs.Producer
}

// NewPostgresCollectionStore creates a new PostgreSQL collection store.
// producers records what created each collection (#1579); pass nil in a
// deployment that keeps no such record and the note is skipped. Pass
// indexjobs.WithProducer to have collection writes enqueue their own index job;
// without it, collections are indexed on the reconciler's next sweep.
//
// Only the writes that move the indexed text notify: UpdateConfig and
// UpdateThumbnail leave name, description and section text alone, so they leave
// the stored vector valid and owe no re-embed.
func NewPostgresCollectionStore(db *sql.DB, producers producedby.Store, opts ...indexjobs.StoreOption) portaldomain.CollectionStore {
	return &postgresCollectionStore{
		db:        db,
		producers: producers,
		index:     indexjobs.ResolveStoreOptions(opts).Producer,
	}
}

func (s *postgresCollectionStore) Insert(ctx context.Context, c portaldomain.Collection) error { //nolint:revive // interface impl
	configJSON, err := json.Marshal(c.Config)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	query := `
		INSERT INTO portal_collections (id, owner_id, owner_email, name, description, thumbnail_s3_key, config)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	_, err = s.db.ExecContext(ctx, query, c.ID, c.OwnerID, c.OwnerEmail, c.Name, c.Description, c.ThumbnailS3Key, configJSON)
	if err != nil {
		return fmt.Errorf("inserting collection: %w", err)
	}
	// After the write, never before: a job claimed while the row still holds its
	// pre-write text would have the worker stamp that snapshot as current.
	s.index.NotifyWrite(ctx, c.ID)
	// The create, recorded against whatever produced it. It is what a managed
	// script run's collection listing is scoped by, because the owner id such a
	// row records is the principal two owners' same-named scripts share
	// (#1579). A collection numbers no versions, so the write carries none.
	producedby.Note(ctx, s.producers, producedby.Write{
		TargetKind: producedby.TargetCollection,
		TargetID:   c.ID,
		Created:    true,
	})
	return nil
}

func (s *postgresCollectionStore) Get(ctx context.Context, id string) (*portaldomain.Collection, error) { //nolint:revive // interface impl
	// Fetch the collection header.
	coll, err := s.getHeader(ctx, id)
	if err != nil {
		return nil, err
	}

	// Fetch sections.
	sections, err := s.getSections(ctx, id)
	if err != nil {
		return nil, err
	}

	// Fetch items for all sections in one query.
	sectionIDs := make([]string, len(sections))
	for i, sec := range sections {
		sectionIDs[i] = sec.ID
	}

	itemsBySection, err := s.getItemsBySections(ctx, sectionIDs)
	if err != nil {
		return nil, err
	}

	for i := range sections {
		items, ok := itemsBySection[sections[i].ID]
		if !ok {
			items = []portaldomain.CollectionItem{}
		}
		sections[i].Items = items
	}
	coll.Sections = sections

	return coll, nil
}

// collectionColumns is the header projection shared by getHeader, the list
// query, and the ranked-search queries, in collectionScanDest order so the scan
// cannot drift from the SELECT.
const collectionColumns = `id, owner_id, owner_email, name, description, thumbnail_s3_key, config, created_at, updated_at, deleted_at`

// collectionScanDest returns the scan destinations for one collection header row
// in collectionColumns order. The ranked-search scanners append their score
// column to this slice.
func collectionScanDest(c *portaldomain.Collection, configJSON *[]byte, deletedAt *sql.NullTime) []any {
	return []any{
		&c.ID, &c.OwnerID, &c.OwnerEmail, &c.Name, &c.Description, &c.ThumbnailS3Key, configJSON,
		&c.CreatedAt, &c.UpdatedAt, deletedAt,
	}
}

// finishScannedCollection applies the nullable deleted_at and unmarshals the
// config JSON (best-effort) for a freshly scanned collection header.
func finishScannedCollection(c *portaldomain.Collection, configJSON []byte, deletedAt sql.NullTime) {
	if deletedAt.Valid {
		c.DeletedAt = &deletedAt.Time
	}
	if len(configJSON) > 0 {
		_ = json.Unmarshal(configJSON, &c.Config) // best-effort; empty config on error
	}
}

func (s *postgresCollectionStore) getHeader(ctx context.Context, id string) (*portaldomain.Collection, error) {
	query := `
		SELECT ` + collectionColumns + `
		FROM portal_collections WHERE id = $1
	`
	var c portaldomain.Collection
	var deletedAt sql.NullTime
	var configJSON []byte
	err := s.db.QueryRowContext(ctx, query, id).Scan(collectionScanDest(&c, &configJSON, &deletedAt)...)
	if err != nil {
		return nil, fmt.Errorf("querying collection: %w", err)
	}
	finishScannedCollection(&c, configJSON, deletedAt)
	return &c, nil
}

func (s *postgresCollectionStore) getSections(ctx context.Context, collectionID string) ([]portaldomain.CollectionSection, error) {
	query := `
		SELECT id, collection_id, title, description, position, created_at
		FROM portal_collection_sections
		WHERE collection_id = $1
		ORDER BY position
	`
	rows, err := s.db.QueryContext(ctx, query, collectionID)
	if err != nil {
		return nil, fmt.Errorf("querying sections: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	sections := []portaldomain.CollectionSection{}
	for rows.Next() {
		var sec portaldomain.CollectionSection
		if err := rows.Scan(&sec.ID, &sec.CollectionID, &sec.Title, &sec.Description, &sec.Position, &sec.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning section row: %w", err)
		}
		sections = append(sections, sec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating section rows: %w", err)
	}
	return sections, nil
}

func (s *postgresCollectionStore) getItemsBySections(ctx context.Context, sectionIDs []string) (map[string][]portaldomain.CollectionItem, error) {
	if len(sectionIDs) == 0 {
		return map[string][]portaldomain.CollectionItem{}, nil
	}

	query := `
		SELECT ci.id, ci.section_id, ci.asset_id, ci.position, ci.created_at,
		       COALESCE(pa.name, ''), COALESCE(pa.content_type, ''),
		       COALESCE(pa.thumbnail_s3_key, ''), COALESCE(pa.thumbnail_dark_s3_key, ''),
		       COALESCE(pa.thumbnail_version, 0), COALESCE(pa.thumbnail_dark_version, 0),
		       COALESCE(pa.thumbnail_renderer, 0), COALESCE(pa.description, '')
		FROM portal_collection_items ci
		LEFT JOIN portal_assets pa ON ci.asset_id = pa.id AND pa.deleted_at IS NULL
		WHERE ci.section_id = ANY($1)
		ORDER BY ci.position
	`
	rows, err := s.db.QueryContext(ctx, query, pq.Array(sectionIDs))
	if err != nil {
		return nil, fmt.Errorf("querying items: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	result := make(map[string][]portaldomain.CollectionItem)
	for rows.Next() {
		var item portaldomain.CollectionItem
		if err := rows.Scan(
			&item.ID, &item.SectionID, &item.AssetID, &item.Position, &item.CreatedAt,
			&item.AssetName, &item.AssetContentType,
			&item.AssetThumbnail, &item.AssetThumbnailDark,
			&item.AssetThumbnailVersion, &item.AssetThumbnailDarkVersion,
			&item.AssetThumbnailRenderer, &item.AssetDescription,
		); err != nil {
			return nil, fmt.Errorf("scanning item row: %w", err)
		}
		result[item.SectionID] = append(result[item.SectionID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating item rows: %w", err)
	}
	return result, nil
}

func (s *postgresCollectionStore) List(ctx context.Context, filter portaldomain.CollectionFilter) ([]portaldomain.Collection, int, error) { //nolint:revive // interface impl
	limit := filter.EffectiveLimit()

	countQB, selectQB := s.buildListQueries(filter, limit)

	total, err := s.countQuery(ctx, countQB)
	if err != nil {
		return nil, 0, err
	}

	collections, err := s.listedCollections(ctx, selectQB)
	if err != nil {
		return nil, 0, err
	}
	return collections, total, nil
}

// listedCollections reads the listing's page of rows, without counting the rows
// there are.
func (s *postgresCollectionStore) listedCollections(ctx context.Context, selectQB sq.SelectBuilder) ([]portaldomain.Collection, error) {
	collections, err := s.executeListQuery(ctx, selectQB)
	if err != nil {
		return nil, err
	}
	if err := s.populateAssetTags(ctx, collections); err != nil {
		return nil, fmt.Errorf("populating asset tags: %w", err)
	}
	return collections, nil
}

// buildListQueries constructs the count and select query builders for listing collections.
func (*postgresCollectionStore) buildListQueries(filter portaldomain.CollectionFilter, limit int) (countQB, selectQB sq.SelectBuilder) {
	countQB = psq.Select("COUNT(*)").From("portal_collections").Where("deleted_at IS NULL")
	selectQB = psq.Select(
		"id", "owner_id", "owner_email", "name", "description", "thumbnail_s3_key", "config",
		"created_at", "updated_at", "deleted_at",
	).From("portal_collections").Where("deleted_at IS NULL").
		OrderBy(filter.Order()...).Limit(uint64(limit)).Offset(uint64(filter.Offset)) // #nosec G115 -- limit/offset are validated positive ints from EffectiveLimit()

	switch {
	case filter.Reach != nil:
		// A reach replaces the owner scope (#2500); an unidentified one
		// matches nothing.
		reach := reachstore.CollectionPredicate(filter.Reach)
		countQB = countQB.Where(reach)
		selectQB = selectQB.Where(reach)
	case filter.OwnerID != "":
		countQB = countQB.Where(sq.Eq{colOwnerID: filter.OwnerID})
		selectQB = selectQB.Where(sq.Eq{colOwnerID: filter.OwnerID})
	}
	if len(filter.Owners) > 0 {
		byOwner := reachstore.OwnersPredicate(colOwnerEmail, filter.Owners)
		countQB = countQB.Where(byOwner)
		selectQB = selectQB.Where(byOwner)
	}
	if filter.IDs != nil {
		byID := sq.Expr("portal_collections.id = ANY(?)", pq.Array(filter.IDs))
		countQB = countQB.Where(byID)
		selectQB = selectQB.Where(byID)
	}
	if filter.ProducedBy.Named() {
		// What this producer created, not what shares its owner id: a run's
		// collections record the principal script:<name>, which two owners'
		// same-named scripts share, while a producer id is the script's own
		// (#1579).
		byProducer := producedByPredicate(
			producedby.TargetCollection, "portal_collections.id", filter.ProducedBy)
		countQB = countQB.Where(byProducer)
		selectQB = selectQB.Where(byProducer)
	}
	if filter.Search != "" {
		// The owner is searchable for the same reason as on assets: the
		// admin list spans every owner, so "whose collections are these" is a
		// question the search box has to be able to answer (#1292). On the
		// owner-scoped portal list every row shares one owner, so the extra
		// arm matches nothing the name and description arms did not.
		cond := listquery.Owned(filter.Search, []listquery.Owner{{Address: colOwnerEmail}}, colName, colDescription)
		countQB = countQB.Where(cond)
		selectQB = selectQB.Where(cond)
	}

	return countQB, selectQB
}

// countQuery executes a count query and returns the total.
func (s *postgresCollectionStore) countQuery(ctx context.Context, qb sq.SelectBuilder) (int, error) {
	countSQL, countArgs, err := qb.ToSql()
	if err != nil {
		return 0, fmt.Errorf("building count query: %w", err)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil { // #nosec G701 -- builder-generated query
		return 0, fmt.Errorf("counting collections: %w", err)
	}
	return total, nil
}

// executeListQuery runs the select query and scans the results into a collection slice.
func (s *postgresCollectionStore) executeListQuery(ctx context.Context, qb sq.SelectBuilder) ([]portaldomain.Collection, error) {
	selectSQL, selectArgs, err := qb.ToSql()
	if err != nil {
		return nil, fmt.Errorf("building select query: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, selectSQL, selectArgs...) // #nosec G701 -- builder-generated query
	if err != nil {
		return nil, fmt.Errorf("querying collections: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var collections []portaldomain.Collection
	for rows.Next() {
		var c portaldomain.Collection
		var deletedAt sql.NullTime
		var configJSON []byte
		if err := rows.Scan(
			&c.ID, &c.OwnerID, &c.OwnerEmail, &c.Name, &c.Description, &c.ThumbnailS3Key, &configJSON,
			&c.CreatedAt, &c.UpdatedAt, &deletedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning collection row: %w", err)
		}
		if deletedAt.Valid {
			c.DeletedAt = &deletedAt.Time
		}
		if len(configJSON) > 0 {
			_ = json.Unmarshal(configJSON, &c.Config)
		}
		collections = append(collections, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating collection rows: %w", err)
	}

	return collections, nil
}

// assetTagsSQL reads the tags of the live assets of each collection.
const assetTagsSQL = `
	SELECT cs.collection_id, ARRAY_AGG(DISTINCT t.tag ORDER BY t.tag)
	FROM portal_collection_sections cs
	JOIN portal_collection_items ci ON ci.section_id = cs.id
	JOIN portal_assets pa ON pa.id = ci.asset_id AND pa.deleted_at IS NULL
	CROSS JOIN LATERAL jsonb_array_elements_text(` + listquery.TagsList + `) AS t(tag)
	WHERE cs.collection_id = ANY($1)
	GROUP BY cs.collection_id`

// populateAssetTags fetches unique asset tags for a batch of collections in one query.
func (s *postgresCollectionStore) populateAssetTags(ctx context.Context, collections []portaldomain.Collection) error {
	if len(collections) == 0 {
		return nil
	}

	ids := make([]string, len(collections))
	for i, c := range collections {
		ids[i] = c.ID
	}

	tagRows, err := s.db.QueryContext(ctx, assetTagsSQL, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("querying asset tags: %w", err)
	}
	defer tagRows.Close() //nolint:errcheck // best-effort cleanup

	tagMap := make(map[string][]string)
	for tagRows.Next() {
		var collID string
		var tags []string
		if err := tagRows.Scan(&collID, pq.Array(&tags)); err != nil {
			return fmt.Errorf("scanning tag row: %w", err)
		}
		tagMap[collID] = tags
	}
	if err := tagRows.Err(); err != nil {
		return fmt.Errorf("iterating tag rows: %w", err)
	}

	for i := range collections {
		if tags, ok := tagMap[collections[i].ID]; ok {
			collections[i].AssetTags = tags
		}
	}
	return nil
}

// execer is what a one-row write runs on: the pool, or a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// oneRow is a write that must change one row: what it does, for its errors,
// and what none changed means.
type oneRow struct {
	doing   string
	missing error
}

func (o oneRow) write(ctx context.Context, db execer, query string, args ...any) error {
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("collection store, "+o.doing+": %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return wrapRowsAffected(err)
	}
	if affected == 0 {
		return o.missing
	}
	return nil
}

// updateText drops the embedding, and its callers enqueue the row's own index
// job, so the new name + description (these feed CollectionIndexText) are
// re-embedded off the request path within one embed rather than on the next
// sweep. The embedding columns are added by migration 000063, which runs at
// startup before any request is served, so they always exist here.
func updateText(ctx context.Context, db execer, id, name, description string) error {
	return oneRow{"updating collection", errCollStoreNotFound}.write(ctx, db, `UPDATE portal_collections
		SET name = $1, description = $2, updated_at = $3,
		    embedding = NULL, embedding_model = '', embedding_text_hash = NULL, updated_by = $5
		WHERE id = $4 AND deleted_at IS NULL`, name, description, time.Now(), id, savedat.Actor(ctx))
}

func updateConfig(ctx context.Context, db execer, id string, config portaldomain.CollectionConfig) error {
	configJSON, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	return oneRow{"updating config", errCollStoreNotFound}.write(ctx, db,
		`UPDATE portal_collections SET config = $1, updated_at = $2, updated_by = $4 WHERE id = $3 AND deleted_at IS NULL`, configJSON, time.Now(), id, savedat.Actor(ctx))
}

func (s *postgresCollectionStore) Update(ctx context.Context, id, name, description string) error { //nolint:revive // interface impl
	if err := savedat.Save(ctx, s.db, savedat.Collections, id, func(on savedat.DB) error { return updateText(ctx, on, id, name, description) }); err != nil {
		return err
	}
	s.index.NotifyWrite(ctx, id)
	return nil
}

func (s *postgresCollectionStore) UpdateConfig(ctx context.Context, id string, config portaldomain.CollectionConfig) error { //nolint:revive // interface impl
	return savedat.Save(ctx, s.db, savedat.Collections, id, func(on savedat.DB) error { return updateConfig(ctx, on, id, config) })
}

func (s *postgresCollectionStore) SoftDelete(ctx context.Context, id string) error { //nolint:revive // interface impl
	return oneRow{"soft-deleting collection", errCollStoreNotFoundDel}.write(ctx, s.db,
		`UPDATE portal_collections SET deleted_at = $1, updated_at = $1, deleted_by = $3 WHERE id = $2 AND deleted_at IS NULL`, time.Now(), id, savedat.Actor(ctx))
}

func (s *postgresCollectionStore) SetSections(ctx context.Context, collectionID string, sections []portaldomain.CollectionSection) error { //nolint:revive // interface impl
	return s.inTx(ctx, collectionID, func(tx *sql.Tx) error {
		return s.replaceSections(ctx, tx, collectionID, sections)
	})
}

var _ portaldomain.CollectionSaver = (*postgresCollectionStore)(nil)

// Save writes every part of the edit in one transaction (#3552).
func (s *postgresCollectionStore) Save(ctx context.Context, id string, edit portaldomain.CollectionEdit) error {
	return s.inTx(ctx, id, func(tx *sql.Tx) error {
		if err := updateText(ctx, tx, id, edit.Name, edit.Description); err != nil {
			return err
		}
		if edit.Config != nil {
			if err := updateConfig(ctx, tx, id, *edit.Config); err != nil {
				return err
			}
		}
		if edit.Sections == nil {
			return nil
		}
		return s.replaceSections(ctx, tx, id, edit.Sections)
	})
}

// inTx runs write in one transaction and, once it is committed, enqueues the
// collection's index job.
func (s *postgresCollectionStore) inTx(ctx context.Context, id string, write func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // committed below on success

	if err := savedat.Hold(ctx, tx, savedat.Collections, id); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	s.index.NotifyWrite(ctx, id)
	return nil
}

// replaceSections deletes existing sections and inserts new ones within a transaction.
func (*postgresCollectionStore) replaceSections(ctx context.Context, tx *sql.Tx, collectionID string, sections []portaldomain.CollectionSection) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM portal_collection_sections WHERE collection_id = $1`, collectionID); err != nil {
		return fmt.Errorf("deleting existing sections: %w", err)
	}

	sectionStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO portal_collection_sections (id, collection_id, title, description, position) VALUES ($1, $2, $3, $4, $5)`)
	if err != nil {
		return fmt.Errorf("preparing section insert: %w", err)
	}
	defer sectionStmt.Close() //nolint:errcheck // best-effort cleanup

	itemStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ($1, $2, $3, $4)`)
	if err != nil {
		return fmt.Errorf("preparing item insert: %w", err)
	}
	defer itemStmt.Close() //nolint:errcheck // best-effort cleanup

	for i, sec := range sections {
		if _, err := sectionStmt.ExecContext(ctx, sec.ID, collectionID, sec.Title, sec.Description, i); err != nil {
			return fmt.Errorf("inserting section %d: %w", i, err)
		}
		for j, item := range sec.Items {
			if _, err := itemStmt.ExecContext(ctx, item.ID, sec.ID, item.AssetID, j); err != nil {
				return fmt.Errorf("inserting item %d in section %d: %w", j, i, err)
			}
		}
	}

	// Refresh the denormalized sections_text (the lexical FTS source for section
	// content) and drop the embedding; SetSections enqueues the row's own index
	// job after the commit, so the new section text is re-embedded off the request
	// path within one embed. Touches updated_at in the same write.
	if _, err := tx.ExecContext(ctx,
		`UPDATE portal_collections
		    SET sections_text = $1, embedding = NULL, embedding_model = '',
		        embedding_text_hash = NULL, updated_at = $2, updated_by = $4
		  WHERE id = $3`,
		portaldomain.SectionsText(sections), time.Now(), collectionID, savedat.Actor(ctx)); err != nil {
		return fmt.Errorf("updating collection sections_text: %w", err)
	}

	return nil
}
