package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
)

// ChangesetStore persists and queries knowledge changesets.
type ChangesetStore interface {
	InsertChangeset(ctx context.Context, cs Changeset) error
	GetChangeset(ctx context.Context, id string) (*Changeset, error)
	ListChangesets(ctx context.Context, filter ChangesetFilter) ([]Changeset, int, error)
	RollbackChangeset(ctx context.Context, id, rolledBackBy string) error
}

// changesetDB is the database a changeset is kept in: a *sql.DB, or one that
// joins the transaction its caller is in, which a list of targets needs its
// record written in (#3573).
type changesetDB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// postgresChangesetStore implements ChangesetStore using PostgreSQL.
type postgresChangesetStore struct {
	db changesetDB
}

// NewPostgresChangesetStore creates a new PostgreSQL changeset store.
func NewPostgresChangesetStore(db changesetDB) ChangesetStore {
	return &postgresChangesetStore{db: db}
}

// InsertChangeset persists a changeset to the knowledge_changesets table. Who
// approved it is whoever reviewed its insights last (#3340), kept here since
// undoing the change replaces the reviewer on the insight.
func (s *postgresChangesetStore) InsertChangeset(ctx context.Context, cs Changeset) error {
	prevVal, err := json.Marshal(cs.PreviousValue)
	if err != nil {
		return fmt.Errorf("marshaling previous_value: %w", err)
	}

	newVal, err := json.Marshal(cs.NewValue)
	if err != nil {
		return fmt.Errorf("marshaling new_value: %w", err)
	}

	srcIDs, err := json.Marshal(cs.SourceInsightIDs)
	if err != nil {
		return fmt.Errorf("marshaling source_insight_ids: %w", err)
	}

	places, urns := cs.Targets, make([]string, len(cs.Targets))
	if places == nil {
		places = []ChangesetTarget{}
	}
	for i := range places {
		urns[i] = places[i].TargetURN
	}
	targets, err := json.Marshal(places)
	if err != nil {
		return fmt.Errorf("marshaling targets: %w", err)
	}

	query := `
		INSERT INTO knowledge_changesets
		(id, target_urn, change_type, previous_value, new_value, source_insight_ids, approved_by, applied_by, targets, target_urns)
		VALUES ($1, $2, $3, $4, $5, $6, COALESCE(NULLIF($7::text, ''), (
			SELECT m.metadata->>'reviewed_by' FROM memory_records m
			 WHERE m.id IN (SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof($6::jsonb) = 'array' THEN $6::jsonb ELSE '[]' END)) AND m.metadata->>'reviewed_by' <> ''
			 ORDER BY m.metadata->>'reviewed_at' DESC LIMIT 1), ''), $8, $9, $10)
	`

	_, err = s.db.ExecContext(ctx, query,
		cs.ID, cs.TargetURN, cs.ChangeType, prevVal, newVal, srcIDs,
		cs.ApprovedBy, cs.AppliedBy, targets, pq.Array(urns),
	)
	if err != nil {
		return fmt.Errorf("inserting changeset: %w", err)
	}

	return nil
}

// GetChangeset retrieves a single changeset by ID.
func (s *postgresChangesetStore) GetChangeset(ctx context.Context, id string) (*Changeset, error) {
	query := `
		SELECT id, created_at, target_urn, change_type, previous_value, new_value,
		       source_insight_ids, approved_by, applied_by, rolled_back,
		       rolled_back_by, rolled_back_at, targets
		FROM knowledge_changesets WHERE id = $1
	`
	cs, err := scanChangeset(s.db.QueryRowContext(ctx, query, id))
	if err != nil {
		return nil, fmt.Errorf("querying changeset: %w", err)
	}
	return &cs, nil
}

// unmarshalChangesetJSON unmarshals JSON columns into Changeset fields.
func unmarshalChangesetJSON(cs *Changeset, prevVal, newVal, srcIDs, targets []byte) error {
	if err := json.Unmarshal(prevVal, &cs.PreviousValue); err != nil {
		return fmt.Errorf("unmarshaling previous_value: %w", err)
	}
	if err := json.Unmarshal(newVal, &cs.NewValue); err != nil {
		return fmt.Errorf("unmarshaling new_value: %w", err)
	}
	if err := json.Unmarshal(srcIDs, &cs.SourceInsightIDs); err != nil {
		return fmt.Errorf("unmarshaling source_insight_ids: %w", err)
	}
	if err := json.Unmarshal(targets, &cs.Targets); err != nil {
		return fmt.Errorf("unmarshaling targets: %w", err)
	}
	return nil
}

