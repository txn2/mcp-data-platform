package search

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// workSource answers one archived work item, and only when it is asked for.
type workSource struct{}

func (workSource) Name() string           { return knowledge.SourceWork }
func (workSource) Scope() knowledge.Scope { return knowledge.ScopePerUser }
func (workSource) Search(_ context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
	if !q.Archived {
		return nil, nil
	}
	return []knowledge.Hit{{Source: knowledge.SourceWork, Text: "WEB-2 Send the survey", Archived: true}}, nil
}

// TestSearch_ArchivedReachesTheWorkSource: archived work items are answered,
// marked, only by a search that asks for them (#3575).
func TestSearch_ArchivedReachesTheWorkSource(t *testing.T) {
	tk := New("default", knowledge.NewRouter(nil, nil, workSource{}))
	for _, asked := range []bool{false, true} {
		res, _, err := tk.handleSearch(ctxFor(userAID, userAEmail), &mcp.CallToolRequest{},
			searchInput{Intent: "survey", Sources: []string{knowledge.SourceWork}, Archived: asked})
		if err != nil {
			t.Fatal(err)
		}
		text, ok := res.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("content is %T", res.Content[0])
		}
		if got := strings.Contains(text.Text, `"archived": true`); got != asked {
			t.Errorf("archived=%v answered %s", asked, text.Text)
		}
	}
}
