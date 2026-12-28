package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/memory"
)

// Metadata keys used when round-tripping insights through memory.Record.Metadata.
const (
	metaKeyReviewedBy  = "reviewed_by"
	metaKeyReviewNotes = "review_notes"
	// Review/apply timestamps. The postgres store had reviewed_at/applied_at
	// columns; the memory model carries them in metadata so the Insight JSON
	// contract (reviewed_at/applied_at) stays populated through the adapter.
	metaKeyReviewedAt = "reviewed_at"
	metaKeyAppliedAt  = "applied_at"
	// metaKeyInsightStatus is the shared insight-overlay key (see pkg/memory),
	// so memory_capture and this adapter agree on where review state lives.
	metaKeyInsightStatus = memory.MetaKeyInsightStatus
	metaKeyChangesetRef  = "changeset_ref"
	// metaKeySupersededBy is what replaced a superseded insight (#3022).
	metaKeySupersededBy = "superseded_by"
	// metaKeyLegacyStatus is the original review status of an insight migrated
	// from knowledge_insights (migration 000031); those rows carry no
	// insight_status, so this is the pending source for migrated candidates.
	metaKeyLegacyStatus = memory.MetaKeyLegacyStatus
)

// memoryInsightAdapter implements InsightStore by delegating to a memory.Store.
// It is a knowledge-dimension view of the shared memory store: every query it
// issues is scoped to dimension via the dimension field, so callers can never
// see (or supersede) memory records from other dimensions.
type memoryInsightAdapter struct {
	store     memory.Store
	dimension string
}

// NewMemoryInsightAdapter creates an InsightStore backed by a memory.Store.
func NewMemoryInsightAdapter(store memory.Store) InsightStore {
	return &memoryInsightAdapter{store: store, dimension: memory.DimensionKnowledge}
}

// Insert creates a new insight record in the memory store.
func (a *memoryInsightAdapter) Insert(ctx context.Context, insight Insight) error {
	record := insightToRecord(insight)
	if err := a.store.Insert(ctx, record); err != nil {
		return fmt.Errorf("inserting insight record: %w", err)
	}
	return nil
}

// Get retrieves a single insight by ID. It is dimension-scoped like List and
// Search (the adapter is a knowledge-dimension view of the shared memory store): a
// record from another dimension is a memory, not an insight, so it is reported
// not-found rather than returned mislabeled. This keeps the by-id read consistent
// with the search paths, so an mcp:insight:<id> reference that actually names a
// non-knowledge memory record cannot resolve as an insight (#699).
func (a *memoryInsightAdapter) Get(ctx context.Context, id string) (*Insight, error) {
	record, err := a.store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("getting insight record: %w", err)
	}
	if record.Dimension != a.dimension {
		return nil, fmt.Errorf("insight %s: %w", id, memory.ErrRecordNotFound)
	}
	insight := recordToInsight(*record)
	return &insight, nil
}

// eachActiveInsightRecord pages the entire result of mf and invokes fn for every
// record. mf must carry the coarse memory status (the store cannot filter on the
// exact insight status, which lives in metadata and is recovered per record by
// the caller's fn). List and Stats share this so the multi-page walk and its
// page size have a single definition: a future paging fix applied here cannot
// drift the two out of agreement, the disagreement #706 was filed for. The
// stable total ordering the OFFSET-paged walk needs (created_at DESC with the
// primary-key id as tie-breaker) is guaranteed by the store itself
// (memory.applyPagination), so tied created_at values cannot skip or duplicate
// a record on a page boundary.
//
// Cost note: this walks the whole matching set (one store page per memory.MaxLimit
// records), so it is O(matching active records), the same shape as Stats. Callers
// that pass EntityURN are store-filtered to one entity (a small set); the
// unscoped review-queue walk is bounded by the active insight count. Pushing the
// exact-status predicate into the store (so it can LIMIT/OFFSET/COUNT directly)
// is the larger future optimization noted in #706.
func (a *memoryInsightAdapter) eachActiveInsightRecord(ctx context.Context, mf memory.Filter, fn func(memory.Record)) error {
	mf.Dimension = a.dimension
	mf.Limit = memory.MaxLimit
	mf.Offset = 0
	for {
		records, _, err := a.store.List(ctx, mf)
		if err != nil {
			return fmt.Errorf("listing insight records: %w", err)
		}
		for i := range records {
			fn(records[i])
		}
		if len(records) < memory.MaxLimit {
			return nil
		}
		mf.Offset += memory.MaxLimit
	}
}

