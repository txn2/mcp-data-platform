package memory

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	memstore "github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

const idLength = 16

// memory_manage command names. Defined as constants so the dispatch
// switch, the help map, and any audit/log statements all reference
// the same literal — and goconst doesn't flag the repeats.
const (
	cmdUpdate           = "update"
	cmdForget           = "forget"
	cmdList             = "list"
	cmdReviewStale      = "review_stale"
	cmdReviewDuplicates = "review_duplicates"
	cmdConsolidate      = "consolidate"
	// fieldMessage is the JSON key used in successful command results.
	fieldMessage = "message"
)

// handleManage dispatches memory_manage commands. Creating memory moved to the
// memory_capture tool (#633); this tool manages the lifecycle of existing
// records.
func (t *Toolkit) handleManage(ctx context.Context, _ *mcp.CallToolRequest, input manageInput) (*mcp.CallToolResult, any, error) {
	// Every lifecycle action (update, forget, consolidate, the reviews) is one
	// operation with a span under the call (#1898).
	ctx, op := opsobs.Start(ctx, opsobs.OpMemoryManage)
	res, out, err := t.dispatchManage(ctx, input)
	opsobs.EndTool(ctx, op, res, err)
	return res, out, err
}

// dispatchManage routes a memory_manage command to its handler.
func (t *Toolkit) dispatchManage(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	switch input.Command {
	case cmdUpdate:
		return t.handleUpdate(ctx, input)
	case cmdForget:
		return t.handleForget(ctx, input)
	case cmdList:
		return t.handleList(ctx, input)
	case cmdReviewStale:
		return t.handleReviewStale(ctx, input)
	case cmdReviewDuplicates:
		return t.handleReviewDuplicates(ctx, input)
	case cmdConsolidate:
		return t.handleConsolidate(ctx, input)
	case "":
		return helpResult(), nil, nil
	default:
		return toolkit.ErrorResult(fmt.Sprintf("unknown command %q: use update, forget, list, review_stale, review_duplicates, or consolidate (create with memory_capture)", input.Command)), nil, nil
	}
}

// handleUpdate modifies an existing memory record.
func (t *Toolkit) handleUpdate(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	if input.ID == "" {
		return toolkit.ErrorResult("id is required for update"), nil, nil
	}

	ctx, record, result := changeable(ctx, t.store, input.ID, cmdUpdate)
	if result != nil {
		return result, nil, nil
	}
	updates := memstore.RecordUpdate{
		Content:    input.Content,
		Category:   input.Category,
		Confidence: input.Confidence,
		Dimension:  input.Dimension,
		Metadata:   memstore.OwnMetadata(input.Metadata),
		Based:      true,
	}
	if err := record.CheckUpdate(updates); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if err := input.validUpdate(); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	// The checks above are about the record as it was read. One that was
	// approved or changed since then stays as it is.
	if err := t.store.Update(memstore.WithVersion(ctx, record.Version()), input.ID, updates); err != nil {
		return toolkit.ErrorResult("failed to update memory: " + err.Error()), nil, nil
	}
	// Changed content is re-embedded off the request (#1987): the index job
	// sees the stored vector's text hash no longer matches and embeds the new
	// text, so a slow embedder never holds the update open.
	if input.Content != "" {
		t.notifyIndex(ctx, input.ID)
	}

	return toolkit.JSONResult(map[string]any{
		"id":         input.ID,
		fieldMessage: "Memory updated successfully.",
	}), nil, nil
}

// validUpdate checks what an update sends; what is empty stays as it is.
func (in *manageInput) validUpdate() error {
	if in.Content != "" {
		if err := memstore.ValidateContent(in.Content); err != nil {
			return err
		}
	}
	if err := memstore.ValidateCategory(in.Category); err != nil {
		return err
	}
	return memstore.ValidateConfidence(in.Confidence)
}

