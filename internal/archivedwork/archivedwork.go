// Package archivedwork refuses a change to what hangs on an archived work item
// (#3575): its discussion and its attributes, whose stores know nothing of a
// project's work. The item's own state, text and dates are refused by the
// service that changes them.
package archivedwork

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrArchived refuses the change, and says what makes it possible.
var ErrArchived = errors.New("this work item is archived, so it can only be read; a Lead of its project restores it first")

// Querier is a transaction or a database.
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Page refuses a change to what hangs on the knowledge page pageID when that
// page is an archived work item. Any other id, "" included, passes.
func Page(ctx context.Context, q Querier, pageID string) error {
	if pageID == "" {
		return nil
	}
	return refuse(q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM project_work WHERE page_id = $1 AND archived_at IS NOT NULL)`, pageID))
}

// Thread refuses a change to the discussion thread threadID when it is on an
// archived work item.
func Thread(ctx context.Context, q Querier, threadID string) error {
	return refuse(q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM portal_threads t JOIN project_work w ON w.page_id = t.knowledge_page_id
		                WHERE t.id = $1 AND w.archived_at IS NOT NULL)`, threadID))
}

func refuse(row *sql.Row) error {
	var archived bool
	if err := row.Scan(&archived); err != nil {
		return fmt.Errorf("reading whether the work item is archived: %w", err)
	}
	if archived {
		return ErrArchived
	}
	return nil
}
