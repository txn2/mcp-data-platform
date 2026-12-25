// Package knowledge provides a knowledge capture toolkit for the MCP data platform.
package knowledge

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// category classifies the type of insight being captured.
type category string

// Valid insight categories.
const (
	categoryCorrection    category = "correction"
	categoryBusinessCtx   category = "business_context"
	categoryDataQuality   category = "data_quality"
	categoryUsageGuidance category = "usage_guidance"
	categoryRelationship  category = "relationship"
	categoryEnhancement   category = "enhancement"
)

// validCategories is the set of accepted category values.
var validCategories = map[category]bool{
	categoryCorrection:    true,
	categoryBusinessCtx:   true,
	categoryDataQuality:   true,
	categoryUsageGuidance: true,
	categoryRelationship:  true,
	categoryEnhancement:   true,
}

// ValidateCategory checks whether a category value is valid.
func ValidateCategory(c string) error {
	if c == "" {
		return errors.New("category is required and must be one of: correction, business_context, data_quality, usage_guidance, relationship, enhancement")
	}
	if !validCategories[category(c)] {
		return fmt.Errorf("invalid category %q: must be one of: correction, business_context, data_quality, usage_guidance, relationship, enhancement", c)
	}
	return nil
}

// confidence indicates how confident the submitter is in the insight.
type confidence string

// Valid confidence levels.
const (
	confidenceHigh   confidence = "high"
	confidenceMedium confidence = "medium"
	confidenceLow    confidence = "low"
)

// validConfidences is the set of accepted confidence values.
var validConfidences = map[confidence]bool{
	confidenceHigh:   true,
	confidenceMedium: true,
	confidenceLow:    true,
}

// ValidateConfidence checks whether a confidence value is valid.
// An empty string is valid and defaults to "medium".
func ValidateConfidence(c string) error {
	if c == "" {
		return nil
	}
	if !validConfidences[confidence(c)] {
		return fmt.Errorf("invalid confidence %q: must be one of: high, medium, low", c)
	}
	return nil
}

// NormalizeConfidence returns the confidence value, defaulting to "medium" if empty.
func NormalizeConfidence(c string) string {
	if c == "" {
		return string(confidenceMedium)
	}
	return c
}

// source indicates where the insight originated.
type source string

// Valid source values.
const (
	sourceUser           source = "user"
	sourceAgentDiscovery source = "agent_discovery"
	sourceEnrichmentGap  source = "enrichment_gap"
)

// validSources is the set of accepted source values.
var validSources = map[source]bool{
	sourceUser:           true,
	sourceAgentDiscovery: true,
	sourceEnrichmentGap:  true,
}

// ValidateSource checks whether a source value is valid.
// An empty string is valid and defaults to "user".
func ValidateSource(s string) error {
	if s == "" {
		return nil
	}
	if !validSources[source(s)] {
		return fmt.Errorf("invalid source %q: must be one of: user, agent_discovery, enrichment_gap", s)
	}
	return nil
}

// NormalizeSource returns the source value, defaulting to "user" if empty.
func NormalizeSource(s string) string {
	if s == "" {
		return string(sourceUser)
	}
	return s
}

// Insight validation constraints.
const (
	MinInsightTextLen   = 10
	MaxInsightTextLen   = 4000
	MaxEntityURNs       = 10
	MaxRelatedColumns   = 20
	MaxSuggestedActions = 5
	MaxApplyChanges     = 20
	MaxInsightIDs       = 50
)

// ValidateInsightText checks whether the insight text meets length requirements.
func ValidateInsightText(text string) error {
	if text == "" {
		return fmt.Errorf("insight_text is required (minimum %d characters)", MinInsightTextLen)
	}
	n := utf8.RuneCountInString(text)
	if n < MinInsightTextLen {
		return fmt.Errorf("insight_text must be at least %d characters (got %d)", MinInsightTextLen, n)
	}
	if n > MaxInsightTextLen {
		return fmt.Errorf("insight_text must be at most %d characters (got %d)", MaxInsightTextLen, n)
	}
	return nil
}

