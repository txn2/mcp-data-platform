package knowledge

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// changesetSummary is the discovery-surface view of a changeset, omitting the
// verbose before/after value maps. Returned by the list_changesets action.
type changesetSummary struct {
	ChangesetID      string     `json:"changeset_id"`
	CreatedAt        time.Time  `json:"created_at"`
	TargetURN        string     `json:"target_urn"`
	ChangeType       string     `json:"change_type"`
	AppliedBy        string     `json:"applied_by,omitempty"`
	SourceInsightIDs []string   `json:"source_insight_ids,omitempty"`
	RolledBack       bool       `json:"rolled_back"`
	RolledBackBy     string     `json:"rolled_back_by,omitempty"`
	RolledBackAt     *time.Time `json:"rolled_back_at,omitempty"`
	// Revertible reports whether this changeset can be rolled back automatically,
	// computed with rollback's own all-or-nothing gate (#922). It folds in the
	// already-rolled-back state so a caller filtering on this field alone never picks a
	// changeset the rollback would refuse. It does NOT model the newer-changeset
	// conflict, a dynamic condition surfaced only at rollback time; when unrevertible
	// for a structural reason, UnrevertibleChangeTypes names the blocking change types.
	Revertible              bool     `json:"revertible"`
	UnrevertibleChangeTypes []string `json:"unrevertible_change_types,omitempty"`
	// Targets are the places a changeset of several wrote (#3573), those the
	// caller's persona reaches; HiddenTargets counts the others.
	Targets       []targetSummary `json:"targets,omitempty"`
	HiddenTargets int             `json:"hidden_targets,omitempty"`
}

// targetSummary is one place of a changeset without its values.
type targetSummary struct {
	TargetURN  string `json:"target_urn"`
	ChangeType string `json:"change_type"`
}

// withTargets adds the places of a changeset of several that the caller's
// persona reaches.
func (t *Toolkit) withTargets(ctx context.Context, sum changesetSummary, cs *Changeset) changesetSummary {
	for _, place := range cs.Targets {
		if !t.reaches(ctx, place.TargetURN) {
			sum.HiddenTargets++
			continue
		}
		sum.Targets = append(sum.Targets, targetSummary{TargetURN: place.TargetURN, ChangeType: place.ChangeType})
	}
	return sum
}

// handleRollback reverts a previously applied changeset, restoring the mutated
// aspects to their pre-change state.
func (t *Toolkit) handleRollback(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	if input.ChangesetID == "" {
		return toolkit.ErrorResult("changeset_id is required for rollback action"), nil, nil
	}
	if t.requireConfirmation && !input.Confirm {
		return toolkit.JSONResultTyped(map[string]any{
			"confirmation_required": true,
			"changeset_id":          input.ChangesetID,
			fieldMessage:            "Set confirm: true to roll back this changeset.",
		})
	}

	cs, err := t.changesetStore.GetChangeset(ctx, input.ChangesetID)
	if err != nil {
		return toolkit.ErrorResult("changeset not found: " + input.ChangesetID), nil, nil
	}
	if msg := t.rollbackRefusal(ctx, cs, input.EntityURN); msg != "" {
		return toolkit.ErrorResult(msg), nil, nil
	}

	deps := RollbackDeps{
		Catalog: t.curator.store, Changesets: t.changesetStore, Insights: t.store,
		Pages: t.pageWriter, Instructions: t.instructions, Transactions: t.transactions,
	}
	result, err := RevertChangeset(ctx, deps, cs, authorFromContext(ctx))
	if err != nil {
		return rollbackErrorResult(err), nil, nil
	}
	return toolkit.JSONResultTyped(result)
}

// rollbackRefusal is why the caller may not roll cs back, or "": it wrote
// nothing of the entity they named, or a place their persona does not reach.
func (t *Toolkit) rollbackRefusal(ctx context.Context, cs *Changeset, entity string) string {
	places := cs.Places()
	if entity != "" && !slices.ContainsFunc(places, func(p ChangesetTarget) bool { return t.isTarget(ctx, p.TargetURN, entity) }) {
		return "changeset " + cs.ID + " does not belong to entity " + entity
	}
	for _, p := range places {
		switch {
		case t.reaches(ctx, p.TargetURN):
		case len(places) == 1:
			return unreachable(p.TargetURN)
		default:
			return "changeset " + cs.ID + " also wrote a place your persona does not reach, so you cannot roll it back"
		}
	}
	return t.writtenBeyondReach(ctx, cs, places)
}

// writtenBeyondReach refuses a rollback that would write on an entity the
// caller does not reach. A place can stand for many: a tag taken off tables
// names the tag, so what counts is every entity the catalog changed.
func (t *Toolkit) writtenBeyondReach(ctx context.Context, cs *Changeset, places []ChangesetTarget) string {
	ids := make([]string, 0, len(places))
	for _, p := range places {
		ids = append(ids, strsFromMap(p.NewValue, fieldCatalogChanges)...)
	}
	if len(ids) == 0 || t.curator.store == nil {
		return ""
	}
	written, err := t.curator.store.ChangedEntities(ctx, ids)
	if err != nil {
		slog.ErrorContext(ctx, "knowledge: reading what a changeset wrote failed",
			"changeset", logsan.SanitizeForLog(cs.ID), "error", logsan.SanitizeForLog(err.Error()))
		return "rollback failed: what changeset " + cs.ID + " wrote could not be read, so nothing was restored"
	}
	if t.curator.beyond(ctx, written) == 0 {
		return ""
	}
	return "changeset " + cs.ID + " also wrote datasets or columns your persona does not reach, so you cannot roll it back"
}

