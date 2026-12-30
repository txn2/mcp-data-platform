// Package workundo takes back an epic or a work item made a moment ago (#3318,
// #3319). Work is closed or archived and never deleted, so this is only for one
// nothing else has happened to: not changed, not discussed, not waited for, and
// an epic with no work in it.
package workundo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kindCreated is the undo of a new epic or work item.
const kindCreated = "project_work_created"

// Service keeps and takes back what was made.
type Service struct {
	DB       *sql.DB
	Projects linkundo.Projects
	Steps    *undo.Steps
	// Actor is the caller of a request.
	Actor func(ctx context.Context) (project.Actor, bool)
}

// Register names the restore. It is called while the server is put together.
func (s *Service) Register() {
	s.Steps.Register(kindCreated, undo.Route("POST", "/api/v1/portal/projects/{id}/work"), linkundo.MayChange(s.Projects, s.Actor, "changing work"), s.takeBack)
}

type before struct {
	Project string `json:"project"`
}

// Created is the ticket that takes back the epic or work item with a page id,
// which by made in a project. The item is made whatever becomes of the ticket:
// one that cannot be kept is logged, and the answer carries none.
func (s *Service) Created(ctx context.Context, by, projectID, page string) *undo.Ticket {
	if s == nil {
		return nil
	}
	t, err := s.Steps.Keep(ctx, s.DB, undo.Step{Kind: kindCreated, Subject: page, By: by, Before: before{Project: projectID}})
	if err != nil {
		slog.WarnContext(ctx, "a new work item cannot be undone", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

func (s *Service) takeBack(ctx context.Context, _, page string, _ json.RawMessage) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin undo: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	if err := remove(ctx, tx, page); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit undo: %w", err)
	}
	return nil
}

// spare locks new work, and is undo.ErrChanged for work that is gone and for the
// ongoing epic a project is left with since: it keeps one.
func spare(ctx context.Context, tx *sql.Tx, page string) error {
	var projectID string
	var ongoing bool
	err := tx.QueryRowContext(ctx, `SELECT project_id, perpetual FROM project_work WHERE page_id = $1 FOR UPDATE`, page).Scan(&projectID, &ongoing)
	if errors.Is(err, sql.ErrNoRows) {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("lock new work: %w", err)
	}
	if !ongoing {
		return nil
	}
	other, err := worklock.OtherOngoing(ctx, tx, projectID, page)
	if err == nil && !other {
		return undo.ErrChanged
	}
	return err
}

// remove deletes the page with everything it had, when it is as it was made.
func remove(ctx context.Context, tx *sql.Tx, page string) error {
	if err := spare(ctx, tx, page); err != nil {
		return err
	}
	var untouched bool
	if err := tx.QueryRowContext(ctx, untouchedSQL, page).Scan(&untouched); err != nil {
		return fmt.Errorf("read new work: %w", err)
	}
	if !untouched {
		return undo.ErrChanged
	}
	// Marking the page deleted first runs what follows a deleted page.
	for _, q := range []string{
		`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = $1`,
		`DELETE FROM project_events WHERE subject_kind IN ('work_item', 'epic') AND subject_id = $1`,
		`DELETE FROM portal_knowledge_pages WHERE id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, q, page); err != nil {
			return fmt.Errorf("take back new work: %w", err)
		}
	}
	return nil
}

// untouchedSQL reports whether nothing has happened to the page $1 since it was
// made.
const untouchedSQL = `
	SELECT EXISTS (
	    SELECT 1 FROM project_work w JOIN portal_knowledge_pages pg ON pg.id = w.page_id
	     WHERE w.page_id = $1 AND w.version = 1 AND w.archived_at IS NULL AND pg.deleted_at IS NULL AND pg.current_version = 1)
	   AND NOT EXISTS (SELECT 1 FROM portal_threads t WHERE t.knowledge_page_id = $1)
	   AND NOT EXISTS (SELECT 1 FROM project_work i WHERE i.epic_id = $1)
	   AND NOT EXISTS (SELECT 1 FROM project_log_entries e WHERE e.item_id = $1)
	   AND NOT EXISTS (SELECT 1 FROM item_attribute_values v
	                    WHERE v.item_kind = 'knowledge_page' AND v.attribute_id = 'atr_work_blocked_by' AND v.text_value = $1)
	   AND (SELECT COUNT(*) FROM item_attribute_groups g WHERE g.item_kind = 'knowledge_page' AND g.item_id = $1) <= 1`