// actionType classifies a suggested catalog change.
type actionType string

// Valid action types.
const (
	actionUpdateDescription actionType = "update_description"
	actionAddTag            actionType = "add_tag"
	actionRemoveTag         actionType = "remove_tag"
	actionAddGlossaryTerm   actionType = "add_glossary_term"
	actionFlagQualityIssue  actionType = "flag_quality_issue"
	actionAddDocumentation  actionType = "add_documentation"
	actionAddCuratedQuery   actionType = "add_curated_query"

	// Structured properties and incidents.
	actionSetStructuredProperty    actionType = "set_structured_property"
	actionRemoveStructuredProperty actionType = "remove_structured_property"
	actionRaiseIncident            actionType = "raise_incident"
	actionResolveIncident          actionType = "resolve_incident"

	// Curation change types (#726). delete_tag takes a tag off every dataset
	// and column carrying it (entity_urn is the tag);
	// set_custom_property/remove_custom_property edit an entity's custom
	// properties, one key per change.
	actionDeleteTag            actionType = "delete_tag"
	actionSetCustomProperty    actionType = "set_custom_property"
	actionRemoveCustomProperty actionType = "remove_custom_property"

	// Context document actions.
	actionAddContextDocument    actionType = "add_context_document"
	actionUpdateContextDocument actionType = "update_context_document"
	actionRemoveContextDocument actionType = "remove_context_document"

	// Platform prompt action.
	actionAddPrompt actionType = "add_prompt"
)

// actionTypeList is a human-readable list of valid action types for error messages.
const actionTypeList = "update_description, add_tag, remove_tag, add_glossary_term, flag_quality_issue, " +
	"add_documentation, add_curated_query, set_structured_property, remove_structured_property, " +
	"raise_incident, resolve_incident, add_context_document, update_context_document, remove_context_document, " +
	"add_prompt, delete_tag, set_custom_property, remove_custom_property"

// validActionTypes is the set of accepted action type values.
var validActionTypes = map[actionType]bool{
	actionUpdateDescription:        true,
	actionAddTag:                   true,
	actionRemoveTag:                true,
	actionAddGlossaryTerm:          true,
	actionFlagQualityIssue:         true,
	actionAddDocumentation:         true,
	actionAddCuratedQuery:          true,
	actionSetStructuredProperty:    true,
	actionRemoveStructuredProperty: true,
	actionRaiseIncident:            true,
	actionResolveIncident:          true,
	actionAddContextDocument:       true,
	actionUpdateContextDocument:    true,
	actionRemoveContextDocument:    true,
	actionAddPrompt:                true,
	actionDeleteTag:                true,
	actionSetCustomProperty:        true,
	actionRemoveCustomProperty:     true,
}

// SuggestedAction represents a proposed catalog change.
type SuggestedAction struct {
	ActionType       string `json:"action_type" example:"update_description"`
	Target           string `json:"target" example:"amount"`
	Detail           string `json:"detail" example:"Gross margin before returns"`
	QuerySQL         string `json:"query_sql,omitempty"`
	QueryDescription string `json:"query_description,omitempty"`
}

// ValidateSuggestedActions validates a slice of suggested actions.
func ValidateSuggestedActions(actions []SuggestedAction) error {
	if len(actions) > MaxSuggestedActions {
		return fmt.Errorf("suggested_actions exceeds maximum of %d (got %d)", MaxSuggestedActions, len(actions))
	}
	for i, a := range actions {
		if !validActionTypes[actionType(a.ActionType)] {
			return fmt.Errorf("suggested_actions[%d]: invalid action_type %q: must be one of: %s", i, a.ActionType, actionTypeList)
		}
		if a.ActionType == string(actionAddCuratedQuery) && a.QuerySQL == "" {
			return fmt.Errorf("suggested_actions[%d]: query_sql is required for add_curated_query", i)
		}
	}
	return nil
}

