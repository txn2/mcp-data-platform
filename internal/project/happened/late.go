package happened

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Late keeps which epics and work items are late, and hands each that became so
// to the automations that run for it (#3740). One replica does it at a time. An
// item is late once, until it is closed or has a date to come.
type Late struct {
	DB *sql.DB
	// Today is the day it is where the deployment is.
	Today func() time.Time
}

// lateSQL keeps what is late on the day $1, an open work item and an open epic
// whose day has passed, and hands what was not late before to its automations.
const lateSQL = `
	WITH late AS (
		SELECT w.page_id AS item, w.kind, w.project_id AS project, v.text_value AS due
		  FROM item_attribute_values v
		  JOIN project_work w ON w.page_id = v.item_id AND w.archived_at IS NULL
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
		  LEFT JOIN item_attribute_values st ON st.item_kind = 'knowledge_page' AND st.item_id = w.page_id AND st.position = 0 AND st.attribute_id = '` + worksql.State + `'
		  LEFT JOIN item_attribute_values es ON es.item_kind = 'knowledge_page' AND es.item_id = w.page_id AND es.position = 0 AND es.attribute_id = '` + worksql.EpicStatus + `'
		 WHERE v.item_kind = 'knowledge_page' AND v.position = 0 AND v.attribute_id IN ('` + worksql.Due + `', '` + worksql.EpicDue + `')
		   AND v.text_value <> '' AND v.text_value < $1
		   AND COALESCE(st.text_value, '') <> '` + worksql.Closed + `' AND COALESCE(es.text_value, '') NOT IN ('` + worksql.EpicClosed + `', '` + worksql.EpicArchived + `')
	), gone AS (
		DELETE FROM project_work_late l WHERE NOT EXISTS (SELECT 1 FROM late WHERE late.item = l.item_id)
	), new AS (
		INSERT INTO project_work_late (item_id) SELECT item FROM late ON CONFLICT (item_id) DO NOTHING RETURNING item_id
	)
	INSERT INTO project_handler_events (handler_id, event, call_id, action, project_id, subject_kind, subject_id, item_id, to_value)
	SELECT h.handler_id, h.event, 'late' || pg_current_xact_id()::text, '` + projectevent.BecameLate + `', late.project, late.kind, late.item, late.item, late.due
	  FROM new JOIN late ON late.item = new.item_id CROSS JOIN LATERAL project_handlers_for(late.project, ARRAY['` + projectevent.OnLate + `']) h
	 ORDER BY late.project, late.item`

// Pass looks once.
func (l *Late) Pass(ctx context.Context) error {
	const looking = "look for late work: %w"
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(looking, err)
	}
	defer func() { _ = tx.Rollback() }()
	var mine bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('project_work_late'))`).Scan(&mine); err != nil {
		return fmt.Errorf(looking, err)
	}
	if !mine {
		return nil
	}
	if _, err := tx.ExecContext(ctx, lateSQL, l.Today().Format(time.DateOnly)); err != nil {
		return fmt.Errorf(looking, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf(looking, err)
	}
	return nil
}
