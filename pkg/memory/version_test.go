package memory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A person's own text cannot make a record a reviewed insight.
func TestOwnMetadata(t *testing.T) {
	given := map[string]any{"note": "mine", MetaKeyInsightStatus: "approved", "reviewed_by": "boss@example.com", "applied_at": "now"}
	assert.Equal(t, map[string]any{"note": "mine"}, OwnMetadata(given))
	assert.Len(t, given, 4, "what the caller holds is left as it was")
	assert.Nil(t, OwnMetadata(nil))
}

func TestReviewStatus(t *testing.T) {
	for want, r := range map[string]Record{
		"approved":              {Status: StatusArchived, Metadata: map[string]any{MetaKeyInsightStatus: "approved", MetaKeyLegacyStatus: "rejected"}},
		"applied":               {Metadata: map[string]any{MetaKeyLegacyStatus: "applied"}},
		insightStatusRejected:   {Status: StatusArchived},
		InsightStatusSuperseded: {Status: StatusSuperseded},
		InsightStatusPending:    {Status: StatusActive, Metadata: map[string]any{MetaKeyInsightStatus: 7}},
	} {
		assert.Equal(t, want, r.ReviewStatus())
	}
}

// The version moves with what a person changes and with a decision, and not
// with what the platform notes by itself.
func TestVersionMovesWithWhatAPersonChanges(t *testing.T) {
	base := func() Record {
		return Record{Content: "Sales are net.", Dimension: "business", Category: "definition", EntityURNs: []string{"mcp:dataset:a"}, Status: StatusActive, Metadata: map[string]any{}}
	}
	was := base()
	for name, change := range map[string]func(*Record){
		"text":     func(r *Record) { r.Content = "Sales are gross." },
		"kind":     func(r *Record) { r.Category = "correction" },
		"about":    func(r *Record) { r.EntityURNs = nil },
		"decided":  func(r *Record) { r.Metadata[MetaKeyInsightStatus] = "approved" },
		"remark":   func(r *Record) { r.Metadata["review_notes"] = "right" },
		"replaced": func(r *Record) { r.Status = StatusSuperseded },
	} {
		now := base()
		change(&now)
		assert.NotEqual(t, was.Version(), now.Version(), name)
	}
	for name, change := range map[string]func(*Record){
		"looked at":   func(r *Record) { r.Metadata[MetaKeyRecallCheck] = "2026-12-01" },
		"stale":       func(r *Record) { r.Status = StatusStale },
		"saved again": func(r *Record) { r.UpdatedAt = time.Now() },
	} {
		now := base()
		change(&now)
		assert.Equal(t, was.Version(), now.Version(), name)
	}
}

func TestLastChange(t *testing.T) {
	decided := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	r := Record{CreatedBy: "ana@example.com", UpdatedAt: decided, Metadata: map[string]any{"reviewed_by": "boss@example.com", "reviewed_at": decided.Format(time.RFC3339Nano)}}
	by, at := r.LastChange()
	assert.Equal(t, "boss@example.com", by)
	assert.True(t, decided.Equal(at))
	r.UpdatedAt = decided.Add(time.Hour)
	by, at = r.LastChange()
	assert.Equal(t, "ana@example.com", by, "its owner changed it after the decision")
	assert.Equal(t, r.UpdatedAt, at)
}
