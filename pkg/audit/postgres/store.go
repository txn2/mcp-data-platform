// Package postgres provides PostgreSQL storage for audit logs.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync/atomic"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// auditMaintenanceLockKey is the PostgreSQL advisory-lock key that
// serializes the audit maintenance tick across replicas. Multi-pod
// deployments race to acquire this lock at the start of each tick;
// exactly one wins and runs the partition rotation + retention DELETE,
// the rest skip until next tick. The value is FNV-1a of a stable
// namespace string so it does not collide with other advisory-lock
// users in the same database.
var auditMaintenanceLockKey = func() int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("mcp-data-platform:audit_logs:maintenance"))
	return int64(h.Sum64())
}()

const (
	defaultRetentionDays = 90
	defaultQueryCapacity = 100
	maxQueryCapacity     = 10000
)

// SQL column names for the audit_logs table. Defined as constants so
// the same literal does not appear repeatedly across the column list,
// predicates, and ORDER BY clauses inside this package.
const (
	colTimestamp     = "timestamp"
	colUserID        = "user_id"
	colToolName      = "tool_name"
	colDurationMS    = "duration_ms"
	colPersona       = "persona"
	colConnection    = "connection"
	colSessionID     = "session_id"
	colToolkitKind   = "toolkit_kind"
	colErrorMessage  = "error_message"
	colErrorCategory = "error_category"
	colUserEmail     = "user_email"
	colSuccess       = "success"
	colSource        = "source"
	colEventKind     = "event_kind"
	colPurpose       = "purpose"
	colAPIKey        = "api_key"
	colSecrets       = "secrets"
)

// psq is the PostgreSQL statement builder with dollar placeholders.
var psq = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// auditColumns lists columns returned by audit SELECT queries.
var auditColumns = []string{
	"id", colTimestamp, colDurationMS, "request_id", colSessionID,
	colUserID, colUserEmail, colPersona, colToolName, colToolkitKind,
	"toolkit_name", colConnection, colPurpose, "parameters", colSuccess, colErrorMessage, colErrorCategory,
	"response_chars", "request_chars", "content_blocks",
	"transport", "source", "enrichment_applied",
	"enrichment_tokens_full", "enrichment_tokens_dedup",
	"enrichment_mode", "enrichment_match_kind", "authorized",
	colEventKind, "call_site", "handlers",
	"personas", "allowed_by", "signed_in_email", "signed_in_subject",
	"arguments_not_kept", colAPIKey, colSecrets,
}

// Store implements audit.Logger using PostgreSQL.
type Store struct {
	db            *sql.DB
	retentionDays int
	cancel        context.CancelFunc
	done          chan struct{}
	// connectionIndexed is set once every partition has its connection index.
	connectionIndexed atomic.Bool
}

// Config configures the PostgreSQL audit store.
type Config struct {
	RetentionDays int
}

// New creates a new PostgreSQL audit store.
func New(db *sql.DB, cfg Config) *Store {
	if cfg.RetentionDays == 0 {
		cfg.RetentionDays = defaultRetentionDays
	}
	return &Store{
		db:            db,
		retentionDays: cfg.RetentionDays,
	}
}