// List returns insights matching the given filter, with total being the exact
// count of matching insights (not the coarse active-record count).
//
// The status/confidence filter cannot be delegated to a single store page.
// memory.Filter's status enum is coarser than the insight status (pending,
// approved and applied all collapse to memory StatusActive, see
// mapInsightStatusToMemory) and it has no confidence field. A store-side
// LIMIT/OFFSET over the coarse status would therefore (a) report total as the
// count of all active records rather than the requested status, and (b) drop
// matching records that sit behind non-matching ones in the active set, so a
// pending insight past the first page becomes invisible and un-reviewable
// (#706). So walk the whole matching active set (eachActiveInsightRecord),
// recover and filter on the exact insight status and confidence, then count and
// paginate the survivors in Go.
func (a *memoryInsightAdapter) List(ctx context.Context, filter InsightFilter) ([]Insight, int, error) {
	owner, status := sharedInsightScope(filter.Shared, filter.CapturedBy, filter.Status)
	mf := memory.Filter{
		Category:  filter.Category,
		EntityURN: filter.EntityURN,
		CreatedBy: owner,
		Source:    filter.Source,
		Since:     filter.Since,
		Until:     filter.Until,
		// Lossy map; the exact status is recovered per record below. Derived from
		// the caller's status, not the shared arm's pinned one (see coarseStatus).
		Status: coarseStatus(filter.Status),
		// Exact where the store can express it, so the walk reads only the
		// matching rows; the per-record filter below still governs.
		InsightStatus: storeInsightStatus(status),
	}

	matched := make([]Insight, 0)
	err := a.eachActiveInsightRecord(ctx, mf, func(r memory.Record) {
		insight := recordToInsight(r)
		if filter.Confidence != "" && insight.Confidence != filter.Confidence {
			return
		}
		if status != "" && insight.Status != status {
			return
		}
		matched = append(matched, insight)
	})
	if err != nil {
		return nil, 0, err
	}

	// The walk preserves the store's created_at DESC order (newest-first). When the
	// caller wants oldest-first (the age-ordered review queue, #764), reverse the
	// fully materialized set before paging so every page is in ascending order.
	if filter.OrderCreatedAsc {
		slices.Reverse(matched)
	}

	// total is the exact matching count so the caller's pagination footer agrees
	// with the stat card; pageInsights returns the requested window in the walk's
	// order (or its reverse when oldest-first was requested).
	page, _, _ := pageInsights(matched, filter.Offset, filter.Limit)
	return page, len(matched), nil
}

// InsightSearchQuery parameterizes a relevance-ranked insight search. It
// is owner-scoped (CapturedBy) and, like List, restricted to the knowledge
// dimension by the adapter. Embedding drives semantic (hybrid) ranking
// when non-empty; a nil/empty Embedding selects the lexical-only path used
// when no embedding provider is configured. The caller (the portal search
// handler) owns the embedder and precomputes Embedding so the adapter does
// not depend on an embedding provider.
type InsightSearchQuery struct {
	QueryText  string
	Embedding  []float32
	CapturedBy string
	Status     string
	Limit      int
	// Shared requests the organization-wide arm instead of the owner arm: the
	// applied insights of every capturer, not the caller's own. It is a single
	// flag rather than "leave CapturedBy empty" so that reaching across owners
	// is impossible without also pinning the status — the adapter overrides
	// both CapturedBy and Status together (see sharedInsightScope), so a caller
	// that forgets to set an owner gets applied insights, never everyone's
	// private pending captures (#980 B2).
	Shared bool
}

// sharedInsightScope resolves the owner and status a query runs under. It is
// the one place the shared arm's two invariants are enforced together: no owner
// predicate, and the applied status pinned regardless of what the caller asked
// for. Owner queries pass through untouched.
func sharedInsightScope(shared bool, capturedBy, status string) (owner, resolvedStatus string) {
	if shared {
		return "", StatusApplied
	}
	return capturedBy, status
}

