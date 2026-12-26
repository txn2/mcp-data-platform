// Package conncalls reads the calls that were made on one connection from the
// audit log: how many a rule would have met (#3463), which can be tested again
// (#3464) and which paths of an API they went to (#3462).
//
// What it reads is other people's data. It is for administrators, and what an
// API connection does not keep is not in the log either.
package conncalls

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Most is the most calls that one question reads, the newest first.
const Most = 20_000

// largest is the size of what was sent, in bytes as it is stored, above which
// only its small values are read, each no larger than largestValue: they say
// which operation it was.
const (
	largest      = 32 << 10
	largestValue = 2 << 10
)

// Call is one call in the log.
type Call struct {
	ID            string
	At            time.Time
	User, Persona string
	Tool, Kind    string
	// Args is what the log kept of what was sent. Whole is false when it is
	// not all of it: the connection keeps no values, or they are too large to
	// read for a list.
	Args  map[string]any
	Whole bool
	// Worked is a call that ran, Waited one that ran nothing and waits for
	// somebody; the others failed or were refused.
	Worked, Waited bool
	Runs           []audit.HandlerRun
}

const callsSQL = `SELECT id, timestamp, COALESCE(user_email, ''), COALESCE(persona, ''), tool_name, COALESCE(toolkit_kind, ''),
	       CASE WHEN pg_column_size(parameters) <= $4 THEN parameters
	            ELSE (SELECT jsonb_object_agg(key, value) FROM jsonb_each(parameters) WHERE pg_column_size(value) <= $5) END,
	       pg_column_size(parameters) > $4, arguments_not_kept,
	       success, ` + audit.SQLRanNothing + `, handlers
	  FROM audit_logs
	 WHERE connection = $1 AND timestamp > $2 AND event_kind IN ('mcp_tool_call', 'apigateway_invoke')
	 ORDER BY timestamp DESC LIMIT $3`

// Read is how much of the time asked about was read.
type Read struct {
	Calls int
	// All is false when there were more calls than Most: Oldest is then the
	// oldest that was read.
	All    bool
	Oldest time.Time
}

// Each hands the calls on a connection since a time to fn, the newest first
// and one at a time, so that no list of them is held. connection is the name
// its calls carry.
func Each(ctx context.Context, db *sql.DB, connection string, since time.Time, fn func(Call)) (Read, error) {
	return firstOf(ctx, db, asked{connection, since, Most}, fn)
}

// asked is which calls are read: those on a connection since a time, no more
// than most.
type asked struct {
	connection string
	since      time.Time
	most       int
}

func firstOf(ctx context.Context, db *sql.DB, a asked, fn func(Call)) (Read, error) {
	rows, err := db.QueryContext(ctx, callsSQL, a.connection, a.since, a.most+1, largest, largestValue)
	if err != nil {
		return Read{}, fmt.Errorf("reading the calls of a connection: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := Read{All: true, Oldest: a.since.UTC()}
	for rows.Next() {
		if out.Calls == a.most {
			out.All = false
			break
		}
		c, err := scan(rows)
		if err != nil {
			return out, err
		}
		out.Calls++
		out.Oldest = c.At
		fn(c)
	}
	if out.All {
		out.Oldest = a.since.UTC()
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("reading the calls of a connection: %w", err)
	}
	return out, nil
}

func scan(rows *sql.Rows) (Call, error) {
	var (
		c             Call
		sent, runs    []byte
		tooLarge      sql.NullBool
		valuesNotKept bool
	)
	if err := rows.Scan(&c.ID, &c.At, &c.User, &c.Persona, &c.Tool, &c.Kind, &sent, &tooLarge, &valuesNotKept,
		&c.Worked, &c.Waited, &runs); err != nil {
		return c, fmt.Errorf("reading a call: %w", err)
	}
	c.At, c.Whole = c.At.UTC(), !valuesNotKept && !tooLarge.Bool
	// The log takes any JSON. What is not an object has no arguments.
	_ = json.Unmarshal(sent, &c.Args)
	_ = json.Unmarshal(runs, &c.Runs)
	if c.Args == nil {
		c.Args = map[string]any{}
	}
	return c, nil
}