// Log records an audit event. A background export is recorded when it is handed
// over and again under the same id when its work ends, in either order: the row
// keeps how the work ended, which is the longer of the two.
func (s *Store) Log(ctx context.Context, event audit.Event) error {
	params, err := json.Marshal(event.Parameters)
	if err != nil {
		params = []byte("{}")
	}
	params = storableJSON(params)

	query := `
		INSERT INTO audit_logs
		(id, timestamp, duration_ms, request_id, session_id, user_id, user_email, persona, tool_name, toolkit_kind, toolkit_name, connection, purpose, parameters, success, error_message, error_category, created_date, response_chars, request_chars, content_blocks, transport, source, enrichment_applied, enrichment_tokens_full, enrichment_tokens_dedup, enrichment_mode, enrichment_match_kind, authorized, event_kind, call_site, handlers, personas, allowed_by, signed_in_email, signed_in_subject, feedback_prompt, arguments_not_kept, api_key, secrets)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, NULLIF($34, ''), NULLIF($35, ''), NULLIF($36, ''), NULLIF($37, ''), $38, $39, $40)
		ON CONFLICT (id, created_date) DO UPDATE SET
			duration_ms = EXCLUDED.duration_ms, parameters = EXCLUDED.parameters, success = EXCLUDED.success,
			error_message = EXCLUDED.error_message, error_category = EXCLUDED.error_category,
			response_chars = EXCLUDED.response_chars, content_blocks = EXCLUDED.content_blocks
		WHERE EXCLUDED.duration_ms >= audit_logs.duration_ms
	`

	_, err = s.db.ExecContext(ctx, query, storable([]any{
		event.ID,
		event.Timestamp,
		event.DurationMS,
		event.RequestID,
		event.SessionID,
		event.UserID,
		event.UserEmail,
		event.Persona,
		event.ToolName,
		event.ToolkitKind,
		event.ToolkitName,
		event.Connection,
		event.Purpose,
		params,
		event.Success,
		event.ErrorMessage,
		event.ErrorCategory,
		event.Timestamp.Format("2006-01-02"),
		event.ResponseChars,
		event.RequestChars,
		event.ContentBlocks,
		event.Transport,
		event.Source,
		event.EnrichmentApplied,
		event.EnrichmentTokensFull,
		event.EnrichmentTokensDedup,
		event.EnrichmentMode,
		event.EnrichmentMatchKind,
		event.Authorized,
		string(event.EventKind),
		pq.Array(event.CallSite),
		handlersJSON(event.Handlers),
		nullableArray(event.Personas),
		event.AllowedBy,
		event.SignedInEmail,
		event.SignedInSubject,
		event.FeedbackPrompt,
		event.ArgumentsNotKept,
		event.KeyName,
		pq.Array(append([]string{}, event.Secrets...)),
	})...)
	if err != nil {
		return fmt.Errorf("inserting audit log: %w", err)
	}

	return nil
}

// applyAuditFilter adds filter conditions to a SELECT builder.
func applyAuditFilter(qb sq.SelectBuilder, filter audit.QueryFilter) sq.SelectBuilder {
	for _, eq := range []struct{ col, val string }{
		{"id", filter.ID},
		{colUserID, filter.UserID},
		{colSessionID, filter.SessionID},
		{colToolName, filter.ToolName},
		{colToolkitKind, filter.ToolkitKind},
		{colConnection, filter.Connection},
		{colSource, filter.Source},
		{colEventKind, filter.EventKind},
		{colAPIKey, filter.APIKey},
	} {
		if eq.val != "" {
			qb = qb.Where(sq.Eq{eq.col: eq.val})
		}
	}
	if filter.Secret != "" {
		qb = qb.Where(sq.Or{
			sq.Expr(colSecrets+" @> ?", pq.Array([]string{filter.Secret})),
			sq.Expr(colConnection+" = ANY(?)", pq.Array(filter.SecretConnections)),
		})
	}
	if len(filter.IDs) > 0 {
		qb = qb.Where(sq.Eq{"id": filter.IDs})
	}
	if filter.StartTime != nil {
		qb = qb.Where(sq.GtOrEq{colTimestamp: *filter.StartTime})
	}
	if filter.EndTime != nil {
		qb = qb.Where(sq.LtOrEq{colTimestamp: *filter.EndTime})
	}
	if filter.Success != nil {
		qb = qb.Where(outcome(*filter.Success))
	}
	if filter.Search != "" {
		like := "%" + filter.Search + "%"
		qb = qb.Where(sq.Or{
			sq.ILike{colUserID: like},
			sq.ILike{colToolName: like},
			sq.ILike{colToolkitKind: like},
			sq.ILike{colConnection: like},
			sq.ILike{colPersona: like},
			sq.ILike{colErrorMessage: like},
			sq.ILike{colPurpose: like},
		})
	}
	return qb
}

// buildQuery renders the filtered, sorted, paged event listing and the
// arguments its filter binds. The statement is composed through the query
// builder, so no string in this file is it; the function is what lets a test
// hand a representative rendering to a real PostgreSQL to parse and plan
// (#1512).
func buildQuery(filter audit.QueryFilter) (query string, args []any, err error) {
	qb := applyAuditFilter(psq.Select(auditColumns...).From("audit_logs"), filter)

	orderCol := sortColumn(filter.SortBy)
	orderDir := "DESC"
	if filter.SortOrder == audit.SortAsc {
		orderDir = "ASC"
	}
	qb = qb.OrderBy(orderCol + " " + orderDir)
	if filter.Limit > 0 {
		qb = qb.Limit(uint64(filter.Limit))
	}
	if filter.Offset > 0 {
		qb = qb.Offset(uint64(filter.Offset))
	}

	return render(qb, "audit")
}

