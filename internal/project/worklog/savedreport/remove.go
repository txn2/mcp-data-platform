package savedreport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kindRemoved is the undo of deleting a report.
const kindRemoved = "report_removed"

// Removed is the answer to deleting a report.
type Removed struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// deleteSQL deletes a report and answers its row.
const deleteSQL = `
	WITH gone AS (DELETE FROM project_reports WHERE id = $1 AND (owner = $2 OR ($3 AND shared <> '')) RETURNING *)
	SELECT to_jsonb(gone) FROM gone`

// Remove deletes a report: the caller's own, or as an administrator one that is
// shared. Who did can take it back for a few minutes, with its id, so what shows
// it does so again.
func (s *Service) Remove(ctx context.Context, actor project.Actor, id string) (*Removed, error) {
	r, err := s.reader(ctx, actor)
	if err != nil {
		return nil, err
	}
	of, err := s.one(ctx, r, id)
	if err != nil {
		return nil, err
	}
	if !of.CanDelete {
		return nil, notAllowed("only who saved a report deletes it")
	}
	out := &Removed{}
	if err := s.within(ctx, func(tx *sql.Tx) error {
		var row json.RawMessage
		switch err := tx.QueryRowContext(ctx, deleteSQL, id, r.Actor.Email, r.Actor.Admin).Scan(&row); {
		case errors.Is(err, sql.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("delete the report: %w", err)
		}
		if s.steps == nil {
			return nil
		}
		out.Undo, err = s.steps.Keep(ctx, tx, undo.Step{Kind: kindRemoved, Subject: id, By: r.Actor.Email, Before: row})
		return err
	}); err != nil {
		return nil, err
	}
	s.record(ctx, r.Actor, "report_remove", of)
	return out, nil
}

func (s *Service) within(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := s.Entries.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// RegisterUndo names what puts a deleted report back. It is called while the
// server is put together.
func (s *Service) RegisterUndo(steps *undo.Steps, caller func(ctx context.Context) (project.Actor, bool)) {
	s.steps = steps
	steps.Register(kindRemoved, undo.Route("DELETE", "/api/v1/portal/reports/{id}"), func(ctx context.Context, by, _ string, before json.RawMessage) error {
		var was struct{ Owner string }
		if err := json.Unmarshal(before, &was); err != nil {
			return fmt.Errorf("read the deleted report: %w", err)
		}
		if actor, ok := caller(ctx); !ok || (!strings.EqualFold(was.Owner, by) && !actor.Admin) {
			return undo.ErrNotAllowed
		}
		return nil
	}, s.putBack)
}

// putBackSQL inserts a report as it was. Its project may have been deleted
// meanwhile, and its owner may have another report by that name.
const putBackSQL = `
	INSERT INTO project_reports (id, owner, name, look, shared, shared_project, created_at, updated_at)
	SELECT r.id, r.owner, r.name, r.look, r.shared, (SELECT p.id FROM projects p WHERE p.id = r.shared_project), r.created_at, r.updated_at
	  FROM jsonb_populate_record(NULL::project_reports, $1) r`

func (s *Service) putBack(ctx context.Context, _, _ string, before json.RawMessage) error {
	_, err := s.Entries.DB.ExecContext(ctx, putBackSQL, []byte(before))
	var there *pq.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &there) && there.Code == uniqueViolation:
		return undo.ErrChanged
	}
	return fmt.Errorf("put the report back: %w", err)
}