// RelatedColumn represents a column related to an insight.
type RelatedColumn struct {
	URN       string `json:"urn" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Column    string `json:"column" example:"amount"`
	Relevance string `json:"relevance" example:"direct"`
}

// ValidateEntityURNs validates the entity URN slice.
func ValidateEntityURNs(urns []string) error {
	if len(urns) > MaxEntityURNs {
		return fmt.Errorf("entity_urns exceeds maximum of %d (got %d)", MaxEntityURNs, len(urns))
	}
	return nil
}

// ValidateRelatedColumns validates the related columns slice.
func ValidateRelatedColumns(cols []RelatedColumn) error {
	if len(cols) > MaxRelatedColumns {
		return fmt.Errorf("related_columns exceeds maximum of %d (got %d)", MaxRelatedColumns, len(cols))
	}
	return nil
}

// Insight represents a captured domain knowledge insight.
type Insight struct {
	ID               string            `json:"id" example:"a1b2c3d4e5f67890a1b2c3d4e5f67890"`
	CreatedAt        time.Time         `json:"created_at" example:"2026-01-15T14:30:00Z"`
	SessionID        string            `json:"session_id" example:"sess_abc123"`
	CapturedBy       string            `json:"captured_by" example:"analyst@example.com"`
	Persona          string            `json:"persona" example:"analyst"`
	Source           string            `json:"source" example:"user"`
	Category         string            `json:"category" example:"correction"`
	InsightText      string            `json:"insight_text" example:"The amount column represents gross margin before returns, not revenue."`
	Confidence       string            `json:"confidence" example:"high"`
	EntityURNs       []string          `json:"entity_urns"`
	RelatedColumns   []RelatedColumn   `json:"related_columns"`
	SuggestedActions []SuggestedAction `json:"suggested_actions"`
	Status           string            `json:"status" example:"pending"`
	// SinkClass is the #633 organizing axis carried onto the backing memory
	// record so the unified write path and apply_knowledge sink router can
	// route by it. Empty for insights captured before #633.
	SinkClass string `json:"sink_class,omitempty" example:"schema_entity"`

	// Lifecycle fields (populated by migrations 000007 and 000008)
	ReviewedBy  string     `json:"reviewed_by,omitempty" example:"admin@example.com"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	ReviewNotes string     `json:"review_notes,omitempty" example:"Verified with data engineering team"`
	// AppliedBy, AppliedAt and ChangesetRef record the last application. They are
	// retained when a rollback returns the insight to the review queue (#1257), so
	// the next reviewer sees the destination and changeset that were already tried
	// rather than deciding blind; a pending insight carrying them is one whose
	// application was reverted.
	AppliedBy    string     `json:"applied_by,omitempty"`
	AppliedAt    *time.Time `json:"applied_at,omitempty"`
	ChangesetRef string     `json:"changeset_ref,omitempty"`
	// SupersededBy is what replaced a superseded insight (#3022): another
	// insight or a knowledge page, as its mcp: reference. Empty when none was
	// named, or the insight is not superseded.
	SupersededBy string `json:"superseded_by,omitempty" example:"mcp:knowledge_page:orders-export"`

	// Version changes with everything a person changes of the insight and with a
	// decision on it. A decision sends the one it was made on.
	Version string `json:"version,omitempty" example:"9f2c1a7be0d4c853"`
	// ChangedBy made that version, at ChangedAt.
	ChangedBy string    `json:"-"`
	ChangedAt time.Time `json:"-"`

	// Withdrawn reports that the author forgot the record the insight is. Its
	// Status is still what a review last gave it, so a reader deciding on it
	// asks this first.
	Withdrawn bool `json:"-"`

	// MayBeOutdated reports that a table it is about was marked as outdated,
	// and the author has not said since that it is still right (#3341).
	MayBeOutdated bool `json:"-"`
}

// Insight status constants.
const (
	StatusPending    = "pending"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
	StatusApplied    = "applied"
	StatusSuperseded = "superseded"
)

