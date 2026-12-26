// Package memory provides persistent memory storage for agent and analyst sessions.
package memory

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// LOCOMO dimension values.
const (
	DimensionKnowledge    = "knowledge"
	DimensionEvent        = "event"
	DimensionEntity       = "entity"
	DimensionRelationship = "relationship"
	DimensionPreference   = "preference"
)

// validDimensions is the set of accepted dimension values.
var validDimensions = map[string]bool{
	DimensionKnowledge:    true,
	DimensionEvent:        true,
	DimensionEntity:       true,
	DimensionRelationship: true,
	DimensionPreference:   true,
}

// Sink-class values (#633): the single organizing axis for the unified
// memory_capture write path. Each maps to a dimension and a review/promotion
// policy. personal_preference and episodic_event stay as live memory;
// business_knowledge, schema_entity, and operational_rule are reviewed and
// promotable to a canonical sink (the catalog for schema_entity; wiki/rules
// deferred).
const (
	SinkPersonalPreference = "personal_preference"
	SinkBusinessKnowledge  = "business_knowledge"
	SinkSchemaEntity       = "schema_entity"
	SinkOperationalRule    = "operational_rule"
	SinkEpisodicEvent      = "episodic_event"
)

// validSinkClasses is the set of accepted sink-class values.
var validSinkClasses = map[string]bool{
	SinkPersonalPreference: true,
	SinkBusinessKnowledge:  true,
	SinkSchemaEntity:       true,
	SinkOperationalRule:    true,
	SinkEpisodicEvent:      true,
}

// SinkClassDimension returns the LOCOMO dimension a sink-class is stored under.
// The three reviewed classes all live in the knowledge dimension; preference
// and event have their own.
func SinkClassDimension(sinkClass string) string {
	switch sinkClass {
	case SinkPersonalPreference:
		return DimensionPreference
	case SinkEpisodicEvent:
		return DimensionEvent
	default:
		return DimensionKnowledge
	}
}

// SinkClassIsLive reports whether a sink-class is live-for-the-capturer on
// write (no review). personal_preference and episodic_event are personal and
// live immediately; the rest are reviewed before promotion to a shared sink.
func SinkClassIsLive(sinkClass string) bool {
	return sinkClass == SinkPersonalPreference || sinkClass == SinkEpisodicEvent
}

// ValidateSinkClass checks whether a sink-class value is valid.
func ValidateSinkClass(s string) error {
	if !validSinkClasses[s] {
		return fmt.Errorf("invalid sink_class %q: must be one of: personal_preference, business_knowledge, schema_entity, operational_rule, episodic_event", s)
	}
	return nil
}

// DeriveSinkClass infers the sink-class of a pre-#633 record from its dimension
// and whether it carries entity URNs, matching the 000069 backfill so reads are
// consistent for rows captured before the column existed.
func DeriveSinkClass(dimension string, hasEntityURNs bool) string {
	switch dimension {
	case DimensionPreference:
		return SinkPersonalPreference
	case DimensionEvent:
		return SinkEpisodicEvent
	case DimensionEntity:
		return SinkSchemaEntity
	case DimensionRelationship:
		return SinkBusinessKnowledge
	case DimensionKnowledge:
		if hasEntityURNs {
			return SinkSchemaEntity
		}
		return SinkBusinessKnowledge
	default:
		return SinkBusinessKnowledge
	}
}

