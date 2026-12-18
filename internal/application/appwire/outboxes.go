package appwire

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// outboxes is the application service's view of the webhook sources that
// read an outbox (#3152): the source's record in the platform database, and
// the outbox itself through the live application database toolkit.
type outboxes struct {
	db  *sql.DB
	reg *registry.Registry
}

// outboxConfig is what Waiting reads of a webhook source's stored config:
// its input and the database it reads (whsource.Config's JSON).
type outboxConfig struct {
	Input    string `json:"input"`
	Postgres *struct {
		Connection string `json:"connection"`
		Mode       string `json:"mode"`
		Table      string `json:"table"`
	} `json:"postgres"`
}

// Waiting implements appoutbox.Store: a disabled postgres outbox source on
// connection whose outbox the connection's role cannot read yet.
func (o outboxes) Waiting(ctx context.Context, name, connection string) (table string, waiting bool, err error) {
	var enabled bool
	var raw []byte
	err = o.db.QueryRowContext(ctx, `SELECT enabled, config FROM webhook_sources WHERE name = $1`, name).Scan(&enabled, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading webhook source: %w", err)
	}
	var cfg outboxConfig
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return "", false, fmt.Errorf("reading webhook source config: %w", err)
	}
	p := cfg.Postgres
	if enabled || cfg.Input != "postgres" || p == nil || p.Mode != "outbox" || p.Connection != connection {
		return "", false, nil
	}
	pg := Live(o.reg)
	if pg == nil {
		return "", false, nil
	}
	return p.Table, pg.CheckOutbox(ctx, connection, p.Table) != nil, nil
}

// Enable implements appoutbox.Store: the source is turned on, and each
// replica's postgres listener starts it at its next pass.
func (o outboxes) Enable(ctx context.Context, name string) error {
	if _, err := o.db.ExecContext(ctx, `UPDATE webhook_sources SET enabled = TRUE, updated_at = NOW()
		 WHERE name = $1 AND NOT enabled`, name); err != nil {
		return fmt.Errorf("enabling webhook source: %w", err)
	}
	return nil
}

// runningJob names a run of one of the application's scripts running in
// environment env, which is never the last (#3151): a run of the last names
// "".
func runningJob(db *sql.DB) func(ctx context.Context, applicationID, env string) (string, error) {
	return func(ctx context.Context, applicationID, env string) (string, error) {
		var name string
		err := db.QueryRowContext(ctx, `
			SELECT s.name || ', started ' || to_char(COALESCE(r.started_at, r.created_at) AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') || ' UTC'
			  FROM script_runs r
			  JOIN scripts s ON s.id = r.script_id
			  JOIN application_parts p ON p.kind = 'script' AND p.part_id = r.script_id::text
			 WHERE p.application_id = $1 AND r.status = 'running'
			   AND r.environment = $2
			 ORDER BY r.started_at LIMIT 1`, applicationID, env).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("reading running runs: %w", err)
		}
		return name, nil
	}
}
