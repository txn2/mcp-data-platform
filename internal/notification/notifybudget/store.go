package notifybudget

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// gatherSQL moves what changed to what is looked at: the item itself, the epic
// it is in, its project and the projects above it, each that has a budget or that
// somebody was told of. Two replicas share the changes between them. What runs of
// automations changed and nobody else is one of those runs' (#3740).
const gatherSQL = `
WITH RECURSIVE taken AS (
	DELETE FROM project_budget_changes WHERE id = ANY(ARRAY(
		SELECT id FROM project_budget_changes ORDER BY id LIMIT 20000 FOR UPDATE SKIP LOCKED))
	RETURNING log_id, item_kind, item_id, changed_at, run_id
), up (log_id, kind, id, first_at, last_at, run_id, depth) AS (
	SELECT log_id, item_kind, item_id, MIN(changed_at), MAX(changed_at), CASE WHEN bool_and(run_id <> '') THEN MAX(run_id) ELSE '' END, 0 FROM taken GROUP BY log_id, item_kind, item_id
	UNION ALL
	SELECT up.log_id, n.kind, n.id, up.first_at, up.last_at, up.run_id, up.depth + 1
	  FROM up CROSS JOIN LATERAL (
	       SELECT 'epic', w.epic_id FROM project_work w WHERE up.kind = 'work_item' AND w.page_id = up.id AND w.epic_id IS NOT NULL
	       UNION ALL SELECT 'project', w.project_id FROM project_work w WHERE up.kind = 'epic' AND w.page_id = up.id
	       UNION ALL SELECT 'project', w.project_id FROM project_work w WHERE up.kind = 'work_item' AND w.page_id = up.id AND w.epic_id IS NULL
	       UNION ALL SELECT 'project', p.parent_id FROM projects p WHERE up.kind = 'project' AND p.id = up.id AND p.parent_id IS NOT NULL) n (kind, id)
	 WHERE up.depth < 20
)
INSERT INTO project_budget_due (log_id, item_id, item_kind, first_at, last_at, run_id)
SELECT up.log_id, up.id, up.kind, MIN(up.first_at), MAX(up.last_at), CASE WHEN bool_and(up.run_id <> '') THEN MAX(up.run_id) ELSE '' END
  FROM up JOIN project_logs l ON l.group_id = up.log_id
 WHERE EXISTS (SELECT 1 FROM item_attribute_values v WHERE v.item_kind = up.kind AND v.item_id = up.id AND v.attribute_id = l.budget_attribute)
    OR EXISTS (SELECT 1 FROM project_budget_told t WHERE t.log_id = up.log_id AND t.item_id = up.id)
 GROUP BY up.log_id, up.id, up.kind
 ORDER BY up.log_id, up.id
ON CONFLICT (log_id, item_id) DO UPDATE
   SET first_at = LEAST(project_budget_due.first_at, EXCLUDED.first_at), last_at = GREATEST(project_budget_due.last_at, EXCLUDED.last_at),
       run_id = CASE WHEN project_budget_due.run_id = '' THEN '' ELSE EXCLUDED.run_id END`

// dueSQL is what has not changed for ten seconds, so that an import is looked at
// once, at its end, and what has been changing for ten minutes. xmin is the
// transaction that wrote a row last: another one for each change that is gathered,
// whatever its time.
const dueSQL = `
SELECT log_id, item_kind, item_id, xmin::text, run_id FROM project_budget_due
 WHERE last_at < NOW() - INTERVAL '10 seconds' OR first_at < NOW() - INTERVAL '10 minutes'
 ORDER BY log_id, item_kind, last_at LIMIT 500`

// finish keeps what became of a budget, once: the replica that takes it off the
// list does. Nothing is kept of one that a change was gathered for since it was
// read, which is looked at again.
func (t *Teller) finish(ctx context.Context, d due, keep func(*sql.Tx) error) error {
	tx, err := t.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin to tell of a budget: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	taken, err := one(tx.ExecContext(ctx, `DELETE FROM project_budget_due WHERE log_id = $1 AND item_id = $2 AND xmin::text = $3`, d.log, d.id, d.written))
	if err != nil {
		return fmt.Errorf("take a budget off the list: %w", err)
	}
	if !taken {
		return nil
	}
	if err := keep(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("keep what people are told of a budget: %w", err)
	}
	return nil
}

