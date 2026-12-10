package knowledge

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// rankedPages is a page writer whose search answers the same ranking for
// every probe, safely from several goroutines.
type rankedPages struct {
	*fakePageWriter
	mu      sync.Mutex
	results []knowledgepage.ScoredPage
	err     error
	probes  int
}

func (r *rankedPages) SemanticSearch(context.Context, []float32, int) ([]knowledgepage.ScoredPage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.probes++
	return r.results, r.err
}

func scored(id string, score float64, builtin bool) knowledgepage.ScoredPage {
	return knowledgepage.ScoredPage{Page: knowledgepage.Page{ID: id, Slug: id + "-slug", Title: id + " title", Builtin: builtin}, Score: score}
}

// TestCandidatePages holds #2985: each insight lists at most three pages, best
// first, never a built-in page or one under the floor, and [] for none.
func TestCandidatePages(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{
		scored("a", 0.95, false), scored("builtin", 0.9, true), scored("b", 0.8, false),
		scored("c", 0.7, false), scored("d", 0.6, false), scored("far", 0.2, false),
	}}
	tk := &Toolkit{pageWriter: pw, embeddingProv: fakeEmbedder{}}
	insights := []Insight{{ID: "i1", InsightText: "orders refresh hourly"}, {ID: "i2", InsightText: "x"}, {ID: "i3", InsightText: "y"}}
	got := tk.candidatePages(context.Background(), insights)
	require.Len(t, got, 3)
	for _, id := range []string{"i1", "i2", "i3"} {
		require.Len(t, got[id], maxCandidatePages)
		assert.Equal(t, "a", got[id][0].ID, "the closest page first")
		assert.Equal(t, "a-slug", got[id][0].Slug)
		assert.Equal(t, []string{"a", "b", "c"}, []string{got[id][0].ID, got[id][1].ID, got[id][2].ID})
	}
	assert.Equal(t, 3, pw.probes)

	pw.results = []knowledgepage.ScoredPage{scored("far", 0.1, false)}
	got = tk.candidatePages(context.Background(), insights[:1])
	assert.NotNil(t, got["i1"])
	assert.Empty(t, got["i1"], "nothing close is [], never null")

	pw.err = errors.New("search down")
	got = tk.candidatePages(context.Background(), insights[:1])
	assert.Empty(t, got["i1"])
}

// TestCandidatePages_NoEmbedder lists none without a real embedder.
func TestCandidatePages_NoEmbedder(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{scored("a", 0.95, false)}}
	for _, emb := range []embedding.Provider{nil, embedding.NewNoopProvider(8)} {
		tk := &Toolkit{pageWriter: pw, embeddingProv: emb}
		got := tk.candidatePages(context.Background(), []Insight{{ID: "i1"}})
		assert.NotNil(t, got["i1"])
		assert.Empty(t, got["i1"])
	}
	assert.Zero(t, pw.probes)
}

// TestWithCandidates sets the pages on review items.
func TestWithCandidates(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{scored("a", 0.95, false)}}
	tk := &Toolkit{pageWriter: pw, embeddingProv: fakeEmbedder{}}
	items := tk.withCandidates(context.Background(), toReviewItems([]Insight{{ID: "i1", InsightText: "t"}}))
	require.Len(t, items[0].CandidatePages, 1)
	assert.Equal(t, "a", items[0].CandidatePages[0].ID)
}