// rollbackErrorResult maps rollback failures to user-facing tool errors with the
// most actionable message for each failure mode.
func rollbackErrorResult(err error) *mcp.CallToolResult {
	var unrevertible *UnrevertibleError
	var conflict *RollbackConflictError
	var pageEdited *PageEditedError
	var instructionsEdited *InstructionsEditedError
	var places *PlacesChangedError
	switch {
	case errors.As(err, &places):
		return toolkit.ErrorResult(places.Error())
	case errors.Is(err, ErrChangesetAlreadyRolledBack):
		return toolkit.ErrorResult("changeset has already been rolled back")
	case errors.As(err, &unrevertible):
		return toolkit.ErrorResult(unrevertible.Error())
	case errors.As(err, &conflict):
		return toolkit.ErrorResult(conflict.Error())
	case errors.As(err, &pageEdited):
		return toolkit.ErrorResult(pageEdited.Error())
	case errors.As(err, &instructionsEdited):
		return toolkit.ErrorResult(instructionsEdited.Error())
	default:
		return toolkit.ErrorResult("rollback failed: " + err.Error())
	}
}

// handleListChangesets returns the changesets for an entity so an agent can
// discover rollback targets without already holding their ids.
func (t *Toolkit) handleListChangesets(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	if input.EntityURN == "" {
		return toolkit.ErrorResult("entity_urn is required for list_changesets action"), nil, nil
	}
	if !t.reaches(ctx, t.changesetTarget(ctx, input.EntityURN)) {
		return toolkit.JSONResultTyped(map[string]any{
			fieldEntityURN: input.EntityURN, "total": 0, "changesets": []changesetSummary{},
		})
	}

	changesets, total, err := t.changesetStore.ListChangesets(ctx, ChangesetFilter{
		EntityURN: t.changesetTarget(ctx, input.EntityURN),
		Limit:     MaxLimit,
	})
	if err != nil {
		return toolkit.ErrorResult("failed to list changesets: " + err.Error()), nil, nil
	}

	summaries := make([]changesetSummary, 0, len(changesets))
	for i := range changesets {
		summaries = append(summaries, t.withTargets(ctx, toChangesetSummary(&changesets[i]), &changesets[i]))
	}

	return toolkit.JSONResultTyped(map[string]any{
		fieldEntityURN: input.EntityURN,
		"total":        total,
		"changesets":   summaries,
	})
}

// toChangesetSummary projects a changeset onto the discovery view.
func toChangesetSummary(cs *Changeset) changesetSummary {
	revertible, blockingTypes := changesetRevertibility(cs)
	// An already-rolled-back changeset cannot be rolled back again, so report it as not
	// revertible regardless of its structural revertibility (#922 review).
	if cs.RolledBack {
		revertible = false
	}
	return changesetSummary{
		ChangesetID:             cs.ID,
		CreatedAt:               cs.CreatedAt,
		TargetURN:               cs.TargetURN,
		ChangeType:              cs.ChangeType,
		AppliedBy:               cs.AppliedBy,
		SourceInsightIDs:        cs.SourceInsightIDs,
		RolledBack:              cs.RolledBack,
		RolledBackBy:            cs.RolledBackBy,
		RolledBackAt:            cs.RolledBackAt,
		Revertible:              revertible,
		UnrevertibleChangeTypes: blockingTypes,
	}
}

// isTarget reports whether a changeset recorded under target is about entity:
// the same entity, or a retired copy of the table the changeset wrote.
func (t *Toolkit) isTarget(ctx context.Context, target, entity string) bool {
	if target == entity || target == t.changesetTarget(ctx, entity) {
		return true
	}
	ref, err := t.curator.resolveTarget(ctx, entity)
	if err != nil {
		return false
	}
	live, _, err := t.follow(ctx, ref)
	return err == nil && live.String() == target
}

// changesetTarget is the target a changeset about entity is recorded under:
// its catalog reference when the catalog resolves it, else entity as given (a
// page, an instruction section, or a changeset written before the catalog).
func (t *Toolkit) changesetTarget(ctx context.Context, entity string) string {
	entity = t.pageChangesets(ctx, entity)
	if t.curator.store == nil {
		return entity
	}
	ref, err := t.curator.resolveTarget(ctx, entity)
	if err != nil {
		return entity
	}
	return ref.String()
}

// pageChangesets is the target a page's changesets are recorded under when
// entity is a knowledge page reference, else entity.
func (t *Toolkit) pageChangesets(ctx context.Context, entity string) string {
	if t.pageWriter == nil || !strings.HasPrefix(entity, refscheme.KnowledgePage) {
		return entity
	}
	page, err := t.pageByKey(ctx, entity)
	if err != nil {
		return entity
	}
	return PageTargetURN(cmp.Or(page.Slug, page.ID))
}
