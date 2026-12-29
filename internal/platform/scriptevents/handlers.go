package scriptevents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// ErrHandlerNotFound is a webhook handler that does not exist.
var ErrHandlerNotFound = errors.New("no such webhook handler")

// ErrHandlerTaken is a webhook handler moved onto an environment where the
// script already has a handler for its source (#3255).
var ErrHandlerTaken = errors.New("the script already has a webhook handler for that source in that environment")

// pgUniqueViolation is PostgreSQL's unique_violation.
const pgUniqueViolation = "23505"

// Handler is one webhook handler (#2434): each event the source stores
// enqueues one run of the script while it is enabled.
type Handler struct {
	ID       string `json:"id"`
	ScriptID string `json:"script_id"`
	Source   string `json:"event_source"`
	Enabled  bool   `json:"enabled"`
	// Environment is the application environment its runs execute in,
	// empty for the last (#2696).
	Environment string    `json:"environment,omitempty"`
	CreatedBy   string    `json:"created_by"`
	UpdatedBy   string    `json:"updated_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// NotRun is the events it could not start a run for since the last run
	// it did start, nil for none (#3193).
	NotRun *NotRun `json:"events_not_run,omitempty"`
}

// HandlerFilter selects webhook handlers. A nil ScriptIDs matches every
// script and an empty one none; an empty Source matches every source.
type HandlerFilter struct {
	ScriptIDs []string
	Source    string
}

const handlerColumns = `id, script_id, source, enabled, created_by, updated_by, created_at, updated_at, environment,
	not_run_count, not_run_event, not_run_received_at, not_run_reason`

func scanHandler(row interface{ Scan(...any) error }, extra ...any) (Handler, error) {
	var (
		h  Handler
		n  NotRun
		at sql.NullTime
	)
	err := row.Scan(append([]any{
		&h.ID, &h.ScriptID, &h.Source, &h.Enabled, &h.CreatedBy, &h.UpdatedBy, &h.CreatedAt, &h.UpdatedAt, &h.Environment,
		&n.Count, &n.EventID, &at, &n.Reason,
	}, extra...)...)
	if n.Count > 0 {
		n.ReceivedAt = at.Time
		h.NotRun = &n
	}
	return h, err
}

// NewHandler is a binding of a script to a source.
type NewHandler struct {
	ScriptID, Source string
	// Environment is "" for the last one, or a script in no application.
	Environment string
	Actor       string
	// Enabled turns the handler on or off: nil leaves one that is there as it
	// is, and a new one is on (#3688).
	Enabled *bool
}

// AddHandler binds a script to a source in an environment, or answers the
// handler that already binds it there (#3255). created reports a new handler.
func (s *PostgresStore) AddHandler(ctx context.Context, n NewHandler) (h Handler, created bool, err error) {
	row := s.db.QueryRowContext(ctx, `
		INSERT INTO script_webhook_handlers (script_id, source, environment, created_by, updated_by, enabled)
		VALUES ($1, $2, $3, $4, $4, COALESCE($5, TRUE))
		ON CONFLICT (script_id, source, environment) DO UPDATE
		   SET enabled = COALESCE($5, script_webhook_handlers.enabled), updated_by = EXCLUDED.updated_by, updated_at = NOW()
		RETURNING `+handlerColumns+`, (xmax = 0)`, n.ScriptID, n.Source, n.Environment, n.Actor, n.Enabled)
	h, err = scanHandler(row, &created)
	if err != nil {
		return Handler{}, false, fmt.Errorf("binding script %s to webhook source %s: %w", n.ScriptID, n.Source, err)
	}
	return h, created, nil
}

// HandlerByID returns one webhook handler.
func (s *PostgresStore) HandlerByID(ctx context.Context, id string) (Handler, error) {
	h, err := scanHandler(s.db.QueryRowContext(ctx, `SELECT `+handlerColumns+` FROM script_webhook_handlers WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Handler{}, ErrHandlerNotFound
	}
	if err != nil {
		return Handler{}, fmt.Errorf("reading webhook handler %s: %w", id, err)
	}
	return h, nil
}

// Handlers lists the webhook handlers a filter matches, by source.
func (s *PostgresStore) Handlers(ctx context.Context, filter HandlerFilter) ([]Handler, error) {
	var ids any
	if filter.ScriptIDs != nil {
		ids = pq.Array(filter.ScriptIDs)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+handlerColumns+` FROM script_webhook_handlers
		 WHERE ($1::uuid[] IS NULL OR script_id = ANY($1::uuid[]))
		   AND ($2::text = '' OR source = $2::text)
		 ORDER BY source, created_at`, ids, filter.Source)
	if err != nil {
		return nil, fmt.Errorf("listing webhook handlers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Handler{}
	for rows.Next() {
		h, err := scanHandler(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning a webhook handler: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing webhook handlers: %w", err)
	}
	return out, nil
}

// EnableHandler turns one webhook handler on or off.
func (s *PostgresStore) EnableHandler(ctx context.Context, id string, enabled bool, actor string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE script_webhook_handlers
		   SET enabled = $2, updated_by = $3, updated_at = NOW() WHERE id = $1`, id, enabled, actor)
	if err != nil {
		return fmt.Errorf("changing webhook handler %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrHandlerNotFound
	}
	return nil
}

// DeleteHandler removes one webhook handler. The runs its events made keep
// their source and event.
func (s *PostgresStore) DeleteHandler(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM script_webhook_handlers WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("deleting webhook handler %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrHandlerNotFound
	}
	return nil
}

// SetHandlerEnvironment changes the environment a webhook handler's runs
// execute in (#2696), refused with ErrHandlerTaken where the script already
// has a handler for the source (#3255). enabled turns it on or off with the
// move; nil leaves it.
func (s *PostgresStore) SetHandlerEnvironment(ctx context.Context, id, env, actor string, enabled *bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE script_webhook_handlers
		   SET environment = $2, updated_by = $3, enabled = COALESCE($4, enabled), updated_at = NOW() WHERE id = $1`, id, env, actor, enabled)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && string(pqErr.Code) == pgUniqueViolation {
		return ErrHandlerTaken
	}
	if err != nil {
		return fmt.Errorf("setting webhook handler environment: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrHandlerNotFound
	}
	return nil
}
