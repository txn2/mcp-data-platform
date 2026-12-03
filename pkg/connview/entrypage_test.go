package connview

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// pagerTK is an api toolkit whose trusted connection's catalog has an entry
// page the caller may read.
type pagerTK struct {
	listerTK
	entry map[string]string
}

func (p *pagerTK) EntryPage(_ context.Context, connection string) (vendorlinks.Link, bool) {
	slug, ok := p.entry[connection]
	return vendorlinks.Link{ID: "kp-" + slug, Slug: slug, Title: "Overview"}, ok
}

// TestBuild_EntryPageFirst is #2880: a trusted connection reading a catalog
// lists the catalog's entry page first among its pages, once; a connection
// whose entry page the caller may not read lists none.
func TestBuild_EntryPageFirst(t *testing.T) {
	tk := &pagerTK{
		kind: "api", conns: []toolkit.ConnectionDetail{
			{Name: "vl-prod", CatalogID: "vectorline"}, {Name: "vl-test", CatalogID: "vectorline"}, {Name: "plain"},
		},
		entry: map[string]string{"vl-prod": "vectorline/overview", "plain": "never"},
	}
	pages := fakePages{byConn: map[string][]knowledgepage.PageRef{"api/vl-prod": pageRefs(5)}}
	out := Build(context.Background(), []registry.Toolkit{tk}, Deps{Pages: pages})

	prod := out.Connections[0]
	if prod.KnowledgePageCount != 6 || len(prod.KnowledgePages) != maxKnowledgePages {
		t.Fatalf("the entry page counts and the sample stays bounded: %+v", prod)
	}
	if prod.KnowledgePages[0] != (KnowledgePage{ID: "kp-vectorline/overview", Slug: "vectorline/overview", Title: "Overview"}) {
		t.Fatalf("the entry page is first: %+v", prod.KnowledgePages[0])
	}
	if len(out.Connections[1].KnowledgePages) != 0 {
		t.Fatalf("no entry page the caller may read lists none: %+v", out.Connections[1])
	}
	if len(out.Connections[2].KnowledgePages) != 0 {
		t.Fatalf("a connection reading no catalog lists no entry page: %+v", out.Connections[2])
	}

	again := Build(context.Background(), []registry.Toolkit{tk}, Deps{Pages: fakePages{byConn: map[string][]knowledgepage.PageRef{
		"api/vl-prod": {{ID: "kp-vectorline/overview", Slug: "vectorline/overview", Title: "Overview"}},
	}}})
	if again.Connections[0].KnowledgePageCount != 1 {
		t.Fatalf("a page that already references the connection is listed once: %+v", again.Connections[0])
	}
}
