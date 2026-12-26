package workarchive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kindArchived is the undo of archiving work items, however many (#3318).
const kindArchived = "project_work_archived"

// Undo keeps which work items a change archived and takes them out again, each
// to the place it had.
type Undo struct {
	Steps *undo.Steps
	// Actor is the caller of a request.
	Actor func(ctx context.Context) (project.Actor, bool)
}

// Register names the restore of s. It is called while the server is put
// together.
func (u *Undo) Register(s *Service) {
	u.Steps.Register(kindArchived, undo.Route("POST", "/api/v1/portal/projects/{id}/work-archive"), func(ctx context.Context, _, projectID string, _ json.RawMessage) error {
		return s.mayTakeBack(ctx, u.Actor, projectID)
	}, func(ctx context.Context, by, _ string, before json.RawMessage) error {
		return s.takeBack(ctx, by, before)
	})
}

// archivedItems is the items of a step and the version archiving gave each.
type archivedItems struct {
	IDs      []string `json:"ids"`
	Versions []int64  `json:"versions"`
}

// keep keeps the items a change archived, all of one project, and puts the
// ticket in kept: there is none when they are of several.
func (u *Undo) keep(ctx context.Context, tx *sql.Tx, by string, list []marked, kept **undo.Ticket) (err error) {
	if u == nil || len(list) == 0 {
		return nil
	}
	var was archivedItems
	for _, m := range list {
		if m.project != list[0].project {
			return nil
		}
		was.IDs, was.Versions = append(was.IDs, m.id), append(was.Versions, int64(m.version))
	}
	*kept, err = u.Steps.Keep(ctx, tx, undo.Step{Kind: kindArchived, Subject: list[0].project, By: by, Before: was})
	return err
}

// mayTakeBack lets the caller who leads the project now.
func (s *Service) mayTakeBack(ctx context.Context, caller func(context.Context) (project.Actor, bool), projectID string) error {
	actor, ok := caller(ctx)
	if !ok {
		return undo.ErrNotAllowed
	}
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return err
	}
	if w.LeadOf(projectID, restoring) != nil {
		return undo.ErrNotAllowed
	}
	return nil
}

// takeBack takes a step's items out of the archive for by: all of them, or none
// when one was changed since.
func (s *Service) takeBack(ctx context.Context, by string, before json.RawMessage) error {
	var was archivedItems
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("read what was archived: %w", err)
	}
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if err := lockArchived(ctx, tx, was.IDs); err != nil {
			return nil, err
		}
		list, err := mark(ctx, tx, takeBackSQL, pq.Array(was.IDs), pq.Array(was.Versions), by)
		if err == nil && len(list) != len(was.IDs) {
			err = undo.ErrChanged
		}
		return events(restoring, by, list), err
	})
}

// takeBackSQL takes the items $1 out of the archive, each still at its version
// in $2, for $3. One archived from Backlog stays when its epic no longer takes
// work.
const takeBackSQL = `
	UPDATE project_work u
	   SET archived_at = NULL, archived_by = '', archived_closed = FALSE, version = u.version + 1,
	       changed_by = $3, changed_action = 'work_restored', changed_to = '', changed_at = NOW()
	  FROM unnest($1::text[], $2::bigint[]) AS k(id, version)
	 WHERE u.page_id = k.id AND u.version = k.version AND u.archived_at IS NOT NULL
	   AND (u.archived_closed OR NOT EXISTS (
	        SELECT 1 FROM item_attribute_values es WHERE es.item_kind = 'knowledge_page' AND es.item_id = u.epic_id
	           AND es.attribute_id = 'atr_epic_status' AND es.position = 0 AND es.text_value IN ('ato_epic_closed', 'ato_epic_archived')))
	RETURNING u.page_id, u.project_id, u.version`
