package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// defaultMetricsWindow is the default lookback when no time range is specified.
const defaultMetricsWindow = 24 * time.Hour

// defaultBreakdownLimit is the default number of breakdown entries returned.
const defaultBreakdownLimit = 10

// maxBreakdownLimit caps the number of breakdown entries to prevent abuse.
const maxBreakdownLimit = 100

// A hold is a call that waits for a person: an approval or an answer
// (audit.CategoryInputRequired, audit.CategoryPlanned). It is recorded with success false by design,
// and it is not a failure either, so the success rate leaves it out of both
// sides and the error count leaves it out (#2819). These are the SQL every
// metric shares, so no two disagree about what a hold is.
const (
	sqlIsHold      = audit.SQLRanNothing
	sqlHoldCount   = "COUNT(*) FILTER (WHERE " + sqlIsHold + ") AS hold_count"
	sqlErrorCount  = "COUNT(*) FILTER (WHERE " + audit.SQLFailed + ") AS error_count"
	sqlIsNotHold   = "NOT " + sqlIsHold
	sqlSuccessRate = "CASE WHEN COUNT(*) FILTER (WHERE " + sqlIsNotHold + ") > 0 THEN CAST(COUNT(*) FILTER (WHERE success = true) AS FLOAT) / COUNT(*) FILTER (WHERE " + sqlIsNotHold + ") ELSE 0 END AS success_rate"
)

// buildTimeseriesQuery renders the per-bucket call counts the metrics dashboard plots, with the arguments its filter binds.
// The statement is composed through the query builder, so no string in
// this file is it; the function is what lets a test hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildTimeseriesQuery(filter audit.TimeseriesFilter) (query string, args []any, err error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)

	// Resolution is validated against ValidResolutions — safe for column expression.
	truncExpr := fmt.Sprintf("date_trunc('%s', timestamp) AS bucket", string(filter.Resolution))

	qb := psq.Select(
		truncExpr,
		"COUNT(*) AS count",
		"COUNT(*) FILTER (WHERE success = true) AS success_count",
		sqlErrorCount,
		"COALESCE(AVG(duration_ms), 0) AS avg_duration_ms",
		sqlHoldCount,
	).From("audit_logs").
		Where(sq.GtOrEq{colTimestamp: start}).
		Where(sq.LtOrEq{colTimestamp: end})

	if filter.UserID != "" {
		qb = qb.Where(sq.Eq{colUserID: filter.UserID})
	}
	if filter.EventKind != "" {
		qb = qb.Where(sq.Eq{colEventKind: filter.EventKind})
	}

	qb = qb.GroupBy("bucket").
		OrderBy("bucket ASC")

	return render(qb, "timeseries")
}

// buildOverviewQuery renders the headline totals the metrics dashboard opens on, with the arguments its filter binds.
// The statement is composed through the query builder, so no string in
// this file is it; the function is what lets a test hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildOverviewQuery(filter audit.MetricsFilter) (query string, args []any, err error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)

	qb := psq.Select(
		"COUNT(*) AS total_calls",
		sqlSuccessRate,
		"COALESCE(AVG(duration_ms), 0) AS avg_duration_ms",
		"COUNT(DISTINCT user_id) AS unique_users",
		"COUNT(DISTINCT tool_name) AS unique_tools",
		"CASE WHEN COUNT(*) > 0 THEN CAST(COUNT(*) FILTER (WHERE enrichment_applied = true) AS FLOAT) / COUNT(*) ELSE 0 END AS enrichment_rate",
		sqlErrorCount,
		sqlHoldCount,
	).From("audit_logs").
		Where(sq.GtOrEq{colTimestamp: start}).
		Where(sq.LtOrEq{colTimestamp: end})

	if filter.UserID != "" {
		qb = qb.Where(sq.Eq{colUserID: filter.UserID})
	}
	if filter.EventKind != "" {
		qb = qb.Where(sq.Eq{colEventKind: filter.EventKind})
	}

	return render(qb, "overview")
}

