package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/pagepassage"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// statusNotFound is what a review says of an id it cannot answer for: one that
// names nothing, a memory that is not an insight, or an insight its author
// withdrew, which are not told apart.
const statusNotFound = "not_found"

// minActionText is the least of one suggested action's text an answer gives
// when the insight alone is longer than an answer holds.
const minActionText = 200

// unreturnedInsight is an insight a review named and did not return, and why:
// the status it has when it is not pending, or statusNotFound.
type unreturnedInsight struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// reviewShape is what each item of an itemized review carries beside the
// insight itself.
type reviewShape struct {
	// actions gives the suggested actions themselves, beside their count.
	actions bool
	// pages gives the candidate pages, and the answer their sections.
	pages bool
}

// item is one insight as the review returns it, before its candidate pages are
// found.
func (s reviewShape) item(in Insight) bulkReviewItem {
	item := bulkReviewItem{SuggestedActionsCount: len(in.SuggestedActions)}
	if s.actions {
		item.SuggestedActions = append([]SuggestedAction{}, in.SuggestedActions...)
	}
	if s.pages {
		item.CandidatePages = []CandidatePage{}
	}
	in.SuggestedActions = nil
	item.Insight = in
	return item
}

// items is each insight as the review returns it.
func (s reviewShape) items(insights []Insight) []bulkReviewItem {
	items := make([]bulkReviewItem, len(insights))
	for i := range insights {
		items[i] = s.item(insights[i])
		items[i].fitActions(bulkReviewItemBudgetBytes)
	}
	return items
}

// size is what one insight takes of a page's byte budget: its item in the
// indented form the answer is written in, and the room its candidate pages are
// given once the page is cut. It is measured on the item rather than estimated
// by field, so the two cannot drift; no field of an item can fail to marshal.
func (s reviewShape) size(in Insight) int {
	b, _ := json.MarshalIndent(s.item(in), "", "  ")
	if s.pages {
		return len(b) + candidatePagesReserve
	}
	return len(b)
}

// fitActions cuts the suggested actions of an item that alone takes more than
// budget, marking it: at most MaxSuggestedActions of them, and of their texts
// what the budget leaves. What an insight suggests has no length limit, and
// the first item of a page is returned whatever it takes.
func (it *bulkReviewItem) fitActions(budget int) {
	if whole, _ := json.MarshalIndent(it, "", "  "); len(whole) <= budget {
		return
	}
	if len(it.SuggestedActions) == 0 {
		return
	}
	it.SuggestedActionsTruncated = true
	it.SuggestedActions = it.SuggestedActions[:min(len(it.SuggestedActions), MaxSuggestedActions)]
	var fields []*string
	for i := range it.SuggestedActions {
		a := &it.SuggestedActions[i]
		fields = append(fields, &a.ActionType, &a.Target, &a.Detail, &a.QuerySQL, &a.QueryDescription)
	}
	texts := make([]string, len(fields))
	for i, f := range fields {
		texts[i], *f = *f, ""
	}
	bare, _ := json.MarshalIndent(it, "", "  ")
	fitted, _ := pagepassage.Fit(texts, max(budget-len(bare), len(texts)*minActionText), budget)
	for i, f := range fields {
		*f = fitted[i]
	}
}

// reviewNamed answers a bulk_review that names insights (#3224): each pending
// one in full, with what it suggests, inside the budget a page of the queue
// has, and for each other id its status, so one stale id does not fail the
// call. Whoever calls it holds apply_knowledge, which already lists every
// pending insight's text.
func (t *Toolkit) reviewNamed(ctx context.Context, input applyKnowledgeInput) (*mcp.CallToolResult, any, error) {
	pending, others, err := t.namedInsights(ctx, distinctIDs(input.InsightIDs))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	limit := input.Limit
	if limit <= 0 {
		limit = MaxInsightIDs
	}
	shape := reviewShape{actions: true, pages: !input.OmitCandidatePages}
	page := pageInsightsBudgeted(pending, input.Offset, limit, bulkReviewItemBudgetBytes, shape.size)
	result := map[string]any{"not_pending": others}
	t.addReviewPage(ctx, result, page, shape)
	return toolkit.JSONResultTyped(result)
}

// namedInsights is the pending insights among ids, in the order named, and
// what the others are.
func (t *Toolkit) namedInsights(ctx context.Context, ids []string) ([]Insight, []unreturnedInsight, error) {
	found := make([]*Insight, len(ids))
	var (
		mu     sync.Mutex
		failed error
	)
	eachOf(len(ids), func(i int) {
		insight, err := openInsight(ctx, t.store, ids[i])
		if err != nil && !errors.Is(err, ErrInsightNotFound) {
			mu.Lock()
			defer mu.Unlock()
			failed = errors.Join(failed, err)
			return
		}
		found[i] = insight
	})
	if failed != nil {
		return nil, nil, fmt.Errorf("failed to read the insights: %w", failed)
	}
	pending, others := []Insight{}, []unreturnedInsight{}
	for i, insight := range found {
		switch {
		case insight == nil:
			others = append(others, unreturnedInsight{ID: ids[i], Status: statusNotFound})
		case insight.Status != StatusPending:
			others = append(others, unreturnedInsight{ID: ids[i], Status: insight.Status})
		default:
			pending = append(pending, *insight)
		}
	}
	return pending, others, nil
}

// openInsight reads an insight a reviewer may decide on. An id that names
// nothing, a memory that is not an insight and an insight its author withdrew
// are each ErrInsightNotFound.
func openInsight(ctx context.Context, store InsightStore, id string) (*Insight, error) {
	insight, err := store.Get(ctx, id)
	switch {
	case errors.Is(err, memory.ErrRecordNotFound), errors.Is(err, ErrInsightNotFound):
		return nil, fmt.Errorf("insight %s: %w", id, ErrInsightNotFound)
	case err != nil:
		return nil, fmt.Errorf("insight %s: %w", id, err)
	case insight == nil || insight.Withdrawn:
		return nil, fmt.Errorf("insight %s: %w", id, ErrInsightNotFound)
	}
	return insight, nil
}

// distinctIDs is ids with the blanks and repeats left out, in order.
func distinctIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