// sortColumn is the column a requested sort names, spelled as the allowlist
// spells it so the statement never carries the caller's string; an unknown or
// empty one sorts by time.
func sortColumn(requested string) string {
	for col := range audit.ValidSortColumns {
		if col == requested {
			return col
		}
	}
	return colTimestamp
}

// Query retrieves audit events matching the filter.
func (s *Store) Query(ctx context.Context, filter audit.QueryFilter) ([]audit.Event, error) {
	query, args, err := buildQuery(filter)
	if err != nil {
		return nil, err
	}

	return s.executeQuery(ctx, query, args, filter.Limit)
}

// buildCountQuery renders the count over the same filter buildQuery pages, a
// function for the same reason buildQuery is.
func buildCountQuery(filter audit.QueryFilter) (query string, args []any, err error) {
	return render(applyAuditFilter(psq.Select("COUNT(*)").From("audit_logs"), filter), "count")
}

// buildCountUpToQuery renders a count that stops at limit matching rows: the
// count reads no more of a large table than the limit (#2272).
func buildCountUpToQuery(filter audit.QueryFilter, limit int) (query string, args []any, err error) {
	inner := applyAuditFilter(psq.Select("1").From("audit_logs"), filter).Limit(uint64(max(limit, 0)))
	return render(psq.Select("COUNT(*)").FromSelect(inner, "matching"), "bounded count")
}

// CountUpTo returns the number of audit events matching the filter, counting
// no further than limit: a result equal to limit means at least that many.
func (s *Store) CountUpTo(ctx context.Context, filter audit.QueryFilter, limit int) (int, error) {
	query, args, err := buildCountUpToQuery(filter, limit)
	if err != nil {
		return 0, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting audit logs: %w", err)
	}
	return count, nil
}

// Count returns the number of audit events matching the filter.
func (s *Store) Count(ctx context.Context, filter audit.QueryFilter) (int, error) {
	query, args, err := buildCountQuery(filter)
	if err != nil {
		return 0, err
	}

	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting audit logs: %w", err)
	}
	return count, nil
}

// buildDistinctQuery renders the distinct-values lookup for one filter column,
// a function for the same reason buildQuery is. With no time range it is a
// loose index scan, which reads one index entry per distinct value; within a
// range it reads the range's rows. A NULL is not a value a filter can choose.
func buildDistinctQuery(column string, startTime, endTime *time.Time) (query string, args []any, err error) {
	if startTime == nil && endTime == nil {
		return looseScan(column) + " SELECT val FROM v WHERE val IS NOT NULL", nil, nil
	}
	qb := psq.Select("DISTINCT " + column).From("audit_logs").Where(sq.NotEq{column: nil}).OrderBy(column)
	qb = withTimeRange(qb, startTime, endTime)
	return render(qb, "distinct")
}

// looseScan is a recursive CTE v(val) walking column's index: its smallest
// value, then repeatedly the smallest above the last, one index probe each, so
// the distinct values of a table of tens of millions of rows are read in as
// many probes as there are values (#2272). column is one the callers allow,
// never caller input, and every column it is used with is indexed.
func looseScan(column string) string {
	return "WITH RECURSIVE v(val) AS (" +
		"(SELECT " + column + " FROM audit_logs WHERE " + column + " IS NOT NULL ORDER BY " + column + " LIMIT 1)" +
		" UNION ALL" +
		" SELECT (SELECT a." + column + " FROM audit_logs a WHERE a." + column + " > v.val ORDER BY a." + column + " LIMIT 1)" +
		" FROM v WHERE v.val IS NOT NULL)"
}

// buildDistinctPairsQuery renders the two-column distinct lookup that labels an
// id with its display value. Labeling users with no time range walks the
// user_id index and reads one labeled row per user (#2272).
func buildDistinctPairsQuery(col1, col2 string, startTime, endTime *time.Time) (query string, args []any, err error) {
	if startTime == nil && endTime == nil && col1 == colUserID {
		return looseScan(col1) +
			" SELECT v.val, l." + col2 + " FROM v CROSS JOIN LATERAL (SELECT a." + col2 + " FROM audit_logs a" +
			" WHERE a." + col1 + " = v.val AND a." + col2 + " <> '' LIMIT 1) l WHERE v.val IS NOT NULL", nil, nil
	}
	qb := psq.Select("DISTINCT " + col1 + ", " + col2).From("audit_logs").
		Where(sq.NotEq{col2: ""}).OrderBy(col1)
	qb = withTimeRange(qb, startTime, endTime)
	return render(qb, "distinct pairs")
}