// applyChangesetFilter adds filter conditions to a SELECT builder.
func applyChangesetFilter(qb sq.SelectBuilder, filter ChangesetFilter) sq.SelectBuilder {
	if filter.IDs != nil {
		qb = qb.Where(sq.Expr("id = ANY(?)", pq.Array(filter.IDs)))
	}
	if filter.EntityURN != "" {
		qb = qb.Where(sq.Expr("(target_urn = ? OR target_urns @> ARRAY[?]::text[])", filter.EntityURN, filter.EntityURN))
	}
	if filter.AppliedBy != "" {
		qb = qb.Where(sq.Eq{colAppliedBy: filter.AppliedBy})
	}
	if filter.Since != nil {
		qb = qb.Where(sq.GtOrEq{colCreatedAt: *filter.Since})
	}
	if filter.Until != nil {
		qb = qb.Where(sq.LtOrEq{colCreatedAt: *filter.Until})
	}
	if filter.RolledBack != nil {
		qb = qb.Where(sq.Eq{"rolled_back": *filter.RolledBack})
	}
	if filter.SourceInsightID != "" {
		// JSONB array containment: does source_insight_ids contain this id?
		qb = qb.Where(sq.Expr("source_insight_ids @> ?::jsonb", strconv.Quote(filter.SourceInsightID)))
	}
	return qb
}

// scanChangeset scans a row of the changeset columns, in their order.
func scanChangeset(row interface{ Scan(dest ...any) error }) (Changeset, error) {
	var cs Changeset
	var prevVal, newVal, srcIDs, targets []byte
	var rolledBackAt sql.NullTime

	if err := row.Scan(
		&cs.ID, &cs.CreatedAt, &cs.TargetURN, &cs.ChangeType,
		&prevVal, &newVal, &srcIDs,
		&cs.ApprovedBy, &cs.AppliedBy, &cs.RolledBack,
		&cs.RolledBackBy, &rolledBackAt, &targets,
	); err != nil {
		return Changeset{}, fmt.Errorf("scanning changeset row: %w", err)
	}

	if rolledBackAt.Valid {
		cs.RolledBackAt = &rolledBackAt.Time
	}

	if err := unmarshalChangesetJSON(&cs, prevVal, newVal, srcIDs, targets); err != nil {
		return Changeset{}, err
	}
	return cs, nil
}

// ListChangesets returns changesets matching the filter with pagination.
func (s *postgresChangesetStore) ListChangesets(ctx context.Context, filter ChangesetFilter) ([]Changeset, int, error) {
	countQB := applyChangesetFilter(psq.Select("COUNT(*)").From("knowledge_changesets"), filter)
	countQuery, countArgs, err := countQB.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building count query: %w", err)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting changesets: %w", err)
	}

	limit := filter.EffectiveLimit()
	selectQB := applyChangesetFilter(psq.Select(
		"id", colCreatedAt, "target_urn", "change_type", "previous_value", "new_value",
		"source_insight_ids", "approved_by", colAppliedBy, "rolled_back",
		"rolled_back_by", "rolled_back_at", fieldTargets,
	).From("knowledge_changesets"), filter).
		OrderBy(colCreatedAt + " DESC")
	if limit > 0 {
		selectQB = selectQB.Limit(uint64(limit))
	}
	if filter.Offset > 0 {
		selectQB = selectQB.Offset(uint64(filter.Offset))
	}

	selectQuery, selectArgs, err := selectQB.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building select query: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, selectArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("querying changesets: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var changesets []Changeset
	for rows.Next() {
		cs, err := scanChangeset(rows)
		if err != nil {
			return nil, 0, err
		}
		changesets = append(changesets, cs)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating changeset rows: %w", err)
	}

	return changesets, total, nil
}

// RollbackChangeset marks a changeset as rolled back.
func (s *postgresChangesetStore) RollbackChangeset(ctx context.Context, id, rolledBackBy string) error {
	query := `
		UPDATE knowledge_changesets
		SET rolled_back = TRUE, rolled_back_by = $1, rolled_back_at = $2
		WHERE id = $3 AND rolled_back = FALSE
	`

	result, err := s.db.ExecContext(ctx, query, rolledBackBy, time.Now(), id)
	if err != nil {
		return fmt.Errorf("rolling back changeset: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("changeset not found or already rolled back: %s", id)
	}

	return nil
}

// Verify interface compliance.
var _ ChangesetStore = (*postgresChangesetStore)(nil)

// NewNoopChangesetStore creates a no-op ChangesetStore.
func NewNoopChangesetStore() ChangesetStore {
	return &noopChangesetStore{}
}

// noopChangesetStore is a no-op implementation of ChangesetStore.
// All methods are no-ops; GetChangeset returns "changeset not found".
type noopChangesetStore struct{}

func (*noopChangesetStore) InsertChangeset(_ context.Context, _ Changeset) error { return nil } //nolint:revive // interface impl

func (*noopChangesetStore) GetChangeset(_ context.Context, _ string) (*Changeset, error) { //nolint:revive // interface impl
	return nil, errors.New("changeset not found")
}

func (*noopChangesetStore) ListChangesets(_ context.Context, _ ChangesetFilter) ([]Changeset, int, error) { //nolint:revive // interface impl
	return nil, 0, nil
}

func (*noopChangesetStore) RollbackChangeset(_ context.Context, _, _ string) error { return nil } //nolint:revive // interface impl

// Verify interface compliance.
var _ ChangesetStore = (*noopChangesetStore)(nil)