// buildPerformanceQuery renders the latency percentiles, with the arguments its filter binds.
// The statement is composed through the query builder, so no string in
// this file is it; the function is what lets a test hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildPerformanceQuery(filter audit.MetricsFilter) (query string, args []any, err error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)

	qb := psq.Select(
		"COALESCE(PERCENTILE_CONT(0.50) WITHIN GROUP (ORDER BY duration_ms), 0) AS p50_ms",
		"COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY duration_ms), 0) AS p95_ms",
		"COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY duration_ms), 0) AS p99_ms",
		"COALESCE(AVG(duration_ms), 0) AS avg_ms",
		"COALESCE(MAX(duration_ms), 0) AS max_ms",
		"COALESCE(AVG(response_chars), 0) AS avg_response_chars",
		"COALESCE(AVG(request_chars), 0) AS avg_request_chars",
	).From("audit_logs").
		Where(sq.GtOrEq{colTimestamp: start}).
		Where(sq.LtOrEq{colTimestamp: end})

	if filter.UserID != "" {
		qb = qb.Where(sq.Eq{colUserID: filter.UserID})
	}
	if filter.EventKind != "" {
		qb = qb.Where(sq.Eq{colEventKind: filter.EventKind})
	}

	return render(qb, "performance")
}

// buildEnrichmentQuery renders the enrichment mode tallies and token savings, with the arguments its filter binds.
// The statement is composed through the query builder, so no string in
// this file is it; the function is what lets a test hand a representative
// rendering to a real PostgreSQL to parse and plan (#1512).
func buildEnrichmentQuery(filter audit.MetricsFilter) (query string, args []any, err error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)

	qb := psq.Select(
		"COUNT(*) AS total_calls",
		"COUNT(*) FILTER (WHERE enrichment_applied = true) AS enriched_calls",
		"CASE WHEN COUNT(*) > 0 THEN CAST(COUNT(*) FILTER (WHERE enrichment_applied = true) AS FLOAT) / COUNT(*) ELSE 0 END AS enrichment_rate",
		"COUNT(*) FILTER (WHERE enrichment_mode = 'full') AS full_count",
		"COUNT(*) FILTER (WHERE enrichment_mode = 'summary') AS summary_count",
		"COUNT(*) FILTER (WHERE enrichment_mode = 'reference') AS reference_count",
		"COUNT(*) FILTER (WHERE enrichment_mode = 'none') AS none_count",
		"COALESCE(SUM(enrichment_tokens_full), 0) AS total_tokens_full",
		"COALESCE(SUM(enrichment_tokens_dedup), 0) AS total_tokens_dedup",
		"COALESCE(SUM(enrichment_tokens_full) - SUM(enrichment_tokens_dedup), 0) AS tokens_saved",
		"COALESCE(AVG(NULLIF(enrichment_tokens_full, 0)), 0) AS avg_tokens_full",
		"COALESCE(AVG(NULLIF(enrichment_tokens_dedup, 0)), 0) AS avg_tokens_dedup",
		"COUNT(DISTINCT session_id) AS unique_sessions",
	).From("audit_logs").
		Where(sq.GtOrEq{colTimestamp: start}).
		Where(sq.LtOrEq{colTimestamp: end})

	if filter.UserID != "" {
		qb = qb.Where(sq.Eq{colUserID: filter.UserID})
	}
	if filter.EventKind != "" {
		qb = qb.Where(sq.Eq{colEventKind: filter.EventKind})
	}

	return render(qb, "enrichment")
}

