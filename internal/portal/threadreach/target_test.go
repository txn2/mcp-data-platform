package threadreach

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// A thread is about exactly one thing, by the id of its own kind.
func TestTargetOf(t *testing.T) {
	const (
		asset      = portaldomain.TargetTypeAsset
		page       = portaldomain.TargetTypeKnowledgePage
		standalone = portaldomain.TargetTypeStandalone
	)
	for name, c := range map[string]struct {
		t    threads.Thread
		want Target
		ok   bool
	}{
		"the standalone channel":            {threads.Thread{TargetType: standalone}, Target{Kind: standalone}, true},
		"an asset":                          {threads.Thread{TargetType: asset, AssetID: "a"}, Target{asset, "a"}, true},
		"an asset by its id alone":          {threads.Thread{AssetID: "a"}, Target{asset, "a"}, true},
		"a collection":                      {threads.Thread{CollectionID: "c"}, Target{portaldomain.TargetTypeCollection, "c"}, true},
		"a prompt":                          {threads.Thread{PromptID: "p"}, Target{portaldomain.TargetTypePrompt, "p"}, true},
		"a page":                            {threads.Thread{TargetType: page, KnowledgePageID: "k"}, Target{page, "k"}, true},
		"a project":                         {threads.Thread{ProjectID: "p1"}, Target{portaldomain.TargetTypeProject, "p1"}, true},
		"nothing":                           {threads.Thread{}, Target{}, false},
		"a kind without its id":             {threads.Thread{TargetType: asset}, Target{Kind: asset}, false},
		"the id of another kind":            {threads.Thread{TargetType: page, AssetID: "a"}, Target{Kind: page}, false},
		"two ids":                           {threads.Thread{TargetType: asset, AssetID: "a", CollectionID: "c"}, Target{asset, "a"}, false},
		"the standalone channel with an id": {threads.Thread{TargetType: standalone, AssetID: "a"}, Target{Kind: standalone}, false},
		"a kind there is not":               {threads.Thread{TargetType: "bogus"}, Target{Kind: "bogus"}, false},
	} {
		got, ok := TargetOf(&c.t)
		assert.Equal(t, c.ok, ok, name)
		assert.Equal(t, c.want, got, name)
	}
}
