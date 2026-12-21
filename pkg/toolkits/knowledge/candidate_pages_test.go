package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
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

// reviewToolkit is a toolkit whose reviews rank pw's pages with emb.
func reviewToolkit(pw pageWriter, emb embedding.Provider) *Toolkit {
	tk := &Toolkit{pageWriter: pw}
	tk.SetPageGuards(knowledgepage.PageGuards{}, emb)
	return tk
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
	tk := reviewToolkit(pw, fakeEmbedder{})
	insights := []Insight{{ID: "i1", InsightText: "orders refresh hourly"}, {ID: "i2", InsightText: "x"}, {ID: "i3", InsightText: "y"}}
	got := tk.candidatePages(context.Background(), insights).Pages
	require.Len(t, got, 3)
	for _, id := range []string{"i1", "i2", "i3"} {
		require.Len(t, got[id], maxCandidatePages)
		assert.Equal(t, "a", got[id][0].ID, "the closest page first")
		assert.Equal(t, "a-slug", got[id][0].Slug)
		assert.Equal(t, []string{"a", "b", "c"}, []string{got[id][0].ID, got[id][1].ID, got[id][2].ID})
	}
	assert.Equal(t, 3, pw.probes)

	pw.results = []knowledgepage.ScoredPage{scored("far", 0.1, false)}
	got = tk.candidatePages(context.Background(), insights[:1]).Pages
	assert.NotNil(t, got["i1"])
	assert.Empty(t, got["i1"], "nothing close is [], never null")

	pw.err = errors.New("search down")
	got = tk.candidatePages(context.Background(), insights[:1]).Pages
	assert.Empty(t, got["i1"])
}

// TestCandidatePages_NoEmbedder lists none without a real embedder.
func TestCandidatePages_NoEmbedder(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{scored("a", 0.95, false)}}
	for _, emb := range []embedding.Provider{nil, embedding.NewNoopProvider(8)} {
		tk := reviewToolkit(pw, emb)
		got := tk.candidatePages(context.Background(), []Insight{{ID: "i1"}}).Pages
		assert.NotNil(t, got["i1"])
		assert.Empty(t, got["i1"])
	}
	assert.Zero(t, pw.probes)
}

// TestWithCandidates sets the pages on review items.
func TestWithCandidates(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{scored("a", 0.95, false)}}
	tk := reviewToolkit(pw, fakeEmbedder{})
	items, sections := tk.withCandidates(context.Background(), reviewShape{pages: true}.items([]Insight{{ID: "i1", InsightText: "t"}}))
	require.Len(t, items[0].CandidatePages, 1)
	assert.Equal(t, "a", items[0].CandidatePages[0].ID)
	assert.NotNil(t, sections)
	assert.Empty(t, sections, "a page with no text has no section")
}

// wordEmbedder places a text by the topic words it uses, so the section about
// the insight's topic is the closest one.
type wordEmbedder struct{ fakeEmbedder }

func (wordEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		low := strings.ToLower(text)
		out[i] = []float32{float32(strings.Count(low, "refund")), float32(strings.Count(low, "shipping")), 0.1}
	}
	return out, nil
}

const refundPage = "# Store policy\n\n## Refund period\n\nRefunds are accepted for 14 days.\n\n## Shipping\n\nShipping takes three days.\n"

func policyPage(id, body string) knowledgepage.ScoredPage {
	p := scored(id, 0.9, false)
	p.Page.Body, p.Page.CurrentVersion = body, 7
	return p
}

// TestCandidatePages_Sections holds #3042: a candidate names its version, its
// size and the section the insight would change, two insights about one
// section share its text, and the heading is one a patch takes.
func TestCandidatePages_Sections(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{policyPage("p", refundPage)}}
	tk := reviewToolkit(pw, wordEmbedder{})
	items, sections := tk.withCandidates(context.Background(), reviewShape{pages: true}.items([]Insight{
		{ID: "i1", InsightText: "the refund period is 30 days"},
		{ID: "i2", InsightText: "a refund is paid to the card used"},
		{ID: "i3", InsightText: "shipping takes five days"},
	}))
	require.Len(t, sections, 2, "two insights about one section send it once")
	for i, heading := range []string{"## Refund period", "## Refund period", "## Shipping"} {
		require.Len(t, items[i].CandidatePages, 1)
		c := items[i].CandidatePages[0]
		assert.Equal(t, 7, c.Version)
		assert.Equal(t, len(refundPage), c.SizeBytes)
		at := slices.IndexFunc(sections, func(s PageSection) bool { return s.Key == c.Section })
		require.GreaterOrEqual(t, at, 0)
		assert.Equal(t, heading, sections[at].Heading)
		assert.Equal(t, "p", sections[at].PageID)
		assert.False(t, sections[at].Truncated)
	}
	assert.Equal(t, "## Refund period\n\nRefunds are accepted for 14 days.\n\n", sections[0].Text)

	res, err := textpatch.Apply(refundPage, []textpatch.Edit{{Op: "replace_section", Section: sections[0].Heading, Text: "## Refund period\n\n30 days."}},
		textpatch.Options{Syntax: textpatch.SyntaxMarkdown})
	require.NoError(t, err)
	assert.NotContains(t, res.Body, "14 days")
	assert.Contains(t, res.Body, "## Shipping")
}

