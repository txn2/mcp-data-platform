// Package projectrun starts an automation for what happens in a project (#3740).
//
// A change writes what happened, once for each handler that runs for it, in its
// own transaction (project_handler_events). A pass takes what one call did and
// starts one run for all of it, in a transaction that also removes what it took,
// so two replicas start one run and a change is saved without waiting for either.
//
// The run is its script's author's: what they may not read is not told
// (happened.Reader). The handler is somebody's who leads the project or is an
// administrator, which is asked again for each run.
package projectrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
)

// Handler runs a script for what happens in one project, in it and the projects
// under it, or, with no project, in every project.
type Handler struct {
	ID, ScriptID string
	// Project is the project's id, "" for every project, and ProjectName what it
	// is called.
	Project, ProjectName string
	SubProjects          bool
	// Events is what it runs for, of projectevent.On, and OnlyWhen what a change
	// has to meet, all of them.
	Events      []string
	OnlyWhen    []happened.Condition
	Environment string
	Enabled     bool
	// SetBy is who added it, turned it on or changed it last, and SetRoles the
	// roles they had then. Their right to have it is asked again for each run.
	SetBy    string
	SetRoles []string
	// Stopped is why it was turned off when that right was gone, "" for one that
	// a person turned off.
	Stopped string
	// NotRun is the events it started no run for, nil for none.
	NotRun *NotRun
	// Last is the last run it started, nil for none that is kept.
	Last                 *Started
	CreatedBy, UpdatedBy string
	CreatedAt, UpdatedAt time.Time
}

// NotRun is events a handler started no run for: how many, the last one and why.
// The reason is the platform's own sentence and holds nothing of an event.
type NotRun struct {
	Count  int       `json:"count" example:"2"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason" example:"the script is disabled"`

	why string
}

// OfScript is a reason that says something of the script or its author, which is
// for who reads the script's page.
func (n *NotRun) OfScript() bool { return n.why == whyScript || n.why == whyAccess }

// Started is a run a handler started.
type Started struct {
	RunID string    `json:"run_id" example:"sr_5d21a7"`
	At    time.Time `json:"at"`
}

// Store keeps the handlers.
type Store struct{ DB *sql.DB }

const (
	handlerColumns = `h.id, h.script_id, COALESCE(h.project_id, ''), COALESCE(p.name, ''), h.sub_projects, h.events, h.only_when, h.environment, h.enabled,
	h.set_by, h.set_roles, h.stopped, h.not_run_count, h.not_run_at, h.not_run_reason, h.not_run_why, h.created_by, h.updated_by, h.created_at, h.updated_at,
	COALESCE(l.run_id, ''), l.started_at`
	handlerSelect = `SELECT ` + handlerColumns + handlerFrom
	handlerFrom   = `
	  FROM script_project_handlers h LEFT JOIN projects p ON p.id = h.project_id
	  LEFT JOIN LATERAL (SELECT r.run_id, r.started_at FROM script_project_runs r WHERE r.handler_id = h.id ORDER BY r.started_at DESC LIMIT 1) l ON TRUE`

	addSQL = `INSERT INTO script_project_handlers (script_id, project_id, sub_projects, events, only_when, environment, enabled, set_by, set_roles, created_by, updated_by)
	VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, $7, $8, $9, $8, $8) RETURNING id`
	// allowed is what a change by somebody who may have the handler does beside
	// what they change: it is theirs from now on, and why it was stopped or did
	// not run is over.
	allowed   = `set_by = $2, set_roles = $3, updated_by = $2, updated_at = NOW(), stopped = '', not_run_count = 0, not_run_at = NULL, not_run_why = '', not_run_reason = ''`
	changeSQL = `UPDATE script_project_handlers SET ` + allowed + `,
	       project_id = NULLIF($4, ''), sub_projects = $5, events = $6, only_when = $7, environment = $8, enabled = $9
	 WHERE id = $1`
	enableSQL = `UPDATE script_project_handlers SET ` + allowed + `, enabled = TRUE WHERE id = $1`
	// A handler that somebody turns off keeps whose it is.
	disableSQL = `UPDATE script_project_handlers SET enabled = FALSE, stopped = '', updated_by = $2, updated_at = NOW() WHERE id = $1`
	moveSQL    = `UPDATE script_project_handlers SET environment = $2, updated_by = $3, updated_at = NOW() WHERE id = $1`
	deleteSQL  = `DELETE FROM script_project_handlers WHERE id = $1`
)

