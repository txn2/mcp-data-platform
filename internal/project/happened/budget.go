package happened

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// BudgetAt is a budget or goal that reached a percentage: the logbook, what it is
// on, a project, an epic or a work item, and the project that is in. Call is what
// belongs together, and Run the run of an automation that used it up, "" for
// anybody else.
type BudgetAt struct {
	Log, Kind, ID, Project string
	Percent                int
	Call, Run              string
}

const reachedSQL = `
	INSERT INTO project_handler_events (handler_id, event, call_id, action, project_id, subject_kind, subject_id, item_id, to_value, run_id)
	SELECT h.handler_id, h.event, $2, '` + projectevent.BudgetReached + `', $1, '` + projectevent.SubjectGroup + `', $3, $4, $5::int::text, $6
	  FROM project_handlers_for($1, ARRAY['` + projectevent.OnBudget + `']) h`

// Reached hands it to the automations that run for it, in tx, the transaction
// that keeps that it was reached. It holds no figure: what the run is told is
// read as its author.
func Reached(ctx context.Context, tx *sql.Tx, b BudgetAt) error {
	item := b.ID
	if b.Kind == attribute.KindProject {
		item = ""
	}
	if _, err := tx.ExecContext(ctx, reachedSQL, b.Project, b.Call, b.Log, item, b.Percent, b.Run); err != nil {
		return fmt.Errorf("tell the automations of a budget: %w", err)
	}
	return nil
}
