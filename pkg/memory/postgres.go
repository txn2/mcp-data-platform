package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/pgvector/pgvector-go"
	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
)

// tableName is the PostgreSQL table backing memory records.
// The DML patterns (INSERT INTO memory_records, FROM memory_records,
// UPDATE memory_records, DELETE FROM memory_records) are generated
// by the squirrel query builder at runtime.
const tableName = "memory_records"

// ErrRecordNotFound is returned (wrapped with the offending id) when a memory
// record id does not resolve. It is a sentinel so a caller can distinguish a stale
// id from a transport error with errors.Is; the knowledge fetch surface maps it to
// a structured not-found (#699). The store deliberately does NOT surface the raw
// sql.ErrNoRows, so consumers must match on this sentinel, not sql.ErrNoRows.
var ErrRecordNotFound = errors.New("memory record not found")

// notFoundErr wraps ErrRecordNotFound with the offending id so the sentinel is
// matchable with errors.Is while the message still names the missing record.
func notFoundErr(id string) error { return fmt.Errorf("looking up %s: %w", id, ErrRecordNotFound) }

// SQL column names. Defined as constants because squirrel queries
// reference them in column lists, predicates, and updates — repeating
// the literals would mean drift if a column is ever renamed.
const (
	colCreatedBy      = "created_by"
	colCategory       = "category"
	colEntityURNs     = "entity_urns"
	colCreatedAt      = "created_at"
	colDimension      = "dimension"
	colSinkClass      = "sink_class"
	colConfidence     = "confidence"
	colMetadata       = "metadata"
	colPersona        = "persona"
	colContent        = "content"
	colRelatedColumns = "related_columns"
	colSource         = "source"
	colStatus         = "status"
	colEmbedding      = "embedding"
	colEmbedModel     = "embedding_model"
	colEmbedTextHash  = "embedding_text_hash"
)

// insightStatusExpr is the SQL equivalent of the Go resolveInsightStatus
// precedence in pkg/toolkits/knowledge: the insight review status is
// metadata.insight_status, falling back to metadata.legacy_status for rows
// migrated from knowledge_insights (migration 000031), falling back to the
// coarse status column. The column fallback is deliberately omitted here: it
// maps active to "pending" and can never yield "approved" or "applied", so an
// expression over the two metadata keys alone is exact for every status a
// caller can filter on that the column does not already carry. It MUST stay
// byte-identical to the expression migration 000095 indexes, or the planner
// will not use that index.
//
// This lives in pkg/memory rather than the knowledge toolkit because the
// metadata keys it reads are declared here (MetaKeyInsightStatus,
// MetaKeyLegacyStatus) as the single source of truth for the insight overlay.
const insightStatusExpr = "COALESCE(NULLIF(" + colMetadata + "->>'" + MetaKeyInsightStatus + "', ''), " +
	"NULLIF(" + colMetadata + "->>'" + MetaKeyLegacyStatus + "', ''))"

// psq is the PostgreSQL statement builder with dollar placeholders.
var psq = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// postgresStore implements Store using PostgreSQL with pgvector.
type postgresStore struct {
	db sharedtx.DB
}

// NewPostgresStore creates a new PostgreSQL memory store.
func NewPostgresStore(db *sql.DB) Store {
	return &postgresStore{db: sharedtx.Over(db)}
}

// Insert creates a new memory record.
func (s *postgresStore) Insert(ctx context.Context, record Record) error {
	entityURNs, err := json.Marshal(record.EntityURNs)
	if err != nil {
		return fmt.Errorf("marshaling entity_urns: %w", err)
	}

	relatedCols, err := json.Marshal(record.RelatedColumns)
	if err != nil {
		return fmt.Errorf("marshaling related_columns: %w", err)
	}

	metadata, err := json.Marshal(record.Metadata)
	if err != nil {
		return fmt.Errorf("marshaling metadata: %w", err)
	}

	columns := []string{
		"id", colCreatedBy, colPersona, colDimension, colSinkClass,
		colContent, colCategory, colConfidence, colSource,
		colEntityURNs, colRelatedColumns, colMetadata, colStatus,
	}
	values := []any{
		record.ID, record.CreatedBy, record.Persona, record.Dimension, record.SinkClass,
		record.Content, record.Category, record.Confidence, record.Source,
		entityURNs, relatedCols, metadata, record.Status,
	}

	if len(record.Embedding) > 0 {
		columns = append(columns, colEmbedding, colEmbedModel, colEmbedTextHash)
		values = append(values,
			pgvector.NewVector(record.Embedding), record.EmbeddingModel, record.EmbeddingTextHash)
	}

	qb := psq.Insert(tableName).Columns(columns...).Values(values...)

	query, args, err := qb.ToSql()
	if err != nil {
		return fmt.Errorf("building insert query: %w", err)
	}

	_, err = s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("inserting memory record: %w", err)
	}

	return nil
}

