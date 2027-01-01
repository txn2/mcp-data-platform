// Package worklock takes the locks of a change of a project and its work, in
// one order (#3584).
package worklock

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
)

// The order of locks. A change of a project or of its work that needs more than
// one takes them in this order, so that two changes wait for each other and
// neither is ended by the database:
//
//  1. the project tree (projectstore's lockTree);
//  2. epics, by their ids (Epics);
//  3. work items, by their ids (Items);
//  4. the project's row (Project). An entry in its history takes a share of
//     it, so it comes after the work the entry is about;
//  5. pages. The page of an epic or a work item is only written under the lock of
//     its work row, so it may be written before the project's row is held.

// Epics locks epics until the transaction ends.
func Epics(ctx context.Context, tx *sql.Tx, ids ...string) error {
	return work(ctx, tx, "epics", ids)
}

// Items locks work items until the transaction ends, after their epics.
func Items(ctx context.Context, tx *sql.Tx, ids ...string) error {
	return work(ctx, tx, "work items", ids)
}

func work(ctx context.Context, tx *sql.Tx, what string, ids []string) error {
	if _, err := tx.ExecContext(ctx, `SELECT page_id FROM project_work WHERE page_id = ANY($1) ORDER BY page_id FOR UPDATE`, pq.Array(ids)); err != nil {
		return fmt.Errorf("lock %s: %w", what, err)
	}
	return nil
}

// Dates locks the epic or work item page and reads the two dates it has now, each
// "" for none, by the attributes they are held in.
func Dates(ctx context.Context, tx *sql.Tx, page, startAttr, dueAttr string) (start, due string, err error) {
	if err := work(ctx, tx, "dates", []string{page}); err != nil {
		return "", "", err
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(text_value) FILTER (WHERE attribute_id = $2), ''), COALESCE(MAX(text_value) FILTER (WHERE attribute_id = $3), '')
		  FROM item_attribute_values WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id IN ($2, $3)`, page, startAttr, dueAttr).Scan(&start, &due); err != nil {
		return "", "", fmt.Errorf("read dates: %w", err)
	}
	return start, due, nil
}

// Project locks the row of a project, for a decision about all of its epics.
func Project(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
		return fmt.Errorf("lock project: %w", err)
	}
	return nil
}

// OtherOngoing reports whether the project has an active ongoing epic besides
// epic, read under the project's lock: two changes that each end one of two
// cannot both be told that the other stays.
func OtherOngoing(ctx context.Context, tx *sql.Tx, project, epic string) (bool, error) {
	if err := Project(ctx, tx, project); err != nil {
		return false, err
	}
	var is bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM project_work w JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
		                 LEFT JOIN item_attribute_values s ON s.item_kind = 'knowledge_page' AND s.item_id = w.page_id
		                      AND s.attribute_id = 'atr_epic_status' AND s.position = 0
		                WHERE w.project_id = $1 AND w.kind = 'epic' AND w.perpetual AND w.page_id <> $2
		                  AND COALESCE(s.text_value, 'ato_epic_active') = 'ato_epic_active')`, project, epic).Scan(&is); err != nil {
		return false, fmt.Errorf("read ongoing epics: %w", err)
	}
	return is, nil
}
