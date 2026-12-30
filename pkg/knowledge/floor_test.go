package knowledge

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/opranking"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// rankedResources is a resource store that answers what a test ranked.
type rankedResources struct {
	fakeResourceStore
	files   []resource.ScoredResource
	folders []resource.ScoredFolder
}

func (r *rankedResources) Search(context.Context, resource.SearchQuery) ([]resource.ScoredResource, error) {
	return r.files, nil
}

func (r *rankedResources) SearchFolders(context.Context, resource.SearchQuery) ([]resource.ScoredFolder, error) {
	return r.folders, nil
}

// Every source that finds items by meaning leaves out what is not near enough,
// and none leaves out what holds the words, however far away (#3717).
func TestSourcesLeaveOutWhatIsTooFar(t *testing.T) {
	const intent = "late refunds"
	floor := opranking.Floor(intent)
	near, far := floor+0.001, floor-0.001
	// What each source ranks: one near, one far, one far that holds the words.
	type item struct {
		id      string
		score   float64
		meaning bool
	}
	items := []item{{"near", near, true}, {"far", far, true}, {"worded", far, false}}

	var (
		assets   fakeAssetSearcher
		pages    fakePageSearcher
		prompts  fakePromptSearcher
		scripts  fakeScriptSearcher
		calls    fakeCalls
		notes    fakeMemoryStore
		insights fakeInsightStore
		tables   fakeCatalogIndex
		files    rankedResources
	)
	for _, i := range items {
		assets.scored = append(assets.scored, portal.ScoredAsset{Asset: portal.Asset{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		pages.scored = append(pages.scored, knowledgepage.ScoredPage{Page: knowledgepage.Page{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		prompts.scored = append(prompts.scored, prompt.ScoredPrompt{Prompt: prompt.Prompt{Name: i.id}, Score: i.score, MeaningOnly: i.meaning})
		scripts.scored = append(scripts.scored, script.ScoredScript{Script: script.Script{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		calls.scored = append(calls.scored, callrecord.Scored{Record: callrecord.Record{EventID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		notes.hybrid = append(notes.hybrid, memory.ScoredRecord{Record: memory.Record{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		insights.scored = append(insights.scored, knowledgekit.ScoredInsight{Insight: knowledgekit.Insight{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		tables.hits = append(tables.hits, CatalogIndexHit{URN: i.id, Name: i.id, Score: i.score, MeaningOnly: i.meaning})
		files.files = append(files.files, resource.ScoredResource{Resource: resource.Resource{ID: i.id}, Score: i.score, MeaningOnly: i.meaning})
		files.folders = append(files.folders, resource.ScoredFolder{Path: i.id, Score: i.score, MeaningOnly: i.meaning})
	}
	catalog := NewCatalogProvider(&fakeTableSearcher{})
	catalog.SetIndexSearcher(&tables)
	folder := func(path string) string { return resource.FolderKey(resource.ScopeFilter{}, path) }

	for _, tt := range []struct {
		from Provider
		want []string
	}{
		{NewAssetsProvider(&assets), []string{"near", "worded"}},
		{NewKnowledgePagesProvider(&pages), []string{"near", "worded"}},
		{NewPromptsProvider(&prompts), []string{"near", "worded"}},
		{NewScriptsProvider(&scripts), []string{"near", "worded"}},
		{NewCallsProvider(&calls), []string{"near", "worded"}},
		{NewMemoryProvider(&notes), []string{"near", "worded"}},
		{NewInsightsProvider(&insights), []string{"near", "worded"}},
		{catalog, []string{"near", "worded"}},
		{NewResourcesProvider(&files, nil, "", nil), []string{"near", folder("near"), "worded", folder("worded")}},
	} {
		t.Run(tt.from.Name(), func(t *testing.T) {
			hits, err := tt.from.Search(t.Context(), Query{Intent: intent, Embedding: []float32{1}, Limit: 50, Caller: Caller{UserID: "u1", Email: "ana@example.com"}})
			require.NoError(t, err)
			got := make([]string, 0, len(hits))
			for _, h := range hits {
				got = append(got, h.Ref)
			}
			slices.Sort(got)
			slices.Sort(tt.want)
			assert.Equal(t, tt.want, got)
		})
	}
}