// Apply-knowledge action names exposed by the apply_knowledge MCP tool.
const (
	actionBulkReview     = "bulk_review"
	actionReview         = "review"
	actionSynthesize     = "synthesize"
	actionApply          = "apply"
	actionApprove        = "approve"
	actionReject         = "reject"
	actionRollback       = "rollback"
	actionListChangesets = "list_changesets"
	// actionBulkUntag removes a tag from every entity that carries it (#726). It is
	// a top-level action rather than a per-entity change because it fans out across
	// the entities a search finds, recording one changeset that lists them.
	actionBulkUntag = "bulk_untag"
	// actionSupersede retires insights as superseded, naming what replaced
	// them, without touching the changeset an applied one produced (#3022).
	actionSupersede = "supersede"
)

// validTransitions defines allowed status transitions.
//
// applied -> pending is the rollback edge (#1257): reverting a changeset undoes
// the application, so the insight goes back to the one state the review queue is
// made of instead of a terminal rolled_back nobody would ever see again. It keeps
// its applied_by/applied_at/changeset_ref, so the reviewer who sees it next knows
// what was already tried. Discarding an insight stays reject's job.
var validTransitions = map[string]map[string]bool{
	StatusPending: {
		StatusApproved:   true,
		StatusRejected:   true,
		StatusSuperseded: true,
	},
	StatusApproved: {
		StatusApplied:  true,
		StatusRejected: true,
	},
	StatusApplied: {
		StatusPending: true,
		// An applied fact that went out of date is retired without rolling
		// back the changeset it produced (#3022): the text it wrote stays,
		// often corrected by hand since, and the insight leaves search.
		StatusSuperseded: true,
	},
}

// ValidateStatusTransition checks whether a status transition is allowed.
func ValidateStatusTransition(from, to string) error {
	allowed, ok := validTransitions[from]
	if !ok || !allowed[to] {
		return &TransitionError{From: from, To: to}
	}
	return nil
}

// TransitionError refuses a decision that an insight cannot take from where it
// stands.
type TransitionError struct{ From, To string }

func (e *TransitionError) Error() string {
	return fmt.Sprintf("invalid status transition from %q to %q", e.From, e.To)
}

// InsightFilter defines filtering criteria for listing insights.
type InsightFilter struct {
	Status     string
	Category   string
	EntityURN  string
	CapturedBy string
	Confidence string
	Source     string
	Since      *time.Time
	Until      *time.Time
	Limit      int
	Offset     int
	// OrderCreatedAsc lists insights oldest-first (created_at ASC) instead of the
	// default newest-first (created_at DESC). The review queue uses it to work the
	// oldest, stalest review debt first (#764).
	OrderCreatedAsc bool
	// Shared lists the applied insights of every capturer rather than one
	// owner's. Like InsightSearchQuery.Shared it overrides CapturedBy and Status
	// together, so listing across owners cannot be reached without pinning the
	// applied status (#980 B2).
	Shared bool
}

// DefaultLimit is the default page size for list queries.
const DefaultLimit = 20

// MaxLimit is the maximum page size for list queries.
const MaxLimit = 100

// EffectiveLimit returns the limit to use, applying defaults and caps.
func (f *InsightFilter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultLimit
	}
	if f.Limit > MaxLimit {
		return MaxLimit
	}
	return f.Limit
}

// InsightStats holds aggregated insight statistics.
type InsightStats struct {
	TotalPending int                    `json:"total_pending"`
	ByEntity     []EntityInsightSummary `json:"by_entity"`
	ByCategory   map[string]int         `json:"by_category"`
	ByConfidence map[string]int         `json:"by_confidence"`
	ByStatus     map[string]int         `json:"by_status"`
	// OldestPendingAt is the created_at of the oldest pending insight, or nil
	// when the pending queue is empty. It surfaces review-queue staleness so
	// pending insights do not silently age (#764).
	OldestPendingAt *time.Time `json:"oldest_pending_at,omitempty"`
	// PendingOver30d counts pending insights older than
	// PendingStalenessThresholdDays, the accumulating review debt (#764).
	PendingOver30d int `json:"pending_over_30d"`
}

