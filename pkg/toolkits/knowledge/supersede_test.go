package knowledge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// retiringStore is the spy store with the supersede write, applying it the
// way the memory adapter does: status, review fields and replacement in one
// write, the application record kept.
type retiringStore struct {
	*fullSpyStore
	retired []Retirement
	err     error
}

func (s *retiringStore) MarkSuperseded(_ context.Context, id string, r Retirement) error {
	if s.err != nil {
		return s.err
	}
	s.retired = append(s.retired, r)
	for i := range s.Insights {
		if s.Insights[i].ID == id {
			s.Insights[i].Status = StatusSuperseded
			s.Insights[i].ReviewedBy = r.By
			s.Insights[i].ReviewNotes = r.Notes
			s.Insights[i].SupersededBy = r.SupersededBy
		}
	}
	return nil
}

func appliedInsight(id string) Insight {
	at := time.Now()
	return Insight{ID: id, Status: StatusApplied, AppliedBy: "a@example.com", AppliedAt: &at, ChangesetRef: "cs-1"}
}

func newRetiringStore(insights ...Insight) *retiringStore {
	return &retiringStore{fullSpyStore: &fullSpyStore{Insights: insights}}
}

// pagesWith holds knowledge page kp_1 at slug.
func pagesWith(slug string) *fakePageWriter {
	pw := newFakePageWriter()
	pw.pages[slug] = &knowledgepage.Page{ID: "kp_1", Slug: slug}
	return pw
}

func TestSupersedeInsight(t *testing.T) {
	ctx := context.Background()

	t.Run("an applied insight is superseded and keeps its application", func(t *testing.T) {
		store := newRetiringStore(appliedInsight("i1"))
		err := SupersedeInsight(ctx, store, pagesWith("orders-export"), "i1",
			Retirement{By: "rev@example.com", Notes: "export is hourly now", SupersededBy: "mcp:knowledge_page:orders-export"})
		require.NoError(t, err)
		got := store.Insights[0]
		assert.Equal(t, StatusSuperseded, got.Status)
		assert.Equal(t, "mcp:knowledge_page:orders-export", got.SupersededBy)
		assert.Equal(t, "rev@example.com", got.ReviewedBy)
		assert.Equal(t, "export is hourly now", got.ReviewNotes)
		assert.Equal(t, "cs-1", got.ChangesetRef, "the changeset reference stays")
	})

	t.Run("a pending insight is superseded as before, with no replacement", func(t *testing.T) {
		store := newRetiringStore(Insight{ID: "i1", Status: StatusPending})
		require.NoError(t, SupersedeInsight(ctx, store, nil, "i1", Retirement{By: "rev"}))
		assert.Equal(t, StatusSuperseded, store.Insights[0].Status)
		assert.Empty(t, store.Insights[0].SupersededBy)
	})

	t.Run("an insight replacement is written canonically", func(t *testing.T) {
		store := newRetiringStore(appliedInsight("i1"), Insight{ID: "i2", Status: StatusApplied})
		require.NoError(t, SupersedeInsight(ctx, store, nil, "i1", Retirement{SupersededBy: " mcp:insight:i2 "}))
		assert.Equal(t, "mcp:insight:i2", store.retired[0].SupersededBy)
	})

	refused := []struct {
		name  string
		store InsightStore
		pages PageLookup
		id    string
		by    string
		want  error
	}{
		{"a store that cannot retire", &fullSpyStore{Insights: []Insight{appliedInsight("i1")}}, nil, "i1", "", ErrSupersedeUnavailable},
		{"an unknown insight", newRetiringStore(), nil, "nope", "", ErrInsightNotFound},
		{"a rejected insight", newRetiringStore(Insight{ID: "i1", Status: StatusRejected}), nil, "i1", "", ErrSupersedeTransition},
		{"an approved insight not yet applied", newRetiringStore(Insight{ID: "i1", Status: StatusApproved}), nil, "i1", "", ErrSupersedeTransition},
		{"a missing page", newRetiringStore(appliedInsight("i1")), pagesWith("a"), "i1", "mcp:knowledge_page:b", ErrBadReplacement},
		{"a page with no page store", newRetiringStore(appliedInsight("i1")), nil, "i1", "mcp:knowledge_page:a", ErrBadReplacement},
		{"a missing insight", newRetiringStore(appliedInsight("i1")), nil, "i1", "mcp:insight:i9", ErrBadReplacement},
		{"itself", newRetiringStore(appliedInsight("i1")), nil, "i1", "mcp:insight:i1", ErrBadReplacement},
		{"another kind of reference", newRetiringStore(appliedInsight("i1")), nil, "i1", "mcp:asset:a1", ErrBadReplacement},
		{"not a reference", newRetiringStore(appliedInsight("i1")), nil, "i1", "the new page", ErrBadReplacement},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			err := SupersedeInsight(ctx, tc.store, tc.pages, tc.id, Retirement{SupersededBy: tc.by})
			require.ErrorIs(t, err, tc.want)
			if rs, ok := tc.store.(*retiringStore); ok {
				assert.Empty(t, rs.retired, "nothing is written on a refusal")
			}
		})
	}

	t.Run("a page found by its id", func(t *testing.T) {
		store := newRetiringStore(appliedInsight("i1"))
		require.NoError(t, SupersedeInsight(ctx, store, pagesWith("orders"), "i1", Retirement{SupersededBy: "mcp:knowledge_page:kp_1"}))
	})

	t.Run("a write failure is reported", func(t *testing.T) {
		store := newRetiringStore(appliedInsight("i1"))
		store.err = errors.New("db down")
		err := SupersedeInsight(ctx, store, nil, "i1", Retirement{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "superseding i1")
	})
}