// stallingEmbedder answers the insights, which carry no line break, and holds
// a page's sections until the caller's time is up.
type stallingEmbedder struct {
	wordEmbedder
	insightCalls atomic.Int32
}

func (e *stallingEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if strings.Contains(texts[0], "\n") {
		<-ctx.Done()
		return nil, errors.New("out of time")
	}
	e.insightCalls.Add(1)
	return e.wordEmbedder.EmbedBatch(ctx, texts)
}

// TestCandidatePages_SlowEmbedder: a review asks for all its insights at once,
// and when the sections are not embedded in time it names them by the words
// they share with the insight.
func TestCandidatePages_SlowEmbedder(t *testing.T) {
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{policyPage("p", refundPage)}}
	emb := &stallingEmbedder{}
	tk := reviewToolkit(pw, emb)
	ranked := tk.embedInsights(context.Background(), []Insight{
		{ID: "i1", InsightText: "refunds are accepted for 30 days"}, {ID: "i2", InsightText: "shipping takes five days"},
	})
	assert.Equal(t, int32(1), emb.insightCalls.Load())
	for i := range ranked {
		ranked[i].pages = tk.rankPages(context.Background(), ranked[i].query.Vectors)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	found := tk.closestSections(ctx, ranked)
	require.NotNil(t, found[0][0])
	assert.Equal(t, "## Refund period", found[0][0].Heading)
	require.NotNil(t, found[1][0])
	assert.Equal(t, "## Shipping", found[1][0].Heading)
}

// TestBulkReview_SectionsFitTheBudget: a full page of insights about long
// sections stays within the item budget, and each cut section says so.
func TestBulkReview_SectionsFitTheBudget(t *testing.T) {
	insights := make([]Insight, 0, 40)
	var body strings.Builder
	for i := range 40 {
		insights = append(insights, Insight{ID: fmt.Sprintf("i%d", i), Status: StatusPending, InsightText: fmt.Sprintf("topic%d changed", i)})
		fmt.Fprintf(&body, "## topic%d\n\n%s\n\n", i, strings.Repeat("<long> text\n", 600))
	}
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{
		policyPage("p", body.String()), policyPage("q", body.String()), policyPage("r", body.String()),
	}}
	tk := newApplyToolkit(t, &fullSpyStore{Insights: insights}, &spyChangesetStore{}, newFakeCatalog())
	tk.SetPageWriter(pw)
	tk.SetPageGuards(knowledgepage.PageGuards{}, topicEmbedder{})

	result, _, err := tk.handleApplyKnowledge(context.Background(), nil, applyKnowledgeInput{Action: "bulk_review", Itemize: true, Limit: MaxLimit})
	require.NoError(t, err)
	out := parseJSONResult(t, result)
	items, _ := out["insights"].([]any)
	sections, _ := out["sections"].([]any)
	require.NotEmpty(t, items)
	require.Len(t, sections, len(items)*maxCandidatePages)
	for _, raw := range sections {
		s, _ := raw.(map[string]any)
		assert.Equal(t, true, s["truncated"])
		text, _ := s["text"].(string)
		assert.NotEmpty(t, text)
		size, _ := s["size_bytes"].(float64)
		assert.Less(t, len(text), int(size))
	}
	ib, err := json.MarshalIndent(items, "", "  ")
	require.NoError(t, err)
	sb, err := json.MarshalIndent(sections, "", "  ")
	require.NoError(t, err)
	assert.LessOrEqual(t, len(ib)+len(sb), bulkReviewItemBudgetBytes)
}

// topicEmbedder places "topicN" on the Nth axis.
type topicEmbedder struct{ fakeEmbedder }

func (topicEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, 41)
		v[40] = 0.1
		for n := range 40 {
			if slices.Contains(strings.Fields(text), fmt.Sprintf("topic%d", n)) {
				v[n] = 1
			}
		}
		out[i] = v
	}
	return out, nil
}

// TestInsightPages reads one insight's pages for the portal.
func TestInsightPages(t *testing.T) {
	long := "## Refund period\n\n" + strings.Repeat("Refunds are accepted for 14 days. ", 200)
	pw := &rankedPages{fakePageWriter: newFakePageWriter(), results: []knowledgepage.ScoredPage{policyPage("p", long)}}
	tk := newApplyToolkit(t, &fullSpyStore{Insights: []Insight{{ID: "i1", InsightText: "refund period"}}}, &spyChangesetStore{}, newFakeCatalog())
	tk.SetPageWriter(pw)
	tk.SetPageGuards(knowledgepage.PageGuards{}, wordEmbedder{})

	got, err := tk.InsightPages(context.Background(), "i1")
	require.NoError(t, err)
	require.Len(t, got.Pages["i1"], 1)
	require.Len(t, got.Sections, 1)
	assert.True(t, got.Sections[0].Truncated)
	assert.Equal(t, len(long), got.Sections[0].SizeBytes)
	assert.Len(t, got.Sections[0].Text, maxSectionText-2, "two line breaks take two bytes each in JSON")

	_, err = tk.InsightPages(context.Background(), "missing")
	assert.Error(t, err)
}