// Insight-overlay metadata keys and the pending status value (#296/#633). A
// knowledge-dimension memory record carries insight review state and catalog
// proposals in its metadata, so the knowledge toolkit's apply_knowledge reads it
// as an insight while the memory toolkit's memory_capture writes it directly,
// without either toolkit importing the other. These string values are the single
// source of truth for that convention.
const (
	MetaKeyInsightStatus    = "insight_status"
	MetaKeySuggestedActions = "suggested_actions"
	MetaKeySessionID        = "session_id"
	// MetaKeyLegacyStatus holds the original review status of an insight migrated
	// from the old knowledge_insights table (migration 000031). Those rows carry
	// no insight_status key, so legacy_status is the pending source for migrated
	// candidates. resolveInsightStatus falls back to it after insight_status, and
	// the enrichment push gate must honor both keys (#745).
	MetaKeyLegacyStatus = "legacy_status"
	// MetaKeySentAt is when a declined insight was corrected and sent to review
	// again (#3338). How long it waits is counted from there.
	MetaKeySentAt = "sent_at"
	// MetaKeyStillRight holds the references of the tables a person was asked
	// about after they changed, when the person said that the memory is still
	// right (#3341): the staleness check does not mark it for them again.
	MetaKeyStillRight = "still_right"
	// MetaKeySources holds the calls a capture confirms, as mcp:call:<event_id>
	// references (#1321). It is how an agent says "this query answered the
	// question": the call catalog reads the key to decide that the record it
	// names was satisfied, and the description the capture carries is what
	// makes the query worth reusing. Not a review-state key, but stored beside
	// them for the same reason — the two toolkits agree on the convention
	// without importing each other.
	MetaKeySources = "sources"
	// MetaKeyRecallCheck records where a capture's recall-first check stands
	// (#1987). A capture is stored before it is embedded, so the check that
	// finds the records it restates runs when the index job writes its vector:
	// RecallCheckPending until then, RecallCheckDone after.
	MetaKeyRecallCheck = "recall_check"
	// MetaKeySimilarExisting holds the records the recall-first check found
	// similar to a capture but not close enough to supersede, as {id, score}
	// pairs, so the owner can decide whether to consolidate them.
	MetaKeySimilarExisting = "similar_existing"
	InsightStatusPending   = "pending"
	// InsightStatusApproved and InsightStatusApplied are the two a reviewer said
	// yes to.
	InsightStatusApproved = "approved"
	InsightStatusApplied  = "applied"
	// InsightStatusSuperseded mirrors knowledgekit.StatusSuperseded. It is the
	// review-status counterpart of the StatusSuperseded lifecycle column: when a
	// record is superseded, its insight review status must follow, or the insights
	// read path (which filters on insight_status) keeps surfacing the stale record.
	InsightStatusSuperseded = "superseded"
	// RecallCheckPending and RecallCheckDone are the MetaKeyRecallCheck values.
	RecallCheckPending = "pending"
	RecallCheckDone    = "done"
)

// Status values for memory records.
const (
	StatusActive     = "active"
	StatusStale      = "stale"
	StatusSuperseded = "superseded"
	StatusArchived   = "archived"
)

// validStatuses is the set of accepted status values.
var validStatuses = map[string]bool{
	StatusActive:     true,
	StatusStale:      true,
	StatusSuperseded: true,
	StatusArchived:   true,
}

// Category values for memory records.
const (
	CategoryCorrection    = "correction"
	CategoryBusinessCtx   = "business_context"
	CategoryDataQuality   = "data_quality"
	CategoryUsageGuidance = "usage_guidance"
	CategoryRelationship  = "relationship"
	CategoryEnhancement   = "enhancement"
	CategoryGeneral       = "general"
)

// validCategories is the set of accepted category values.
var validCategories = map[string]bool{
	CategoryCorrection:    true,
	CategoryBusinessCtx:   true,
	CategoryDataQuality:   true,
	CategoryUsageGuidance: true,
	CategoryRelationship:  true,
	CategoryEnhancement:   true,
	CategoryGeneral:       true,
}

// Source values for memory records.
const (
	SourceUser           = "user"
	SourceAgentDiscovery = "agent_discovery"
	SourceEnrichmentGap  = "enrichment_gap"
	SourceAutomation     = "automation"
	SourceLineageEvent   = "lineage_event"
)

// validSources is the set of accepted source values.
var validSources = map[string]bool{
	SourceUser:           true,
	SourceAgentDiscovery: true,
	SourceEnrichmentGap:  true,
	SourceAutomation:     true,
	SourceLineageEvent:   true,
}

// Confidence values for memory records.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

// validConfidences is the set of accepted confidence values.
var validConfidences = map[string]bool{
	ConfidenceHigh:   true,
	ConfidenceMedium: true,
	ConfidenceLow:    true,
}

// Validation constraints.
const (
	MinContentLen    = 10
	MaxContentLen    = 4000
	MaxEntityURNs    = 10
	MaxRelatedCols   = 20
	DefaultLimit     = 20
	MaxLimit         = 100
	DefaultDimension = DimensionKnowledge
)