// coarseStatus is the lifecycle-column predicate a query runs under. It is
// derived from the status the CALLER asked for, never from the status the
// shared arm pins, so both arms admit the same lifecycle states.
//
// Deriving it from the pinned status instead would silently narrow the shared
// arm: applied maps to the active column value, which would drop an applied
// insight the staleness watcher has since flagged stale (it flags any active
// record carrying entity URNs, knowledge-dimension rows included). The capturer,
// whose arm carries no status, would still see it. Organization knowledge would
// then vanish for everyone but its author the moment a watched entity changed,
// which is the very gap the shared arm exists to close. Selecting applied rows
// is the exact insight-status predicate's job; the column must not double as it.
func coarseStatus(callerStatus string) string {
	return mapInsightStatusToMemory(callerStatus)
}

// storeFilterableStatuses are the insight statuses that memory.InsightStatus
// expresses exactly, so the store can filter on them instead of the caller
// post-filtering after the top-k cut.
//
// The store predicate reads the insight overlay metadata only. It is exact for
// precisely those statuses the coarse status column can never resolve to,
// because for them an absent overlay key is not a match under either rule:
// resolveInsightStatus falls back to mapMemoryStatusToInsight, which yields
// pending, rejected or superseded and never these two. Pushing pending down
// would instead drop the records that carry no overlay key at all and are
// pending by virtue of the column, so those statuses stay post-filtered.
var storeFilterableStatuses = map[string]bool{
	StatusApproved: true,
	StatusApplied:  true,
}

// storeInsightStatus returns the status to push into the store query, or empty
// when the status must be recovered and post-filtered per record instead.
func storeInsightStatus(status string) string {
	if storeFilterableStatuses[status] {
		return status
	}
	return ""
}

// ScoredInsight pairs an insight with its search relevance score.
type ScoredInsight struct {
	Insight Insight
	Score   float64
	// MeaningOnly is true for one found by its meaning alone, whose text does
	// not hold the query's words.
	MeaningOnly bool `json:"-"`
}

// InsightSearcher is the optional relevance-search capability of an
// InsightStore. Only the memory-backed adapter implements it; the legacy
// SQL store and the noop store do not. Both the recall_insight tool and the
// portal insight-search route type-assert the wired store against this to
// gate registration, so the capability is declared once here next to the
// query and result types it uses.
type InsightSearcher interface {
	Search(ctx context.Context, q InsightSearchQuery) ([]ScoredInsight, error)
}

// SearchableInsightStore is an InsightStore that also supports relevance
// search. Only the memory-backed adapter satisfies it; the legacy SQL store and
// the noop store implement InsightStore but not InsightSearcher. The unified
// search wiring asserts the wired store against this so the insights search
// provider gets both the entity-keyed lookup (List, filtered by EntityURN) and
// the relevance search (Search) from one value.
type SearchableInsightStore interface {
	InsightStore
	InsightSearcher
}