// PendingStalenessThresholdDays is the age, in days, at or past which a pending
// insight is counted as stale review debt (reported as pending_over_30d). An
// unreviewed queue erodes the knowledge flywheel, so this threshold makes the
// aging visible to reviewers and to agents nudging them (#764). "At or past"
// (age >= threshold) matches the portal's age badge, which flags a row stale at
// the same 30-day mark, so the count and the badge never disagree.
const PendingStalenessThresholdDays = 30

// PendingReview is the lightweight review-queue summary: the pending count and
// its staleness rollup, without the by-category/by-confidence group-bys that the
// full InsightStats carries. It lets platform_info surface the review-debt nudge
// per session without the heavier Stats fan-out (#764).
type PendingReview struct {
	TotalPending    int        `json:"total_pending"`
	OldestPendingAt *time.Time `json:"oldest_pending_at,omitempty"`
	PendingOver30d  int        `json:"pending_over_30d"`
}

// pendingStalenessCutoff returns the timestamp at or before which a pending
// insight is counted as stale review debt (aged >= PendingStalenessThresholdDays).
func pendingStalenessCutoff(now time.Time) time.Time {
	return now.Add(-PendingStalenessThresholdDays * 24 * time.Hour)
}

// isStalePending reports whether a pending insight created at created is stale
// review debt relative to cutoff, i.e. aged at least the threshold. The single
// definition (created <= cutoff) is shared by every path that counts stale debt
// so the postgres, memory, and in-memory rollups agree at the boundary.
func isStalePending(created, cutoff time.Time) bool {
	return !created.After(cutoff)
}

// pendingStalenessFromInsights computes the oldest pending created_at (nil when
// none) and the stale count from an in-memory pending set, so the itemized
// bulk_review path (which already holds every pending insight) reports the same
// staleness rollup as the counts path without a second store query.
func pendingStalenessFromInsights(pending []Insight, cutoff time.Time) (oldest *time.Time, over30d int) {
	for i := range pending {
		created := pending[i].CreatedAt
		if oldest == nil || created.Before(*oldest) {
			c := created
			oldest = &c
		}
		if isStalePending(created, cutoff) {
			over30d++
		}
	}
	return oldest, over30d
}

// EntityInsightSummary summarizes insights for a single entity.
type EntityInsightSummary struct {
	EntityURN  string   `json:"entity_urn"`
	Count      int      `json:"count"`
	Categories []string `json:"categories"`
	LatestAt   string   `json:"latest_at"`
}

// InsightUpdate holds fields that can be edited on a non-applied insight.
type InsightUpdate struct {
	InsightText string `json:"insight_text,omitempty"`
	Category    string `json:"category,omitempty"`
	Confidence  string `json:"confidence,omitempty"`
}

// Changeset records one apply: its changes, the catalog changes it wrote, and
// the insights it promoted.
type Changeset struct {
	ID               string         `json:"id" example:"cs_x1y2z3a4b5c6d7e8"`
	CreatedAt        time.Time      `json:"created_at" example:"2026-01-15T16:00:00Z"`
	TargetURN        string         `json:"target_urn" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	ChangeType       string         `json:"change_type" example:"update_description"`
	PreviousValue    map[string]any `json:"previous_value"`
	NewValue         map[string]any `json:"new_value"`
	SourceInsightIDs []string       `json:"source_insight_ids"`
	ApprovedBy       string         `json:"approved_by" example:"admin@example.com"`
	AppliedBy        string         `json:"applied_by" example:"admin@example.com"`
	RolledBack       bool           `json:"rolled_back" example:"false"`
	RolledBackBy     string         `json:"rolled_back_by,omitempty"`
	RolledBackAt     *time.Time     `json:"rolled_back_at,omitempty"`
	// Targets are the places the changeset wrote when it wrote several (#3573),
	// in the order written, and empty when TargetURN is the one it wrote.
	Targets []ChangesetTarget `json:"targets"`
}

// ChangesetTarget is one place a changeset wrote, with its values before and
// after.
type ChangesetTarget struct {
	TargetURN     string         `json:"target_urn" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	ChangeType    string         `json:"change_type" example:"update_description"`
	PreviousValue map[string]any `json:"previous_value"`
	NewValue      map[string]any `json:"new_value"`
}