// handleForget soft-deletes a memory record.
func (t *Toolkit) handleForget(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	if input.ID == "" {
		return toolkit.ErrorResult("id is required for forget"), nil, nil
	}

	ctx, _, result := changeable(ctx, t.store, input.ID, "archive")
	if result != nil {
		return result, nil, nil
	}

	if err := t.store.Delete(ctx, input.ID); err != nil {
		return toolkit.ErrorResult("failed to archive memory: " + err.Error()), nil, nil
	}

	return toolkit.JSONResult(map[string]any{
		"id":         input.ID,
		fieldMessage: "Memory archived successfully.",
	}), nil, nil
}

// changeable fetches a record that the caller is about to change, and answers
// the context to change it with, or the refusal: everybody changes what they
// wrote, and an administrator every record (#3703).
func changeable(ctx context.Context, store memstore.Store, id, action string) (context.Context, *memstore.Record, *mcp.CallToolResult) {
	record, err := store.Get(ctx, id)
	if err != nil {
		return ctx, nil, toolkit.ErrorResult("memory not found")
	}
	ctx, ok := changing(ctx, record)
	if !ok {
		return ctx, nil, toolkit.ErrorResult("you can only " + action + " your own memories")
	}
	return ctx, record, nil
}

// changing reports whether the caller may change record. The context it answers
// keeps an administrator's name with the change of a record that somebody else
// wrote.
func changing(ctx context.Context, record *memstore.Record) (context.Context, bool) {
	pc := middleware.GetPlatformContext(ctx)
	switch {
	case ownsMemory(pc, record):
		return ctx, true
	case pc != nil && pc.IsAdmin:
		return memstore.ByAdministrator(ctx, cmp.Or(pc.UserEmail, pc.UserID)), true
	}
	return ctx, false
}

// ownsMemory reports whether the caller created record.
func ownsMemory(pc *middleware.PlatformContext, record *memstore.Record) bool {
	return reader(pc).Wrote(record)
}

// reader is who asks. Whoever reviews insights reads them with apply_knowledge.
func reader(pc *middleware.PlatformContext) memstore.Reader {
	if pc == nil {
		return memstore.Reader{}
	}
	return memstore.Reader{Email: pc.UserEmail, All: pc.IsAdmin}
}

// handleList returns the caller's memory records matching filters, and
// everybody's to an administrator.
func (t *Toolkit) handleList(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	filter, err := reader(middleware.GetPlatformContext(ctx)).Listing(memstore.Filter{
		Dimension: input.FilterDimension,
		Category:  input.FilterCategory,
		Status:    input.FilterStatus,
		EntityURN: input.FilterEntityURN,
		Limit:     input.Limit,
		Offset:    input.Offset,
	})
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	// Default to active status.
	if filter.Status == "" {
		filter.Status = memstore.StatusActive
	}

	records, total, err := t.store.List(ctx, filter)
	if err != nil {
		return toolkit.ErrorResult("failed to list memories: " + err.Error()), nil, nil
	}

	return toolkit.JSONResult(map[string]any{
		"records": records,
		"total":   total,
		"limit":   filter.EffectiveLimit(),
		"offset":  filter.Offset,
	}), nil, nil
}

// handleReviewStale returns stale memory records for review: an
// administrator's review covers every record, and anyone else reviews their
// own.
func (t *Toolkit) handleReviewStale(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	filter, err := reader(middleware.GetPlatformContext(ctx)).Listing(memstore.Filter{
		Status: memstore.StatusStale,
		Limit:  input.Limit,
		Offset: input.Offset,
	})
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	records, total, err := t.store.List(ctx, filter)
	if err != nil {
		return toolkit.ErrorResult("failed to list stale memories: " + err.Error()), nil, nil
	}

	return toolkit.JSONResult(map[string]any{
		"records":    records,
		"total":      total,
		"limit":      filter.EffectiveLimit(),
		"offset":     filter.Offset,
		fieldMessage: fmt.Sprintf("%d stale memories found. Use 'update' to revise or 'forget' to archive.", total),
	}), nil, nil
}

