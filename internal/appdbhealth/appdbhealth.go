// Package appdbhealth reads an application database's health from its own
// statistics views (#2409): the server and its extensions, table and index
// sizes and their vacuum state, unused, duplicate and invalid indexes,
// transaction id age, connections against the limit, long-running and
// idle-in-transaction sessions, blocking lock chains, the cache hit ratio,
// replication lag, and the statements pg_stat_statements ranks first when the
// extension is installed.
//
// It reads through the postgres toolkit's Query as the connection's own login,
// so the own-database refusal and the reset a released connection runs hold.
// A section the database refuses is reported under Errors with the toolkit's
// value-free summary; the rest of the report stands.
//
// Statement and session text can repeat a literal. Report carries it for the
// administrator reading the report and nothing else: Summary, the form the
// history keeps and the alerts are built from, carries none of it.
package appdbhealth

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Report is one reading of an application database's health.
type Report struct {
	Connection  string    `json:"connection"`
	GeneratedAt time.Time `json:"generated_at"`
	Server      Server    `json:"server"`
	// Extensions are the extensions the database holds.
	Extensions  []Extension   `json:"extensions"`
	Connections ConnectionUse `json:"connections"`
	// Status and Findings are the report judged against the health settings,
	// by the rule the alerts are posted by (#2528); empty until judged.
	Status      string            `json:"status,omitempty"`
	Findings    []Problem         `json:"findings"`
	Tables      []TableStats      `json:"tables"`
	Indexes     IndexReport       `json:"indexes"`
	Sessions    []Session         `json:"sessions"`
	Blocking    []Blocked         `json:"blocking"`
	Replication []Replica         `json:"replication"`
	Statements  StatementsSection `json:"statements"`
	// Drift is the last comparison with the migrations, nil when there was
	// none.
	Drift *DriftState `json:"drift,omitempty"`
	// Errors names each section the database did not answer, with the
	// toolkit's summary of why. Empty when the report is complete.
	Errors []SectionError `json:"errors"`
	// Dead are the tables whose dead rows take space worth looking at
	// (FindDead, JudgeDead), and Naptime the database's autovacuum_naptime.
	Dead    []DeadTable   `json:"-"`
	Naptime time.Duration `json:"-"`
}

// Server is the server and the database the connection reaches.
type Server struct {
	Version   string `json:"version"`
	VersionNo int64  `json:"version_num"`
	Database  string `json:"database"`
	SizeBytes int64  `json:"size_bytes"`
	// TransactionIDAge is the age of the database's oldest unfrozen
	// transaction id; PostgreSQL stops accepting writes near 2^31.
	TransactionIDAge int64 `json:"transaction_id_age"`
	// CacheHitRatio is the share of block reads served from shared buffers.
	CacheHitRatio float64 `json:"cache_hit_ratio"`
	InRecovery    bool    `json:"in_recovery"`
	// Tables is how many tables the database holds. The report lists the
	// largest 200.
	Tables     int64  `json:"tables"`
	StatsReset string `json:"stats_reset,omitempty"`
}

// Extension is one installed extension.
type Extension struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ConnectionUse is the server's client connections against its limit.
type ConnectionUse struct {
	Max     int64            `json:"max"`
	Total   int64            `json:"total"`
	ByState map[string]int64 `json:"by_state"`
}

// TableStats is one table's size and maintenance state.
type TableStats struct {
	Schema      string `json:"schema"`
	Name        string `json:"name"`
	SizeBytes   int64  `json:"size_bytes"`
	RowEstimate int64  `json:"row_estimate"`
	LiveTuples  int64  `json:"live_tuples"`
	DeadTuples  int64  `json:"dead_tuples"`
	// DeadRatio is dead tuples over live and dead together.
	DeadRatio       float64 `json:"dead_ratio"`
	SeqScans        int64   `json:"seq_scans"`
	IndexScans      int64   `json:"index_scans"`
	LastVacuum      string  `json:"last_vacuum,omitempty"`
	LastAutovacuum  string  `json:"last_autovacuum,omitempty"`
	LastAnalyze     string  `json:"last_analyze,omitempty"`
	LastAutoanalyze string  `json:"last_autoanalyze,omitempty"`
	// TransactionIDAge is the age of the table's oldest unfrozen
	// transaction id.
	TransactionIDAge int64 `json:"transaction_id_age"`
	// Replaced counts the rows updated or deleted, and Vacuums the times the
	// table was vacuumed, since the statistics began. JudgeDead reads them.
	Replaced int64 `json:"-"`
	Vacuums  int64 `json:"-"`
}

