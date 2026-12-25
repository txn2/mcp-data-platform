// Package maintruns is the maintenance of an application database that was run
// before and that runs now (#3469), and why a command ended early. What ran
// before is in the audit log and what runs now in the server, so a background
// run needs no table.
package maintruns

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Why a command did not end as asked (#3469).
const (
	ReasonInUse   = "table_in_use"
	ReasonTooLong = "too_long"
	ReasonStopped = "stopped"
	ReasonFailed  = "failed"
)

// The SQLSTATEs of a lock not granted in time, and of a canceled statement.
const (
	stateLockNotAvailable = "55P03"
	stateCanceled         = "57014"
)

// ReasonOf is why err ended a command, "" for none, and what the database said
// of it. The text can repeat a value: it is for the administrator who ran the
// command, and is neither recorded nor logged.
func ReasonOf(err error) (reason, said string) {
	if err == nil {
		return "", ""
	}
	f, ok := errors.AsType[*postgres.FailedError](err)
	if !ok || f.Statement == nil {
		return ReasonFailed, ""
	}
	switch {
	case f.Statement.SQLState == stateLockNotAvailable:
		reason = ReasonInUse
	case f.Statement.SQLState == stateCanceled && strings.Contains(f.Statement.Message, "statement timeout"):
		reason = ReasonTooLong
	case f.Statement.SQLState == stateCanceled:
		reason = ReasonStopped
	default:
		reason = ReasonFailed
	}
	return reason, f.CallerText()
}

// Maintenance is what a database's maintenance does now and what was done
// before.
type Maintenance struct {
	Running []Running
	// RunningKnown is false when the database did not say what runs.
	RunningKnown bool
	Items        []Run
}

// Of is the maintenance of connection: the runs db's audit log holds under tool,
// and what q says runs now. A database that does not answer leaves the runs.
func Of(ctx context.Context, db *sql.DB, q Reader, connection, tool string) (Maintenance, error) {
	items, err := runsBefore(ctx, db, connection, tool)
	if err != nil {
		return Maintenance{}, err
	}
	running, err := runningNow(ctx, q, connection)
	if err != nil {
		running = []Running{}
	}
	return Maintenance{Running: running, RunningKnown: err == nil, Items: items}, nil
}

// Run is a maintenance command an administrator ran, from the audit log.
type Run struct {
	ID      string    `json:"id" example:"9f1c..."`
	At      time.Time `json:"at"`
	By      string    `json:"by" example:"admin@example.com"`
	Command string    `json:"command" enums:"analyze,vacuum,vacuum_full,reindex" example:"vacuum"`
	// Table is "" for the whole database.
	Table      string `json:"table" example:"public.sessions"`
	Done       bool   `json:"done"`
	DurationMS int64  `json:"duration_ms" example:"9120"`
	// Reason is why it was not done: table_in_use, too_long, stopped or
	// failed.
	Reason string `json:"reason,omitempty" enums:"table_in_use,too_long,stopped,failed"`
	// Said is what the record keeps of an error: its SQLSTATE, and the
	// constraint, table or column it names, never a value of a row (#3180). The
	// full text of the database is in the answer to the command alone.
	Said string `json:"said,omitempty" example:"postgres: statement failed with SQLSTATE 23505 (unique_violation); constraint orders_number_key; table orders"`
}

// maxSaid bounds what is answered of a recorded error.
const maxSaid = 500

// maxRuns is how many past commands are answered.
const maxRuns = 50

// runsBefore is the last maintenance of connection that the audit log holds
// under tool, the newest first.
func runsBefore(ctx context.Context, db *sql.DB, connection, tool string) ([]Run, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, timestamp, COALESCE(NULLIF(user_email, ''), user_id, ''),
		COALESCE(parameters->>'command', ''), COALESCE(parameters->>'table', ''), success, COALESCE(duration_ms, 0), COALESCE(parameters->>'reason', ''),
		CASE WHEN success THEN '' ELSE COALESCE(error_message, '') END
		FROM audit_logs WHERE connection = $1 AND tool_name = $2 ORDER BY timestamp DESC LIMIT $3`, connection, tool, maxRuns)
	if err != nil {
		return nil, fmt.Errorf("reading what maintenance was done: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Run{}
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.ID, &r.At, &r.By, &r.Command, &r.Table, &r.Done, &r.DurationMS, &r.Reason, &r.Said); err != nil {
			return nil, fmt.Errorf("reading what maintenance was done: %w", err)
		}
		if !r.Done && r.Reason == "" {
			r.Reason = ReasonFailed // recorded before the reason was
		}
		r.Said = logsan.Excerpt(r.Said, maxSaid)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what maintenance was done: %w", err)
	}
	return out, nil
}

// Running is a maintenance statement the database runs now, whichever
// replica, automation or person started it.
type Running struct {
	PID       int64   `json:"pid" example:"48377"`
	User      string  `json:"user" example:"store_app"`
	Statement string  `json:"statement" example:"VACUUM (ANALYZE) \"orders\""`
	Seconds   float64 `json:"seconds" example:"74"`
	// MayStop is whether the platform may cancel it.
	MayStop bool `json:"may_stop"`
}

// Reader runs one read-only statement and names the connection's roles: the
// postgres toolkit.
type Reader interface {
	Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error)
	ConnectionRoles(connection string) []string
}

// runningSQL is the maintenance that sessions, not autovacuum, run in the
// database. Its text is shown to the administrator and kept nowhere, as a
// session's is in the health report.
const runningSQL = `/* mcp-data-platform */ SELECT pid::int8, COALESCE(usename::text, ''), query,
 EXTRACT(EPOCH FROM now() - query_start)::float8, COALESCE(usename::text = ANY($1::text[]), false)
FROM pg_stat_activity WHERE datname = current_database() AND backend_type = 'client backend' AND state = 'active'
 AND query ~* '^\s*(VACUUM|ANALYZE|REINDEX)\M' ORDER BY query_start LIMIT 50`

// The columns of runningSQL.
const (
	colPID = iota
	colUser
	colStatement
	colSeconds
	colMayStop
)

// runningNow is the maintenance connection's database runs now.
func runningNow(ctx context.Context, q Reader, connection string) ([]Running, error) {
	names := q.ConnectionRoles(connection)
	roles := make([]any, 0, len(names))
	for _, r := range names {
		roles = append(roles, r)
	}
	res, err := q.Query(ctx, postgres.Statement{Connection: connection, SQL: runningSQL, Params: []any{roles}})
	if err != nil {
		return nil, err
	}
	out := []Running{}
	for _, row := range res.Rows {
		var r Running
		r.PID, _ = row[colPID].(int64)
		r.User, _ = row[colUser].(string)
		r.Statement, _ = row[colStatement].(string)
		r.Seconds, _ = row[colSeconds].(float64)
		r.MayStop, _ = row[colMayStop].(bool)
		out = append(out, r)
	}
	return out, nil
}