// handleReviewDuplicates lists the caller's high-similarity active record
// pairs for consolidation review, the backstop for near-duplicates the
// capture-time recall gate missed (#762). Memory content is per-user, so the
// listing is scoped to the caller's own records — the same boundary
// consolidate/update/forget enforce, keeping every listed pair actionable.
// The similarity floor is the capture-time suggest threshold: the backstop
// exists precisely for pairs below the auto-supersede bar.
//
// The listing is summary-first and byte-bounded (#783): each pair is a bounded
// preview, not the two full records, and the response never exceeds
// duplicatePairBudgetBytes. The agent reads a record in full with fetch
// mcp:memory:<id> or memory_manage list before consolidating. It is not
// offset-paginated — the candidate set shrinks from the top as pairs are
// consolidated, so the correct pagination is to consolidate the surfaced pairs
// and re-run (which always re-presents the current highest-similarity pairs);
// more_pairs signals when the byte budget or the requested limit hid lower-scored
// pairs. See the package comment in duplicates.go for the full rationale.
func (t *Toolkit) handleReviewDuplicates(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	finder, ok := t.store.(memstore.DuplicateFinder)
	if !ok {
		return toolkit.ErrorResult("review_duplicates requires the database-backed memory store with vector search"), nil, nil
	}
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil || pc.UserEmail == "" {
		return toolkit.ErrorResult("a user identity (email) is required to review duplicates"), nil, nil
	}

	// Over-fetch by one so an exactly-full page can be distinguished from a
	// truncated one: len(pairs) > want means at least one more pair exists beyond
	// the requested limit. want is capped at maxDuplicatePageSize (one below the
	// store's MaxLimit), so want+1 never exceeds MaxLimit and the store never
	// clamps the probe away — the more-by-count check is reliable at every page
	// size, including the ceiling.
	want := effectiveDuplicateLimit(input.Limit)
	pairs, err := finder.SimilarActivePairs(ctx, pc.UserEmail, recallSuggestThreshold, want+1)
	if err != nil {
		return toolkit.ErrorResult("failed to list duplicate candidates: " + err.Error()), nil, nil
	}
	moreByLimit := len(pairs) > want
	if moreByLimit {
		pairs = pairs[:want]
	}

	summaries, budgetCapped := budgetSummaries(pairs, duplicatePairBudgetBytes)
	more := moreByLimit || budgetCapped
	result := map[string]any{
		"pairs":      summaries,
		"total":      len(summaries),
		fieldMessage: reviewDuplicatesMessage(len(summaries), more),
	}
	if more {
		// The byte budget or the requested limit hid lower-scored pairs.
		// Consolidate the shown pairs and re-run to surface the rest.
		result["more_pairs"] = true
	}
	return toolkit.JSONResult(result), nil, nil
}

// reviewDuplicatesMessage builds the review_duplicates guidance: the always-on
// preview/consolidate instructions, plus a re-run nudge when more pairs were
// hidden by the byte budget or the page limit.
func reviewDuplicatesMessage(shown int, more bool) string {
	const base = " Each side is a bounded preview; read the full record with fetch mcp:memory:<id>" +
		" or memory_manage list before consolidating. To consolidate a pair, use command=consolidate" +
		" with id (the record to keep) and duplicate_id (the record it supersedes)."
	if more {
		return fmt.Sprintf("Showing the %d highest-similarity active pair(s); more remain.%s"+
			" Consolidate these and re-run review_duplicates to surface the rest.", shown, base)
	}
	return fmt.Sprintf("%d high-similarity active pair(s) found.%s", shown, base)
}

