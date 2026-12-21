package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// reviewed runs one bulk_review and returns its answer.
func reviewed(t *testing.T, tk *Toolkit, input applyKnowledgeInput) map[string]any {
	t.Helper()
	input.Action = actionBulkReview
	res, _, err := tk.handleApplyKnowledge(context.Background(), nil, input)
	require.NoError(t, err)
	require.False(t, res.IsError)
	return parseJSONResult(t, res)
}

func rowsOf(m map[string]any, key string) []map[string]any {
	list, _ := m[key].([]any)
	out := make([]map[string]any, len(list))
	for i := range list {
		out[i], _ = list[i].(map[string]any)
	}
	return out
}

func TestReviewNamed_ReturnsThePendingInFullAndSaysWhatTheOthersAre(t *testing.T) {
	store := &fullSpyStore{Insights: []Insight{
		{ID: "p1", Status: StatusPending, InsightText: "first", SuggestedActions: []SuggestedAction{
			{ActionType: testActionAddTag, Detail: "pii"}, {ActionType: "add_curated_query", QuerySQL: "SELECT 1"},
		}},
		{ID: "p2", Status: StatusPending, InsightText: "second"},
		{ID: "a1", Status: StatusApplied},
		{ID: "w1", Status: StatusPending, Withdrawn: true},
	}}
	tk := newApplyToolkit(t, store, &spyChangesetStore{}, newFakeCatalog())

	// Naming insights is enough: itemize is implied, and blanks and repeats
	// are read once, in the order named.
	out := reviewed(t, tk, applyKnowledgeInput{InsightIDs: []string{"p2", " p1 ", "", "p2", "a1", "w1", "none"}})
	rows := rowsOf(out, "insights")
	require.Len(t, rows, 2)
	assert.Equal(t, "p2", rows[0]["id"])
	assert.Equal(t, []any{}, rows[0]["suggested_actions"], "an insight that suggests nothing says so")
	assert.Equal(t, "first", rows[1]["insight_text"])
	assert.Equal(t, float64(2), rows[1]["suggested_actions_count"])
	actions := rowsOf(rows[1], "suggested_actions")
	require.Len(t, actions, 2)
	assert.Equal(t, "SELECT 1", actions[1]["query_sql"])
	assert.NotContains(t, rows[1], "suggested_actions_truncated")
	assert.Equal(t, []map[string]any{
		{"id": "a1", "status": StatusApplied}, {"id": "w1", "status": "not_found"}, {"id": "none", "status": "not_found"},
	}, rowsOf(out, "not_pending"))
	assert.Equal(t, float64(2), out["returned"])
	assert.NotContains(t, out, "next_offset")
}

func TestReviewNamed_AStoreThatFailsFailsTheCall(t *testing.T) {
	tk := newApplyToolkit(t, &fullSpyStore{GetErr: errors.New("connection refused")}, &spyChangesetStore{}, newFakeCatalog())
	res, _, err := tk.handleApplyKnowledge(context.Background(), nil, applyKnowledgeInput{Action: actionBulkReview, InsightIDs: []string{"p1"}})
	require.NoError(t, err)
	assert.True(t, res.IsError, "an insight that could not be read is not said to be missing")
}

func TestReviewNamed_NoStoreFindsNothing(t *testing.T) {
	tk, err := New(testName, nil)
	require.NoError(t, err)
	tk.SetApplyConfig(ApplyConfig{Enabled: true}, nil, nil)
	out := reviewed(t, tk, applyKnowledgeInput{InsightIDs: []string{"p1"}})
	assert.Equal(t, []map[string]any{{"id": "p1", "status": "not_found"}}, rowsOf(out, "not_pending"))
	assert.Equal(t, []any{}, out["insights"])
}

// TestReviewNamed_StaysInTheBudget: long insights are paged, and one whose
// actions alone are past the budget is cut to it and says so.
func TestReviewNamed_StaysInTheBudget(t *testing.T) {
	insights, ids := make([]Insight, 0, 20), make([]string, 0, 20)
	for i := range 20 {
		id := fmt.Sprintf("p%02d", i)
		ids = append(ids, id)
		insights = append(insights, Insight{ID: id, Status: StatusPending, SuggestedActions: []SuggestedAction{{ActionType: "add_curated_query", QuerySQL: strings.Repeat("SELECT 1; ", 600)}}})
	}
	tk := newApplyToolkit(t, &fullSpyStore{Insights: insights}, &spyChangesetStore{}, newFakeCatalog())
	seen, offset := 0, 0
	for range len(ids) {
		out := reviewed(t, tk, applyKnowledgeInput{InsightIDs: ids, Offset: offset, OmitCandidatePages: true})
		raw, err := json.MarshalIndent(out["insights"], "", "  ")
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw), bulkReviewItemBudgetBytes*11/10)
		seen += len(rowsOf(out, "insights"))
		next, ok := out["next_offset"].(float64)
		if !ok {
			break
		}
		assert.Equal(t, true, out["page_size_capped"])
		offset = int(next)
	}
	assert.Equal(t, len(ids), seen)

	actions := make([]SuggestedAction, 0, 40)
	for range 40 {
		actions = append(actions, SuggestedAction{ActionType: "add_curated_query", Detail: "short", QuerySQL: strings.Repeat("SELECT '<é>' ", 5000)})
	}
	huge := &fullSpyStore{Insights: []Insight{{ID: "huge", Status: StatusPending, SuggestedActions: actions}}}
	tk = newApplyToolkit(t, huge, &spyChangesetStore{}, newFakeCatalog())
	row := rowsOf(reviewed(t, tk, applyKnowledgeInput{InsightIDs: []string{"huge"}}), "insights")[0]
	assert.Equal(t, true, row["suggested_actions_truncated"])
	assert.Equal(t, float64(40), row["suggested_actions_count"])
	cut := rowsOf(row, "suggested_actions")
	require.Len(t, cut, MaxSuggestedActions)
	assert.Equal(t, "short", cut[0]["detail"], "a text that fits is whole")
	raw, err := json.MarshalIndent(row, "", "  ")
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), bulkReviewItemBudgetBytes*11/10)
	assert.Len(t, huge.Insights[0].SuggestedActions[0].QuerySQL, len(actions[0].QuerySQL), "the stored insight is not cut")
}

