package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pagepassage"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// The candidate pages an itemized insight carries (#2985).
const (
	// maxCandidatePages is how many pages one insight lists.
	maxCandidatePages = 3
	// candidatePageFloor is the cosine below which a page is not listed.
	// Measured with the default embedder (nomic-embed-text), a one-sentence
	// insight scores 0.69 to 0.92 against the page it belongs to and at most
	// 0.52 against pages on other subjects, so 0.5 listed unrelated pages and
	// the dedup gate's near-duplicate threshold would list almost nothing.
	// The ranking is the gate's: the insight embedded over IndexChunks, each
	// page by its best chunk.
	candidatePageFloor = 0.6
	// candidateWorkers bounds the searches and the pages embedded at once.
	candidateWorkers = 4
	// sectionTime is how long a review waits for pages' sections to be
	// embedded. Those that are not by then are compared by the words they
	// share with the insight, and a page embedded once is not embedded again,
	// so the next review of the queue has fewer to wait for.
	sectionTime = 8 * time.Second
	// maxSectionText is the most of one section's text an answer carries, in
	// bytes of JSON, and minSectionText what a full answer still gives each.
	maxSectionText = 2000
	minSectionText = 200
	// sectionIndent is what nesting in the answer adds to a section's own
	// JSON: the indentation of its lines, the comma and the line breaks.
	sectionIndent = 64
)

// CandidatePage is a knowledge page an insight may belong to: an update to
// it rather than a new page.
type CandidatePage struct {
	ID    string  `json:"id" example:"kp_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Slug  string  `json:"slug" example:"refund-policy"`
	Title string  `json:"title" example:"Refund policy"`
	Score float64 `json:"score" example:"0.81"`
	// Version is the page's current version, what page.base_version takes.
	Version   int `json:"version" example:"7"`
	SizeBytes int `json:"size_bytes" example:"4180"`
	// Section is the key of the part of the page closest to the insight, in
	// the answer's sections; absent when no part relates to it.
	Section string `json:"section,omitempty" example:"s1"`
}

// PageSection is the part of a candidate page an insight would change (#3042).
// Insights that point at the same part share one entry.
type PageSection struct {
	Key    string `json:"key" example:"s1"`
	PageID string `json:"page_id" example:"kp_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	// Heading is what a patch's replace_section takes as section; "" for the
	// text above the page's first heading, which has none.
	Heading string `json:"heading" example:"## Refund period"`
	// Text is all that replace_section would replace, unless Truncated.
	Text      string `json:"text" example:"## Refund period\n\nRefunds are accepted for 14 days."`
	SizeBytes int    `json:"size_bytes" example:"49"`
	// Truncated reports that Text stops before the section ends: the page is
	// fetched before the section is replaced.
	Truncated bool `json:"truncated"`
}

// CandidateReview is the pages insights may belong to: the pages by insight
// id, an entry for each insight, and the parts of them the insights would
// change.
type CandidateReview struct {
	Pages    map[string][]CandidatePage
	Sections []PageSection
}

// rankedInsight is one insight's text, its vectors and the pages it is
// closest to.
type rankedInsight struct {
	id    string
	query pagepassage.Query
	pages []knowledgepage.DedupCandidate
}

// candidatePages ranks the pages each insight is closest to. The page store
// applies the caller's read scope (vendor and project pages), and the sections
// are read from the rows it answers, so a page the caller cannot read is
// neither listed nor quoted; a built-in page, which no apply updates, is left
// out. Every insight has an entry, [] for none and for every insight when no
// embedding provider is configured. The sections' texts are whole: the caller
// cuts them to its answer.
func (t *Toolkit) candidatePages(ctx context.Context, insights []Insight) CandidateReview {
	out := CandidateReview{Pages: make(map[string][]CandidatePage, len(insights)), Sections: []PageSection{}}
	for i := range insights {
		out.Pages[insights[i].ID] = []CandidatePage{}
	}
	if t.pageWriter == nil || t.embeddingProv == nil || t.embeddingProv.Kind() == embedding.KindNoop {
		return out
	}
	ranked := t.embedInsights(ctx, insights)
	eachOf(len(ranked), func(i int) { ranked[i].pages = t.rankPages(ctx, ranked[i].query.Vectors) })

	bounded, cancel := context.WithTimeout(ctx, sectionTime)
	defer cancel()
	found := t.closestSections(bounded, ranked)
	for i := range ranked {
		for n := range ranked[i].pages {
			c := &ranked[i].pages[n]
			out.Pages[ranked[i].id] = append(out.Pages[ranked[i].id], CandidatePage{
				ID: c.ID, Slug: c.Slug, Title: c.Title, Score: c.Score,
				Version: c.Page.CurrentVersion, SizeBytes: len(c.Page.Body),
				Section: out.sectionKey(c.ID, found[i][n]),
			})
		}
	}
	return out
}

