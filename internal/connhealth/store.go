// Package connhealth keeps what the last call and the last test found of each
// connection, across replicas and restarts, and judges from it whether the
// connection works (#3461, #3462).
package connhealth

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/connstate"
)

// ID names a connection.
type ID struct{ Kind, Name string }

// String is the form a list and a bulk action name a connection by.
func (id ID) String() string { return id.Kind + "/" + id.Name }

// Test is the outcome of one test an administrator asked for.
type Test struct {
	At time.Time `json:"at"`
	OK bool      `json:"ok"`
	// Refused is true when the service answered and refused the key or the
	// password, which is not the same as no answer.
	Refused bool   `json:"refused"`
	Detail  string `json:"detail,omitempty" example:"Trino 482, catalog hive"`
	Error   string `json:"error,omitempty"`
	By      string `json:"by,omitempty" example:"dana@example.com"`
}

// Record is what is kept of one connection.
type Record struct {
	ID
	// State and Reason are words of internal/connstate, from the last call.
	State, Reason string
	FoundAt       time.Time
	// AnsweredAt is the last time a call or a test was answered.
	AnsweredAt time.Time
	Test       *Test
}

// Store reads and writes connection_states.
type Store struct{ DB *sql.DB }

// All is every record, by connection.
func (s Store) All(ctx context.Context) (map[ID]Record, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, name, state, reason, found_at, answered_at,
		tested_at, test_ok, test_refused, test_detail, test_error, tested_by FROM connection_states`)
	if err != nil {
		return nil, fmt.Errorf("reading the states of connections: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[ID]Record{}
	for rows.Next() {
		var r Record
		var t Test
		var found, answered, tested sql.NullTime
		if err := rows.Scan(&r.Kind, &r.Name, &r.State, &r.Reason, &found, &answered,
			&tested, &t.OK, &t.Refused, &t.Detail, &t.Error, &t.By); err != nil {
			return nil, fmt.Errorf("reading the states of connections: %w", err)
		}
		r.FoundAt, r.AnsweredAt = found.Time, answered.Time
		if t.At = tested.Time; tested.Valid {
			r.Test = &t
		}
		out[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the states of connections: %w", err)
	}
	return out, nil
}

// SaveTest keeps the outcome of a test. A test is also the newest thing known
// of the connection.
func (s Store) SaveTest(ctx context.Context, id ID, t Test) error {
	state := connstate.Unreachable
	switch {
	case t.OK:
		state = connstate.Healthy
	case t.Refused:
		state = connstate.AuthFailed
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO connection_states AS c
			(kind, name, state, found_at, answered_at, tested_at, test_ok, test_refused, test_detail, test_error, tested_by)
		VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN $4::timestamptz END, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (kind, name) DO UPDATE SET state = EXCLUDED.state, reason = '', found_at = EXCLUDED.found_at,
			answered_at = COALESCE(EXCLUDED.answered_at, c.answered_at), tested_at = EXCLUDED.tested_at, test_ok = EXCLUDED.test_ok,
			test_refused = EXCLUDED.test_refused, test_detail = EXCLUDED.test_detail, test_error = EXCLUDED.test_error, tested_by = EXCLUDED.tested_by
		WHERE c.tested_at IS NULL OR c.tested_at <= EXCLUDED.tested_at`,
		id.Kind, id.Name, state, t.At, t.OK, t.Refused, t.Detail, t.Error, t.By)
	if err != nil {
		return fmt.Errorf("keeping the test of a connection: %w", err)
	}
	return nil
}

// save keeps what calls found, all connections in one statement. Another
// replica's newer record stays.
func (s Store) save(ctx context.Context, found map[ID]seen) error {
	kinds, names := make([]string, 0, len(found)), make([]string, 0, len(found))
	states, reasons := make([]string, 0, len(found)), make([]string, 0, len(found))
	at, answered := make([]time.Time, 0, len(found)), make([]time.Time, 0, len(found))
	for id, f := range found {
		kinds, names = append(kinds, id.Kind), append(names, id.Name)
		states, reasons = append(states, f.last.State), append(reasons, f.last.Reason)
		at, answered = append(at, f.last.At), append(answered, f.answered)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO connection_states AS c (kind, name, state, reason, found_at, answered_at)
		SELECT n.kind, n.name, n.state, n.reason, n.at, NULLIF(n.answered, $7::timestamptz)
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::timestamptz[], $6::timestamptz[]) AS n(kind, name, state, reason, at, answered)
		ON CONFLICT (kind, name) DO UPDATE SET
			state = CASE WHEN c.found_at > EXCLUDED.found_at THEN c.state ELSE EXCLUDED.state END,
			reason = CASE WHEN c.found_at > EXCLUDED.found_at THEN c.reason ELSE EXCLUDED.reason END,
			found_at = GREATEST(c.found_at, EXCLUDED.found_at), answered_at = GREATEST(c.answered_at, EXCLUDED.answered_at)`,
		pq.Array(kinds), pq.Array(names), pq.Array(states), pq.Array(reasons), pq.Array(at), pq.Array(answered), time.Time{})
	if err != nil {
		return fmt.Errorf("keeping the states of connections: %w", err)
	}
	return nil
}

// Schema is whether a GraphQL connection has a schema, and why the last read
// of it failed.
type Schema struct {
	Held  bool
	Error string
}

// Schemas is the schema of each GraphQL connection one was read or uploaded
// for.
func (s Store) Schemas(ctx context.Context) (map[string]Schema, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT connection, schema_hash <> '', read_error FROM graphql_connection_schemas`)
	if err != nil {
		return nil, fmt.Errorf("reading which connections have a schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Schema{}
	for rows.Next() {
		var name string
		var schema Schema
		if err := rows.Scan(&name, &schema.Held, &schema.Error); err != nil {
			return nil, fmt.Errorf("reading which connections have a schema: %w", err)
		}
		out[name] = schema
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which connections have a schema: %w", err)
	}
	return out, nil
}