func TestHandleSupersede(t *testing.T) {
	store := newRetiringStore(appliedInsight("i1"), Insight{ID: "i2", Status: StatusRejected})
	tk := newApplyToolkit(t, store, &spyChangesetStore{}, newFakeCatalog())
	tk.SetPageWriter(pagesWith("orders-export"))
	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserID: "rev@example.com"})

	res, _, err := tk.handleApplyKnowledge(ctx, nil, applyKnowledgeInput{
		Action: actionSupersede, InsightIDs: []string{"i1", "i2"},
		SupersededBy: "mcp:knowledge_page:orders-export", ReviewNotes: "hourly now",
	})
	require.NoError(t, err)
	require.False(t, res.IsError)
	m := parseJSONResult(t, res)
	assert.InDelta(t, 1, m["updated"], 0)
	assert.InDelta(t, 2, m["total"], 0)
	assert.Len(t, m["errors"], 1)
	assert.Equal(t, "rev@example.com", store.Insights[0].ReviewedBy)
	assert.Empty(t, store.StatusCalls, "supersede does not go through UpdateStatus")

	res, _, err = tk.handleApplyKnowledge(ctx, nil, applyKnowledgeInput{Action: actionSupersede})
	require.NoError(t, err)
	assert.True(t, res.IsError, "insight_ids is required")
}

func TestValidateStatusTransition_AppliedToSuperseded(t *testing.T) {
	require.NoError(t, ValidateStatusTransition(StatusApplied, StatusSuperseded))
	require.Error(t, ValidateStatusTransition(StatusApplied, StatusRejected))
}

func TestMemoryInsightAdapter_MarkSuperseded(t *testing.T) {
	store := &mockMemoryStore{}
	adapter, ok := NewMemoryInsightAdapter(store).(InsightRetirer)
	require.True(t, ok, "the memory adapter retires insights")
	r := Retirement{By: "rev@example.com", Notes: "hourly now", SupersededBy: "mcp:knowledge_page:kp_1"}
	require.NoError(t, adapter.MarkSuperseded(context.Background(), "ins-001", r))
	assert.Equal(t, "ins-001", store.updateID)
	assert.Equal(t, memory.StatusSuperseded, store.updateData.Status)
	assert.Equal(t, StatusSuperseded, store.updateData.Metadata[metaKeyInsightStatus])
	assert.Equal(t, "rev@example.com", store.updateData.Metadata[metaKeyReviewedBy])
	assert.Equal(t, "hourly now", store.updateData.Metadata[metaKeyReviewNotes])
	assert.Equal(t, "mcp:knowledge_page:kp_1", store.updateData.Metadata[metaKeySupersededBy])
	assert.NotEmpty(t, store.updateData.Metadata[metaKeyReviewedAt])
	assert.NotContains(t, store.updateData.Metadata, metaKeyChangesetRef, "the application record is kept by the merge")

	var got Insight
	extractInsightMetadata(store.updateData.Metadata, &got)
	assert.Equal(t, "mcp:knowledge_page:kp_1", got.SupersededBy)

	store.updateErr = errors.New("down")
	require.Error(t, adapter.MarkSuperseded(context.Background(), "ins-001", r))
}

func TestReviewFailure(t *testing.T) {
	cases := map[error]int{
		ErrInsightNotFound:      404,
		ErrSupersedeTransition:  409,
		ErrBadReplacement:       400,
		ErrSupersedeUnavailable: 501,
		errors.New("db down"):   500,
	}
	for err, want := range cases {
		if got, _ := ReviewFailure(err); got != want {
			t.Errorf("ReviewFailure(%v) = %d, want %d", err, got, want)
		}
	}
}

func TestReview(t *testing.T) {
	store := newRetiringStore(Insight{ID: "i1", Status: StatusPending}, appliedInsight("i2"))
	require.NoError(t, Review(context.Background(), store, nil, "i1", Decision{Status: StatusApproved, By: "rev", Notes: "ok"}))
	assert.Equal(t, StatusApproved, store.Insights[0].Status)
	require.NoError(t, Review(context.Background(), store, nil, "i2", Decision{Status: StatusSuperseded, By: "rev"}))
	assert.Equal(t, StatusSuperseded, store.Insights[1].Status)
}