// render turns a builder into the statement it composes, naming what failed.
// It is the one place the builder's error is wrapped, so each build function
// above is a single expression and the failure reads the same wherever it comes
// from.
func render(qb sq.SelectBuilder, what string) (query string, args []any, err error) {
	query, args, err = qb.ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("building %s query: %w", what, err)
	}
	return query, args, nil
}

// withTimeRange narrows a builder to the optional window both distinct lookups
// accept.
func withTimeRange(qb sq.SelectBuilder, startTime, endTime *time.Time) sq.SelectBuilder {
	if startTime != nil {
		qb = qb.Where(sq.GtOrEq{colTimestamp: *startTime})
	}
	if endTime != nil {
		qb = qb.Where(sq.LtOrEq{colTimestamp: *endTime})
	}
	return qb
}

// Distinct returns sorted unique values for the given column, scoped by optional time range.
func (s *Store) Distinct(ctx context.Context, column string, startTime, endTime *time.Time) ([]string, error) {
	allowed := map[string]bool{
		colUserID:      true,
		colToolName:    true,
		colToolkitKind: true,
		colSource:      true,
		colEventKind:   true,
		colConnection:  true,
	}
	if !allowed[column] {
		return nil, fmt.Errorf("distinct not supported for column %q", column)
	}

	if column == colConnection && startTime == nil && endTime == nil {
		startTime = s.connectionsSince(ctx)
	}

	query, args, err := buildDistinctQuery(column, startTime, endTime)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying distinct %s: %w", column, err)
	}
	defer func() { _ = rows.Close() }()

	var values []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scanning distinct %s: %w", column, err)
		}
		values = append(values, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating distinct %s: %w", column, err)
	}
	return values, nil
}

// DistinctPairs returns a mapping of col1 values to col2 values. When col2 is
// empty for a row, the row is skipped. This is used to map e.g. user_id to
// user_email for display labels.
func (s *Store) DistinctPairs(ctx context.Context, col1, col2 string, startTime, endTime *time.Time) (map[string]string, error) {
	allowed := map[string]bool{colUserID: true, colUserEmail: true}
	if !allowed[col1] || !allowed[col2] {
		return nil, fmt.Errorf("distinct pairs not supported for columns %q, %q", col1, col2)
	}

	query, args, err := buildDistinctPairsQuery(col1, col2, startTime, endTime)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying distinct pairs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := make(map[string]string)
	for rows.Next() {
		var v1, v2 string
		if err := rows.Scan(&v1, &v2); err != nil {
			return nil, fmt.Errorf("scanning distinct pair: %w", err)
		}
		result[v1] = v2
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating distinct pairs: %w", err)
	}
	return result, nil
}