// sectionKey is the key of a page's passage in the review's sections, which
// it joins the first time it is named; "" for no passage.
func (r *CandidateReview) sectionKey(pageID string, p *pagepassage.Passage) string {
	if p == nil {
		return ""
	}
	for i := range r.Sections {
		if r.Sections[i].PageID == pageID && r.Sections[i].Heading == p.Heading && r.Sections[i].Text == p.Text {
			return r.Sections[i].Key
		}
	}
	key := fmt.Sprintf("s%d", len(r.Sections)+1)
	r.Sections = append(r.Sections, PageSection{
		Key: key, PageID: pageID, Heading: p.Heading, Text: p.Text, SizeBytes: len(p.Text),
	})
	return key
}

// fit cuts the sections' texts so the review's sections take about budget
// bytes of the answer, each marked when its text stops early.
func (r *CandidateReview) fit(budget int) {
	texts := make([]string, len(r.Sections))
	for i := range r.Sections {
		texts[i] = r.Sections[i].Text
		bare := r.Sections[i]
		bare.Text = ""
		b, _ := json.MarshalIndent(bare, "", "  ") // no field can fail to marshal
		budget -= len(b) + sectionIndent
	}
	fitted, wasCut := pagepassage.Fit(texts, max(budget, len(texts)*minSectionText), maxSectionText)
	for i := range r.Sections {
		r.Sections[i].Text, r.Sections[i].Truncated = fitted[i], wasCut[i]
	}
}

// eachOf runs do for 0 to n-1, candidateWorkers at a time.
func eachOf(n int, do func(i int)) {
	var wg sync.WaitGroup
	work := make(chan int)
	for range min(candidateWorkers, n) {
		wg.Go(func() {
			for i := range work {
				do(i)
			}
		})
	}
	for i := range n {
		work <- i
	}
	close(work)
	wg.Wait()
}

// embedInsights is each insight with its vectors, all of them asked of the
// embedder in one call: one at a time, each would wait its turn behind
// whatever the indexer has queued there.
func (t *Toolkit) embedInsights(ctx context.Context, insights []Insight) []rankedInsight {
	out := make([]rankedInsight, len(insights))
	ends := make([]int, len(insights))
	texts := make([]string, 0, len(insights))
	for i := range insights {
		texts = append(texts, knowledgepage.IndexChunks("", insights[i].InsightText, nil, embedding.MaxInputBytes(t.embeddingProv))...)
		ends[i] = len(texts)
		out[i] = rankedInsight{id: insights[i].ID, query: pagepassage.Query{Text: insights[i].InsightText}}
	}
	vectors := embedding.EmbedChunksForSearch(ctx, t.embeddingProv, texts)
	if len(vectors) != len(texts) {
		return out
	}
	from := 0
	for i := range out {
		out[i].query.Vectors = vectors[from:ends[i]]
		from = ends[i]
	}
	return out
}

// rankPages is the pages an insight's vectors are closest to, best first.
func (t *Toolkit) rankPages(ctx context.Context, vectors [][]float32) []knowledgepage.DedupCandidate {
	ranked, err := knowledgepage.NearDuplicatePages(ctx, t.pageWriter, vectors, candidatePageFloor)
	if err != nil {
		return nil
	}
	var pages []knowledgepage.DedupCandidate
	for i := range ranked {
		if ranked[i].Builtin {
			continue
		}
		pages = append(pages, ranked[i])
		if len(pages) == maxCandidatePages {
			break
		}
	}
	return pages
}

// pageQueries is one page and the places in the ranking that list it.
type pageQueries struct {
	doc pagepassage.Doc
	at  [][2]int // insight, then its nth page
	ask []pagepassage.Query
}

// closestSections is, for each insight's each page, the section the insight
// is closest to. A page several insights list is embedded once.
func (t *Toolkit) closestSections(ctx context.Context, ranked []rankedInsight) [][]*pagepassage.Passage {
	found := make([][]*pagepassage.Passage, len(ranked))
	byPage := map[string]*pageQueries{}
	var pages []*pageQueries
	for i := range ranked {
		found[i] = make([]*pagepassage.Passage, len(ranked[i].pages))
		for n := range ranked[i].pages {
			page := &ranked[i].pages[n].Page
			q, ok := byPage[page.ID]
			if !ok {
				q = &pageQueries{doc: pagepassage.Doc{ID: page.ID, Version: page.CurrentVersion, Body: page.Body}}
				byPage[page.ID] = q
				pages = append(pages, q)
			}
			q.at = append(q.at, [2]int{i, n})
			q.ask = append(q.ask, ranked[i].query)
		}
	}
	eachOf(len(pages), func(p int) {
		for k, passage := range t.passages.Closest(ctx, pages[p].doc, pages[p].ask) {
			at := pages[p].at[k]
			found[at[0]][at[1]] = passage
		}
	})
	return found
}

// InsightPages is the pages one insight may belong to and the part of each it
// would change, as the caller of ctx may read them: what the portal shows a
// reviewer beside the insight. It is nil when there is no such insight.
func (t *Toolkit) InsightPages(ctx context.Context, id string) (*CandidateReview, error) {
	insight, err := t.store.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading insight: %w", err)
	}
	if insight == nil {
		return nil, nil //nolint:nilnil // no such insight, and nothing failed
	}
	review := t.candidatePages(ctx, []Insight{*insight})
	review.fit(maxCandidatePages * maxSectionText * 2)
	return &review, nil
}
