package knowledge

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// named is a hit a person gave a name.
func named(source, ref, name, text string, score float64) Hit {
	return Hit{Source: source, Ref: ref, Names: []string{name}, Text: name + "\n" + text, Score: score, Match: MatchText}
}

// saidIn is a hit nobody named, found by its words.
func saidIn(source, ref, text string, score float64) Hit {
	return Hit{Source: source, Ref: ref, Text: text, Score: score, Match: MatchText}
}

func meant(h Hit) Hit {
	h.Match = MatchMeaning
	return h
}

// inRank is the refs of a result's hits by their rank, with how each matched.
func inRank(t *testing.T, groups []SourceGroup) (refs, matches []string) {
	t.Helper()
	n := 0
	for _, g := range groups {
		n += len(g.Hits)
	}
	refs, matches = make([]string, n), make([]string, n)
	for _, g := range groups {
		for i, h := range g.Hits {
			require.True(t, h.Rank >= 1 && h.Rank <= n && refs[h.Rank-1] == "", "rank %d of %s", h.Rank, h.Ref)
			assert.True(t, i == 0 || g.Hits[i-1].Rank < h.Rank, "a group is in the order of its ranks")
			refs[h.Rank-1], matches[h.Rank-1] = h.Ref, h.Match
		}
	}
	return refs, matches
}

// A thing named for the query is above everything that mentions it, whatever
// the kinds and the scores (#3589).
func TestAllocate_NamesBeforeMentions(t *testing.T) {
	calls := make([]Hit, 0, 30)
	for i := range 30 {
		calls = append(calls, saidIn(SourceCalls, fmt.Sprintf("call-%02d", i), "select 1 -- Harbor Street", 1))
	}
	in := results(
		calls,
		[]Hit{saidIn(SourceMemory, "memory", "Deliveries for Harbor Street go to the back door", 1)},
		[]Hit{named(SourceKnowledgePages, "long", "Handbook", "Harbor Street opens at 8", 0.9), named(SourceKnowledgePages, "page", "Harbor Street", "", 0.2)},
		[]Hit{named(SourceAssets, "asset", "Harbor Street", "", 0.4)},
		[]Hit{named(SourceScripts, "automation", "Harbor Street", "", 0.3)},
	)
	for _, ranking := range []string{rankingHybrid, rankingLexical} {
		groups, _ := allocate(in, matcherFor(&Query{Intent: "harbor street"}, ranking), 20)
		refs, matches := inRank(t, groups)
		assert.ElementsMatch(t, []string{"asset", "automation", "page"}, refs[:3])
		assert.Equal(t, []string{MatchName, MatchName, MatchName, MatchText}, matches[:4])
		assert.Equal(t, []string{"long", "memory"}, refs[3:5], "a page that mentions it, then a memory, then the calls")
		assert.Equal(t, SourceCalls, groups[len(groups)-1].Source, "the most hits do not lead")
	}
}

func TestMatcher_Steps(t *testing.T) {
	for _, tc := range []struct {
		query, name string
		want        step
	}{
		{"Harbor Street", "harbor street", stepIsName},
		{"store_sales", "Store sales", stepIsName},
		{"Zoë's report", "Zoes Report", stepIsName},
		{"about us", "About us", stepIsName},
		{"harb", "Harbor Street", stepInName},
		{"street harbor", "About Harbor Street", stepInName},
		{"the returns", "Return policies", stepInName},
		{"return policy", "Returns policies", stepInName},
		{"harbor street sign", "Harbor Street plan", stepNamePart},
		{"harbor street sign", "Harbor plan", stepMeaning},
		{"how do we count sales", "Weekly sales", stepMeaning},                            // one word of two
		{"how long do customers have to bring a coat back", "Customer list", stepMeaning}, // one word of five
		{"OPS-27", "OPS-275 Check", stepMeaning},
		{"harbor str", "Harbor Street", stepInName},
		{"online store", "Types of stored files", stepMeaning}, // some words are whole words
		{"open online store", "Online store finder", stepNamePart},
		{"online store", "Store finder", stepMeaning},
		{"harbor", "The old harvest", stepMeaning},
		{"harbor", "", stepMeaning},
	} {
		m := matcherFor(&Query{Intent: tc.query}, rankingHybrid)
		assert.Equal(t, tc.want, m.nameStep(tc.name), "%q in %q", tc.query, tc.name)
	}
}