// Get retrieves a single memory record by ID.
func (s *postgresStore) Get(ctx context.Context, id string) (*Record, error) {
	query, args, err := psq.Select(recordColumns()...).
		From(tableName).
		Where(sq.Eq{"id": id}).
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("building get query: %w", err)
	}

	record, err := scanRecord(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFoundErr(id)
		}
		return nil, fmt.Errorf("querying memory record: %w", err)
	}

	return record, nil
}

// Update modifies fields on an existing memory record.
func (s *postgresStore) Update(ctx context.Context, id string, updates RecordUpdate) error {
	qb, hasUpdates, err := buildUpdateColumns(updates)
	if err != nil {
		return err
	}

	if !hasUpdates {
		return errors.New("no fields to update")
	}

	if !updates.KeepUpdatedAt {
		qb = qb.Set("updated_at", time.Now())
	}
	qb = qb.Where(sq.Eq{"id": id})

	query, args, err := qb.ToSql()
	if err != nil {
		return fmt.Errorf("building update query: %w", err)
	}

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("updating memory record: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if rows == 0 {
		return notFoundErr(id)
	}

	return nil
}

// buildUpdateColumns applies non-empty fields from RecordUpdate to a squirrel UpdateBuilder.
func buildUpdateColumns(updates RecordUpdate) (sq.UpdateBuilder, bool, error) {
	qb := psq.Update(tableName)
	hasUpdates := false

	if updates.Content != "" {
		qb = qb.Set(colContent, updates.Content)
		hasUpdates = true
	}
	if updates.Category != "" {
		qb = qb.Set(colCategory, updates.Category)
		hasUpdates = true
	}
	if updates.Confidence != "" {
		qb = qb.Set(colConfidence, updates.Confidence)
		hasUpdates = true
	}
	if updates.Dimension != "" {
		qb = qb.Set(colDimension, updates.Dimension)
		hasUpdates = true
	}
	if updates.Status != "" {
		qb = qb.Set(colStatus, updates.Status)
		hasUpdates = true
	}
	if updates.Metadata != nil {
		meta, err := json.Marshal(updates.Metadata)
		if err != nil {
			return qb, false, fmt.Errorf("marshaling metadata: %w", err)
		}
		qb = qb.Set(colMetadata, sq.Expr("metadata || ?::jsonb", meta))
		hasUpdates = true
	}
	if len(updates.Embedding) > 0 {
		qb = qb.Set(colEmbedding, pgvector.NewVector(updates.Embedding)).
			Set(colEmbedModel, updates.EmbeddingModel).
			Set(colEmbedTextHash, updates.EmbeddingTextHash)
		hasUpdates = true
	}

	return qb, hasUpdates, nil
}

// Delete soft-deletes a memory record by setting status to archived.
func (s *postgresStore) Delete(ctx context.Context, id string) error {
	query, args, err := psq.Update(tableName).
		Set(colStatus, StatusArchived).
		Set("updated_at", time.Now()).
		Where(sq.Eq{"id": id}).
		ToSql()
	if err != nil {
		return fmt.Errorf("building delete query: %w", err)
	}

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("archiving memory record: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if rows == 0 {
		return notFoundErr(id)
	}

	return nil
}

