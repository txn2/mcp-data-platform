package appdbhealth

import (
	"strconv"
	"time"
)

// The statements a report runs. Each reads PostgreSQL's own catalog and
// statistics views and writes nothing; each casts what it returns to a type
// the toolkit maps to a plain JSON value. They read the database the
// connection reaches, except connections, which counts the server's.

const serverSQL = `/* mcp-data-platform */ SELECT current_setting('server_version') AS version,
 current_setting('server_version_num')::int8 AS version_num,
 current_database() AS database,
 pg_database_size(current_database())::int8 AS size_bytes,
 current_setting('max_connections')::int8 AS max_connections,
 (SELECT age(datfrozenxid)::int8 FROM pg_database WHERE datname = current_database()) AS xid_age,
 (SELECT COALESCE(sum(blks_hit)::float8 / NULLIF(sum(blks_hit) + sum(blks_read), 0), 0)
    FROM pg_stat_database WHERE datname = current_database()) AS cache_hit_ratio,
 pg_is_in_recovery() AS in_recovery,
 (SELECT count(*)::int8 FROM pg_stat_user_tables) AS tables,
 (SELECT stats_reset FROM pg_stat_database WHERE datname = current_database()) AS stats_reset`

const extensionsSQL = `/* mcp-data-platform */ SELECT extname AS name, extversion AS version FROM pg_extension ORDER BY extname`

const connectionsSQL = `/* mcp-data-platform */ SELECT COALESCE(state, 'unknown') AS state, count(*)::int8 AS n
FROM pg_stat_activity WHERE backend_type = 'client backend' GROUP BY 1 ORDER BY 1`

// tablesSQL lists the largest user tables. A partitioned parent holds no
// rows and no transaction ids of its own, so its age is zero.
const tablesSQL = tableRowsSQL + ` LIMIT 200`

// lockedSQL is the relations somebody holds, or waits for, with a lock that
// keeps everybody else out. PostgreSQL's size functions wait for such a lock,
// so the report of a database in which one is held would wait with everything
// else (#3467): the size of these is the one counted at the last analyze.
const lockedSQL = `ARRAY(SELECT l.relation FROM pg_locks l WHERE l.locktype = 'relation' AND l.mode = 'AccessExclusiveLock'
  AND l.pid <> pg_backend_pid() AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database()))`

// indexSizeSQL is the size of the index ic.
const indexSizeSQL = `CASE WHEN ic.oid = ANY(` + lockedSQL + `) THEN ic.relpages::int8 * current_setting('block_size')::int8
 ELSE pg_relation_size(ic.oid)::int8 END`

// tableSizeSQL is the size of the table c with its indexes and its long values.
const tableSizeSQL = `(SELECT CASE WHEN bool_or(p.oid = ANY(` + lockedSQL + `)) THEN sum(p.relpages)::int8 * current_setting('block_size')::int8
  ELSE pg_total_relation_size(c.oid)::int8 END
  FROM (SELECT c.oid UNION ALL SELECT c.reltoastrelid UNION ALL SELECT x.indexrelid FROM pg_index x WHERE x.indrelid = c.oid) o
  JOIN pg_class p ON p.oid = o.oid)`

// tableRowsSQL is every user table, the largest first.
const tableRowsSQL = `/* mcp-data-platform */ SELECT s.schemaname AS schema, s.relname AS name,
 ` + tableSizeSQL + ` AS size_bytes, GREATEST(c.reltuples, 0)::int8 AS row_estimate,
 s.n_live_tup::int8 AS live_tuples, s.n_dead_tup::int8 AS dead_tuples,
 s.seq_scan::int8 AS seq_scans, COALESCE(s.idx_scan, 0)::int8 AS index_scans,
 s.last_vacuum, s.last_autovacuum, s.last_analyze, s.last_autoanalyze,
 (s.n_tup_upd + s.n_tup_del)::int8 AS replaced, (s.vacuum_count + s.autovacuum_count)::int8 AS vacuums,
 (SELECT setting::int8 FROM pg_settings WHERE name = 'autovacuum_naptime') AS naptime,
 CASE WHEN c.relkind IN ('r', 'm', 't') THEN age(c.relfrozenxid)::int8 ELSE 0 END AS xid_age
FROM pg_stat_user_tables s JOIN pg_class c ON c.oid = s.relid
ORDER BY 3 DESC NULLS LAST, s.schemaname, s.relname`

// unusedIndexesSQL lists valid indexes never scanned since the statistics
// were reset that back no constraint: dropping one would not change what the
// table accepts.
const unusedIndexesSQL = `/* mcp-data-platform */ SELECT s.schemaname AS schema, s.relname AS table, s.indexrelname AS name,
 ` + indexSizeSQL + ` AS size_bytes, s.idx_scan::int8 AS scans
FROM pg_stat_user_indexes s JOIN pg_index i ON i.indexrelid = s.indexrelid JOIN pg_class ic ON ic.oid = s.indexrelid
WHERE s.idx_scan = 0 AND i.indisvalid AND NOT i.indisunique AND NOT i.indisprimary
 AND NOT EXISTS (SELECT 1 FROM pg_constraint con WHERE con.conindid = s.indexrelid)
ORDER BY 4 DESC, 1, 2, 3 LIMIT 100`

