package pagepassage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// topics is an embedder with one dimension per topic word, so a text is close
// to the texts naming the same topics.
type topics struct {
	mu      sync.Mutex
	batches int
	err     error
}

var topicWords = []string{"refund", "shipping", "warranty"}

func vector(text string) []float32 {
	v := make([]float32, len(topicWords)+1)
	v[len(topicWords)] = 0.1
	for i, w := range topicWords {
		v[i] = float32(strings.Count(strings.ToLower(text), w))
	}
	return v
}

func (*topics) Embed(_ context.Context, text string) ([]float32, error) { return vector(text), nil }

func (e *topics) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.batches++
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = vector(t)
	}
	return out, e.err
}

func (*topics) Dimension() int { return len(topicWords) + 1 }
func (*topics) Kind() string   { return "topics" }

const policy = `Everything a customer may ask for.

# Policy

## Refunds

Refunds are accepted for 14 days.

### Exceptions

A refund is never given on a gift card.

## Shipping

Shipping takes three days.
`

func ask(text string) Query { return Query{Text: text, Vectors: [][]float32{vector(text)}} }

// TestClosest: each query gets the section about it, with the heading a patch
// takes and the whole span that patch replaces, subsections included.
func TestClosest(t *testing.T) {
	f := New(&topics{})
	got := f.Closest(context.Background(), Doc{ID: "p", Version: 1, Body: policy}, []Query{ask("shipping"), ask("the refund period is 30 days")})
	require.Len(t, got, 2)
	require.NotNil(t, got[0])
	assert.Equal(t, "## Shipping", got[0].Heading)
	assert.Equal(t, "## Shipping\n\nShipping takes three days.\n", got[0].Text)
	require.NotNil(t, got[1])
	assert.Contains(t, []string{"## Refunds", "### Exceptions"}, got[1].Heading)

	res, err := textpatch.Apply(policy, []textpatch.Edit{{Op: "replace_section", Section: got[0].Heading, Text: "## Shipping\n\nTwo days."}}, textpatch.Options{Syntax: textpatch.SyntaxMarkdown})
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(policy, got[0].Text, "## Shipping\n\nTwo days.", 1), strings.TrimSuffix(res.Body, "\n"),
		"the text quoted is exactly what the patch replaced")
}

// TestClosest_LongSection: a section is found by any one part of it, however
// long it is and however far down, over a short one that only touches on the
// subject.
func TestClosest_LongSection(t *testing.T) {
	filler := strings.Repeat("Shipping is by road. ", 600)
	body := "# Refund and shipping\n\nRefund and shipping rules.\n\n## Terms\n\n" + filler + "\n\n" + strings.Repeat("A refund takes 14 days. ", 20) + "\n"
	got := New(&topics{}).Closest(context.Background(), Doc{ID: "p", Version: 1, Body: body}, []Query{ask("the refund takes 30 days")})
	require.NotNil(t, got[0])
	assert.Equal(t, "## Terms", got[0].Heading)
}

// TestPieces bounds what one page costs to compare, and loses none of its text.
func TestPieces(t *testing.T) {
	body := "# A\n\nshort\n\n# B\n\n" + strings.Repeat("word ", 1000) + "\n\n# C\n"
	parts := split(body)
	texts, ends := pieces(parts, 6000)
	require.Len(t, ends, 2)
	assert.Equal(t, 1, ends[0])
	assert.Equal(t, len(texts), ends[1])
	words := 0
	for _, s := range texts[1:] {
		assert.True(t, strings.HasPrefix(s, "B\n"), "each piece says where it is")
		assert.LessOrEqual(t, len(s), pieceBytes+len("B\n"))
		words += strings.Count(s, "word")
	}
	assert.Equal(t, 1000, words)

	texts, _ = pieces(split("# Long\n\n"+strings.Repeat("word ", 200_000)), 6000)
	assert.LessOrEqual(t, len(texts), maxPieces+1)
	for _, s := range texts {
		assert.LessOrEqual(t, len(s), 6000)
	}
	texts, ends = pieces(split("# A\n\n## B\n"), 6000)
	assert.Len(t, texts, 2, "a heading with no text is compared by its path")
	assert.Equal(t, []int{1, 2}, ends)
}

// TestClosest_KeepsVectors: a page is embedded once per version.
func TestClosest_KeepsVectors(t *testing.T) {
	e := &topics{}
	f := New(e)
	doc := Doc{ID: "p", Version: 1, Body: policy}
	for range 3 {
		f.Closest(context.Background(), doc, []Query{ask("refund")})
	}
	assert.Equal(t, 1, e.batches)
	doc.Version = 2
	f.Closest(context.Background(), doc, []Query{ask("refund")})
	assert.Equal(t, 2, e.batches, "a new version is embedded again")

	for i := range maxCachedPages + 10 {
		f.Closest(context.Background(), Doc{ID: fmt.Sprint(i), Version: 1, Body: "refund"}, []Query{ask("refund")})
	}
	assert.Len(t, f.pages, maxCachedPages)
}