func TestMatcher_TextAndMeaning(t *testing.T) {
	q := Query{Intent: "gift card"}
	hybrid, lexical := matcherFor(&q, rankingHybrid), matcherFor(&q, rankingLexical)
	says, not := Hit{Text: "A gift card counts when it is used"}, Hit{Text: "Vouchers"}
	assert.Equal(t, stepText, hybrid.stepOf(&says), "a source that does not say has its text read")
	assert.Equal(t, stepMeaning, hybrid.stepOf(&not))
	assert.Equal(t, stepText, lexical.stepOf(&not), "ranked by words alone, every hit holds one")
	not.Match = MatchText
	assert.Equal(t, stepText, hybrid.stepOf(&not), "the store knows words the snippet does not show")
	says.Match = MatchMeaning
	assert.Equal(t, stepMeaning, hybrid.stepOf(&says))
	says.linked = true
	assert.Equal(t, stepLinked, hybrid.stepOf(&says))
	assert.Empty(t, hybrid.rank("x", says).Match, "no words were compared for a linked hit")
}

// A name that shares one common word with a question does not come before the
// text that answers it: "structured data" found twenty pages about some data
// before the one about structured data.
func TestAllocate_AWordInANameIsNotAnAnswer(t *testing.T) {
	in := results([]Hit{
		named(SourceKnowledgePages, "note", "Data source note", "", 1),
		named(SourceKnowledgePages, "retention", "Data retention schedule", "", 0.9),
		named(SourceKnowledgePages, "checklist", "Before a site goes public", "Add structured data as JSON-LD.", 1),
	})
	groups, _ := allocate(in, matcherFor(&Query{Intent: "structured data"}, rankingHybrid), 10)
	refs, _ := inRank(t, groups)
	assert.Equal(t, "checklist", refs[0])
}

// Text comes before meaning, a kind decides within a step, and the names of
// things are compared with what was asked, not with the context folded into it.
func TestAllocate_StepThenKind(t *testing.T) {
	in := results(
		[]Hit{saidIn(SourceMemory, "memory", "tills", 1)},
		[]Hit{meant(named(SourceAssets, "asset", "Registers", "", 1))},
		[]Hit{named(SourceCatalog, "table", "store.tills", "", 0.1)},
		[]Hit{named(SourcePrompts, "prompt", "Tills", "", 0.1)},
		[]Hit{named("other", "other", "Tills", "", 1)},
	)
	groups, _ := allocate(in, matcherFor(&Query{Intent: "tills\nfor the new store at the harbor", Asked: "tills"}, rankingHybrid), 10)
	refs, matches := inRank(t, groups)
	assert.Equal(t, []string{"prompt", "other", "table", "memory", "asset"}, refs)
	assert.Equal(t, []string{MatchName, MatchName, MatchName, MatchText, MatchMeaning}, matches)
}

// Every source has its place among the kinds.
func TestKindPlace(t *testing.T) {
	listed := map[string]bool{}
	for _, kinds := range kindOrder {
		for _, k := range kinds {
			assert.False(t, listed[k], "%s has two places", k)
			listed[k] = true
		}
	}
	for src := range knownSourceNames {
		assert.True(t, listed[src], "%s has no place among the kinds", src)
	}
}

// Through the router: the order and what each hit says of itself reach the
// answer, and a hit linked to an entity the query names stays first.
func TestRouter_SaysHowEachHitMatched(t *testing.T) {
	linked := named(SourceKnowledgePages, "linked", "Notes", "", 1)
	linked.linked = true
	r := NewRouter(embedding.NewNoopProvider(4), nil,
		&fakeProvider{name: SourceKnowledgePages, hits: []Hit{linked, named(SourceKnowledgePages, "page", "Tills", "", 0.1)}},
		&fakeProvider{name: SourceCalls, hits: []Hit{saidIn(SourceCalls, "call", "tills", 9)}},
	)
	res, err := r.Search(context.Background(), Query{Intent: "tills", Limit: 10})
	require.NoError(t, err)
	refs, matches := inRank(t, res.Groups)
	assert.Equal(t, []string{"linked", "page", "call"}, refs)
	assert.Equal(t, []string{"", MatchName, MatchText}, matches)
}