// duplicateIndexesSQL groups a table's indexes by what they index: the same
// columns, operator classes, collations, expressions and predicate.
const duplicateIndexesSQL = `/* mcp-data-platform */ SELECT n.nspname AS schema, t.relname AS table,
 array_agg(ic.relname::text ORDER BY ic.relname) AS names, min(pg_get_indexdef(i.indexrelid)) AS definition
FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid JOIN pg_class t ON t.oid = i.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_toast%'
GROUP BY n.nspname, t.relname, i.indrelid, i.indkey::text, i.indclass::text, i.indcollation::text,
 COALESCE(pg_get_expr(i.indexprs, i.indrelid), ''), COALESCE(pg_get_expr(i.indpred, i.indrelid), '')
HAVING count(*) > 1 ORDER BY 1, 2 LIMIT 100`

const invalidIndexesSQL = `/* mcp-data-platform */ SELECT n.nspname AS schema, t.relname AS table, ic.relname AS name,
 ` + indexSizeSQL + ` AS size_bytes, 0::int8 AS scans
FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid JOIN pg_class t ON t.oid = i.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE NOT i.indisvalid ORDER BY 1, 2, 3 LIMIT 100`

// sessionsSQL lists this database's client backends running a statement past
// longRunning, and every one idle in a transaction, leaving out the backend
// reading it.
func sessionsSQL(longRunning time.Duration) string {
	secs := strconv.FormatInt(int64(longRunning.Seconds()), decimal)
	return `/* mcp-data-platform */ SELECT pid::int8 AS pid, usename::text, COALESCE(application_name, '') AS application, state,
 EXTRACT(EPOCH FROM now() - COALESCE(xact_start, query_start))::float8 AS seconds,
 EXTRACT(EPOCH FROM now() - state_change)::float8 AS state_seconds,
 COALESCE(wait_event_type || ':' || wait_event, '') AS wait, query
FROM pg_stat_activity
WHERE datname = current_database() AND backend_type = 'client backend' AND pid <> pg_backend_pid()
 AND ((state = 'active' AND now() - query_start >= make_interval(secs => ` + secs + `))
   OR state LIKE 'idle in transaction%')
ORDER BY seconds DESC LIMIT 100`
}

const blockingSQL = `/* mcp-data-platform */ SELECT pid::int8 AS pid, usename::text, COALESCE(application_name, '') AS application,
 pg_blocking_pids(pid)::int8[] AS blocked_by, query,
 EXTRACT(EPOCH FROM now() - COALESCE(query_start, backend_start))::float8 AS seconds
FROM pg_stat_activity
WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0
ORDER BY seconds DESC LIMIT 100`

// holdersSQL names the sessions whose process ids $1 lists. here is whether
// one is in this database.
const holdersSQL = `/* mcp-data-platform */ SELECT pid::int8 AS pid, COALESCE(usename::text, '') AS usename,
 COALESCE(application_name, '') AS application, COALESCE(state, '') AS state,
 COALESCE(EXTRACT(EPOCH FROM now() - COALESCE(xact_start, query_start)), 0)::float8 AS seconds,
 COALESCE(EXTRACT(EPOCH FROM now() - state_change), 0)::float8 AS state_seconds,
 COALESCE(wait_event_type || ':' || wait_event, '') AS wait, COALESCE(query, '') AS query,
 datname IS NOT DISTINCT FROM current_database() AS here
FROM pg_stat_activity WHERE pid = ANY($1::int8[]) ORDER BY pid`

const replicationSQL = `/* mcp-data-platform */ SELECT COALESCE(application_name, '') AS name, COALESCE(state, '') AS state,
 COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn), 0)::int8 AS lag_bytes,
 COALESCE(EXTRACT(EPOCH FROM replay_lag), 0)::float8 AS lag_seconds
FROM pg_stat_replication ORDER BY 1`

// statementsSQL ranks the application's statements by total time: every
// statement of this database but the platform's own, which carry
// sqltag.Platform, the session plumbing every call through the
// toolkit runs around a statement (its BEGIN with the SET LOCAL bounds, its
// COMMIT or ROLLBACK, and the reset a released connection runs), and the
// statements whose text this connection's role cannot read, which
// hiddenStatementsSQL counts instead. $1 is the query ids of the platform's
// own statements (#2536): pg_stat_statements keeps the text of an entry's
// first execution, and a statement first recorded before the platform tagged
// its statements keeps its untagged text under the id every tagged execution
// is added to.
const statementsSQL = `/* mcp-data-platform */ SELECT queryid::text AS query_id, calls::int8 AS calls,
 total_exec_time::float8 AS total_ms, mean_exec_time::float8 AS mean_ms, max_exec_time::float8 AS max_ms,
 rows::int8 AS rows, query
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())` + applicationStatements + `
ORDER BY total_exec_time DESC LIMIT 20`

// hiddenStatementsSQL counts the statements of other roles whose text this
// connection's role cannot read: PostgreSQL answers their text as
// <insufficient privilege> unless the role holds pg_read_all_stats.
const hiddenStatementsSQL = `/* mcp-data-platform */ SELECT count(*)::int8 AS n
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
 AND query = '<insufficient privilege>'`

// statementsSinceSQL reads when pg_stat_statements started counting.
const statementsSinceSQL = `/* mcp-data-platform */ SELECT stats_reset AS since FROM pg_stat_statements_info`

// applicationStatements is the condition that leaves the platform's own
// statements and the unreadable ones out of the ranking.
const applicationStatements = `
 AND query <> '<insufficient privilege>'
 AND strpos(query, '/* mcp-data-platform */') = 0
 AND queryid::text <> ALL($1::text[])
 AND query !~* '^\s*(BEGIN|START TRANSACTION|COMMIT|END|ROLLBACK|SET LOCAL |SET SESSION AUTHORIZATION DEFAULT|RESET ALL|DISCARD |CLOSE ALL|UNLISTEN \*|SAVEPOINT |RELEASE )'
 AND query !~* '^\s*SELECT pg_advisory_unlock_all\(\)'`
