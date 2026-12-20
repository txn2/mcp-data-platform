package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// foundItems answers fixed items and keeps what it was asked.
type foundItems struct {
	items []AttributeItem
	err   error
	words string
}

func (f *foundItems) ByWords(_ context.Context, words string, _ int) ([]AttributeItem, error) {
	f.words = words
	return f.items, f.err
}

func (f *foundItems) ByFilter(context.Context, AttributeFilter) ([]AttributeItem, error) {
	return f.items, f.err
}

// hitSource answers fixed hits for any search.
type hitSource struct {
	name string
	hits []Hit
}

func (s hitSource) Name() string { return s.name }
func (hitSource) Scope() Scope   { return ScopeShared }
func (s hitSource) Search(context.Context, Query) ([]Hit, error) {
	return append([]Hit{}, s.hits...), nil
}

func attributeRouter(f AttributeFinder) *Router {
	r := NewRouter(nil, nil,
		hitSource{SourceAssets, []Hit{{Ref: "logo", Reference: "mcp:asset:logo", Score: 1}, {Ref: "other", Reference: "mcp:asset:other", Score: 0.5}}},
		hitSource{SourceMemory, []Hit{{Ref: "m1", Score: 1}}},
	)
	r.SetAttributes(f)
	return r
}

func refsOf(res Result) map[string][]string {
	out := map[string][]string{}
	for _, g := range res.Groups {
		for _, h := range g.Hits {
			out[g.Source] = append(out[g.Source], h.Ref)
		}
	}
	return out
}

var (
	someone = Caller{Email: "sam@example.com"}
	byCode  = AttributeFilter{Filter: json.RawMessage(`{"client-project.billing-code": "ACME-2041"}`)}
	held    = []AttributeItem{
		{Kind: "project", ID: "prj_a", Name: "Acme website", URL: "/portal/projects/prj_a", Matched: []string{"Billing code ACME-2041"}},
		{Kind: "asset", ID: "logo", Name: "Logo options", Reference: "mcp:asset:logo", Matched: []string{"Billing code ACME-2041, through Acme website"}},
	}
)

// TestSearch_ByAttributeFilter: a filter alone lists every item it finds with
// how each matched; with an intent the other sources keep only those items,
// and a source whose hits are not items is not asked.
func TestSearch_ByAttributeFilter(t *testing.T) {
	r := attributeRouter(&foundItems{items: held})
	res, err := r.Search(context.Background(), Query{Attributes: byCode, Caller: someone})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{SourceAttributes: {"prj_a", "logo"}}, refsOf(res))
	assert.Equal(t, []string{"Billing code ACME-2041"}, res.Groups[0].Hits[0].Matched)
	assert.Equal(t, "project", res.Groups[0].Hits[0].Dimension)
	assert.Equal(t, "/portal/projects/prj_a", res.Groups[0].Hits[0].PortalURL)

	res, err = r.Search(context.Background(), Query{Attributes: byCode, Intent: "logo", Caller: someone})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{SourceAttributes: {"logo", "prj_a"}, SourceAssets: {"logo"}}, refsOf(res))

	res, err = r.Search(context.Background(), Query{Attributes: byCode, Intent: "logo", Sources: []string{SourceMemory}, Caller: someone})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{SourceAttributes: {"logo", "prj_a"}}, refsOf(res), "the filter's own items are always listed")
	assert.Empty(t, res.UnknownSources)
}

// TestSearch_ByWords: an intent finds the items whose values its words match,
// beside every other source.
func TestSearch_ByWords(t *testing.T) {
	f := &foundItems{items: held}
	res, err := attributeRouter(f).Search(context.Background(), Query{Intent: "ACME-2041", Caller: someone})
	require.NoError(t, err)
	assert.Equal(t, "ACME-2041", f.words)
	assert.Equal(t, []string{"prj_a", "logo"}, refsOf(res)[SourceAttributes])
	assert.Equal(t, []string{"m1"}, refsOf(res)[SourceMemory])

	res, err = attributeRouter(f).Search(context.Background(), Query{Intent: "ACME-2041"})
	require.NoError(t, err)
	assert.NotContains(t, refsOf(res), SourceAttributes, "nobody signed in is told of no value")

	f.err = errors.New("down")
	res, err = attributeRouter(f).Search(context.Background(), Query{Intent: "ACME-2041", Caller: someone})
	require.NoError(t, err, "one source down leaves the rest")
	assert.NotContains(t, refsOf(res), SourceAttributes)
	res, err = attributeRouter(&foundItems{items: held}).Search(context.Background(), Query{EntityURNs: []string{"mcp:dataset:(a,b,c)"}, Caller: someone})
	require.NoError(t, err)
	assert.NotContains(t, refsOf(res), SourceAttributes, "a lookup by dataset has no words to match")
}

// TestSearch_RefusedFilter: a filter the caller may not ask is refused, never
// answered as an empty search; so is one where there are no attributes.
func TestSearch_RefusedFilter(t *testing.T) {
	_, err := attributeRouter(&foundItems{err: &RefusedError{Msg: "there is no attribute"}}).Search(context.Background(), Query{Attributes: byCode, Intent: "logo", Caller: someone})
	refused, ok := AsRefused(err)
	require.True(t, ok)
	assert.Equal(t, "there is no attribute", refused.Msg)

	bare := attributeRouter(nil)
	_, err = bare.Search(context.Background(), Query{Attributes: byCode, Caller: someone})
	_, ok = AsRefused(err)
	assert.True(t, ok)
	assert.Len(t, bare.Providers(), 2)
	(*Router)(nil).SetAttributes(&foundItems{})
	again := attributeRouter(&foundItems{})
	again.SetAttributes(&foundItems{})
	assert.Len(t, again.Providers(), 3, "added once")
}

// TestAttributeHits_Limit: a source answers no more than it is asked for.
func TestAttributeHits_Limit(t *testing.T) {
	assert.Len(t, attributeHits(held, 1), 1)
	assert.Len(t, attributeHits(held, 0), 2)
}
