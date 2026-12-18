package knowledge

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// TestPagesProvider_PortalURL is #3143: a fetched page, a search hit and a
// browsed page carry where a person reads the page, a project's page inside
// its project; with no portal address none is set.
func TestPagesProvider_PortalURL(t *testing.T) {
	const base = "https://portal.example.com"
	projectPage := knowledgepage.Page{ID: "kp1", Title: "Refunds", ProjectID: "prj_1"}
	orgPage := knowledgepage.Page{ID: "kp2", Title: "Glossary"}
	s := &fakePageSearcher{
		page:      &projectPage,
		scored:    []knowledgepage.ScoredPage{{Page: projectPage, Score: 1}, {Page: orgPage, Score: 0.5}},
		listPages: []knowledgepage.Page{orgPage},
		listTotal: 1,
	}
	p := NewKnowledgePagesProvider(s)
	p.SetPortalBase(base)
	ctx := context.Background()

	doc, _, err := p.Fetch(ctx, "mcp:knowledge_page:kp1", Caller{})
	if err != nil {
		t.Fatal(err)
	}
	if want := base + "/portal/projects/prj_1/knowledge/kp1"; doc.PortalURL != want {
		t.Errorf("fetch portal_url = %q, want %q", doc.PortalURL, want)
	}
	hits, err := p.Search(ctx, Query{Intent: "refunds"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].PortalURL != base+"/portal/projects/prj_1/knowledge/kp1" || hits[1].PortalURL != base+"/portal/knowledge/pages/kp2" {
		t.Errorf("hits = %+v", hits)
	}
	page, err := p.Browse(ctx, BrowseQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if page.Hits[0].PortalURL != base+"/portal/knowledge/pages/kp2" {
		t.Errorf("browse hit = %+v", page.Hits[0])
	}

	bare, _, err := NewKnowledgePagesProvider(s).Fetch(ctx, "mcp:knowledge_page:kp1", Caller{})
	if err != nil {
		t.Fatal(err)
	}
	if bare.PortalURL != "" {
		t.Errorf("no portal address: portal_url = %q, want none", bare.PortalURL)
	}
}