// Record represents a single memory record.
type Record struct {
	ID        string    `json:"id" example:"mem_a1b2c3d4e5f6"`
	CreatedAt time.Time `json:"created_at" example:"2026-03-18T08:11:08Z"`
	UpdatedAt time.Time `json:"updated_at" example:"2026-03-18T08:11:08Z"`
	CreatedBy string    `json:"created_by" example:"sarah.chen@example.com"`
	Persona   string    `json:"persona" example:"admin"`
	Dimension string    `json:"dimension" example:"knowledge"`
	// SinkClass is the #633 organizing axis (personal_preference,
	// business_knowledge, schema_entity, operational_rule, episodic_event). It
	// drives routing in the unified write path. Empty on rows captured before
	// the axis existed; DeriveSinkClass reconstructs it from Dimension on read.
	SinkClass      string          `json:"sink_class,omitempty" example:"schema_entity"`
	Content        string          `json:"content" example:"The daily_sales table in the retail schema is partitioned by date."`
	Category       string          `json:"category" example:"business_context"`
	Confidence     string          `json:"confidence" example:"high"`
	Source         string          `json:"source" example:"user"`
	EntityURNs     []string        `json:"entity_urns"`
	RelatedColumns []RelatedColumn `json:"related_columns"`
	Embedding      []float32       `json:"embedding,omitempty"`
	// EmbeddingModel records the provider model that produced Embedding
	// (e.g. "nomic-embed-text"); EmbeddingTextHash is the SHA-256 of the
	// content fed to the embedder. They are the breadcrumbs the indexjobs
	// memory consumer uses to dedup re-embeds and detect model-swap gaps.
	// The synchronous write path stamps both when the embedder is healthy;
	// they are empty/nil on rows embedded before the column existed or
	// saved during an embedder outage (the reconciler later backfills).
	EmbeddingModel    string         `json:"embedding_model,omitempty"`
	EmbeddingTextHash []byte         `json:"embedding_text_hash,omitempty"`
	Metadata          map[string]any `json:"metadata"`
	Status            string         `json:"status" example:"active"`
	StaleReason       string         `json:"stale_reason,omitempty"`
	StaleAt           *time.Time     `json:"stale_at,omitempty"`
	LastVerified      *time.Time     `json:"last_verified,omitempty"`
}

// RelatedColumn represents a column related to a memory record.
type RelatedColumn struct {
	URN       string `json:"urn" example:"mcp:dataset:(trino,warehouse,hive.sales.orders)"`
	Column    string `json:"column" example:"amount"`
	Relevance string `json:"relevance" example:"direct"`
}

// Filter defines criteria for listing memory records.
type Filter struct {
	CreatedBy string
	Persona   string
	Dimension string
	// SinkClass filters on the #633 organizing axis (personal_preference,
	// business_knowledge, schema_entity, operational_rule, episodic_event). It is
	// the lifecycle axis the portal Memory view browses by; unlike Dimension, it
	// distinguishes the three reviewable knowledge-dimension classes from one
	// another.
	SinkClass string
	Category  string
	Status    string
	// InsightStatus restricts to one exact insight review status (pending,
	// approved, applied, ...) read from the record's insight overlay metadata,
	// which is finer than Status: pending, approved and applied all store as
	// StatusActive. Empty means no insight-status predicate. Only
	// knowledge-dimension records carry the overlay, so a non-empty value on
	// another dimension matches nothing.
	InsightStatus string
	Source        string
	EntityURN     string
	// EntityLinked restricts to records carrying at least one entity URN --
	// the records whose truth a catalog can be asked about. The staleness
	// watcher filters by it so its batch of N is N checkable records rather
	// than N rows of which some cannot be checked at all (#1625).
	EntityLinked bool
	Since        *time.Time
	Until        *time.Time
	Limit        int
	Offset       int
	// SortBy overrides the default ordering column (created_at). It must
	// be a key of ValidSortColumns; unknown columns fall back to the
	// default. ORDER BY cannot be parameterized, so the column is spliced
	// into SQL and only allowlisted values are accepted.
	SortBy string
	// SortDirection is one of SortAsc, SortDesc, SortAscNullsFirst, or
	// SortDescNullsLast. Unknown values fall back to SortDesc.
	SortDirection string
}

// Sort directions accepted by Filter.SortDirection.
const (
	SortAsc           = "ASC"
	SortDesc          = "DESC"
	SortAscNullsFirst = "ASC NULLS FIRST"
	SortDescNullsLast = "DESC NULLS LAST"
)

// ValidSortColumns lists memory-record columns that Filter.SortBy may
// reference. Only these values are ever spliced into an ORDER BY clause.
var ValidSortColumns = map[string]bool{
	"created_at":    true,
	"updated_at":    true,
	"last_verified": true,
	"confidence":    true,
}

// validSortDirections guards the direction half of the ORDER BY splice.
var validSortDirections = map[string]bool{
	SortAsc:           true,
	SortDesc:          true,
	SortAscNullsFirst: true,
	SortDescNullsLast: true,
}

// EffectiveLimit returns the limit capped to MaxLimit, defaulting to DefaultLimit.
func (f *Filter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultLimit
	}
	if f.Limit > MaxLimit {
		return MaxLimit
	}
	return f.Limit
}

