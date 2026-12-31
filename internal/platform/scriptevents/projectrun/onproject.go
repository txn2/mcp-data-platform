package projectrun

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// OnProject is a handler as a project's page has it.
type OnProject struct {
	Handler
	// Script is what the script is called, and Owner whose it is.
	Script, Owner string
	// Runs is how many of the runs that are kept it started: for the project a
	// handler is of all of them, for one under it those that were about that one.
	Runs    int
	LastRun *LastRun
}

// LastRun is the newest of them. Error is the run's whole error, for who may read
// it to be told what of it.
type LastRun struct {
	ID, Status, Trigger, Cause, Error string
	At                                time.Time
}

const onProjectSQL = `WITH RECURSIVE up(id, parent_id, depth) AS (
	SELECT id, parent_id, 0 FROM projects WHERE id = $1
	UNION ALL SELECT p.id, p.parent_id, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16
)
SELECT ` + handlerColumns + `, COALESCE(NULLIF(s.display_name, ''), s.name), s.owner_email, n.runs,
       COALESCE(z.id, ''), COALESCE(z.status, ''), COALESCE(z.trigger_kind, ''), COALESCE(z.failure_cause, ''), COALESCE(z.error, ''), z.at` + handlerFrom + `
  JOIN scripts s ON s.id = h.script_id
  LEFT JOIN LATERAL (SELECT COUNT(DISTINCT r.run_id) AS runs FROM script_project_runs r
                      WHERE r.handler_id = h.id AND (h.project_id = $1 OR r.project_id = $1)) n ON TRUE
  LEFT JOIN LATERAL (SELECT q.id, q.status, q.trigger_kind, q.failure_cause, q.error, COALESCE(q.finished_at, q.started_at, q.created_at) AS at
                       FROM script_project_runs r JOIN script_runs q ON q.id = r.run_id
                      WHERE r.handler_id = h.id AND (h.project_id = $1 OR r.project_id = $1) ORDER BY r.started_at DESC LIMIT 1) z ON TRUE
 WHERE h.project_id IS NULL OR h.project_id = $1 OR (h.sub_projects AND h.project_id IN (SELECT id FROM up))
 ORDER BY lower(COALESCE(NULLIF(s.display_name, ''), s.name)), h.created_at, h.id`

// OnProject is the handlers that run for what happens in a project: its own, of
// the projects above it those that run for the ones under them, and those that
// run for every project.
func (s *Store) OnProject(ctx context.Context, project string) ([]OnProject, error) {
	const reading = "listing what a project starts: %w"
	rows, err := s.DB.QueryContext(ctx, onProjectSQL, project)
	if err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	defer func() { _ = rows.Close() }()
	out := []OnProject{}
	for rows.Next() {
		var o OnProject
		var last LastRun
		var at sql.NullTime
		if o.Handler, err = scanHandler(rows.Scan, &o.Script, &o.Owner, &o.Runs, &last.ID, &last.Status, &last.Trigger, &last.Cause, &last.Error, &at); err != nil {
			return nil, err
		}
		if last.ID != "" {
			last.At, o.LastRun = at.Time.UTC(), &last
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(reading, err)
	}
	return out, nil
}