// slow holds every batch until released.
type slow struct {
	topics
	release chan struct{}
}

func (e *slow) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	select {
	case <-e.release:
		return e.topics.EmbedBatch(ctx, texts)
	case <-ctx.Done():
		return nil, errors.New("out of time")
	}
}

// TestClosest_OutOfTime: a caller who stops waiting is answered by words, and
// the page is still embedded, once, for the next one.
func TestClosest_OutOfTime(t *testing.T) {
	e := &slow{release: make(chan struct{})}
	f := New(e)
	doc := Doc{ID: "p", Version: 1, Body: policy}
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		got := f.Closest(ctx, doc, []Query{ask("Shipping takes five days now")})
		cancel()
		require.NotNil(t, got[0])
		assert.Equal(t, "## Shipping", got[0].Heading)
	}
	close(e.release)
	got := f.Closest(context.Background(), doc, []Query{ask("refund")})
	require.NotNil(t, got[0])
	assert.Equal(t, 1, e.batches)
	assert.Len(t, f.pages, 1)
	assert.Empty(t, f.underway)
}

// TestClosest_ManyPages: past the most embedded at once a page is compared by
// its words, and nothing waits.
func TestClosest_ManyPages(t *testing.T) {
	e := &slow{release: make(chan struct{})}
	defer close(e.release)
	f := New(e)
	for i := range maxEmbedding {
		f.underway[Doc{ID: fmt.Sprint(i)}] = make(chan struct{})
	}
	got := f.Closest(context.Background(), Doc{ID: "p", Version: 1, Body: policy}, []Query{ask("Shipping takes five days now")})
	require.NotNil(t, got[0])
	assert.Equal(t, "## Shipping", got[0].Heading)
}

// TestClosest_ByWords: with no vectors the sections are compared by the words
// they share with the query, and one that shares none is not answered.
func TestClosest_ByWords(t *testing.T) {
	f := New(&topics{err: errors.New("embedder down")})
	doc := Doc{ID: "p", Version: 1, Body: policy}
	got := f.Closest(context.Background(), doc, []Query{ask("Shipping takes five days now"), ask("zebra"), ask("")})
	require.NotNil(t, got[0])
	assert.Equal(t, "## Shipping", got[0].Heading)
	assert.Nil(t, got[1])
	assert.Nil(t, got[2])
	assert.Equal(t, []*Passage{nil}, f.Closest(context.Background(), Doc{ID: "e"}, []Query{ask("refund")}), "an empty page has no passage")
}

// TestSplit names each part and leaves out a heading that only groups others.
func TestSplit(t *testing.T) {
	names := func(body string) []string {
		parts := split(body)
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			out = append(out, p.Heading)
		}
		return out
	}
	assert.Equal(t, []string{"", "## Refunds", "### Exceptions", "## Shipping"}, names(policy))
	assert.Equal(t, []string{""}, names("No headings at all."))
	assert.Equal(t, []string{"# A", "## B"}, names("# A\n\n## B\n"), "a page of headings keeps them")
	assert.Equal(t, []string{"R > One > Notes", "R > Two > Notes"}, names("# R\n## One\n### Notes\na\n## Two\n### Notes\nb\n"))
	assert.Empty(t, names(" \n"))
	assert.Len(t, names(strings.Repeat("# H\ntext\n", maxSections+20)), maxSections)
}

// TestFit cuts the long texts to an even share, leaves the short ones whole,
// and never breaks a character.
func TestFit(t *testing.T) {
	long := strings.Repeat("é", 500)
	got, wasCut := Fit([]string{long, "short", long}, 405, 1000)
	assert.Equal(t, []bool{true, false, true}, wasCut)
	assert.Equal(t, "short", got[1])
	assert.Equal(t, strings.Repeat("é", 100), got[0])
	assert.Equal(t, got[0], got[2])

	got, wasCut = Fit([]string{long}, 10_000, 300)
	assert.True(t, wasCut[0])
	assert.Equal(t, strings.Repeat("é", 150), got[0])

	got, wasCut = Fit([]string{strings.Repeat("<", 100)}, 60, 100)
	assert.True(t, wasCut[0])
	assert.Equal(t, strings.Repeat("<", 10), got[0], "what a character takes in JSON counts")

	got, wasCut = Fit(nil, 100, 100)
	assert.Empty(t, got)
	assert.Empty(t, wasCut)
}
