package appdbhealth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/sqltag"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// answer is what the fake answers a statement containing marker.
type answer struct {
	marker string
	cols   []string
	rows   [][]any
	err    error
}

// fake answers each statement by the first answer whose marker it contains,
// and records the statements and params it was sent.
type fake struct {
	answers []answer
	sent    []postgres.Statement
}

func (f *fake) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	f.sent = append(f.sent, s)
	for _, a := range f.answers {
		if strings.Contains(s.SQL, a.marker) {
			if a.err != nil {
				return nil, a.err
			}
			cols := make([]postgres.Column, len(a.cols))
			for i, c := range a.cols {
				cols[i] = postgres.Column{Name: c}
			}
			return &postgres.Result{Columns: cols, Rows: a.rows}, nil
		}
	}
	return &postgres.Result{}, nil
}

func healthyAnswers() []answer {
	return []answer{
		{
			marker: "server_version_num", cols: []string{"version", "version_num", "database", "size_bytes", "max_connections", "xid_age", "cache_hit_ratio", "in_recovery", "stats_reset"},
			rows: [][]any{{"17.8", int64(170008), "orders", int64(9000), int64(100), int64(1800), 0.99, false, "2026-11-01T00:00:00Z"}},
		},
		{marker: "FROM pg_extension", cols: []string{"name", "version"}, rows: [][]any{{"plpgsql", "1.0"}, {statStatements, "1.11"}}},
		{marker: "GROUP BY 1 ORDER BY 1", cols: []string{"state", "n"}, rows: [][]any{{"active", int64(2)}, {"idle in transaction", int64(1)}}},
		{
			marker: "FROM pg_stat_user_tables", cols: []string{"schema", "name", "size_bytes", "row_estimate", "live_tuples", "dead_tuples", "seq_scans", "index_scans", "last_vacuum", "last_autovacuum", "last_analyze", "last_autoanalyze", "xid_age"},
			rows: [][]any{
				{"public", "orders", int64(4096), int64(3000), int64(3000), int64(1000), int64(4), int64(90), nil, "2026-11-01T00:00:00Z", nil, nil, int64(1700)},
				{"public", "tiny", int64(10), int64(4), int64(4), int64(6), int64(0), int64(0), nil, nil, nil, nil, int64(5)},
			},
		},
		{marker: "s.idx_scan = 0", cols: []string{"schema", "table", "name", "size_bytes", "scans"}, rows: [][]any{{"public", "orders", "orders_note_idx", int64(8192), int64(0)}}},
		{marker: "HAVING count(*) > 1", cols: []string{"schema", "table", "names", "definition"}, rows: [][]any{{"public", "items", []any{"a", "b"}, "CREATE INDEX a ON public.items USING btree (sku)"}}},
		{marker: "WHERE NOT i.indisvalid", cols: []string{"schema", "table", "name", "size_bytes", "scans"}, rows: [][]any{{"public", "items", "items_bad", int64(1), int64(0)}}},
		{
			marker: "pg_backend_pid()", cols: []string{"pid", "usename", "application", "state", "seconds", "state_seconds", "wait", "query"},
			rows: [][]any{
				{int64(10), "app", "psql", "idle in transaction", 40.0, 35.0, "", "UPDATE t SET x = 1"},
				{int64(11), "app", "api", "active", 90.0, 90.0, "Lock:relation", "SELECT pg_sleep(100)"},
			},
		},
		{marker: "pg_blocking_pids", cols: []string{"pid", "usename", "blocked_by", "seconds"}, rows: [][]any{{int64(11), "app", []any{int64(10)}, 12.5}}},
		{marker: "FROM pg_stat_replication", cols: []string{"name", "state", "lag_bytes", "lag_seconds"}, rows: [][]any{{"standby", "streaming", int64(2048), 0.5}}},
		{marker: "FROM pg_stat_statements", cols: []string{"query_id", "calls", "total_ms", "mean_ms", "rows", "query"}, rows: [][]any{{"42", int64(5), 10.0, 2.0, int64(5), "SELECT $1"}}},
	}
}