func TestFitActions_AnItemWithNoActionsIsLeftAlone(t *testing.T) {
	item := reviewShape{actions: true}.item(Insight{InsightText: strings.Repeat("x", 100)})
	item.fitActions(10)
	assert.False(t, item.SuggestedActionsTruncated)
}

// TestBulkReview_WithoutCandidatePagesHoldsMore: the room set aside for them
// is used for insights, and no search for them is made.
func TestBulkReview_WithoutCandidatePagesHoldsMore(t *testing.T) {
	insights := make([]Insight, 0, 60)
	for i := range 60 {
		insights = append(insights, Insight{ID: fmt.Sprintf("i%02d", i), Status: StatusPending, InsightText: "topic1 changed", CreatedAt: time.Now()})
	}
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{policyPage("p", "## topic1\n\ntext")}}
	tk := newApplyToolkit(t, &fullSpyStore{Insights: insights}, &spyChangesetStore{}, newFakeCatalog())
	tk.SetPageWriter(pw)
	tk.SetPageGuards(knowledgepage.PageGuards{}, topicEmbedder{})

	with := reviewed(t, tk, applyKnowledgeInput{Itemize: true, Limit: MaxLimit})
	without := reviewed(t, tk, applyKnowledgeInput{Itemize: true, Limit: MaxLimit, OmitCandidatePages: true})
	assert.Greater(t, len(rowsOf(without, "insights")), len(rowsOf(with, "insights")))
	assert.Contains(t, with, "sections")
	assert.NotEmpty(t, rowsOf(with, "insights")[0]["candidate_pages"])
	assert.NotContains(t, without, "sections")
	assert.NotContains(t, rowsOf(without, "insights")[0], "candidate_pages")
	assert.NotContains(t, rowsOf(without, "insights")[0], "suggested_actions")
}

// TestReviewDecisions_AWithdrawnInsightStaysWithdrawn: approving or
// superseding one would write it back to active.
func TestReviewDecisions_AWithdrawnInsightStaysWithdrawn(t *testing.T) {
	store := &fullSpyStore{Insights: []Insight{{ID: "w1", Status: StatusPending, Withdrawn: true}}}
	tk := newApplyToolkit(t, store, &spyChangesetStore{}, newFakeCatalog())
	for _, action := range []string{actionApprove, actionReject} {
		res, _, err := tk.handleApplyKnowledge(context.Background(), nil, applyKnowledgeInput{Action: action, InsightIDs: []string{"w1"}})
		require.NoError(t, err)
		out := parseJSONResult(t, res)
		assert.Equal(t, float64(0), out[fieldUpdated])
		assert.Equal(t, []any{"w1: not found"}, out["errors"])
	}
	assert.Empty(t, store.StatusCalls)
	retiring := &retiringStore{fullSpyStore: store}
	assert.ErrorIs(t, SupersedeInsight(context.Background(), retiring, nil, "w1", Retirement{}), ErrInsightNotFound)
}

func TestWithdrawn(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		meta   map[string]any
		want   bool
	}{
		"active pending":              {memory.StatusActive, map[string]any{metaKeyInsightStatus: StatusPending}, false},
		"rejected by a review":        {memory.StatusArchived, map[string]any{metaKeyInsightStatus: StatusRejected}, false},
		"rejected before the overlay": {memory.StatusArchived, map[string]any{metaKeyLegacyStatus: StatusRejected}, false},
		"forgotten while pending":     {memory.StatusArchived, map[string]any{metaKeyInsightStatus: StatusPending}, true},
		"forgotten once applied":      {memory.StatusArchived, map[string]any{metaKeyInsightStatus: StatusApplied}, true},
		"forgotten with no overlay":   {memory.StatusArchived, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			got := recordToInsight(memory.Record{Status: tc.status, Metadata: tc.meta})
			assert.Equal(t, tc.want, got.Withdrawn)
		})
	}
}
