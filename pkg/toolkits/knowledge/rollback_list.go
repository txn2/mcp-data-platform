package knowledge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/memory"
)

// PlacesChangedError refuses the rollback of a changeset that wrote several
// places when one of them cannot be restored. It names each of those, and
// nothing was restored (#3573).
type PlacesChangedError struct {
	// Places are the places not restored, and Reasons why, in the same order.
	Places  []string
	Reasons []error
}

// Error implements the error interface.
func (e *PlacesChangedError) Error() string {
	lines := make([]string, len(e.Places))
	for i := range e.Places {
		lines[i] = e.Places[i] + ": " + strings.TrimPrefix(e.Reasons[i].Error(), "rollback blocked: ")
	}
	return "rollback blocked, and nothing was restored, because a changeset is rolled back whole or not at all.\n" +
		strings.Join(lines, "\n")
}

// Unwrap exposes why each place was not restored.
func (e *PlacesChangedError) Unwrap() []error { return e.Reasons }

// revertList restores every place a changeset wrote, last written first,
// returns its insights to review and marks it rolled back, all in one
// transaction. When a place was written again since, nothing is restored.
func revertList(ctx context.Context, deps RollbackDeps, cs *Changeset, by string) (*RollbackResult, error) {
	if deps.Transactions == nil {
		return nil, errors.New("rolling back a changeset of several places is not configured on this deployment")
	}
	result := &RollbackResult{ChangesetID: cs.ID, TargetURN: cs.TargetURN, RevertedChanges: []string{}, RolledBackBy: by}
	err := deps.Transactions(ctx, func(ctx context.Context) error {
		blocked := &PlacesChangedError{}
		for _, place := range slices.Backward(cs.Targets) {
			err := deps.Transactions(ctx, func(ctx context.Context) error {
				restored, err := revertPlace(ctx, deps, cs.at(place), by)
				result.RevertedChanges = append(result.RevertedChanges, restored...)
				return err
			})
			if err != nil {
				blocked.Places, blocked.Reasons = append(blocked.Places, place.TargetURN), append(blocked.Reasons, err)
			}
		}
		if len(blocked.Places) > 0 {
			return blocked
		}
		var err error
		if result.InsightsReturnedToReview, err = returnListed(ctx, deps.Insights, cs, by); err != nil {
			return err
		}
		if err := deps.Changesets.RollbackChangeset(ctx, cs.ID, by); err != nil {
			return fmt.Errorf("recording the rollback: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// revertPlace restores one place of a changeset, given as the changeset it
// would have been alone.
func revertPlace(ctx context.Context, deps RollbackDeps, cs Changeset, by string) ([]string, error) {
	if !strings.HasPrefix(cs.TargetURN, pageTargetPrefix) {
		return catalogRollback(ctx, deps.Catalog, &cs, by)
	}
	restored, err := revertPage(ctx, deps.Pages, &cs, by)
	if err != nil {
		return nil, err
	}
	return []string{restored}, nil
}

// returnListed returns a changeset's applied insights to review. Unlike a
// single place's rollback, whose write has already happened, a failure here
// undoes the whole rollback.
func returnListed(ctx context.Context, store InsightStore, cs *Changeset, by string) ([]string, error) {
	moved := []string{}
	for _, id := range cs.SourceInsightIDs {
		returned, err := store.ReturnToReview(ctx, id, by, cs.ID)
		if errors.Is(err, memory.ErrRecordNotFound) {
			continue // forgotten since: there is nothing to return
		}
		if err != nil {
			return nil, fmt.Errorf("returning insight %s to review: %w", id, err)
		}
		if returned {
			moved = append(moved, id)
		}
	}
	return moved, nil
}

// OfNewerWrites reports whether every place not restored was written again
// since, or is gone: the state of the places, and not a fault.
func (e *PlacesChangedError) OfNewerWrites() bool {
	return !slices.ContainsFunc(e.Reasons, func(err error) bool {
		_, conflict := errors.AsType[*RollbackConflictError](err)
		_, edited := errors.AsType[*PageEditedError](err)
		return !conflict && !edited && !errors.Is(err, ErrPageGone)
	})
}