func TestRead_ReportsEverySection(t *testing.T) {
	f := &fake{answers: healthyAnswers()}
	r := Read(context.Background(), f, "shop", Options{LongRunning: 30 * time.Second})
	assert.Empty(t, r.Errors)
	assert.Equal(t, "17.8", r.Server.Version)
	assert.Equal(t, int64(100), r.Connections.Max)
	assert.Equal(t, int64(3), r.Connections.Total)
	require.Len(t, r.Tables, 2)
	assert.InDelta(t, 0.25, r.Tables[0].DeadRatio, 1e-9)
	assert.Equal(t, "2026-11-01T00:00:00Z", r.Tables[0].LastAutovacuum)
	assert.Equal(t, "orders_note_idx", r.Indexes.Unused[0].Name)
	assert.Equal(t, []string{"a", "b"}, r.Indexes.Duplicate[0].Names)
	assert.Equal(t, "items_bad", r.Indexes.Invalid[0].Name)
	require.Len(t, r.Sessions, 2)
	assert.Equal(t, []int64{10}, r.Blocking[0].BlockedBy)
	assert.Equal(t, int64(2048), r.Replication[0].LagBytes)
	assert.True(t, r.Statements.Installed)
	assert.Equal(t, "SELECT $1", r.Statements.Top[0].Query)
	for _, s := range f.sent {
		if strings.Contains(s.SQL, "state = 'active'") {
			assert.Contains(t, s.SQL, "secs => 30", "the long-running bound reaches the statement")
		}
	}

	sum := Summarize(r)
	assert.Equal(t, 1, sum.IdleInTransaction)
	assert.InDelta(t, 35.0, sum.LongestIdleSeconds, 1e-9)
	assert.Equal(t, 1, sum.LongRunning)
	assert.Equal(t, "public.orders", sum.MaxDeadTable, "a table under the row floor is not judged")
	assert.InDelta(t, 0.03, sum.ConnectionShare(), 1e-9)
	assert.Equal(t, int64(2048), sum.ReplicaLagByte)
	assert.Equal(t, 1, sum.InvalidIndexes)
	assert.Zero(t, Summary{}.ConnectionShare())
}

func TestRead_ASectionTheDatabaseRefusesIsNamed(t *testing.T) {
	answers := append([]answer{{marker: "FROM pg_stat_replication", err: errors.New("appdb: SQLSTATE 42501")}}, healthyAnswers()...)
	r := Read(context.Background(), &fake{answers: answers}, "shop", Options{})
	assert.Equal(t, []SectionError{{Section: SectionReplication, Error: "appdb: SQLSTATE 42501"}}, r.Errors)
	assert.NotEmpty(t, r.Tables, "the rest of the report stands")
}

func TestRead_Statements(t *testing.T) {
	notInstalled := healthyAnswers()
	notInstalled[1].rows = [][]any{{"plpgsql", "1.0"}}
	r := Read(context.Background(), &fake{answers: notInstalled}, "shop", Options{})
	assert.False(t, r.Statements.Installed)
	assert.Contains(t, r.Statements.Note, "not installed")
	assert.Empty(t, r.Errors)

	notLoaded := append([]answer{{marker: "FROM pg_stat_statements", err: errors.New("appdb: SQLSTATE 55000 (object_not_in_prerequisite_state)")}}, healthyAnswers()...)
	r = Read(context.Background(), &fake{answers: notLoaded}, "shop", Options{})
	assert.Contains(t, r.Statements.Note, "shared_preload_libraries")
	assert.Empty(t, r.Errors)

	failed := append([]answer{{marker: "FROM pg_stat_statements", err: errors.New("appdb: SQLSTATE 42501")}}, healthyAnswers()...)
	r = Read(context.Background(), &fake{answers: failed}, "shop", Options{})
	assert.Equal(t, SectionStatements, r.Errors[0].Section)
}

func TestRead_AStandbyHasNoReplicationSection(t *testing.T) {
	answers := healthyAnswers()
	answers[0].rows[0][7] = true
	f := &fake{answers: answers}
	r := Read(context.Background(), f, "shop", Options{})
	assert.Empty(t, r.Replication)
	for _, s := range f.sent {
		assert.NotContains(t, s.SQL, "pg_stat_replication")
	}
}

func TestFindings(t *testing.T) {
	f := &fake{answers: healthyAnswers()}
	none := func(*Report) []DeadTable { return nil }
	got := Findings(context.Background(), f, "shop", "public", func(r *Report) []DeadTable {
		require.NotEmpty(t, r.Tables)
		return []DeadTable{{Table: "public.orders", Live: 60, Dead: 40, BehindRatio: 0.4}, {Table: "public.items", Live: 1, Dead: 1, LastAutovacuum: "2026-12-27T09:15:00Z"}}
	})
	kinds := make([]string, 0, len(got))
	for _, x := range got {
		kinds = append(kinds, x.Kind)
	}
	assert.Equal(t, []string{FindingUnusedIndex, FindingDuplicateIndex, FindingDeadTuples, FindingDeadTuples}, kinds)
	assert.Equal(t, "orders", got[2].Table)
	assert.Contains(t, got[2].Detail, "40% of its rows are dead (40 of 100) and autovacuum has not reclaimed them (it has never finished this table)")
	assert.Contains(t, got[3].Detail, "it last ran at 2026-12-27T09:15:00Z")
	for _, s := range f.sent {
		assert.Contains(t, s.SQL, "= $1", "every read is narrowed to the schema")
		assert.Equal(t, []any{"public"}, s.Params)
		assert.NotContains(t, s.SQL, "pg_stat_activity", "describe reads no session")
	}
	for _, x := range got {
		assert.NotContains(t, x.Detail, "UPDATE t SET", "a finding carries no statement text")
	}
	assert.Len(t, Findings(context.Background(), f, "shop", "public", none), 2, "a table autovacuum keeps up with is no finding")
}

