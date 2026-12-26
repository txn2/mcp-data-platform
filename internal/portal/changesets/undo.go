package changesets

import (
	"context"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// Revert undoes a changeset through the stores that wrote it.
type Revert func(ctx context.Context, cs *knowledge.Changeset, by string) (*knowledge.RollbackResult, error)

// Changesets reads a changeset as the rollback takes it.
type Changesets interface {
	GetChangeset(ctx context.Context, id string) (*knowledge.Changeset, error)
}

// undoable says why a change cannot be undone, nil when it can.
func (s *Store) undoable(ctx context.Context, who Reader, id string) error {
	one, err := s.One(ctx, who, id)
	switch {
	case err != nil:
		return err
	case one.Undone != nil:
		return knowledge.ErrChangesetAlreadyRolledBack
	case one.Block != nil:
		return &BlockedError{*one.Block}
	}
	return nil
}

// keepWhy keeps the reason of an undo, for the change and for whoever reviews
// its insights again.
func keepWhy(ctx context.Context, db sharedtx.DB, id, reason string, back []string) error {
	if _, err := db.ExecContext(ctx, `UPDATE knowledge_changesets SET rolled_back_reason = $2 WHERE id = $1`, id, reason); err != nil {
		return fmt.Errorf("keeping why a change was undone: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE memory_records SET metadata = metadata || jsonb_build_object('review_notes', $2::text) WHERE id = ANY($1)`,
		pq.Array(back), reason); err != nil {
		return fmt.Errorf("telling the next reviewer why: %w", err)
	}
	return nil
}

// Undo puts back what a change replaced, sends its insights back to review
// with the reason, and answers which went.
func (c Config) Undo(ctx context.Context, who Reader, id, reason string) ([]string, error) {
	if err := c.Store.undoable(ctx, who, id); err != nil {
		return nil, err
	}
	var back []string
	err := sharedtx.Run(ctx, c.Store.DB, func(ctx context.Context) error {
		db := sharedtx.Over(c.Store.DB)
		if _, err := db.ExecContext(ctx, `SELECT 1 FROM knowledge_changesets WHERE id = $1 FOR UPDATE`, id); err != nil {
			return fmt.Errorf("undoing a change: %w", err)
		}
		cs, err := c.Changesets.GetChangeset(ctx, id)
		if err != nil {
			return err
		}
		done, err := c.Revert(ctx, cs, who.Email)
		if err != nil {
			return fmt.Errorf("undoing a change: %w", err)
		}
		if back = done.InsightsReturnedToReview; reason == "" {
			return nil
		}
		return keepWhy(ctx, db, id, reason, back)
	})
	if err != nil {
		// Somebody else may have been faster than the check above.
		if now, again := c.Store.One(context.WithoutCancel(ctx), who, id); again == nil && now.Block != nil {
			return nil, &BlockedError{*now.Block}
		}
		return nil, err
	}
	return append([]string{}, back...), nil
}