// Search returns knowledge-dimension insights ranked by relevance to the query.
// It delegates to the shared memory search primitives (HybridSearch when an
// embedding is supplied, LexicalSearch otherwise), enforcing the same
// knowledge-dimension scope as List, then maps the scored records back to
// insights.
//
// Two owner scopes: by default the caller's own insights (CapturedBy), and with
// Shared set the applied insights of every capturer. sharedInsightScope resolves
// which, and pins the applied status for the shared arm so no query can reach
// across owners without one.
//
// The exact insight status is still recovered and post-filtered per record,
// because the memory status enum is coarser than the insight status. For the
// statuses the store can express exactly (storeInsightStatus) the predicate also
// goes into SQL, so a status-restricted search is not first narrowed to a top-k
// of other statuses and then emptied by the post-filter.
func (a *memoryInsightAdapter) Search(ctx context.Context, q InsightSearchQuery) ([]ScoredInsight, error) {
	var (
		scored []memory.ScoredRecord
		err    error
	)
	owner, status := sharedInsightScope(q.Shared, q.CapturedBy, q.Status)
	memStatus := coarseStatus(q.Status)
	if len(q.Embedding) > 0 {
		scored, err = a.store.HybridSearch(ctx, memory.HybridQuery{
			Embedding:     q.Embedding,
			QueryText:     q.QueryText,
			CreatedBy:     owner,
			Dimension:     a.dimension,
			Status:        memStatus,
			InsightStatus: storeInsightStatus(status),
			Limit:         q.Limit,
		})
	} else {
		scored, err = a.store.LexicalSearch(ctx, memory.LexicalQuery{
			QueryText:     q.QueryText,
			CreatedBy:     owner,
			Dimension:     a.dimension,
			Status:        memStatus,
			InsightStatus: storeInsightStatus(status),
			Limit:         q.Limit,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("searching insight records: %w", err)
	}

	results := make([]ScoredInsight, 0, len(scored))
	for i := range scored {
		insight := recordToInsight(scored[i].Record)
		if status != "" && insight.Status != status {
			continue
		}
		results = append(results, ScoredInsight{Insight: insight, Score: scored[i].Score, MeaningOnly: scored[i].MeaningOnly})
	}
	return results, nil
}

// UpdateStatus changes the review status of an insight.
func (a *memoryInsightAdapter) UpdateStatus(ctx context.Context, id, status, reviewedBy, reviewNotes string) error {
	meta := map[string]any{
		metaKeyReviewedBy:    reviewedBy,
		metaKeyReviewNotes:   reviewNotes,
		metaKeyInsightStatus: status,
		metaKeyReviewedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := a.store.Update(ctx, id, memory.RecordUpdate{
		// Persist the mapped memory status to the column, not just the metadata:
		// a rejected insight maps to archived, and recall filters on the status
		// column, so without this a rejected insight stays active and keeps
		// surfacing in memory_recall.
		Status:   mapInsightStatusToMemory(status),
		Metadata: meta,
		Based:    true,
	}); err != nil {
		return fmt.Errorf("updating insight status: %w", err)
	}
	return nil
}

// Update modifies fields on an existing insight.
func (a *memoryInsightAdapter) Update(ctx context.Context, id string, updates InsightUpdate) error {
	if err := a.store.Update(ctx, id, memory.RecordUpdate{
		Content:    updates.InsightText,
		Category:   updates.Category,
		Confidence: updates.Confidence,
	}); err != nil {
		return fmt.Errorf("updating insight: %w", err)
	}
	return nil
}

// Stats returns aggregate counts of insights by category, confidence, and
// status. The memory.Store has no Stats method, so it walks the matching records
// (eachActiveInsightRecord) and tallies them. The filter must be scoped the same
// way List scopes (owner + knowledge dimension); otherwise the totals would count
// other users' records and non-knowledge memory dimensions, leaving the stat card
// and the list disagreeing.
func (a *memoryInsightAdapter) Stats(ctx context.Context, filter InsightFilter) (*InsightStats, error) {
	mf := memory.Filter{
		CreatedBy: filter.CapturedBy,
		Status:    mapInsightStatusToMemory(filter.Status),
	}

	stats := &InsightStats{
		ByCategory:   make(map[string]int),
		ByConfidence: make(map[string]int),
		ByStatus:     make(map[string]int),
	}

	cutoff := pendingStalenessCutoff(time.Now())
	var oldestPending *time.Time
	err := a.eachActiveInsightRecord(ctx, mf, func(r memory.Record) {
		// Recover the insight status (pending/approved/applied/...) from the lossy
		// memory status, so the keys match what callers and the postgres store
		// produce.
		st := resolveInsightStatus(r)
		// Scope every tally to the requested status, the way the postgres store
		// does (its WHERE filters all three group-bys). The memory status filter
		// is lossy: a Status=pending request maps to memory.StatusActive, which
		// also returns approved and applied records (mapInsightStatusToMemory).
		// Without this gate ByStatus/by_category/by_confidence span every active
		// status while TotalPending counts only pending, so the counts disagree
		// with each other and with postgres (#688). An empty filter (the portal
		// "my stats" path, #515) still tallies every status.
		if filter.Status != "" && st != filter.Status {
			return
		}
		stats.ByStatus[st]++
		stats.ByCategory[r.Category]++
		stats.ByConfidence[r.Confidence]++
		// Track pending-queue staleness alongside the pending tally so the
		// rollup always agrees with TotalPending (#764).
		if st == StatusPending {
			since := waitingSince(r)
			if oldestPending == nil || since.Before(*oldestPending) {
				oldestPending = &since
			}
			if isStalePending(since, cutoff) {
				stats.PendingOver30d++
			}
		}
	})
	if err != nil {
		return nil, fmt.Errorf("listing records for insight stats: %w", err)
	}
	stats.TotalPending = stats.ByStatus[StatusPending]
	stats.OldestPendingAt = oldestPending

	return stats, nil
}

// waitingSince is since when a pending insight waits: since it was found, or
// since it was sent to review again after a decline (#3338).
func waitingSince(r memory.Record) time.Time {
	sent, _ := r.Metadata[memory.MetaKeySentAt].(string)
	if at, err := time.Parse(time.RFC3339Nano, sent); err == nil {
		return at
	}
	return r.CreatedAt
}

// MarkApplied records that an insight has been applied to the data platform.
func (a *memoryInsightAdapter) MarkApplied(ctx context.Context, id, appliedBy, changesetRef string) error {
	meta := map[string]any{
		colAppliedBy:        appliedBy,
		metaKeyChangesetRef: changesetRef,
		metaKeyAppliedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		// Persist the applied status explicitly. The memory status of an
		// applied insight stays StatusActive (see mapInsightStatusToMemory),
		// so without this override resolveInsightStatus would report applied
		// insights as pending, inflating the pending count and leaving the
		// applied count at zero (mirrors MarkRolledBack / UpdateStatus).
		metaKeyInsightStatus: StatusApplied,
	}
	// Deliberately metadata-only: applied maps to active, and a legitimately
	// applied insight (approved -> applied) is already active, so the column
	// needs no change. Force-writing active here would resurrect a previously
	// archived insight (e.g. apply called on a rejected id, which the apply path
	// does not transition-validate) back into recall, re-opening #579.
	if err := a.store.Update(ctx, id, memory.RecordUpdate{
		Metadata: meta,
	}); err != nil {
		return fmt.Errorf("marking insight applied: %w", err)
	}
	return nil
}

// ReturnToReview sends an applied insight back to pending after a rollback
// (#1257). It reads the record first so the applied-only gate the postgres store
// expresses in its WHERE clause holds here too: an insight in any other state is
// left untouched, so a rollback can never resurrect one somebody has since
// rejected or superseded.
//
// The metadata write is a merge (memory.RecordUpdate applies `metadata || jsonb`),
// so applied_by, applied_at and changeset_ref survive as the record of the
// application that was reverted.
func (a *memoryInsightAdapter) ReturnToReview(ctx context.Context, id, rolledBackBy, changesetID string) (bool, error) {
	insight, err := a.Get(ctx, id)
	if err != nil {
		return false, fmt.Errorf("reading insight before returning it to review: %w", err)
	}
	if insight.Status != StatusApplied {
		return false, nil
	}

	meta := map[string]any{
		metaKeyReviewedBy:    rolledBackBy,
		metaKeyReviewNotes:   RollbackReviewNote(changesetID),
		metaKeyReviewedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		metaKeyInsightStatus: StatusPending,
	}
	if err := a.store.Update(ctx, id, memory.RecordUpdate{
		// A pending insight is an active record: the application is undone, so the
		// record goes back to exactly the state it was in before it was applied.
		Status:   mapInsightStatusToMemory(StatusPending),
		Metadata: meta,
	}); err != nil {
		return false, fmt.Errorf("returning insight to review: %w", err)
	}
	return true, nil
}

// MarkSuperseded retires one insight as superseded (#3022), recording who
// did it, when, the note and what replaced it in one write. The changeset an
// applied insight produced is not touched, and its application record
// (applied_by, applied_at, changeset_ref) is kept, since the metadata write is
// a merge.
func (a *memoryInsightAdapter) MarkSuperseded(ctx context.Context, id string, r Retirement) error {
	meta := map[string]any{
		metaKeyReviewedBy:    r.By,
		metaKeyReviewNotes:   r.Notes,
		metaKeyReviewedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		metaKeyInsightStatus: StatusSuperseded,
		metaKeySupersededBy:  r.SupersededBy,
	}
	if err := a.store.Update(ctx, id, memory.RecordUpdate{
		Status:   mapInsightStatusToMemory(StatusSuperseded),
		Metadata: meta,
		Based:    true,
	}); err != nil {
		return fmt.Errorf("superseding insight: %w", err)
	}
	return nil
}

// Supersede marks older insights for an entity as superseded by a newer one.
func (a *memoryInsightAdapter) Supersede(ctx context.Context, entityURN, excludeID string) (int, error) {
	// List active records for this entity. Scoped to the knowledge dimension
	// so we never supersede a non-knowledge memory record that happens to
	// reference the same entity URN.
	records, _, err := a.store.List(ctx, memory.Filter{
		Dimension: a.dimension,
		EntityURN: entityURN,
		Status:    memory.StatusActive,
		Limit:     memory.MaxLimit,
	})
	if err != nil {
		return 0, fmt.Errorf("listing records for supersede: %w", err)
	}

	count := 0
	for _, r := range records {
		if r.ID == excludeID {
			continue
		}
		// Only pending insights are superseded, matching the postgres store
		// (WHERE status = pending). Approved/applied/rejected insights map to
		// memory.StatusActive too, but they have been reviewed — a newer capture
		// must not clobber an already-applied insight for the same entity.
		if resolveInsightStatus(r) != StatusPending {
			continue
		}
		if err := a.store.Supersede(ctx, r.ID, excludeID); err != nil {
			return count, fmt.Errorf("superseding %s: %w", r.ID, err)
		}
		count++
	}

	return count, nil
}

// insightToRecord converts an Insight to a memory.Record.
func insightToRecord(insight Insight) memory.Record {
	metadata := map[string]any{}
	if len(insight.SuggestedActions) > 0 {
		metadata["suggested_actions"] = insight.SuggestedActions
	}
	if insight.SessionID != "" {
		metadata["session_id"] = insight.SessionID
	}
	if insight.ReviewedBy != "" {
		metadata[metaKeyReviewedBy] = insight.ReviewedBy
	}
	if insight.ReviewNotes != "" {
		metadata[metaKeyReviewNotes] = insight.ReviewNotes
	}
	if insight.AppliedBy != "" {
		metadata[colAppliedBy] = insight.AppliedBy
	}
	if insight.ChangesetRef != "" {
		metadata[metaKeyChangesetRef] = insight.ChangesetRef
	}

	relatedCols := make([]memory.RelatedColumn, len(insight.RelatedColumns))
	for i, rc := range insight.RelatedColumns {
		relatedCols[i] = memory.RelatedColumn{
			URN:       rc.URN,
			Column:    rc.Column,
			Relevance: rc.Relevance,
		}
	}

	sinkClass := insight.SinkClass
	if sinkClass == "" {
		sinkClass = memory.DeriveSinkClass(memory.DimensionKnowledge, len(insight.EntityURNs) > 0)
	}

	return memory.Record{
		ID:             insight.ID,
		CreatedBy:      insight.CapturedBy,
		Persona:        insight.Persona,
		Dimension:      memory.DimensionKnowledge,
		SinkClass:      sinkClass,
		Content:        insight.InsightText,
		Category:       insight.Category,
		Confidence:     insight.Confidence,
		Source:         insight.Source,
		EntityURNs:     insight.EntityURNs,
		RelatedColumns: relatedCols,
		Metadata:       metadata,
		Status:         mapInsightStatusToMemory(insight.Status),
	}
}

// sinkClassOrDerived returns the record's stored sink_class, or derives it from
// the dimension and entity URNs when the column is empty (rows captured before
// #633 added the column; the migration backfills most, this covers any straggler).
func sinkClassOrDerived(record memory.Record) string {
	if record.SinkClass != "" {
		return record.SinkClass
	}
	dim := record.Dimension
	if dim == "" {
		dim = memory.DimensionKnowledge
	}
	return memory.DeriveSinkClass(dim, len(record.EntityURNs) > 0)
}

// recordToInsight converts a memory.Record to an Insight.
func recordToInsight(record memory.Record) Insight {
	insight := Insight{
		ID:          record.ID,
		CreatedAt:   record.CreatedAt,
		CapturedBy:  record.CreatedBy,
		Persona:     record.Persona,
		Source:      record.Source,
		Category:    record.Category,
		InsightText: record.Content,
		Confidence:  record.Confidence,
		EntityURNs:  record.EntityURNs,
		Status:      resolveInsightStatus(record),
		// Derive the sink-class for rows captured before the column existed
		// (pre-#633 NULL/empty), so callers always see a populated class.
		SinkClass: sinkClassOrDerived(record),
	}

	// Extract RelatedColumns.
	for _, rc := range record.RelatedColumns {
		insight.RelatedColumns = append(insight.RelatedColumns, RelatedColumn{
			URN:       rc.URN,
			Column:    rc.Column,
			Relevance: rc.Relevance,
		})
	}

	extractInsightMetadata(record.Metadata, &insight)
	insight.Withdrawn = memory.Withdrawn(&record)
	insight.Version = record.Version()
	insight.ChangedBy, insight.ChangedAt = record.LastChange()
	insight.MayBeOutdated = record.Status == memory.StatusStale

	// Ensure non-nil slices.
	if insight.EntityURNs == nil {
		insight.EntityURNs = []string{}
	}
	if insight.RelatedColumns == nil {
		insight.RelatedColumns = []RelatedColumn{}
	}
	if insight.SuggestedActions == nil {
		insight.SuggestedActions = []SuggestedAction{}
	}

	return insight
}

// resolveInsightStatus determines the insight status from a memory record,
// preferring an explicit insight_status in metadata over the memory status mapping.
func resolveInsightStatus(record memory.Record) string {
	status := mapMemoryStatusToInsight(record.Status)
	if record.Metadata == nil {
		return status
	}
	// Prefer explicit insight_status (set by UpdateStatus/approve/reject).
	if v, ok := record.Metadata[metaKeyInsightStatus]; ok {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	// Fall back to legacy_status (set by migration from knowledge_insights).
	if v, ok := record.Metadata[metaKeyLegacyStatus]; ok {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return status
}

// extractInsightMetadata populates insight fields from the record metadata map.
func extractInsightMetadata(meta map[string]any, insight *Insight) {
	if meta == nil {
		return
	}
	extractMetadataString(meta, "session_id", &insight.SessionID)
	extractMetadataString(meta, metaKeyReviewedBy, &insight.ReviewedBy)
	extractMetadataString(meta, metaKeyReviewNotes, &insight.ReviewNotes)
	extractMetadataString(meta, colAppliedBy, &insight.AppliedBy)
	extractMetadataString(meta, metaKeyChangesetRef, &insight.ChangesetRef)
	extractMetadataString(meta, metaKeySupersededBy, &insight.SupersededBy)
	extractMetadataTime(meta, metaKeyReviewedAt, &insight.ReviewedAt)
	extractMetadataTime(meta, metaKeyAppliedAt, &insight.AppliedAt)

	if sa, ok := meta["suggested_actions"]; ok {
		b, _ := json.Marshal(sa)
		_ = json.Unmarshal(b, &insight.SuggestedActions)
	}
}

func extractMetadataString(meta map[string]any, key string, target *string) {
	if v, ok := meta[key]; ok {
		if s, ok := v.(string); ok {
			*target = s
		}
	}
}

// extractMetadataTime parses an RFC3339(Nano) timestamp string from metadata
// into target. A missing or unparseable value leaves target unchanged (nil).
func extractMetadataTime(meta map[string]any, key string, target **time.Time) {
	v, ok := meta[key]
	if !ok {
		return
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return
	}
	if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
		*target = &ts
	}
}

// mapInsightStatusToMemory converts insight statuses to memory statuses.
func mapInsightStatusToMemory(status string) string {
	switch status {
	case StatusPending, StatusApproved:
		return memory.StatusActive
	case StatusRejected:
		return memory.StatusArchived
	case StatusSuperseded:
		return memory.StatusSuperseded
	case StatusApplied:
		return memory.StatusActive // Applied insights stay active in memory
	default:
		return status
	}
}

// mapMemoryStatusToInsight converts memory statuses back to insight statuses.
func mapMemoryStatusToInsight(status string) string {
	switch status {
	case memory.StatusActive:
		return StatusPending
	case memory.StatusArchived:
		return StatusRejected
	case memory.StatusSuperseded:
		return StatusSuperseded
	default:
		return status
	}
}

// Verify interface compliance.
var _ InsightStore = (*memoryInsightAdapter)(nil)