// Places are the places a changeset wrote, whether one or several.
func (cs *Changeset) Places() []ChangesetTarget {
	if len(cs.Targets) > 0 {
		return cs.Targets
	}
	return []ChangesetTarget{{
		TargetURN: cs.TargetURN, ChangeType: cs.ChangeType, PreviousValue: cs.PreviousValue, NewValue: cs.NewValue,
	}}
}

// ChangeTypeOf is the change type a changeset records for one place it wrote,
// or its own when it wrote no place of that name.
func (cs *Changeset) ChangeTypeOf(target string) string {
	for _, place := range cs.Targets {
		if place.TargetURN == target {
			return place.ChangeType
		}
	}
	return cs.ChangeType
}

// at is the changeset as if it had written only one of its places.
func (cs Changeset) at(place ChangesetTarget) Changeset {
	cs.TargetURN, cs.ChangeType = place.TargetURN, place.ChangeType
	cs.PreviousValue, cs.NewValue, cs.Targets = place.PreviousValue, place.NewValue, []ChangesetTarget{}
	return cs
}

// ChangesetFilter defines filtering criteria for listing changesets.
type ChangesetFilter struct {
	// IDs are the changesets the caller may see, nil for every one.
	IDs       []string
	EntityURN string
	AppliedBy string
	// SourceInsightID filters to changesets whose source_insight_ids array
	// contains this insight id (the thread -> insight -> changeset bridge).
	SourceInsightID string
	Since           *time.Time
	Until           *time.Time
	RolledBack      *bool
	Limit           int
	Offset          int
}

// EffectiveLimit returns the limit to use, applying defaults and caps.
func (f *ChangesetFilter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultLimit
	}
	if f.Limit > MaxLimit {
		return MaxLimit
	}
	return f.Limit
}

// ApplyChange is a single change an apply writes to the catalog.
type ApplyChange struct {
	ChangeType       string `json:"change_type"`
	Target           string `json:"target"`
	Detail           string `json:"detail"`
	QuerySQL         string `json:"query_sql,omitempty"`
	QueryDescription string `json:"query_description,omitempty"`
	// Edits change parts of the current description in place of detail
	// (update_description only, #2984), in the anchored-edit grammar of
	// knowledge pages; BaseVersion, when set, is the description version they
	// were composed against, and a description written since refuses them.
	Edits       []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion int              `json:"base_version,omitempty"`
}

// ValidateApplyChanges validates the changes slice for the apply action.
func ValidateApplyChanges(changes []ApplyChange) error {
	if len(changes) == 0 {
		return errors.New("changes is required and must not be empty")
	}
	if len(changes) > MaxApplyChanges {
		return fmt.Errorf("changes exceeds maximum of %d (got %d)", MaxApplyChanges, len(changes))
	}
	for i, c := range changes {
		if err := validateApplyChange(c); err != nil {
			return fmt.Errorf("changes[%d]: %w", i, err)
		}
	}
	return nil
}

// validateApplyChange checks a single change for required fields.
func validateApplyChange(c ApplyChange) error {
	if !validActionTypes[actionType(c.ChangeType)] {
		return fmt.Errorf("invalid change_type %q: must be one of: %s", c.ChangeType, actionTypeList)
	}
	if err := validateDescriptionEdits(c); err != nil {
		return err
	}
	return validateChangeRequiredFields(c)
}