func one(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count what changed: %w", err)
	}
	return n == 1, nil
}

// forget takes back what people were told of a budget: it is gone, or less is
// recorded than any percentage of it.
func forget(ctx context.Context, tx *sql.Tx, d due) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_budget_told WHERE log_id = $1 AND item_id = $2`, d.log, d.id); err != nil {
		return fmt.Errorf("forget what people were told of a budget: %w", err)
	}
	return nil
}

// lower takes back what people were told of another budget, and brings down what
// is not reached any more to percent, which is.
func lower(ctx context.Context, tx *sql.Tx, b *budget) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_budget_told WHERE log_id = $1 AND item_id = $2
		AND (attribute_id, budget, currency) IS DISTINCT FROM ($3::text, $4::numeric, $5::text)`, b.log, b.id, b.book.Budget.Of.ID, b.st.Of, b.st.Currency); err != nil {
		return fmt.Errorf("forget what people were told of another budget: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE project_budget_told SET percent = $3 WHERE log_id = $1 AND item_id = $2
		AND percent > $3 AND percent * budget > 100 * $4::numeric`, b.log, b.id, b.percent, b.st.Used); err != nil {
		return fmt.Errorf("bring down what people were told of a budget: %w", err)
	}
	return nil
}

// told is who was told of as much of a budget, or of more.
func (t *Teller) told(ctx context.Context, b *budget) (map[string]bool, error) {
	out := map[string]bool{}
	err := worklog.Reading{DB: t.DB, What: "who was told of a budget"}.Each(ctx, `SELECT person FROM project_budget_told
		WHERE log_id = $1 AND item_id = $2 AND attribute_id = $3 AND budget = $4::numeric AND currency = $5 AND percent >= $6`,
		func(scan func(dest ...any) error) error {
			var person string
			err := scan(&person)
			out[person] = true
			return err
		}, b.log, b.id, b.book.Budget.Of.ID, b.st.Of, b.st.Currency, b.percent)
	return out, err
}

// claim keeps that a person is told, and reports whether they were not before.
func claim(ctx context.Context, tx *sql.Tx, b *budget, person string, percent int) (bool, error) {
	claimed, err := one(tx.ExecContext(ctx, `INSERT INTO project_budget_told (log_id, item_id, person, percent, attribute_id, budget, currency)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7)
		ON CONFLICT (log_id, item_id, person) DO UPDATE SET percent = EXCLUDED.percent, told_at = NOW()
		 WHERE project_budget_told.percent < EXCLUDED.percent`,
		b.log, b.id, person, percent, b.book.Budget.Of.ID, b.st.Of, b.st.Currency))
	if err != nil {
		return false, fmt.Errorf("keep whom a budget was told to: %w", err)
	}
	return claimed, nil
}

// automations is who project_budget_told says was told when the automations of
// the project were (#3740): what they are told of a budget is told once, taken
// back and told again as it is to a person.
const automations = ""

// tellAutomations hands a percentage that was reached to the automations that run
// for it, once. One that people were told of before the automations ever were is
// kept as told: it was reached under the release before.
func (p *pass) tellAutomations(ctx context.Context, tx *sql.Tx, b *budget) error {
	var before bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM project_budget_told WHERE log_id = $1 AND item_id = $2 AND percent >= $3)`,
		b.log, b.id, b.percent).Scan(&before); err != nil {
		return fmt.Errorf("read who was told of a budget: %w", err)
	}
	claimed, err := claim(ctx, tx, b, automations, b.percent)
	if err != nil || !claimed || before {
		return err
	}
	return happened.Reached(ctx, tx, happened.BudgetAt{Log: b.log, Kind: b.kind, ID: b.id, Project: b.st.Place.Project, Percent: b.percent, Call: p.call, Run: b.run})
}