func TestInSchema(t *testing.T) {
	assert.Equal(t, "SELECT 1 FROM t WHERE x = $1\nORDER BY 1", inSchema("SELECT 1 FROM t\nORDER BY 1", "x"))
	assert.Equal(t, "SELECT 1 WHERE a AND x = $1\nGROUP BY 1", inSchema("SELECT 1 WHERE a\nGROUP BY 1", "x"))
	assert.Equal(t, "SELECT 1", inSchema("SELECT 1", "x"))
}

func TestRowReaders(t *testing.T) {
	r := row{"big": "9007199254740993", "f": int64(2), "n": 1.5, "s": 7}
	assert.Equal(t, int64(9007199254740993), r.num("big"))
	assert.Equal(t, int64(1), r.num("n"))
	assert.Zero(t, r.num("s"))
	assert.InDelta(t, 2.0, r.float("f"), 1e-9)
	assert.Zero(t, r.float("s"))
	assert.Equal(t, []int64{}, r.nums("missing"))
	assert.Equal(t, []string{}, r.strs("missing"))
}

// TestStatements_LeavesOutThePlatformsOwn is #2528's statement half: every
// statement the report runs carries the platform's tag, the ranking leaves
// out tagged statements, the toolkit's session plumbing and unreadable text,
// and the unreadable ones are counted.
func TestStatements_LeavesOutThePlatformsOwn(t *testing.T) {
	for name, sql := range map[string]string{
		"server": serverSQL, "extensions": extensionsSQL, "connections": connectionsSQL, "tables": tablesSQL,
		"unused": unusedIndexesSQL, "duplicate": duplicateIndexesSQL, "invalid": invalidIndexesSQL,
		"sessions": sessionsSQL(time.Minute), "blocking": blockingSQL, "replication": replicationSQL,
		"statements": statementsSQL, "hidden": hiddenStatementsSQL,
	} {
		assert.True(t, strings.HasPrefix(sql, sqltag.Platform), "%s carries the platform's tag", name)
	}
	assert.Contains(t, statementsSQL, "strpos(query, '"+sqltag.Platform+"') = 0")
	assert.Contains(t, statementsSQL, "query <> '<insufficient privilege>'")
	assert.Contains(t, statementsSQL, "DISCARD ")
	assert.Contains(t, statementsSQL, "max_exec_time")
	assert.Contains(t, hiddenStatementsSQL, "query = '<insufficient privilege>'")

	answers := append([]answer{
		{marker: "count(*)::int8 AS n", cols: []string{"n"}, rows: [][]any{{int64(4)}}},
		{
			marker: "max_exec_time", cols: []string{"query_id", "calls", "total_ms", "mean_ms", "max_ms", "rows", "query"},
			rows: [][]any{{"7", int64(1), 4100.0, 4100.0, 4100.0, int64(3870), "DELETE FROM carts"}},
		},
	}, healthyAnswers()...)
	r := Read(context.Background(), &fake{answers: answers}, "shop", Options{})
	require.Len(t, r.Statements.Top, 1)
	assert.InDelta(t, 4100.0, r.Statements.Top[0].MaxMS, 1e-9)
	assert.Equal(t, int64(4), r.Statements.HiddenOtherRoles)
	assert.NotNil(t, r.Findings, "findings are [] until judged, never null")
}

// idFake is a querier that also reads the platform's query ids (#2536).
type idFake struct {
	fake
	ids   []string
	err   error
	extra []string
}

func (f *idFake) PlatformQueryIDs(_ context.Context, _ string, extra []string) ([]string, error) {
	f.extra = extra
	return f.ids, f.err
}

// TestStatements_LeaveOutThePlatformsQueryIDs is #2536: the ranking is sent
// the query ids of every statement the platform runs, the report's own
// among them, and is sent an empty list when they cannot be read.
func TestStatements_LeaveOutThePlatformsQueryIDs(t *testing.T) {
	assert.Contains(t, statementsSQL, "queryid::text <> ALL($1::text[])")
	ranked := func(sent []postgres.Statement) postgres.Statement {
		for _, s := range sent {
			if strings.Contains(s.SQL, "max_exec_time") {
				return s
			}
		}
		t.Fatal("the ranking was not read")
		return postgres.Statement{}
	}

	q := &idFake{ids: []string{"-5875789104165997195", "42"}}
	q.answers = healthyAnswers()
	Read(context.Background(), q, "shop", Options{LongRunning: 2 * time.Minute})
	assert.Equal(t, []any{[]any{"-5875789104165997195", "42"}}, ranked(q.sent).Params)
	assert.Contains(t, q.extra, statementsSQL, "the report's own statements are among them")
	assert.Contains(t, q.extra, sessionsSQL(2*time.Minute), "with the long-running bound the report ran")

	failing := &idFake{err: errors.New("down")}
	failing.answers = healthyAnswers()
	Read(context.Background(), failing, "shop", Options{})
	assert.Equal(t, []any{[]any{}}, ranked(failing.sent).Params, "the tag alone filters when the ids cannot be read")

	plain := &fake{answers: healthyAnswers()}
	Read(context.Background(), plain, "shop", Options{})
	assert.Equal(t, []any{[]any{}}, ranked(plain.sent).Params)
}
