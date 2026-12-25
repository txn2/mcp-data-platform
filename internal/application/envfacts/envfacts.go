// Package envfacts reads how each environment of an application came to run
// what it runs, and what waits for it (#3375).
package envfacts

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// EnvironmentFacts is how an environment came to run what it runs.
type EnvironmentFacts struct {
	Name string `json:"name" example:"prod"`
	// Moved is who put the release there and when, nil for an environment that
	// runs none.
	Moved *Moved `json:"moved,omitempty"`
	// Failed is the last migration that failed in the environment's schema,
	// nil once a migration has applied there since.
	Failed *FailedMigration `json:"failed,omitempty"`
	// Waiting is a move into the environment that waits until a person allows
	// it, nil for none.
	Waiting *WaitingMove `json:"waiting,omitempty"`
}

// ToldTo is what a reader is told who is neither the owner nor an
// administrator: not the name of a migration, nor what waits.
func (f *EnvironmentFacts) ToldTo(editor bool) {
	if editor {
		return
	}
	f.Waiting = nil
	if f.Failed != nil {
		f.Failed.Name = ""
	}
}

// WaitingMove is a move an assistant asked for.
type WaitingMove struct {
	// ID is the approval request.
	ID string `json:"id" example:"apr_1f3a..."`
	// Question is what the person who allows it is asked.
	Question string    `json:"question" example:"Promote release 15 of order-system to prod?"`
	By       string    `json:"by" example:"dana@example.com"`
	At       time.Time `json:"at"`
}

// Moved is one move of an environment to the release it runs.
type Moved struct {
	Action  string    `json:"action" enums:"release,rollback,import,pin,promote" example:"promote"`
	By      string    `json:"by" example:"dana@example.com"`
	ByAgent bool      `json:"by_agent"`
	At      time.Time `json:"at"`
}

// FailedMigration is a migration that did not apply. What the database said of
// it is not kept (#3180).
type FailedMigration struct {
	Version int       `json:"version" example:"54"`
	Name    string    `json:"name,omitempty" example:"add delivery notes"`
	By      string    `json:"by" example:"dana@example.com"`
	At      time.Time `json:"at"`
}

// environmentFacts reads every environment of an application in one statement.
// A release lands in the first environment and a rollback of the last is a
// release too, so the newer of the move and the release is what put it there.
const environmentFacts = `
	SELECT e.name, m.action, m.actor, m.by_agent, m.at, f.version, f.name, f.actor, f.at,
	       w.id, w.rendering, w.requester_email, w.created_at
	  FROM application_environments e
	  JOIN applications a ON a.id = e.application_id
	  LEFT JOIN LATERAL (
		SELECT * FROM (
			SELECT action, actor, by_agent, created_at AS at FROM application_moves
			 WHERE application_id = e.application_id AND environment = e.name AND to_release = e.release
			UNION ALL
			SELECT action, created_by, by_agent, created_at FROM application_releases
			 WHERE application_id = e.application_id AND number = e.release
		) x ORDER BY at DESC LIMIT 1) m ON e.release > 0
	  LEFT JOIN LATERAL (
		SELECT ev.version, COALESCE(mi.name, '') AS name, split_part(ev.actor, ' (application ', 1) AS actor, ev.at, ev.event
		  FROM appdb_migration_events ev
		  LEFT JOIN appdb_migrations mi ON mi.connection = a.connection AND mi.schema_name = a.schema_name AND mi.version = ev.version
		 WHERE ev.connection = a.connection AND ev.schema_name = COALESCE(NULLIF(e.schema_name, ''), a.schema_name)
		   AND ev.event IN ('applied', 'reverted', 'failed')
		 ORDER BY ev.at DESC, ev.id DESC LIMIT 1) f ON a.schema_name <> '' AND f.event = 'failed'
	  LEFT JOIN LATERAL (
		SELECT id, call_rendering AS rendering, requester_email, created_at FROM approval_requests r
		 WHERE r.subject_kind = 'application_environment' AND r.purpose = 'application_release' AND r.status = 'pending'
		   AND r.application_id = e.application_id AND r.target = e.name
		 ORDER BY created_at DESC LIMIT 1) w ON TRUE
	 WHERE e.application_id = $1 ORDER BY e.position`

// Failure is an environment whose last migration failed.
type Failure struct {
	// Environment is "" for an application without environments.
	Environment string
	// Version is the migration's.
	Version int
}

// failing is the rule of environmentFacts over all applications: the newest
// event of an environment's schema is a failure. It starts from the newest
// event of each schema, so it is one statement however many there are.
const failing = `
	SELECT a.id, COALESCE(e.name, ''), f.version
	  FROM (SELECT DISTINCT ON (connection, schema_name) connection, schema_name, version, event
	          FROM appdb_migration_events WHERE event IN ('applied', 'reverted', 'failed')
	         ORDER BY connection, schema_name, at DESC, id DESC) f
	  JOIN applications a ON a.connection = f.connection AND a.schema_name <> ''
	  LEFT JOIN application_environments e ON e.application_id = a.id
	 WHERE f.event = 'failed' AND COALESCE(NULLIF(e.schema_name, ''), a.schema_name) = f.schema_name
	 ORDER BY a.id, e.position`

// Failing is the environments of every application whose last migration
// failed, by the application's id and in their order.
func Failing(ctx context.Context, db *sql.DB) (map[string][]Failure, error) {
	rows, err := db.QueryContext(ctx, failing)
	if err != nil {
		return nil, fmt.Errorf("reading which migrations failed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]Failure{}
	for rows.Next() {
		var (
			id string
			f  Failure
		)
		if err := rows.Scan(&id, &f.Environment, &f.Version); err != nil {
			return nil, fmt.Errorf("reading a migration that failed: %w", err)
		}
		out[id] = append(out[id], f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which migrations failed: %w", err)
	}
	return out, nil
}

// Environments is what put each environment of an application where it is.
func Environments(ctx context.Context, db *sql.DB, applicationID string) ([]EnvironmentFacts, error) {
	rows, err := db.QueryContext(ctx, environmentFacts, applicationID)
	if err != nil {
		return nil, fmt.Errorf("reading what put the environments there: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []EnvironmentFacts{}
	for rows.Next() {
		var (
			f                          = EnvironmentFacts{}
			action, by, failed, failer sql.NullString
			byAgent                    sql.NullBool
			at, failedAt               sql.NullTime
			version                    sql.NullInt64
			waits, question, asker     sql.NullString
			askedAt                    sql.NullTime
		)
		if err := rows.Scan(&f.Name, &action, &by, &byAgent, &at, &version, &failed, &failer, &failedAt,
			&waits, &question, &asker, &askedAt); err != nil {
			return nil, fmt.Errorf("reading what put an environment there: %w", err)
		}
		if action.Valid {
			f.Moved = &Moved{Action: action.String, By: by.String, ByAgent: byAgent.Bool, At: at.Time}
		}
		if version.Valid {
			f.Failed = &FailedMigration{Version: int(version.Int64), Name: failed.String, By: failer.String, At: failedAt.Time}
		}
		if waits.Valid {
			f.Waiting = &WaitingMove{ID: waits.String, Question: question.String, By: asker.String, At: askedAt.Time}
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what put the environments there: %w", err)
	}
	return out, nil
}