// Timeseries returns audit event counts bucketed by the given resolution.
func (s *Store) Timeseries(ctx context.Context, filter audit.TimeseriesFilter) ([]audit.TimeseriesBucket, error) {
	if !audit.ValidResolutions[filter.Resolution] {
		return nil, fmt.Errorf("invalid resolution: %q", filter.Resolution)
	}

	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)
	if err := audit.CheckTimeseriesRange(start, end, filter.Resolution); err != nil {
		return nil, err
	}
	query, args, err := buildTimeseriesQuery(filter)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying timeseries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var buckets []audit.TimeseriesBucket
	for rows.Next() {
		var bucket audit.TimeseriesBucket
		if err := rows.Scan(
			&bucket.Bucket,
			&bucket.Count,
			&bucket.SuccessCount,
			&bucket.ErrorCount,
			&bucket.AvgDurationMS,
			&bucket.HoldCount,
		); err != nil {
			return nil, fmt.Errorf("scanning timeseries row: %w", err)
		}
		buckets = append(buckets, bucket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating timeseries rows: %w", err)
	}

	if buckets == nil {
		buckets = []audit.TimeseriesBucket{}
	}

	buckets = audit.ZeroFill(buckets, start, end, filter.Resolution)
	return buckets, nil
}

// clampBreakdownLimit applies default and max bounds to a breakdown limit.
func clampBreakdownLimit(limit int) int {
	if limit <= 0 {
		return defaultBreakdownLimit
	}
	if limit > maxBreakdownLimit {
		return maxBreakdownLimit
	}
	return limit
}

// buildBreakdownQuery composes the SQL for Store.Breakdown. Extracted so
// the caller stays under the cyclomatic-complexity limit even as the
// filter set grows (UserID, ToolName, future scopes). Returns the
// finished SQL string and its positional arguments.
func buildBreakdownQuery(filter audit.BreakdownFilter) (query string, args []any, err error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)
	limit := clampBreakdownLimit(filter.Limit)

	// col is validated against ValidBreakdownDimensions in Breakdown
	// before this helper is called — safe for column reference here.
	col := string(filter.GroupBy)

	// For user_id, display email when available so humans see names, not UUIDs.
	dimensionExpr := fmt.Sprintf("COALESCE(%s, '') AS dimension", col)
	if filter.GroupBy == audit.BreakdownByUserID {
		dimensionExpr = "COALESCE(NULLIF(user_email, ''), user_id, '') AS dimension"
	}

	qb := psq.Select(
		dimensionExpr,
		"COUNT(*) AS count",
		sqlSuccessRate,
		"COALESCE(AVG(duration_ms), 0) AS avg_duration_ms",
		sqlHoldCount,
	).From("audit_logs").
		Where(sq.GtOrEq{colTimestamp: start}).
		Where(sq.LtOrEq{colTimestamp: end})

	if filter.UserID != "" {
		qb = qb.Where(sq.Eq{colUserID: filter.UserID})
	}
	if filter.ToolName != "" {
		// Per-tool scoping: callers asking for stats on a specific tool
		// no longer have to scan a top-N breakdown. Important for the
		// admin Tools detail page (#343 bug 2) — without this filter,
		// platforms with more than Limit distinct tools active in the
		// window dropped low-frequency tools off the breakdown and
		// rendered them as "no calls recorded" in the UI.
		qb = qb.Where(sq.Eq{colToolName: filter.ToolName})
	}
	if filter.EventKind != "" {
		qb = qb.Where(sq.Eq{colEventKind: filter.EventKind})
	}
	if filter.Success != nil {
		qb = qb.Where(outcome(*filter.Success))
	}

	qb = qb.GroupBy("dimension").
		OrderBy("count DESC").
		Limit(uint64(limit)) // #nosec G115 -- limit is clamped to [1, 100] by clampBreakdownLimit

	return render(qb, "breakdown")
}