// handleConsolidate supersedes a duplicate record by the record being kept,
// completing the review_duplicates loop. Both records must belong to the
// caller, or to one other person for an administrator (same ownership rule as
// update/forget), and the kept record must be
// active — otherwise the "duplicate" could be the only live copy of the fact
// and consolidating would silently retire it behind a dead record. The
// supersede preserves the correction chain via metadata.superseded_by rather
// than discarding the duplicate outright.
func (t *Toolkit) handleConsolidate(ctx context.Context, input manageInput) (*mcp.CallToolResult, any, error) {
	if input.ID == "" || input.DuplicateID == "" {
		return toolkit.ErrorResult("consolidate requires id (the record to keep) and duplicate_id (the record it supersedes)"), nil, nil
	}
	if input.ID == input.DuplicateID {
		return toolkit.ErrorResult("id and duplicate_id must differ"), nil, nil
	}

	ctx, keep, result := t.fetchConsolidatePair(ctx, input.ID, input.DuplicateID)
	if result != nil {
		return result, nil, nil
	}
	if keep.Status != memstore.StatusActive {
		return toolkit.ErrorResult("the record to keep must be active (status: " + keep.Status + ")"), nil, nil
	}

	if err := t.store.Supersede(ctx, input.DuplicateID, input.ID); err != nil {
		return toolkit.ErrorResult("failed to consolidate: " + err.Error()), nil, nil
	}

	return toolkit.JSONResult(map[string]any{
		"id":         input.ID,
		"superseded": input.DuplicateID,
		fieldMessage: "Duplicate consolidated: the kept record now supersedes it.",
	}), nil, nil
}

// fetchConsolidatePair loads the two consolidate operands concurrently
// (independent PK lookups) and enforces that the caller may change both. It
// returns the context to change them with and the kept record, or a non-nil
// error result when either record is missing or foreign, or when they are of two
// people: the one whose record is replaced could not read what replaced it.
func (t *Toolkit) fetchConsolidatePair(ctx context.Context, keepID, duplicateID string) (context.Context, *memstore.Record, *mcp.CallToolResult) {
	var keep, dup *memstore.Record
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		r, err := t.store.Get(gctx, keepID)
		if err != nil {
			return fmt.Errorf("loading record to keep: %w", err)
		}
		keep = r
		return nil
	})
	g.Go(func() error {
		r, err := t.store.Get(gctx, duplicateID)
		if err != nil {
			return fmt.Errorf("loading duplicate record: %w", err)
		}
		dup = r
		return nil
	})
	if err := g.Wait(); err != nil {
		return ctx, nil, toolkit.ErrorResult("memory not found")
	}

	for _, r := range []*memstore.Record{keep, dup} {
		var ok bool
		if ctx, ok = changing(ctx, r); !ok {
			return ctx, nil, toolkit.ErrorResult("you can only " + cmdConsolidate + " your own memories")
		}
	}
	if keep.CreatedBy != dup.CreatedBy && !user.SameAddress(keep.CreatedBy, dup.CreatedBy) {
		return ctx, nil, toolkit.ErrorResult("these memories are of two people, and whoever wrote the duplicate could not read the one that replaces it. Correct the duplicate with update, or archive it with forget")
	}
	return ctx, keep, nil
}

// helpResult returns the list of available commands.
func helpResult() *mcp.CallToolResult {
	return toolkit.JSONResult(map[string]any{
		"commands": map[string]string{
			cmdUpdate:           "Update a memory of your own (an administrator updates anybody's; requires id)",
			cmdForget:           "Archive a memory of your own (an administrator archives anybody's; requires id)",
			cmdList:             "List your own memories with optional filters (an administrator lists everybody's)",
			cmdReviewStale:      "List your own memories flagged as stale (an administrator lists everybody's)",
			cmdReviewDuplicates: "List high-similarity active memory pairs for consolidation",
			cmdConsolidate:      "Supersede a duplicate record by the one kept, both of one person (requires id and duplicate_id)",
		},
	})
}

// generateID generates a random hex ID.
func generateID() (string, error) {
	b := make([]byte, idLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating random ID: %w", err)
	}
	return hex.EncodeToString(b), nil
}