// validateDescriptionEdits checks a change's edits and base_version (#2984):
// only update_description takes them, and edits replace detail rather than
// joining it.
func validateDescriptionEdits(c ApplyChange) error {
	if c.ChangeType != string(actionUpdateDescription) {
		if len(c.Edits) > 0 || c.BaseVersion != 0 {
			return fmt.Errorf("edits and base_version apply to update_description only, not %s", c.ChangeType)
		}
		return nil
	}
	if len(c.Edits) > 0 && c.Detail != "" {
		return errors.New("update_description takes detail (the whole new description) or edits (changes to the current one), not both")
	}
	if c.BaseVersion < 0 {
		return errors.New("base_version must not be negative")
	}
	return nil
}

// validateChangeRequiredFields checks type-specific required fields for a change.
func validateChangeRequiredFields(c ApplyChange) error {
	switch c.ChangeType {
	case string(actionAddCuratedQuery):
		return requireField(c.QuerySQL, "query_sql is required for add_curated_query")
	case string(actionAddContextDocument):
		if c.Target == "" || c.Detail == "" {
			return errors.New("target (title) and detail (content) are required for add_context_document")
		}
	case string(actionUpdateContextDocument):
		return requireField(c.Target, "target (document ID) is required for update_context_document")
	case string(actionRemoveContextDocument):
		return requireField(c.Target, "target (document ID) is required for remove_context_document")
	case string(actionAddPrompt):
		return validateAddPromptFields(c)
	case string(actionSetCustomProperty):
		if c.Target == "" || c.Detail == "" {
			return errors.New("target (property key) and detail (value) are required for set_custom_property")
		}
	case string(actionRemoveCustomProperty):
		return requireField(c.Target, "target (property key) is required for remove_custom_property")
	}
	return nil
}

// RequiredFieldError is a sentinel-like error for missing required fields.
type RequiredFieldError string

// Error implements the error interface.
func (e RequiredFieldError) Error() string { return string(e) }

// requireField returns an error with the given message if value is empty.
func requireField(value, msg string) error {
	if value == "" {
		return RequiredFieldError(msg)
	}
	return nil
}

// validateAddPromptFields validates required fields for the add_prompt change type.
func validateAddPromptFields(c ApplyChange) error {
	if c.Target == "" {
		return errors.New("target (prompt name) is required for add_prompt")
	}
	if c.Detail == "" {
		return errors.New("detail (prompt content) is required for add_prompt")
	}
	return nil
}

// EntityMetadata is the summary of an entity's curation that review,
// synthesize and a changeset's before-image carry.
type EntityMetadata struct {
	Description   string   `json:"description"`
	Tags          []string `json:"tags"`
	GlossaryTerms []string `json:"glossary_terms"`
	Owners        []string `json:"owners"`
}

// ProposedChange represents a deterministic change proposal from synthesis.
type ProposedChange struct {
	ChangeType       string   `json:"change_type"`
	Target           string   `json:"target"`
	CurrentValue     string   `json:"current_value"`
	SuggestedValue   string   `json:"suggested_value"`
	SourceInsightIDs []string `json:"source_insight_ids"`
}

// actionList is the human-readable list of valid apply_knowledge actions.
const actionList = "bulk_review, review, synthesize, apply, approve, reject, supersede, rollback, list_changesets, bulk_untag"

// ValidateAction checks whether an action value is valid.
func ValidateAction(action string) error {
	validActions := map[string]bool{
		actionBulkReview:     true,
		actionReview:         true,
		actionSynthesize:     true,
		actionApply:          true,
		actionApprove:        true,
		actionReject:         true,
		actionRollback:       true,
		actionListChangesets: true,
		actionBulkUntag:      true,
		actionSupersede:      true,
	}
	if action == "" {
		return fmt.Errorf("action is required and must be one of: %s", actionList)
	}
	if !validActions[action] {
		return fmt.Errorf("invalid action %q: must be one of: %s", action, actionList)
	}
	return nil
}