// List returns memory records matching the filter with pagination.
func (s *postgresStore) List(ctx context.Context, filter Filter) ([]Record, int, error) {
	// Count total.
	countQB := applyFilter(psq.Select("COUNT(*)").From(tableName), filter)
	countQuery, countArgs, err := countQB.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building count query: %w", err)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting memory records: %w", err)
	}

	// Fetch paginated results.
	selectQB := applyPagination(
		applyFilter(psq.Select(recordColumns()...).From(tableName), filter),
		filter,
	)

	selectQuery, selectArgs, err := selectQB.ToSql()
	if err != nil {
		return nil, 0, fmt.Errorf("building select query: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, selectQuery, selectArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("querying memory records: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	records, err := collectRecordRows(rows)
	if err != nil {
		return nil, 0, err
	}

	return records, total, nil
}

// applyPagination adds ORDER BY, LIMIT, and OFFSET clauses to a query builder.
// The ORDER BY column and direction are validated against allowlists because
// squirrel does not parameterize ORDER BY. The primary-key tie-breaker makes
// every ordering a total order: none of the sortable columns is unique, and a
// non-unique sort lets Postgres OFFSET skip or duplicate a row straddling a
// page boundary, silently dropping or double-counting records in paged walks
// (#706).
func applyPagination(qb sq.SelectBuilder, filter Filter) sq.SelectBuilder {
	orderCol := colCreatedAt
	if ValidSortColumns[filter.SortBy] {
		orderCol = filter.SortBy
	}
	orderDir := SortDesc
	if validSortDirections[filter.SortDirection] {
		orderDir = filter.SortDirection
	}
	tieDir := "DESC"
	if strings.HasPrefix(orderDir, "ASC") {
		tieDir = "ASC"
	}
	qb = qb.OrderBy(orderCol+" "+orderDir, "id "+tieDir)

	if limit := filter.EffectiveLimit(); limit > 0 {
		qb = qb.Limit(uint64(limit))
	}
	if filter.Offset > 0 {
		qb = qb.Offset(uint64(filter.Offset))
	}
	return qb
}

// collectRecordRows scans all rows into a slice of Record.
func collectRecordRows(rows *sql.Rows) ([]Record, error) {
	var records []Record
	for rows.Next() {
		record, err := scanRecordRow(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating memory rows: %w", err)
	}
	return records, nil
}

// VectorSearch performs cosine similarity search over embeddings.
func (s *postgresStore) VectorSearch(ctx context.Context, query VectorQuery) ([]ScoredRecord, error) {
	limit := clampStoreLimit(query.Limit)

	// Build SQL manually to avoid squirrel placeholder collision with the
	// vector parameter ($1) used in the ORDER BY and SELECT expressions.
	// Optional scope predicates start at $2 (only $1=vector is fixed).
	filterClause, filterArgs := scopeFilters(scope{
		createdBy: query.CreatedBy, dimension: query.Dimension, persona: query.Persona,
		status: query.Status, excludeStatuses: query.ExcludeStatuses,
	}, 2)
	args := append([]any{pgvector.NewVector(query.Embedding)}, filterArgs...)

	where := "WHERE embedding IS NOT NULL" + archivedExclusion(query.Status) + filterClause

	sqlStr := fmt.Sprintf( // #nosec G201 -- tableName is a constant, cols are hardcoded, where uses parameterized placeholders, limit is a sanitized int
		"SELECT %s, 1 - (embedding <=> $1) AS score FROM %s %s ORDER BY embedding <=> $1 LIMIT %d",
		rawRecordCols, tableName, where, limit,
	)

	rows, err := s.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, fmt.Errorf("executing vector search: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	return collectScoredRows(rows, query.MinScore)
}

// rawRecordCols is the 17-column record projection used by the raw-SQL
// search paths (VectorSearch, HybridSearch, LexicalSearch). Kept as a
// single constant so the column order stays in lockstep with the
// scanScoredRow / scanHybridRow scanners that read it. The vector,
// lexical, and fused scores are appended per query, after these columns.
const rawRecordCols = "id, created_at, updated_at, created_by, persona, dimension, sink_class, " +
	"content, category, confidence, source, " +
	"entity_urns, related_columns, metadata, " +
	"status, stale_reason, stale_at, last_verified"

// ftsExpr is the full-text vector the lexical arm matches and ranks against:
// the stored column to_tsvector('english', fts_name_words(content)) is
// computed into when a memory is written (migration 000220; fts_name_words
// reads a memory's identifiers by their words, #2230), so ranking reads it
// rather than computing it for each matching row (#2292).
const ftsExpr = "search_fts"

// ftsRankNormalization is the ts_rank_cd normalization bitmask for the
// LexicalSearch score. Bit 1 divides the rank by 1 + log(document length) so a
// short, dense match outranks a long document that mentions the term once;
// without it every single-match record collapses to the same weight-D 0.1 and
// lexical ranking is effectively flat (#578). Bit 32 maps the result into (0,1)
// so the returned score reads as a normalized relevance. Verified against real
// Postgres: with no normalization two single-match records both score 0.1; with
// 1|32 the exact match scores ~0.126 versus ~0.046 for a long single-mention.
//
// Deliberately NOT applied to the HybridSearch lexArm: its ts_rank_cd only
// orders the top-k lexical candidates, and the fused hybrid score uses a
// lexMatch boolean, not the rank value, so normalizing it would change which
// candidates survive without improving the score.
const ftsRankNormalization = 1 | 32

// ftsQuery is the parameterized tsquery the lexical predicate compares
// against. $2 is the user's query text in HybridSearch; LexicalSearch
// rebinds it to $1 (it has no vector parameter).
var ftsQuery = ftsquery.AllWords("$2")

// Scope-filter starting parameter indices. HybridSearch binds $1=vector
// and $2=query, so its optional created_by/dimension/persona/status
// predicates start at $3; LexicalSearch binds only $1=query, so its
// filters start at $2. VectorSearch binds only $1=vector and passes 2.
const (
	hybridFilterStartParam  = 3
	lexicalFilterStartParam = 2
)

// archivedExclusion returns the default predicate that hides archived
// rows. It applies only when the caller requested no explicit status: an
// explicit status (including "archived") is enforced by scopeFilters and
// governs fully, so a portal search can surface archived rows when the
// user asks for them, while recall and the default (status-unset) search
// still exclude archived. Without this, a hardcoded `status <> 'archived'`
// base ANDed with an explicit `status = 'archived'` is unsatisfiable and
// silently returns zero rows.
func archivedExclusion(status string) string {
	if status == "" {
		return " AND status <> 'archived'"
	}
	return ""
}

// scope holds the optional predicates shared by the search arms. created_by is
// the portal's per-user security boundary; excludeDimension and excludeStatuses
// are the negative complements of dimension/status (drop rather than restrict).
type scope struct {
	createdBy string
	dimension string
	persona   string
	status    string
	// insightStatus restricts to one exact insight review status via
	// insightStatusExpr. It is not a column, so it cannot ride the plain
	// column=value loop in scopeFilters. It exists because the status column is
	// coarser than the insight status (pending, approved and applied all store
	// as active): without it the cross-owner insight search would rank the
	// top-k over every owner's active insights and only then drop the
	// non-applied ones in Go, so other owners' pending captures would crowd the
	// applied ones out of the k (#980 B2).
	insightStatus    string
	excludeDimension string
	excludeStatuses  []string
}

// scopeFilters builds the optional scope predicates, parameterized from
// startIdx. It returns the clause (prefixed with " AND " when non-empty) and
// the matching args, appended in the same order the placeholders are emitted so
// the caller can bind them after the fixed query/vector parameters.
func scopeFilters(s scope, startIdx int) (clause string, args []any) {
	idx := startIdx
	for _, f := range []struct {
		col, val string
	}{
		{colCreatedBy, s.createdBy},
		{colDimension, s.dimension},
		{colPersona, s.persona},
		{colStatus, s.status},
	} {
		if f.val == "" {
			continue
		}
		clause += fmt.Sprintf(" AND %s = $%d", f.col, idx)
		args = append(args, f.val)
		idx++
	}
	if s.insightStatus != "" {
		clause += fmt.Sprintf(" AND %s = $%d", insightStatusExpr, idx)
		args = append(args, s.insightStatus)
		idx++
	}
	if s.excludeDimension != "" {
		clause += fmt.Sprintf(" AND %s <> $%d", colDimension, idx)
		args = append(args, s.excludeDimension)
		idx++
	}
	for _, st := range s.excludeStatuses {
		clause += fmt.Sprintf(" AND %s <> $%d", colStatus, idx)
		args = append(args, st)
		idx++
	}
	return clause, args
}

// HybridSearch ranks records by fusing cosine similarity with a lexical
// full-text signal (fuseHybridScore). It runs two index-backed arms and
// fuses in Go rather than ordering by a blended SQL expression, because
// the hnsw ANN index only accelerates a pure `ORDER BY embedding <=> $1
// LIMIT k` and the GIN index only accelerates the tsquery match; a
// single blended ORDER BY would forfeit both. The vector arm returns the
// cosine top-k; the lexical arm returns the full-text top-k (including
// rows with a NULL embedding, which the vector arm cannot see). Their
// union is deduped by id (keeping the higher fused score) and sorted.
func (s *postgresStore) HybridSearch(ctx context.Context, query HybridQuery) ([]ScoredRecord, error) {
	limit := clampStoreLimit(query.Limit)
	filterClause, filterArgs := scopeFilters(scope{
		createdBy: query.CreatedBy, dimension: query.Dimension, persona: query.Persona,
		status: query.Status, insightStatus: query.InsightStatus,
		excludeDimension: query.ExcludeDimension,
	}, hybridFilterStartParam)
	archived := archivedExclusion(query.Status)
	args := make([]any, 0, 2+len(filterArgs))
	args = append(args, pgvector.NewVector(query.Embedding), query.QueryText)
	args = append(args, filterArgs...)

	// #nosec G201 -- tableName/cols/exprs are constants; user input
	// (vector, query text, persona, status) is parameterized; limit is a
	// sanitized int.
	vecArm := fmt.Sprintf(
		"SELECT %s, 1 - (embedding <=> $1) AS vec_score, (%s @@ %s) AS lex_match "+
			"FROM %s WHERE embedding IS NOT NULL%s%s "+
			"ORDER BY embedding <=> $1 LIMIT %d",
		rawRecordCols, ftsExpr, ftsQuery, tableName, archived, filterClause, limit)
	lexArm := fmt.Sprintf(
		"SELECT %s, CASE WHEN embedding IS NOT NULL THEN 1 - (embedding <=> $1) ELSE 0 END AS vec_score, TRUE AS lex_match "+
			"FROM %s WHERE %s @@ %s%s%s "+
			"ORDER BY ts_rank_cd(%s, %s) DESC LIMIT %d",
		rawRecordCols, tableName, ftsExpr, ftsQuery, archived, filterClause, ftsExpr, ftsQuery, limit)
	// #nosec G202 -- vecArm and lexArm are assembled from constant column
	// and expression strings with parameterized placeholders; no user
	// input is concatenated into the SQL.
	sqlStr := "(" + vecArm + ") UNION ALL (" + lexArm + ")"

	rows, err := s.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, fmt.Errorf("executing hybrid search: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	fused, err := collectHybridRows(rows)
	if err != nil {
		return nil, err
	}
	return rankFused(fused, limit), nil
}

// LexicalSearch ranks records by Postgres full-text relevance only. It
// is the graceful-degradation path used when no embedding provider is
// available: it has no vector parameter, surfaces rows whose embedding
// is NULL, and orders by ts_rank_cd. Status defaults to active-or-stale
// (status <> 'archived') with the same optional persona/status scoping
// as the other arms.
func (s *postgresStore) LexicalSearch(ctx context.Context, query LexicalQuery) ([]ScoredRecord, error) {
	limit := clampStoreLimit(query.Limit)
	filterClause, filterArgs := scopeFilters(scope{
		createdBy: query.CreatedBy, dimension: query.Dimension, persona: query.Persona,
		status: query.Status, insightStatus: query.InsightStatus,
		excludeDimension: query.ExcludeDimension,
	}, lexicalFilterStartParam)
	args := make([]any, 0, 1+len(filterArgs))
	args = append(args, query.QueryText)
	args = append(args, filterArgs...)

	// Lexical-only: the tsquery binds to $1 (no vector parameter), so use
	// a $1-bound full-text expression rather than the $2-bound ftsQuery, and
	// it matches any word of the query (#2838).
	lexQuery := ftsquery.AnyWord("$1")
	// #nosec G201 -- tableName/cols/exprs are constants; query text,
	// persona, status are parameterized; limit is a sanitized int.
	sqlStr := fmt.Sprintf(
		"SELECT %s, ts_rank_cd(%s, %s, %d) AS score "+
			"FROM %s WHERE %s @@ %s%s%s "+
			"ORDER BY score DESC LIMIT %d",
		rawRecordCols, ftsExpr, lexQuery, ftsRankNormalization, tableName, ftsExpr, lexQuery, archivedExclusion(query.Status), filterClause, limit)

	rows, err := s.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, fmt.Errorf("executing lexical search: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	return collectScoredRows(rows, 0)
}

// clampStoreLimit bounds a requested search limit to [1, MaxLimit],
// defaulting non-positive values to DefaultLimit.
func clampStoreLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}

// hybridCandidate is one row returned by a HybridSearch arm before
// fusion: the record plus its raw cosine similarity and lexical-match
// flag.
type hybridCandidate struct {
	record   Record
	vecScore float64
	lexMatch bool
}

// collectHybridRows scans the UNION ALL result into candidates.
func collectHybridRows(rows *sql.Rows) ([]hybridCandidate, error) {
	var out []hybridCandidate
	for rows.Next() {
		c, err := scanHybridRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating hybrid search rows: %w", err)
	}
	return out, nil
}

// rankFused fuses each candidate's signals into a single score, dedups
// by record id keeping the higher score (a row can appear in both arms),
// sorts by score descending, and trims to limit. The sort is stable so
// equal-score rows keep arm order (vector arm first), which keeps the
// ranking deterministic.
func rankFused(candidates []hybridCandidate, limit int) []ScoredRecord {
	byID := make(map[string]int, len(candidates))
	var out []ScoredRecord
	for _, c := range candidates {
		score := fuseHybridScore(c.vecScore, c.lexMatch)
		if idx, ok := byID[c.record.ID]; ok {
			if score > out[idx].Score {
				out[idx].Score = score
			}
			continue
		}
		byID[c.record.ID] = len(out)
		out = append(out, ScoredRecord{Record: c.record, Score: score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// collectScoredRows scans all scored rows and filters by minimum score.
func collectScoredRows(rows *sql.Rows, minScore float64) ([]ScoredRecord, error) {
	var results []ScoredRecord
	for rows.Next() {
		record, score, err := scanScoredRow(rows)
		if err != nil {
			return nil, err
		}
		if minScore > 0 && score < minScore {
			continue
		}
		results = append(results, ScoredRecord{Record: *record, Score: score})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating vector search rows: %w", err)
	}

	return results, nil
}

// EntityLookup returns active memories linked to a catalog reference.
func (s *postgresStore) EntityLookup(ctx context.Context, urn, persona, createdBy string) ([]Record, error) {
	urnJSON, err := json.Marshal([]string{urn})
	if err != nil {
		return nil, fmt.Errorf("marshaling entity URN filter: %w", err)
	}

	qb := psq.Select(recordColumns()...).
		From(tableName).
		Where(sq.Expr("entity_urns @> ?::jsonb", urnJSON)).
		Where(sq.Eq{colStatus: StatusActive}).
		OrderBy("created_at DESC").
		Limit(uint64(DefaultLimit))

	if persona != "" {
		qb = qb.Where(sq.Eq{colPersona: persona})
	}
	// createdBy is the per-user scope: a search entity lookup passes
	// the caller's email so it cannot surface another user's entity-linked
	// memories. Empty leaves the lookup persona-scoped (the enrichment path).
	if createdBy != "" {
		qb = qb.Where(sq.Eq{colCreatedBy: createdBy})
	} else {
		// Persona-scoped lookup (createdBy == "") is the enrichment push path:
		// it injects entity-linked knowledge into any same-persona agent's tool
		// results. A pending insight candidate has not been evaluated by anyone
		// yet, so it must not be pushed before it is grounded (#745). Any
		// transition off pending lifts this gate.
		//
		// Every live path that creates a pending candidate stamps an explicit
		// marker: memory_capture and the portal capture set metadata.insight_status
		// = pending; insights migrated from knowledge_insights carry no
		// insight_status and record their state under metadata.legacy_status
		// (migration 000031). The gate keys off those explicit markers, applying
		// resolveInsightStatus's precedence between them: insight_status is
		// authoritative and legacy_status is only the fallback. That precedence
		// matters when a migrated candidate is later approved: UpdateStatus merges
		// the new insight_status without clearing the stale legacy_status='pending',
		// and a naive "either key is pending" gate would keep excluding the
		// now-grounded insight forever. COALESCE(insight_status, legacy_status)
		// resolves to the authoritative value, so the record is gated only while it
		// is truly pending.
		//
		// The gate deliberately stops at the explicit markers and does NOT apply
		// resolveInsightStatus's third-level status-column fallback (an active
		// knowledge record with no marker maps to pending). That fallback is an
		// insight-lens default; applying it here would exclude markerless active
		// memories that are not pending candidates: non-insight memories and
		// established knowledge captured before the marker convention. A record with
		// neither marker therefore resolves to NULL, which IS DISTINCT FROM keeps.
		//
		// A user-scoped lookup (createdBy set) is the caller reading their own
		// memories and may include their own candidates.
		qb = qb.Where(sq.Expr(
			"COALESCE(NULLIF(metadata ->> ?, ''), NULLIF(metadata ->> ?, '')) IS DISTINCT FROM ?",
			MetaKeyInsightStatus, MetaKeyLegacyStatus, InsightStatusPending))
	}

	query, args, err := qb.ToSql()
	if err != nil {
		return nil, fmt.Errorf("building entity lookup query: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying entity memories: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	var records []Record
	for rows.Next() {
		record, err := scanRecordRow(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating entity lookup rows: %w", err)
	}

	return records, nil
}

// MarkStale flags memory records as stale with a reason.
func (s *postgresStore) MarkStale(ctx context.Context, ids []string, reason string) error {
	if len(ids) == 0 {
		return nil
	}

	now := time.Now()
	query, args, err := psq.Update(tableName).
		Set(colStatus, StatusStale).
		Set("stale_reason", reason).
		Set("stale_at", now).
		Set("updated_at", now).
		Where(sq.Eq{"id": ids}).
		ToSql()
	if err != nil {
		return fmt.Errorf("building mark stale query: %w", err)
	}

	_, err = s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("marking records as stale: %w", err)
	}

	return nil
}

// MarkVerified updates the last_verified timestamp for records.
//
// It does not touch updated_at. Verification reads the catalog and changes
// nothing about the record, and updated_at is the column every listing sorts
// by and every reader takes as "when this memory last changed"; a background
// pass that re-dated it made every record look edited minutes ago (#1625).
// The writes that do change a record -- Update, Supersede, Forget, MarkStale --
// move it.
func (s *postgresStore) MarkVerified(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	query, args, err := psq.Update(tableName).
		Set("last_verified", time.Now()).
		Where(sq.Eq{"id": ids}).
		ToSql()
	if err != nil {
		return fmt.Errorf("building mark verified query: %w", err)
	}

	_, err = s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("marking records as verified: %w", err)
	}

	return nil
}

// Supersede marks an old record as superseded by a new one.
// Uses an atomic UPDATE with jsonb || merge to avoid read-modify-write races.
//
// It advances both status axes: the lifecycle status column and, when the record
// carries an insight review status (metadata.insight_status, i.e. it is a reviewable
// insight), that review status too. Without the second half the insights read path,
// which filters on insight_status, keeps surfacing a record the write path already
// superseded (#682). Non-insight records have no insight_status and are left alone.
func (s *postgresStore) Supersede(ctx context.Context, oldID, newID string) error {
	patch, err := json.Marshal(map[string]any{"superseded_by": newID})
	if err != nil {
		return fmt.Errorf("marshaling supersede metadata: %w", err)
	}

	// Build the new metadata:
	//   1. Base: the existing metadata, but coerced to '{}' when it is not a JSON
	//      object. A record captured with no extra metadata is stored as JSON null
	//      (captureMetadata returns nil for the empty case), and `null || obj` yields
	//      a JSON ARRAY in Postgres, which then fails to read back as a map. Coercing
	//      to '{}' keeps the merge an object regardless of the prior shape.
	//   2. The superseded_by patch.
	//   3. insight_status -> superseded, but only when the record already carries one
	//      (a reviewable insight); a null/non-object base has no keys so jsonb_exists
	//      is false and no insight_status is invented.
	// jsonb_exists (the function form of the `?` operator) avoids the `?` being read
	// as a bind placeholder by the dollar-placeholder rewriter.
	metaExpr := sq.Expr(
		"(CASE WHEN jsonb_typeof(metadata) = 'object' THEN metadata ELSE '{}'::jsonb END) "+
			"|| ?::jsonb "+
			"|| (CASE WHEN jsonb_exists(metadata, ?::text) THEN jsonb_build_object(?::text, ?::text) ELSE '{}'::jsonb END)",
		patch, MetaKeyInsightStatus, MetaKeyInsightStatus, InsightStatusSuperseded,
	)

	now := time.Now()
	query, args, err := psq.Update(tableName).
		Set(colStatus, StatusSuperseded).
		Set(colMetadata, metaExpr).
		Set("updated_at", now).
		Where(sq.Eq{"id": oldID}).
		ToSql()
	if err != nil {
		return fmt.Errorf("building supersede query: %w", err)
	}

	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("superseding record: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}
	if rows == 0 {
		return notFoundErr(oldID)
	}

	return nil
}

// applyFilter adds filter conditions to a SELECT builder.
func applyFilter(qb sq.SelectBuilder, filter Filter) sq.SelectBuilder {
	if filter.CreatedBy != "" {
		qb = qb.Where(sq.Eq{colCreatedBy: filter.CreatedBy})
	}
	if filter.Persona != "" {
		qb = qb.Where(sq.Eq{colPersona: filter.Persona})
	}
	if filter.Dimension != "" {
		qb = qb.Where(sq.Eq{colDimension: filter.Dimension})
	}
	if filter.SinkClass != "" {
		qb = qb.Where(sq.Eq{colSinkClass: filter.SinkClass})
	}
	if filter.Category != "" {
		qb = qb.Where(sq.Eq{colCategory: filter.Category})
	}
	if filter.Status != "" {
		qb = qb.Where(sq.Eq{colStatus: filter.Status})
	}
	if filter.InsightStatus != "" {
		qb = qb.Where(sq.Expr(insightStatusExpr+" = ?", filter.InsightStatus))
	}
	if filter.Source != "" {
		qb = qb.Where(sq.Eq{colSource: filter.Source})
	}
	if filter.EntityURN != "" {
		urnJSON, _ := json.Marshal([]string{filter.EntityURN})
		qb = qb.Where(sq.Expr("entity_urns @> ?::jsonb", urnJSON))
	}
	if filter.EntityLinked {
		// Containment rather than jsonb_array_length: the column is NOT NULL
		// DEFAULT '[]', but a record written with no URNs marshals its nil
		// slice to the JSON scalar `null`, on which jsonb_array_length errors
		// (22023) rather than returning zero -- and Postgres is free to
		// evaluate that call before any guard beside it. `@> '[]'` is true for
		// every array and false for `null`, so both spellings of "no URNs" are
		// excluded by one predicate, and it reads through the GIN index the
		// column already carries.
		qb = qb.Where(sq.Expr(colEntityURNs + " @> '[]'::jsonb AND " + colEntityURNs + " <> '[]'::jsonb"))
	}
	if filter.Since != nil {
		qb = qb.Where(sq.GtOrEq{colCreatedAt: *filter.Since})
	}
	if filter.Until != nil {
		qb = qb.Where(sq.LtOrEq{colCreatedAt: *filter.Until})
	}
	return qb
}

// recordColumns returns the column list for memory record queries.
func recordColumns() []string {
	return []string{
		"id", colCreatedAt, "updated_at", colCreatedBy, colPersona, colDimension, colSinkClass,
		colContent, colCategory, colConfidence, colSource,
		colEntityURNs, colRelatedColumns, colMetadata,
		colStatus, "stale_reason", "stale_at", "last_verified",
	}
}

// recordScanBuf holds the scan destinations for one record's standard
// projection (recordColumns/rawRecordCols order) and converts them into a
// Record. It is THE record scanner: every scan path (single row, row set,
// scored row, hybrid row, pair row) builds on dest()+finish(), so a column
// added to recordColumns() is threaded through exactly one place.
type recordScanBuf struct {
	r                                 Record
	entityURNs, relatedCols, metadata []byte
	sinkClass, staleReason            sql.NullString
	staleAt, lastVerified             sql.NullTime
}

// dest returns the scan destinations in recordColumns order.
func (b *recordScanBuf) dest() []any {
	return []any{
		&b.r.ID, &b.r.CreatedAt, &b.r.UpdatedAt, &b.r.CreatedBy, &b.r.Persona, &b.r.Dimension, &b.sinkClass,
		&b.r.Content, &b.r.Category, &b.r.Confidence, &b.r.Source,
		&b.entityURNs, &b.relatedCols, &b.metadata,
		&b.r.Status, &b.staleReason, &b.staleAt, &b.lastVerified,
	}
}

// finish unmarshals the JSON columns and applies nullable values.
func (b *recordScanBuf) finish() (*Record, error) {
	if err := unmarshalRecordJSON(&b.r, b.entityURNs, b.relatedCols, b.metadata); err != nil {
		return nil, err
	}
	b.r.SinkClass = b.sinkClass.String
	applyNullables(&b.r, b.staleReason, b.staleAt, b.lastVerified)
	return &b.r, nil
}

// scanRecord scans a single row from QueryRow into a Record.
func scanRecord(row *sql.Row) (*Record, error) {
	var b recordScanBuf
	if err := row.Scan(b.dest()...); err != nil {
		return nil, fmt.Errorf("scanning memory record: %w", err)
	}
	return b.finish()
}

// scanRecordRow scans a single row from Rows into a Record.
func scanRecordRow(rows *sql.Rows) (*Record, error) {
	var b recordScanBuf
	if err := rows.Scan(b.dest()...); err != nil {
		return nil, fmt.Errorf("scanning memory row: %w", err)
	}
	return b.finish()
}

// scanScoredRow scans a row with an appended score column.
func scanScoredRow(rows *sql.Rows) (*Record, float64, error) {
	var b recordScanBuf
	var score float64
	if err := rows.Scan(append(b.dest(), &score)...); err != nil {
		return nil, 0, fmt.Errorf("scanning scored row: %w", err)
	}
	r, err := b.finish()
	if err != nil {
		return nil, 0, err
	}
	return r, score, nil
}

// scanHybridRow scans a row with appended vec_score and lex_match
// columns (the HybridSearch arms) into a candidate. The 18 record
// columns must match rawRecordCols in order.
func scanHybridRow(rows *sql.Rows) (*hybridCandidate, error) {
	var b recordScanBuf
	var vecScore float64
	var lexMatch bool
	if err := rows.Scan(append(b.dest(), &vecScore, &lexMatch)...); err != nil {
		return nil, fmt.Errorf("scanning hybrid row: %w", err)
	}
	r, err := b.finish()
	if err != nil {
		return nil, err
	}
	return &hybridCandidate{record: *r, vecScore: vecScore, lexMatch: lexMatch}, nil
}

// unmarshalRecordJSON unmarshals JSON columns into Record fields.
func unmarshalRecordJSON(r *Record, entityURNs, relatedCols, metadata []byte) error {
	if err := json.Unmarshal(entityURNs, &r.EntityURNs); err != nil {
		return fmt.Errorf("unmarshaling entity_urns: %w", err)
	}
	if err := json.Unmarshal(relatedCols, &r.RelatedColumns); err != nil {
		return fmt.Errorf("unmarshaling related_columns: %w", err)
	}
	if err := json.Unmarshal(metadata, &r.Metadata); err != nil {
		return fmt.Errorf("unmarshaling metadata: %w", err)
	}
	return nil
}

// applyNullables applies nullable SQL values to a Record.
func applyNullables(r *Record, staleReason sql.NullString, staleAt, lastVerified sql.NullTime) {
	if staleReason.Valid {
		r.StaleReason = staleReason.String
	}
	if staleAt.Valid {
		r.StaleAt = &staleAt.Time
	}
	if lastVerified.Valid {
		r.LastVerified = &lastVerified.Time
	}
}

// Verify interface compliance.
var _ Store = (*postgresStore)(nil)