func (s *Store) executeQuery(ctx context.Context, query string, args []any, limit int) ([]audit.Event, error) {
	allocCap := defaultQueryCapacity
	if limit > 0 && limit <= maxQueryCapacity {
		allocCap = limit
	}
	events := make([]audit.Event, 0, allocCap)

	err := s.eachRow(ctx, query, args, func(event *audit.Event) error {
		events = append(events, *event)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

// Each calls fn with every audit event matching the filter, in its order, as
// the rows arrive: a long read is held one event at a time. It stops at the
// first error fn returns.
func (s *Store) Each(ctx context.Context, filter audit.QueryFilter, fn func(*audit.Event) error) error {
	query, args, err := buildQuery(filter)
	if err != nil {
		return err
	}
	return s.eachRow(ctx, query, args, fn)
}

func (s *Store) eachRow(ctx context.Context, query string, args []any, fn func(*audit.Event) error) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("querying audit logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		event, err := s.scanEvent(rows)
		if err != nil {
			return err
		}
		if err := fn(&event); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterating audit log rows: %w", err)
	}
	return nil
}

func (*Store) scanEvent(rows *sql.Rows) (audit.Event, error) {
	var event audit.Event
	var params, handlers []byte
	var eventKind sql.NullString
	// Nullable on rows written before the purpose column existed (issue #1317).
	var purpose sql.NullString
	// Nullable on rows written before the error_category column existed (#1892).
	var errorCategory sql.NullString
	// Nullable on rows written before #2882/#2883, and when nothing differs.
	var allowedBy, signedInEmail, signedInSubject sql.NullString

	err := rows.Scan(
		&event.ID,
		&event.Timestamp,
		&event.DurationMS,
		&event.RequestID,
		&event.SessionID,
		&event.UserID,
		&event.UserEmail,
		&event.Persona,
		&event.ToolName,
		&event.ToolkitKind,
		&event.ToolkitName,
		&event.Connection,
		&purpose,
		&params,
		&event.Success,
		&event.ErrorMessage,
		&errorCategory,
		&event.ResponseChars,
		&event.RequestChars,
		&event.ContentBlocks,
		&event.Transport,
		&event.Source,
		&event.EnrichmentApplied,
		&event.EnrichmentTokensFull,
		&event.EnrichmentTokensDedup,
		&event.EnrichmentMode,
		&event.EnrichmentMatchKind,
		&event.Authorized,
		&eventKind,
		pq.Array(&event.CallSite),
		&handlers,
		pq.Array(&event.Personas),
		&allowedBy,
		&signedInEmail,
		&signedInSubject,
		&event.ArgumentsNotKept,
		&event.KeyName,
		pq.Array(&event.Secrets),
	)
	if err != nil {
		return event, fmt.Errorf("scanning audit log row: %w", err)
	}
	if len(handlers) > 0 {
		_ = json.Unmarshal(handlers, &event.Handlers)
	}
	event.AllowedBy, event.SignedInEmail, event.SignedInSubject = allowedBy.String, signedInEmail.String, signedInSubject.String

	if len(params) > 0 {
		if err := json.Unmarshal(params, &event.Parameters); err != nil {
			// A corrupt parameters blob must not break history listing:
			// return the event with empty Parameters and record the anomaly.
			slog.Warn("audit: corrupt parameters JSON in stored event",
				"event_id", event.ID, slogKeyError, err)
			event.Parameters = nil
		}
	}
	if eventKind.Valid {
		event.EventKind = audit.EventType(eventKind.String)
	}
	if purpose.Valid {
		event.Purpose = purpose.String
	}
	if errorCategory.Valid {
		event.ErrorCategory = errorCategory.String
	}

	return event, nil
}

// Close cancels the cleanup goroutine and waits for it to exit.
// It is safe to call Close even if StartCleanupRoutine was never called.
func (s *Store) Close() error {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
	return nil
}

// Cleanup removes audit logs older than retention period.
func (s *Store) Cleanup(ctx context.Context) error {
	cutoff := time.Now().AddDate(0, 0, -s.retentionDays)
	query := `DELETE FROM audit_logs WHERE timestamp < $1`
	res, err := s.db.ExecContext(ctx, query, cutoff)
	if err != nil {
		return fmt.Errorf("cleaning up audit logs: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil {
		bgloop.Purged(ctx, bgloop.NameAuditMaintenance, n)
	}
	if _, err := s.db.ExecContext(ctx, sessionsExpired, cutoff); err != nil {
		return fmt.Errorf("cleaning up sessions: %w", err)
	}
	return nil
}

// partitionsAheadDefault controls how far in advance the cleanup loop creates
// monthly partitions. Two months of lookahead handles month-boundary timing
// even on systems whose ticker last fires several hours before midnight UTC.
const partitionsAheadDefault = 2

// slogKeyError is the structured-log key for an error value. Centralized so
// the literal does not repeat across the maintenance loop's warn-and-continue
// branches (each step logs its own error; the next step still runs).
const slogKeyError = "error"

// RetentionDays is how long a call is kept.
func (s *Store) RetentionDays() int { return s.retentionDays }

// StartCleanupRoutine starts a background goroutine that periodically deletes
// old audit logs, creates upcoming monthly partitions, and drops partitions
// whose entire date range has aged past the retention window. The goroutine
// is stopped when Close is called.
//
// Partition rotation is best-effort: a failure to create or drop a partition
// is logged and skipped, never aborts the retention DELETE that runs on the
// same tick. This keeps audit_logs bounded even on a database where the
// partition operations have transient errors.
//
// In multi-replica deployments, only one pod per tick acquires the audit
// maintenance advisory lock and runs the steps; the rest skip silently
// until the next tick. The initial pre-tick ensure also runs under the
// lock so simultaneous pod restarts do not stampede on CREATE TABLE.
func (s *Store) StartCleanupRoutine(interval time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})

	// Best-effort: ensure upcoming partitions exist before the first tick so
	// rows written between startup and the first tick land in named
	// partitions when their month is covered.
	_ = s.runUnderMaintenanceLock(ctx, func(ctx context.Context) error {
		if err := s.EnsureMonthlyPartitions(ctx, partitionsAheadDefault); err != nil {
			slog.WarnContext(ctx, "audit cleanup: initial ensure partitions", slogKeyError, err)
			return err
		}
		return nil
	})

	go func() {
		defer close(s.done)
		filled := make(chan struct{})
		go func() {
			defer close(filled)
			s.fillSessions(ctx)
		}()
		defer func() { <-filled }()
		_ = s.runUnderMaintenanceLock(ctx, s.connectionIndexStep)
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameAuditMaintenance, Every: interval, Body: s.runMaintenanceTick})
	}()
}

