package knowledge

import (
	"context"
	"sync"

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
	// candidateWorkers bounds the insights embedded at once.
	candidateWorkers = 4
)

// CandidatePage is a knowledge page an insight may belong to: an update to
// it rather than a new page.
type CandidatePage struct {
	ID    string  `json:"id"`
	Slug  string  `json:"slug"`
	Title string  `json:"title"`
	Score float64 `json:"score"`
}

// candidatePages ranks the pages each insight is closest to, keyed by insight
// id. The page store applies the caller's read scope (vendor and project
// pages), so a page the caller cannot read is never listed, and a built-in
// page, which no apply updates, is left out. Every insight has an entry, [] for
// none and for every insight when no embedding provider is configured.
func (t *Toolkit) candidatePages(ctx context.Context, insights []Insight) map[string][]CandidatePage {
	out := make(map[string][]CandidatePage, len(insights))
	for i := range insights {
		out[insights[i].ID] = []CandidatePage{}
	}
	if t.pageWriter == nil || t.embeddingProv == nil || t.embeddingProv.Kind() == embedding.KindNoop {
		return out
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		work = make(chan int)
	)
	for range min(candidateWorkers, len(insights)) {
		wg.Go(func() {
			for i := range work {
				found := t.candidatesFor(ctx, insights[i].InsightText)
				mu.Lock()
				out[insights[i].ID] = found
				mu.Unlock()
			}
		})
	}
	for i := range insights {
		work <- i
	}
	close(work)
	wg.Wait()
	return out
}

// candidatesFor is the pages one insight's text is closest to, best first.
func (t *Toolkit) candidatesFor(ctx context.Context, text string) []CandidatePage {
	emb := knowledgepage.CandidateEmbeddings(ctx, t.embeddingProv, "", text, nil)
	ranked, err := knowledgepage.NearDuplicatePages(ctx, t.pageWriter, emb, candidatePageFloor)
	found := []CandidatePage{}
	if err != nil {
		return found
	}
	for _, c := range ranked {
		if c.Builtin {
			continue
		}
		found = append(found, CandidatePage{ID: c.ID, Slug: c.Slug, Title: c.Title, Score: c.Score})
		if len(found) == maxCandidatePages {
			break
		}
	}
	return found
}