// Breakdown returns audit event counts grouped by a dimension.
func (s *Store) Breakdown(ctx context.Context, filter audit.BreakdownFilter) ([]audit.BreakdownEntry, error) {
	if !audit.ValidBreakdownDimensions[filter.GroupBy] {
		return nil, fmt.Errorf("invalid breakdown dimension: %q", filter.GroupBy)
	}

	query, args, err := buildBreakdownQuery(filter)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying breakdown: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []audit.BreakdownEntry
	for rows.Next() {
		var entry audit.BreakdownEntry
		if err := rows.Scan(
			&entry.Dimension,
			&entry.Count,
			&entry.SuccessRate,
			&entry.AvgDurationMS,
			&entry.HoldCount,
		); err != nil {
			return nil, fmt.Errorf("scanning breakdown row: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating breakdown rows: %w", err)
	}

	if entries == nil {
		entries = []audit.BreakdownEntry{}
	}
	return entries, nil
}

// Overview returns aggregate statistics for the given filter.
func (s *Store) Overview(ctx context.Context, filter audit.MetricsFilter) (*audit.Overview, error) {
	query, args, err := buildOverviewQuery(filter)
	if err != nil {
		return nil, err
	}

	var o audit.Overview
	err = s.db.QueryRowContext(ctx, query, args...).Scan(
		&o.TotalCalls,
		&o.SuccessRate,
		&o.AvgDurationMS,
		&o.UniqueUsers,
		&o.UniqueTools,
		&o.EnrichmentRate,
		&o.ErrorCount,
		&o.HoldCount,
	)
	if err != nil {
		return nil, fmt.Errorf("querying overview: %w", err)
	}
	return &o, nil
}

// Performance returns latency percentile statistics for the given filter.
func (s *Store) Performance(ctx context.Context, filter audit.MetricsFilter) (*audit.PerformanceStats, error) {
	query, args, err := buildPerformanceQuery(filter)
	if err != nil {
		return nil, err
	}

	var p audit.PerformanceStats
	err = s.db.QueryRowContext(ctx, query, args...).Scan(
		&p.P50MS,
		&p.P95MS,
		&p.P99MS,
		&p.AvgMS,
		&p.MaxMS,
		&p.AvgResponseChars,
		&p.AvgRequestChars,
	)
	if err != nil {
		// Return zeros when no rows exist.
		if errors.Is(err, sql.ErrNoRows) {
			return &audit.PerformanceStats{}, nil
		}
		return nil, fmt.Errorf("querying performance: %w", err)
	}
	return &p, nil
}

// Enrichment returns aggregate enrichment statistics for the given filter.
func (s *Store) Enrichment(ctx context.Context, filter audit.MetricsFilter) (*audit.EnrichmentStats, error) {
	query, args, err := buildEnrichmentQuery(filter)
	if err != nil {
		return nil, err
	}

	var stats audit.EnrichmentStats
	err = s.db.QueryRowContext(ctx, query, args...).Scan(
		&stats.TotalCalls,
		&stats.EnrichedCalls,
		&stats.EnrichmentRate,
		&stats.FullCount,
		&stats.SummaryCount,
		&stats.ReferenceCount,
		&stats.NoneCount,
		&stats.TotalTokensFull,
		&stats.TotalTokensDedup,
		&stats.TokensSaved,
		&stats.AvgTokensFull,
		&stats.AvgTokensDedup,
		&stats.UniqueSessions,
	)
	if err != nil {
		return nil, fmt.Errorf("querying enrichment: %w", err)
	}
	return &stats, nil
}

// discoveryPatternQuery counts discovery-before-query session patterns. A
// discovery call is search or fetch, the tools that read the catalog.
// The $3 event_kind predicate is a no-op when the bound value is empty
// (caller always passes a value, "" meaning "all kinds"), which keeps
// the SQL static — no string concatenation, no gosec G202.
const discoveryPatternQuery = `
WITH session_tools AS (
    SELECT session_id, toolkit_kind, tool_name,
           MIN(timestamp) AS first_call
    FROM audit_logs
    WHERE timestamp >= $1 AND timestamp <= $2
      AND session_id != ''
      AND ($3 = '' OR event_kind = $3)
    GROUP BY session_id, toolkit_kind, tool_name
),
session_patterns AS (
    SELECT session_id,
           BOOL_OR(tool_name IN ('search', 'fetch')) AS has_discovery,
           BOOL_OR(toolkit_kind = 'trino') AS has_query,
           MIN(CASE WHEN tool_name IN ('search', 'fetch') THEN first_call END) AS first_discovery,
           MIN(CASE WHEN toolkit_kind = 'trino' THEN first_call END) AS first_query
    FROM session_tools
    GROUP BY session_id
)
SELECT
    COUNT(*) AS total_sessions,
    COUNT(*) FILTER (WHERE has_discovery) AS discovery_sessions,
    COUNT(*) FILTER (WHERE has_query) AS query_sessions,
    COUNT(*) FILTER (WHERE has_discovery AND has_query AND first_discovery < first_query) AS discovery_before_query,
    CASE WHEN COUNT(*) > 0 THEN CAST(COUNT(*) FILTER (WHERE has_discovery) AS FLOAT) / COUNT(*) ELSE 0 END AS discovery_rate,
    COUNT(*) FILTER (WHERE has_query AND NOT has_discovery) AS query_without_discovery
FROM session_patterns`

// discoveryTopToolsQuery ranks the discovery tools. Same static-$3
// event_kind predicate as discoveryPatternQuery.
const discoveryTopToolsQuery = `
SELECT tool_name AS dimension,
       COUNT(*) AS count,
       CASE WHEN COUNT(*) > 0 THEN CAST(COUNT(*) FILTER (WHERE success = true) AS FLOAT) / COUNT(*) ELSE 0 END AS success_rate,
       COALESCE(AVG(duration_ms), 0) AS avg_duration_ms
FROM audit_logs
WHERE timestamp >= $1 AND timestamp <= $2
  AND tool_name IN ('search', 'fetch')
  AND ($3 = '' OR event_kind = $3)
GROUP BY tool_name
ORDER BY count DESC
LIMIT 10`

// Discovery returns discovery-before-query pattern statistics for the given filter.
func (s *Store) Discovery(ctx context.Context, filter audit.MetricsFilter) (*audit.DiscoveryStats, error) {
	start, end := defaultTimeRange(filter.StartTime, filter.EndTime)

	var stats audit.DiscoveryStats
	err := s.db.QueryRowContext(ctx, discoveryPatternQuery, start, end, filter.EventKind).Scan(
		&stats.TotalSessions,
		&stats.DiscoverySessions,
		&stats.QuerySessions,
		&stats.DiscoveryBeforeQuery,
		&stats.DiscoveryRate,
		&stats.QueryWithoutDiscovery,
	)
	if err != nil {
		return nil, fmt.Errorf("querying discovery patterns: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, discoveryTopToolsQuery, start, end, filter.EventKind)
	if err != nil {
		return nil, fmt.Errorf("querying top discovery tools: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var entry audit.BreakdownEntry
		if err := rows.Scan(&entry.Dimension, &entry.Count, &entry.SuccessRate, &entry.AvgDurationMS); err != nil {
			return nil, fmt.Errorf("scanning discovery tool row: %w", err)
		}
		stats.TopDiscoveryTools = append(stats.TopDiscoveryTools, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating discovery tool rows: %w", err)
	}

	if stats.TopDiscoveryTools == nil {
		stats.TopDiscoveryTools = []audit.BreakdownEntry{}
	}

	return &stats, nil
}

// defaultTimeRange returns the start and end times, defaulting to the last 24h.
func defaultTimeRange(start, end *time.Time) (startTime, endTime time.Time) {
	now := time.Now()
	startTime = now.Add(-defaultMetricsWindow)
	endTime = now
	if start != nil {
		startTime = *start
	}
	if end != nil {
		endTime = *end
	}
	return startTime, endTime
}

// outcome is the calls that succeeded, or those that failed.
func outcome(success bool) sq.Sqlizer {
	if success {
		return sq.Eq{colSuccess: true}
	}
	return sq.Expr(audit.SQLFailed)
}