func scanHandler(scan func(dest ...any) error, more ...any) (Handler, error) {
	var h Handler
	var only []byte
	var missed NotRun
	var missedAt, lastAt sql.NullTime
	var last Started
	if err := scan(append([]any{
		&h.ID, &h.ScriptID, &h.Project, &h.ProjectName, &h.SubProjects, pq.Array(&h.Events), &only, &h.Environment, &h.Enabled,
		&h.SetBy, pq.Array(&h.SetRoles), &h.Stopped, &missed.Count, &missedAt, &missed.Reason, &missed.why, &h.CreatedBy, &h.UpdatedBy, &h.CreatedAt, &h.UpdatedAt,
		&last.RunID, &lastAt,
	}, more...)...); err != nil {
		return Handler{}, fmt.Errorf("reading a project handler: %w", err)
	}
	if err := json.Unmarshal(only, &h.OnlyWhen); err != nil {
		return Handler{}, fmt.Errorf("reading when a project handler runs: %w", err)
	}
	if missed.Count > 0 {
		missed.At, h.NotRun = missedAt.Time, &missed
	}
	if last.RunID != "" {
		last.At, h.Last = lastAt.Time, &last
	}
	return h, nil
}

// Handler is one handler, scriptevents.ErrHandlerNotFound for none.
func (s *Store) Handler(ctx context.Context, id string) (*Handler, error) {
	h, err := scanHandler(s.DB.QueryRowContext(ctx, handlerSelect+` WHERE h.id = $1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, scriptevents.ErrHandlerNotFound
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// Count is how many a script has.
func (s *Store) Count(ctx context.Context, scriptID string) (int, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM script_project_handlers WHERE script_id = $1`, scriptID).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting project handlers: %w", err)
	}
	return n, nil
}

// ErrNoProject is a project that does not exist.
var ErrNoProject = errors.New("no such project")

// foreignKeyViolation is a row that names one that is not there.
const foreignKeyViolation = "23503"

func noProject(err error) error {
	if e, ok := errors.AsType[*pq.Error](err); ok && e.Code == foreignKeyViolation {
		return ErrNoProject
	}
	return err
}

// Add keeps a new handler and answers it.
func (s *Store) Add(ctx context.Context, h *Handler) (*Handler, error) {
	only, err := json.Marshal(conditions(h.OnlyWhen))
	if err != nil {
		return nil, fmt.Errorf("encoding when a project handler runs: %w", err)
	}
	var id string
	if err := s.DB.QueryRowContext(ctx, addSQL, h.ScriptID, h.Project, h.SubProjects, pq.Array(h.Events), only, h.Environment, h.Enabled,
		h.SetBy, pq.Array(roles(h.SetRoles))).Scan(&id); err != nil {
		return nil, fmt.Errorf("adding a project handler: %w", noProject(err))
	}
	return s.Handler(ctx, id)
}

func conditions(list []happened.Condition) []happened.Condition {
	return append([]happened.Condition{}, list...)
}

func roles(list []string) []string { return append([]string{}, list...) }

// Change sets what h runs for, where and whether it is on, as h.SetBy's.
func (s *Store) Change(ctx context.Context, h *Handler) error {
	only, err := json.Marshal(conditions(h.OnlyWhen))
	if err != nil {
		return fmt.Errorf("encoding when a project handler runs: %w", err)
	}
	return s.write(ctx, changeSQL, h.ID, h.SetBy, pq.Array(roles(h.SetRoles)), h.Project, h.SubProjects, pq.Array(h.Events), only, h.Environment, h.Enabled)
}

// Enable turns a handler on, as who's.
func (s *Store) Enable(ctx context.Context, id, who string, held []string) error {
	return s.write(ctx, enableSQL, id, who, pq.Array(roles(held)))
}

// Disable turns a handler off. What happened before and started no run yet
// starts none.
func (s *Store) Disable(ctx context.Context, id, who string) error {
	return s.write(ctx, disableSQL, id, who)
}

// Move sets the application's environment a handler's runs execute in.
func (s *Store) Move(ctx context.Context, id, environment, who string) error {
	return s.write(ctx, moveSQL, id, environment, who)
}

// Delete removes a handler. The runs it started keep what they were told.
func (s *Store) Delete(ctx context.Context, id string) error { return s.write(ctx, deleteSQL, id) }

func (s *Store) write(ctx context.Context, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("changing a project handler: %w", noProject(err))
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return scriptevents.ErrHandlerNotFound
	}
	return nil
}