// IndexRef is one index.
type IndexRef struct {
	Schema    string `json:"schema"`
	Table     string `json:"table"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Scans     int64  `json:"scans"`
}

// DuplicateIndexes are indexes of one table over the same columns, operator
// classes, expressions and predicate.
type DuplicateIndexes struct {
	Schema     string   `json:"schema"`
	Table      string   `json:"table"`
	Names      []string `json:"names"`
	Definition string   `json:"definition"`
}

// IndexReport lists the indexes worth an operator's look.
type IndexReport struct {
	// Unused were never scanned since the statistics were reset and back no
	// constraint.
	Unused    []IndexRef         `json:"unused"`
	Duplicate []DuplicateIndexes `json:"duplicate"`
	// Invalid were left by a failed CREATE INDEX CONCURRENTLY or REINDEX.
	Invalid []IndexRef `json:"invalid"`
}

// Session is a backend running a statement past the long-running bound, or
// idle in a transaction.
type Session struct {
	PID         int64  `json:"pid"`
	User        string `json:"user"`
	Application string `json:"application"`
	State       string `json:"state"`
	// Seconds is how long the transaction (or, outside one, the statement)
	// has run; StateSeconds how long the session has been in its state.
	Seconds      float64 `json:"seconds"`
	StateSeconds float64 `json:"state_seconds"`
	Wait         string  `json:"wait,omitempty"`
	// Query is the session's current or last statement. It can repeat a
	// literal: it is shown to the administrator and kept nowhere.
	Query string `json:"query"`
	// MayStop is whether the platform sends this session a signal: it is
	// logged in to this database as one of the connection's roles.
	MayStop bool `json:"may_stop"`
}

// Blocked is a backend waiting on a lock others hold.
type Blocked struct {
	PID         int64   `json:"pid"`
	User        string  `json:"user"`
	Application string  `json:"application"`
	BlockedBy   []int64 `json:"blocked_by"`
	Seconds     float64 `json:"seconds"`
	// Query is the statement that waits, shown as a session's is.
	Query   string `json:"query"`
	MayStop bool   `json:"may_stop"`
	// Holders are the sessions of BlockedBy, one that ended since left out.
	Holders []Session `json:"holders"`
}

// Replica is one standby streaming from the server.
type Replica struct {
	Name       string  `json:"name"`
	State      string  `json:"state"`
	LagBytes   int64   `json:"lag_bytes"`
	LagSeconds float64 `json:"lag_seconds"`
}

// StatementsSection is what pg_stat_statements ranks first by total time.
type StatementsSection struct {
	Installed bool `json:"installed"`
	// Note says why there are no statements: the extension is not installed,
	// or installed and not loaded by shared_preload_libraries.
	Note string      `json:"note,omitempty"`
	Top  []Statement `json:"top"`
	// Since is when the counting started, "" when the server does not say.
	Since string `json:"since,omitempty"`
	// HiddenOtherRoles counts the statements of other roles whose text this
	// connection's role cannot read; they are left out of Top (#2528).
	HiddenOtherRoles int64 `json:"hidden_other_roles"`
}

// Statement is one normalized statement and its totals. Query is
// PostgreSQL's normalized text, which can keep a literal of a DDL or utility
// statement: it is shown to the administrator and kept nowhere.
type Statement struct {
	QueryID string  `json:"query_id"`
	Calls   int64   `json:"calls"`
	TotalMS float64 `json:"total_ms"`
	MeanMS  float64 `json:"mean_ms"`
	// MaxMS is the slowest single call.
	MaxMS float64 `json:"max_ms"`
	Rows  int64   `json:"rows"`
	Query string  `json:"query"`
}

// SectionError is a section the database did not answer.
type SectionError struct {
	Section string `json:"section"`
	Error   string `json:"error"`
}

// Options bound what a session must do to be listed.
type Options struct {
	// LongRunning is how long a statement runs before its session is listed.
	LongRunning time.Duration
}

// DefaultLongRunning lists a statement running a minute or more.
const DefaultLongRunning = time.Minute

// The sections a report reads, as Errors names them.
const (
	SectionServer      = "server"
	SectionExtensions  = "extensions"
	SectionConnections = "connections"
	SectionTables      = "tables"
	SectionIndexes     = "indexes"
	SectionSessions    = "sessions"
	SectionBlocking    = "blocking"
	SectionReplication = "replication"
	SectionStatements  = "statements"
	SectionDrift       = "drift"
)

// statStatements is the extension the statements section reads.
const statStatements = "pg_stat_statements"

// Read reads connection's health now.
func Read(ctx context.Context, q Querier, connection string, o Options) *Report {
	if o.LongRunning <= 0 {
		o.LongRunning = DefaultLongRunning
	}
	r := &Report{
		Connection: connection, GeneratedAt: time.Now().UTC(), Extensions: []Extension{},
		Connections: ConnectionUse{ByState: map[string]int64{}}, Tables: []TableStats{},
		Indexes:  IndexReport{Unused: []IndexRef{}, Duplicate: []DuplicateIndexes{}, Invalid: []IndexRef{}},
		Sessions: []Session{}, Blocking: []Blocked{}, Replication: []Replica{},
		Statements: StatementsSection{Top: []Statement{}}, Errors: []SectionError{}, Findings: []Problem{},
	}
	rd := reader{ctx: ctx, q: q, connection: connection, r: r}
	rd.section(SectionServer, serverSQL, rd.server)
	if len(r.Errors) > 0 {
		return r // a database that does not answer is asked once, not once a section
	}
	rd.section(SectionExtensions, extensionsSQL, rd.extension)
	rd.section(SectionConnections, connectionsSQL, rd.connectionState)
	rd.section(SectionTables, tablesSQL, rd.table)
	rd.section(SectionIndexes, unusedIndexesSQL, rd.unusedIndex)
	rd.section(SectionIndexes, duplicateIndexesSQL, rd.duplicateIndex)
	rd.section(SectionIndexes, invalidIndexesSQL, rd.invalidIndex)
	rd.section(SectionSessions, sessionsSQL(o.LongRunning), rd.session)
	rd.section(SectionBlocking, blockingSQL, rd.blocked)
	rd.holders()
	if !r.Server.InRecovery {
		rd.section(SectionReplication, replicationSQL, rd.replica)
	}
	rd.statements(o)
	return r
}

// reader fills one report.
type reader struct {
	ctx        context.Context
	q          Querier
	connection string
	r          *Report
	// params are bound to every statement's placeholders.
	params []any
}

// section runs sql and hands each row to each, recording a failure under name.
func (rd *reader) section(name, sql string, each func(row)) {
	rows, err := query(rd.ctx, rd.q, rd.connection, sql, rd.params...)
	if err != nil {
		rd.r.Errors = append(rd.r.Errors, SectionError{Section: name, Error: err.Error()})
		return
	}
	for _, x := range rows {
		each(x)
	}
}

func (rd *reader) server(x row) {
	rd.r.Server = Server{
		Version: x.str("version"), VersionNo: x.num("version_num"), Database: x.str("database"),
		SizeBytes: x.num("size_bytes"), TransactionIDAge: x.num("xid_age"),
		CacheHitRatio: x.float("cache_hit_ratio"), InRecovery: x.flag("in_recovery"), Tables: x.num("tables"), StatsReset: x.str("stats_reset"),
	}
	rd.r.Connections.Max = x.num("max_connections")
}

func (rd *reader) extension(x row) {
	rd.r.Extensions = append(rd.r.Extensions, Extension{Name: x.str("name"), Version: x.str("version")})
}

func (rd *reader) connectionState(x row) {
	n := x.num("n")
	rd.r.Connections.ByState[x.str("state")] = n
	rd.r.Connections.Total += n
}

func (rd *reader) table(x row) {
	live, dead := x.num("live_tuples"), x.num("dead_tuples")
	rd.r.Naptime = time.Duration(x.num("naptime")) * time.Second
	rd.r.Tables = append(rd.r.Tables, TableStats{
		Schema: x.str("schema"), Name: x.str("name"), SizeBytes: x.num("size_bytes"), RowEstimate: x.num("row_estimate"),
		LiveTuples: live, DeadTuples: dead, DeadRatio: deadRatio(live, dead), SeqScans: x.num("seq_scans"), IndexScans: x.num("index_scans"),
		LastVacuum: x.str("last_vacuum"), LastAutovacuum: x.str("last_autovacuum"),
		LastAnalyze: x.str("last_analyze"), LastAutoanalyze: x.str("last_autoanalyze"), TransactionIDAge: x.num("xid_age"),
		Replaced: x.num("replaced"), Vacuums: x.num("vacuums"),
	})
}

func indexRef(x row) IndexRef {
	return IndexRef{Schema: x.str("schema"), Table: x.str("table"), Name: x.str("name"), SizeBytes: x.num("size_bytes"), Scans: x.num("scans")}
}

func (rd *reader) unusedIndex(x row) { rd.r.Indexes.Unused = append(rd.r.Indexes.Unused, indexRef(x)) }

func (rd *reader) invalidIndex(x row) {
	rd.r.Indexes.Invalid = append(rd.r.Indexes.Invalid, indexRef(x))
}

func (rd *reader) duplicateIndex(x row) {
	rd.r.Indexes.Duplicate = append(rd.r.Indexes.Duplicate, DuplicateIndexes{
		Schema: x.str("schema"), Table: x.str("table"), Names: x.strs("names"), Definition: x.str("definition"),
	})
}

func (rd *reader) session(x row) { rd.r.Sessions = append(rd.r.Sessions, sessionOf(x)) }

func sessionOf(x row) Session {
	return Session{
		PID: x.num("pid"), User: x.str("usename"), Application: x.str("application"), State: x.str("state"),
		Seconds: x.float("seconds"), StateSeconds: x.float("state_seconds"), Wait: x.str("wait"), Query: x.str("query"),
	}
}

func (rd *reader) blocked(x row) {
	rd.r.Blocking = append(rd.r.Blocking, Blocked{
		PID: x.num("pid"), User: x.str("usename"), Application: x.str("application"), BlockedBy: x.nums("blocked_by"),
		Seconds: x.float("seconds"), Query: x.str("query"), Holders: []Session{},
	})
}

// holders names the sessions others wait for (#3467), asked only when some
// session waits. One in another database, which holds a lock on something the
// whole server shares, is named without its database: the platform stops
// none there.
func (rd *reader) holders() {
	pids := []any{}
	for _, b := range rd.r.Blocking {
		for _, pid := range b.BlockedBy {
			if !slices.Contains(pids, any(pid)) {
				pids = append(pids, pid)
			}
		}
	}
	if len(pids) == 0 {
		return
	}
	rows, err := query(rd.ctx, rd.q, rd.connection, holdersSQL, pids)
	if err != nil {
		rd.r.Errors = append(rd.r.Errors, SectionError{Section: SectionBlocking, Error: err.Error()})
		return
	}
	for _, x := range rows {
		h := sessionOf(x)
		h.MayStop = x.flag("here")
		for i, b := range rd.r.Blocking {
			if slices.Contains(b.BlockedBy, h.PID) {
				rd.r.Blocking[i].Holders = append(rd.r.Blocking[i].Holders, h)
			}
		}
	}
}

// MarkStoppable says of every session of the report whether the platform may
// stop it, which it may when the session is logged in as one of roles, the
// connection's own.
func (r *Report) MarkStoppable(roles []string) {
	for i, x := range r.Sessions {
		r.Sessions[i].MayStop = slices.Contains(roles, x.User)
	}
	for i, b := range r.Blocking {
		r.Blocking[i].MayStop = slices.Contains(roles, b.User)
		for j, h := range b.Holders {
			b.Holders[j].MayStop = h.MayStop && slices.Contains(roles, h.User)
		}
	}
}

func (rd *reader) replica(x row) {
	rd.r.Replication = append(rd.r.Replication, Replica{
		Name: x.str("name"), State: x.str("state"), LagBytes: x.num("lag_bytes"), LagSeconds: x.float("lag_seconds"),
	})
}

// statements reads pg_stat_statements when the database holds it. Installed
// and not loaded is reported as such, not as a failure.
func (rd *reader) statements(o Options) {
	installed := false
	for _, e := range rd.r.Extensions {
		installed = installed || e.Name == statStatements
	}
	rd.r.Statements.Installed = installed
	if !installed {
		rd.r.Statements.Note = statStatements + " is not installed in this database"
		return
	}
	rows, err := query(rd.ctx, rd.q, rd.connection, statementsSQL, rd.platformIDs(o))
	if err != nil {
		if strings.Contains(err.Error(), "55000") {
			rd.r.Statements.Note = statStatements + " is installed and not loaded; add it to shared_preload_libraries"
			return
		}
		rd.r.Errors = append(rd.r.Errors, SectionError{Section: SectionStatements, Error: err.Error()})
		return
	}
	for _, x := range rows {
		rd.r.Statements.Top = append(rd.r.Statements.Top, Statement{
			QueryID: x.str("query_id"), Calls: x.num("calls"), TotalMS: x.float("total_ms"),
			MeanMS: x.float("mean_ms"), MaxMS: x.float("max_ms"), Rows: x.num("rows"), Query: x.str("query"),
		})
	}
	rd.section(SectionStatements, hiddenStatementsSQL, func(x row) { rd.r.Statements.HiddenOtherRoles = x.num("n") })
	// An older extension has no such view; the ranking stands without it.
	if since, err := query(rd.ctx, rd.q, rd.connection, statementsSinceSQL); err == nil && len(since) == 1 {
		rd.r.Statements.Since = since[0].str("since")
	}
}

// platformIDs is the query id of every statement the platform runs on the
// connection, which the ranking leaves out whatever text pg_stat_statements
// first recorded for it (#2536), as a list for statementsSQL's $1. Empty when
// the querier cannot read them; the tag still leaves out the statements
// recorded with it.
func (rd *reader) platformIDs(o Options) []any {
	out := []any{}
	ids, ok := rd.q.(QueryIDReader)
	if !ok {
		return out
	}
	own := []string{
		serverSQL, extensionsSQL, connectionsSQL, tablesSQL, unusedIndexesSQL, duplicateIndexesSQL,
		invalidIndexesSQL, sessionsSQL(o.LongRunning), blockingSQL, holdersSQL, replicationSQL,
		statementsSQL, hiddenStatementsSQL, statementsSinceSQL,
	}
	got, err := ids.PlatformQueryIDs(rd.ctx, rd.connection, own)
	if err != nil {
		return out
	}
	for _, id := range got {
		out = append(out, id)
	}
	return out
}

// Problem is one thing an application database's health card names (#2528):
// a condition past its alert threshold, or advice an operator may act on. It
// names objects, numbers and a session's process, never statement text; the
// card joins a session's text from Sessions by PID.
type Problem struct {
	// Kind is one of the Problem* kinds.
	Kind string `json:"kind"`
	// Level is critical or warning, from the alert thresholds, or info for
	// advice no alert is posted for.
	Level  string `json:"level"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Value is the number judged, and Threshold the level it crossed; 0 for
	// advice.
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold,omitempty"`
	Table     string  `json:"table,omitempty"`
	Index     string  `json:"index,omitempty"`
	PID       int64   `json:"pid,omitempty"`
	// Indexes are the indexes of a finding that is of several.
	Indexes []string `json:"indexes,omitempty"`
	// SizeBytes is the size of the index or table the finding is of.
	SizeBytes int64 `json:"size_bytes,omitempty"`
	// BlockedBy are the processes a blocked one waits for, the sessions of
	// which are in the report's Blocking.
	BlockedBy []int64 `json:"blocked_by,omitempty"`
}

// DriftState is what the last comparison of the structure with the migrations
// found (#3467). The report does not compare: that builds the structure in a
// test database.
type DriftState struct {
	CheckedAt time.Time `json:"checked_at"`
	// Differences is how many things differ, and Schemas in which schemas.
	Differences int      `json:"differences"`
	Schemas     []string `json:"schemas"`
	// Unchecked are the schemas with migrations that could not be compared.
	Unchecked []string `json:"unchecked"`
}

// The kinds of problem.
const (
	ProblemTransactionIDAge  = "transaction_id_age"
	ProblemIdleInTransaction = "idle_in_transaction"
	ProblemConnections       = "connections"
	ProblemInvalidIndex      = "invalid_index"
	ProblemDeadTuples        = "dead_tuples"
	ProblemUnusedIndex       = "unused_index"
	ProblemDuplicateIndex    = "duplicate_index"
	ProblemBlocking          = "blocking"
	ProblemLongRunning       = "long_running"
	ProblemDrift             = "drift"
)

// The statuses a report is judged to, and the advice level.
const (
	StatusHealthy  = "healthy"
	StatusWarning  = "warning"
	StatusCritical = "critical"
	LevelInfo      = "info"
)
