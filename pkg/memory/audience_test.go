package memory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const orders = "mcp:dataset:(trino,warehouse,hive.sales.orders)"

func TestWhoCanReadARecord(t *testing.T) {
	status := func(s string) map[string]any { return map[string]any{MetaKeyInsightStatus: s} }
	for name, c := range map[string]struct {
		record  Record
		who     string
		persona string
	}{
		"a preference":                   {Record{Dimension: DimensionPreference, Status: StatusActive}, AudienceAssistant, ""},
		"a memory about a table":         {Record{Dimension: DimensionPreference, Status: StatusActive, EntityURNs: []string{orders}}, AudienceAssistant, "analyst"},
		"one that is out of date":        {Record{Dimension: DimensionPreference, Status: StatusStale, EntityURNs: []string{orders}}, AudienceAssistant, ""},
		"a forgotten memory":             {Record{Dimension: DimensionPreference, Status: StatusArchived, EntityURNs: []string{orders}}, AudienceAuthor, ""},
		"an insight that waits":          {Record{Dimension: DimensionKnowledge, Status: StatusActive, EntityURNs: []string{orders}, Metadata: status(InsightStatusPending)}, AudienceReviewers, ""},
		"one without a review status":    {Record{Dimension: DimensionKnowledge, Status: StatusActive, EntityURNs: []string{orders}}, AudienceReviewers, ""},
		"an approved insight":            {Record{Dimension: DimensionKnowledge, Status: StatusActive, EntityURNs: []string{orders}, Metadata: status("approved")}, AudienceReviewers, "analyst"},
		"an applied insight":             {Record{Dimension: DimensionKnowledge, Status: StatusActive, EntityURNs: []string{orders}, Metadata: status(InsightStatusApplied)}, AudienceEveryone, "analyst"},
		"a declined insight":             {Record{Dimension: DimensionKnowledge, Status: StatusArchived, Metadata: status("rejected")}, AudienceReviewers, ""},
		"an insight that was taken back": {Record{Dimension: DimensionKnowledge, Status: StatusArchived, Metadata: status(InsightStatusPending)}, AudienceAuthor, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c.record.CreatedBy, c.record.Persona = "ann@example.com", "analyst"
			got := AudienceOf(&c.record)
			assert.Equal(t, Audience{Who: c.who, Persona: c.persona}, got)
			assert.True(t, Reader{Email: "ann@example.com"}.CanRead(&c.record))
			assert.True(t, Reader{All: true}.CanRead(&c.record))
			assert.Equal(t, c.who == AudienceEveryone, Reader{Email: "ben@example.com"}.CanRead(&c.record))
			assert.Equal(t, c.who == AudienceEveryone || c.who == AudienceReviewers, Reader{Email: "lena@example.com", Reviews: true}.CanRead(&c.record))
		})
	}
}

func TestNobodyWithoutAnAddressHasARecord(t *testing.T) {
	assert.False(t, Reader{}.Wrote(&Record{}))
	assert.False(t, Reader{}.CanRead(&Record{Dimension: DimensionPreference, Status: StatusActive}))
	_, err := Reader{}.Own(Filter{})
	require.ErrorIs(t, err, ErrNoAddress)
	_, err = Reader{Reviews: true}.Listing(Filter{})
	require.ErrorIs(t, err, ErrNoAddress)
	own, err := Reader{Email: "ann@example.com"}.Listing(Filter{Status: StatusActive})
	require.NoError(t, err)
	assert.Equal(t, Filter{Status: StatusActive, CreatedBy: "ann@example.com"}, own)
	all, err := Reader{All: true}.Listing(Filter{})
	require.NoError(t, err)
	assert.Empty(t, all.CreatedBy)
}