// runMaintenanceTick performs one round of partition rotation and retention
// cleanup, guarded by a PostgreSQL advisory lock so only one replica runs it
// per tick. Each step's error is logged and isolated so a failure in one does
// not skip the others; the retention DELETE is the critical step and must
// always run if reachable.
//
// It returns bgloop.ErrSkipped when another replica held the lock, so the
// skip is counted rather than silent, and the steps' errors joined.
func (s *Store) runMaintenanceTick(ctx context.Context) error {
	return s.runUnderMaintenanceLock(ctx, func(ctx context.Context) error {
		var errs []error
		if err := s.EnsureMonthlyPartitions(ctx, partitionsAheadDefault); err != nil {
			slog.WarnContext(ctx, "audit cleanup: ensure partitions", slogKeyError, err)
			errs = append(errs, err)
		}
		if err := s.Cleanup(ctx); err != nil {
			slog.WarnContext(ctx, "audit cleanup: expired logs", slogKeyError, err)
			errs = append(errs, err)
		}
		if err := s.DropExpiredPartitions(ctx, s.retentionDays); err != nil {
			slog.WarnContext(ctx, "audit cleanup: drop expired partitions", slogKeyError, err)
			errs = append(errs, err)
		}
		errs = append(errs, s.connectionIndexStep(ctx))
		return errors.Join(errs...)
	})
}

// connectionIndexStep is EnsureConnectionIndex as a maintenance step: its
// failure is logged and the next round tries again.
func (s *Store) connectionIndexStep(ctx context.Context) error {
	err := s.EnsureConnectionIndex(ctx)
	if err != nil {
		slog.WarnContext(ctx, "audit cleanup: connection index", slogKeyError, logsan.SanitizeForLog(err.Error()))
	}
	return err
}

// runUnderMaintenanceLock attempts to acquire the audit maintenance advisory
// lock and, if successful, invokes fn. If another replica already holds the
// lock, fn is not invoked and bgloop.ErrSkipped is returned; when the
// database is unreachable, the error. The next tick will retry.
//
// The lock is taken on the process's lock session (internal/advisorylock),
// which every background lock shares, so holding it pins no connection of its
// own (#2169). fn uses s.db; the lock only prevents OTHER replicas from
// running maintenance concurrently.
func (s *Store) runUnderMaintenanceLock(ctx context.Context, fn func(context.Context) error) error {
	release, got, err := advisorylock.Try(ctx, s.db, advisorylock.ID(auditMaintenanceLockKey))
	if err != nil {
		slog.WarnContext(ctx, "audit cleanup: try advisory lock", slogKeyError, logsan.SanitizeForLog(err.Error()))
		return fmt.Errorf("audit cleanup: try advisory lock: %w", err)
	}
	if !got {
		// Another replica holds the lock; skip this tick.
		return bgloop.ErrSkipped
	}
	defer release()

	return fn(ctx)
}

// Verify interface compliance.
var _ audit.Logger = (*Store)(nil)

// nullableArray stores an empty list as NULL.
func nullableArray(v []string) any {
	if len(v) == 0 {
		return nil
	}
	return pq.Array(v)
}

// handlersJSON is the handlers that matched a call as stored: NULL for a
// call none matched, which is nearly every call.
func handlersJSON(runs []audit.HandlerRun) any {
	if len(runs) == 0 {
		return nil
	}
	raw, err := json.Marshal(runs)
	if err != nil {
		return nil
	}
	return raw
}
