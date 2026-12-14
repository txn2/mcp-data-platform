// Package pagepassage finds the part of a knowledge page a text is about
// (#3042): the one section an edit of the page would replace.
//
// A page is embedded in chunks sized to the embedding model, not by heading,
// so the search that finds the page cannot say which section matched. A Finder
// embeds the sections when they are asked about and keeps the vectors, never
// the text, of the pages it read last.
package pagepassage

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/opranking"
	"github.com/txn2/mcp-data-platform/internal/textchunk"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

const (
	// maxSections is how many of a page's sections are compared. A page with
	// more is compared by its first ones.
	maxSections = 40
	// pieceBytes is the most of a section one vector stands for. The longer a
	// text, the less its vector says of any one sentence in it: a section
	// compared whole loses to a short one that only shares its subject.
	pieceBytes = 800
	// maxPieces is about how many pieces a page is compared by. A page with
	// more text than that many is cut into longer ones.
	maxPieces = 64
	// maxCachedPages is how many pages' section vectors are kept.
	maxCachedPages = 128
	// maxEmbedding is how many pages are embedded at once, for every caller
	// together, and embedTime how long one may take.
	maxEmbedding = 8
	embedTime    = 2 * time.Minute
	// minWordLen is the shortest word the word overlap counts.
	minWordLen = 3
)

// Passage is one part of a page's body.
type Passage struct {
	// Heading names the section the way a patch's replace_section takes it.
	// It is "" for the text above the first heading, and for a section whose
	// heading and path both repeat.
	Heading string
	// Text is what replace_section would replace: the heading line and
	// everything under it, subsections included.
	Text string

	// path and own are what the part is compared by: where it is in the page,
	// and its text without its subsections.
	path, own string
}

// Doc is a page's body and what tells one state of it from another.
type Doc struct {
	ID      string
	Version int
	Body    string
}

// Query is the text a passage is looked up for, and its vectors.
type Query struct {
	Text    string
	Vectors [][]float32
}

// cached is the vectors of one version of a page's pieces.
type cached struct {
	version int
	vectors [][]float32
}

// Finder finds passages. It is safe for concurrent use.
type Finder struct {
	prov embedding.Provider

	mu    sync.Mutex
	pages map[string]cached
	// underway is the pages being embedded, each closed when it is done.
	underway map[Doc]chan struct{}
}

// New is a Finder that embeds with prov.
func New(prov embedding.Provider) *Finder {
	return &Finder{prov: prov, pages: make(map[string]cached), underway: make(map[Doc]chan struct{})}
}

// Closest is the passage of doc each query is closest to, in the queries'
// order, nil for a query no passage relates to. They are compared by meaning,
// and by the words they share when the passages cannot be embedded.
func (f *Finder) Closest(ctx context.Context, doc Doc, queries []Query) []*Passage {
	parts := split(doc.Body)
	out := make([]*Passage, len(queries))
	if len(parts) == 0 {
		return out
	}
	texts, ends := pieces(parts, embedding.MaxInputBytes(f.prov))
	vectors := f.vectors(ctx, doc, texts)
	for i, q := range queries {
		score := func(p int) float64 { return overlap(q.Text, parts[p].path+"\n"+parts[p].own) }
		if len(vectors) > 0 && len(q.Vectors) > 0 {
			score = func(p int) float64 {
				from := 0
				if p > 0 {
					from = ends[p-1]
				}
				return nearest(q.Vectors, vectors[from:ends[p]])
			}
		}
		out[i] = best(parts, score)
	}
	return out
}

// best is the part with the highest score, the first of equals, nil when none
// scores above zero.
func best(parts []Passage, score func(int) float64) *Passage {
	var top float64
	found := -1
	for i := range parts {
		if s := score(i); s > top {
			top, found = s, i
		}
	}
	if found < 0 {
		return nil
	}
	return &parts[found]
}

// pieces is the texts the parts are compared by, in the parts' order, each
// within maxBytes and opening with its part's path. Part p's end before
// ends[p], where part p+1's begin.
func pieces(parts []Passage, maxBytes int) (texts []string, ends []int) {
	total := 0
	for i := range parts {
		total += len(parts[i].own)
	}
	budget := max(pieceBytes, total/maxPieces)
	ends = make([]int, len(parts))
	for i, p := range parts {
		own := textchunk.SplitText(p.own, budget, func(s string) []string { return []string{s} })
		if len(own) == 0 {
			own = []string{""}
		}
		for _, piece := range own {
			texts = append(texts, cut(p.path+"\n"+piece, maxBytes))
		}
		ends[i] = len(texts)
	}
	return texts, ends
}