// RecordUpdate holds fields that can be updated on a memory record.
type RecordUpdate struct {
	Content    string
	Category   string
	Confidence string
	Dimension  string
	// Status transitions the record's lifecycle column (active, archived,
	// superseded). Empty leaves it unchanged. Required so a status change made
	// via Update (e.g. an insight rejection that maps to archived) moves the
	// status column, not just metadata, so status-filtered reads honor it.
	Status    string
	Metadata  map[string]any
	Embedding []float32
	// EmbeddingModel and EmbeddingTextHash travel with Embedding: when an
	// update re-embeds changed content, the write path stamps the model
	// and content hash alongside the new vector so the row's breadcrumbs
	// stay consistent with the embedding the indexjobs consumer dedups on.
	EmbeddingModel    string
	EmbeddingTextHash []byte
	// KeepUpdatedAt leaves updated_at as it was: a write the platform makes
	// about the record, such as the recall check's result, rather than an edit
	// of it. updated_at is the record's last edit, and the retention sweep
	// reads it as an archived record's archive time (#2217, #2218).
	KeepUpdatedAt bool
	// Based compares the record with the version that the context carries
	// (WithVersion), when there is one, and refuses the write when the record
	// has another one by now.
	Based bool
}

// ValidateDimension checks whether a dimension value is valid.
func ValidateDimension(d string) error {
	if d == "" {
		return nil
	}
	if !validDimensions[d] {
		return fmt.Errorf("invalid dimension %q: must be one of: knowledge, event, entity, relationship, preference", d)
	}
	return nil
}

// ValidateCategory checks whether a category value is valid.
func ValidateCategory(c string) error {
	if c == "" {
		return nil
	}
	if !validCategories[c] {
		return fmt.Errorf("invalid category %q: must be one of: correction, business_context, data_quality, usage_guidance, relationship, enhancement, general", c)
	}
	return nil
}

// ValidateConfidence checks whether a confidence value is valid.
func ValidateConfidence(c string) error {
	if c == "" {
		return nil
	}
	if !validConfidences[c] {
		return fmt.Errorf("invalid confidence %q: must be one of: high, medium, low", c)
	}
	return nil
}

// ValidateSource checks whether a source value is valid.
func ValidateSource(s string) error {
	if s == "" {
		return nil
	}
	if !validSources[s] {
		return fmt.Errorf("invalid source %q: must be one of: user, agent_discovery, enrichment_gap, automation, lineage_event", s)
	}
	return nil
}

// ValidateStatus checks whether a status value is valid.
func ValidateStatus(s string) error {
	if s == "" {
		return nil
	}
	if !validStatuses[s] {
		return fmt.Errorf("invalid status %q: must be one of: active, stale, superseded, archived", s)
	}
	return nil
}

// ValidateContent checks content length constraints.
// Length is measured in characters, as every limit on text here is.
func ValidateContent(text string) error {
	if text == "" {
		return fmt.Errorf("content is required (minimum %d characters)", MinContentLen)
	}
	n := utf8.RuneCountInString(text)
	if n < MinContentLen {
		return fmt.Errorf("content must be at least %d characters (got %d)", MinContentLen, n)
	}
	if n > MaxContentLen {
		return fmt.Errorf("content must be at most %d characters (got %d)", MaxContentLen, n)
	}
	return nil
}

// ValidateEntityURNs checks the entity URN slice length.
func ValidateEntityURNs(urns []string) error {
	if len(urns) > MaxEntityURNs {
		return fmt.Errorf("entity_urns exceeds maximum of %d (got %d)", MaxEntityURNs, len(urns))
	}
	return nil
}

// ValidateRelatedColumns checks the related columns slice length.
func ValidateRelatedColumns(cols []RelatedColumn) error {
	if len(cols) > MaxRelatedCols {
		return fmt.Errorf("related_columns exceeds maximum of %d (got %d)", MaxRelatedCols, len(cols))
	}
	return nil
}

// NormalizeConfidence returns the confidence value, defaulting to "medium".
func NormalizeConfidence(c string) string {
	if c == "" {
		return ConfidenceMedium
	}
	return c
}

// NormalizeSource returns the source value, defaulting to "user".
func NormalizeSource(s string) string {
	if s == "" {
		return SourceUser
	}
	return s
}

// NormalizeEntityURNs returns the entity URNs a record is about, trimmed, with
// blanks and repeats removed and the caller's order kept.
//
// A record is about an entity once. A repeat carries no information and is not
// harmless: every surface that lists these renders one badge per URN keyed by
// the URN itself, so a duplicate silently drops out of the list it was supposed
// to be in. Normalizing on the write path is what keeps the stored record equal
// to what it means.
func NormalizeEntityURNs(urns []string) []string {
	if len(urns) == 0 {
		return urns
	}
	seen := make(map[string]struct{}, len(urns))
	out := make([]string, 0, len(urns))
	for _, urn := range urns {
		trimmed := strings.TrimSpace(urn)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// NormalizeDimension returns the dimension value, defaulting to "knowledge".
func NormalizeDimension(d string) string {
	if d == "" {
		return DefaultDimension
	}
	return d
}

// NormalizeCategory returns the category value, defaulting to "business_context".
func NormalizeCategory(c string) string {
	if c == "" {
		return CategoryBusinessCtx
	}
	return c
}