// vectors is the vectors of a page's pieces, from the cache when it holds this
// version of the page, nil when they cannot be embedded or are not by the time
// ctx ends. The embedding goes on past that, so a page that takes longer than
// any caller waits is there for a later one.
func (f *Finder) vectors(ctx context.Context, doc Doc, texts []string) [][]float32 {
	if held := f.held(doc, len(texts)); held != nil {
		return held
	}
	if ctx.Err() != nil {
		return nil
	}
	select {
	case <-f.embed(ctx, doc, texts):
		return f.held(doc, len(texts))
	case <-ctx.Done():
		return nil
	}
}

// held is the n vectors kept for this version of the page, nil for none.
func (f *Finder) held(doc Doc, n int) [][]float32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.pages[doc.ID]; ok && c.version == doc.Version && len(c.vectors) == n {
		return c.vectors
	}
	return nil
}

// embed starts embedding a page, unless it is underway, and returns what is
// closed when that is done. With as many underway as there may be it starts
// nothing, and is done at once.
func (f *Finder) embed(ctx context.Context, doc Doc, texts []string) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if done, ok := f.underway[doc]; ok {
		return done
	}
	done := make(chan struct{})
	if len(f.underway) >= maxEmbedding {
		close(done)
		return done
	}
	f.underway[doc] = done
	go func() {
		defer close(done)
		bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), embedTime)
		defer cancel()
		found := embedding.EmbedChunksForSearch(bounded, f.prov, texts)
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.underway, doc)
		if len(found) == len(texts) {
			f.keep(doc, found)
		}
	}()
	return done
}

// keep caches a page's vectors, dropping another page's when the cache is
// full. f.mu is held.
func (f *Finder) keep(doc Doc, vectors [][]float32) {
	if _, held := f.pages[doc.ID]; !held && len(f.pages) >= maxCachedPages {
		for id := range f.pages {
			delete(f.pages, id)
			break
		}
	}
	f.pages[doc.ID] = cached{version: doc.Version, vectors: vectors}
}

// nearest is the highest cosine between any of the query's vectors and any of
// the part's.
func nearest(query, part [][]float32) float64 {
	var top float64
	for _, q := range query {
		for _, v := range part {
			top = max(top, opranking.Cosine(q, v))
		}
	}
	return top
}

// split is the body's passages: the text above the first heading, then each
// section that has text of its own. A heading with only subsections under it
// is left out, since replacing it would replace them all; a body where no
// section has text keeps every one.
func split(body string) []Passage {
	secs := textpatch.Outline(body, textpatch.SyntaxMarkdown)
	lead := len(body)
	if len(secs) > 0 {
		lead, _ = secs[0].Span()
	}
	parts := make([]Passage, 0, len(secs)) // and one more when text precedes the first heading
	if strings.TrimSpace(body[:lead]) != "" {
		parts = append(parts, Passage{Text: body[:lead], own: body[:lead]})
	}
	withText := len(parts)
	for i := range secs {
		if own := ownText(body, secs, i); own != "" {
			parts = append(parts, section(body, secs, i, own))
		}
	}
	if len(parts) == withText {
		for i := range secs {
			parts = append(parts, section(body, secs, i, ""))
		}
	}
	return parts[:min(len(parts), maxSections)]
}

// ownText is the text under secs[i]'s heading and above the next heading.
func ownText(body string, secs []textpatch.Section, i int) string {
	start, end := secs[i].Span()
	if i+1 < len(secs) {
		next, _ := secs[i+1].Span()
		end = min(end, next)
	}
	_, own, _ := strings.Cut(body[start:end], "\n")
	return strings.TrimSpace(own)
}

func section(body string, secs []textpatch.Section, i int, own string) Passage {
	start, end := secs[i].Span()
	return Passage{
		Heading: textpatch.SectionName(secs, i),
		Text:    body[start:end],
		path:    secs[i].Path,
		own:     own,
	}
}

// overlap is the share of the query's words the text holds.
func overlap(query, text string) float64 {
	wanted, held := words(query), words(text)
	if len(wanted) == 0 {
		return 0
	}
	shared := 0
	for w := range wanted {
		if held[w] {
			shared++
		}
	}
	return float64(shared) / float64(len(wanted))
}

// words is the distinct lower-cased words of s, short ones left out.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsFuncSeq(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(w) >= minWordLen {
			out[w] = true
		}
	}
	return out
}
