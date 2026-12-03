package apigateway

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
)

// TestDiscover_ListsVendorPagesOnATrustedConnection is #2880: api_discover
// on a trusted connection with a catalog lists the vendor pages first; an
// untrusted one lists none.
func TestDiscover_ListsVendorPagesOnATrustedConnection(t *testing.T) {
	var asked string
	vendorlinks.Set(func(_ context.Context, catalog string) []vendorlinks.Link {
		asked = catalog
		return []vendorlinks.Link{{Reference: "mcp:knowledge_page:vendor/overview", Title: "Overview", Entry: true}}
	})
	t.Cleanup(func() { vendorlinks.Set(nil) })

	tk := twoSpecConn(t)
	_, payload, _ := tk.handleDiscover(context.Background(), nil, DiscoverInput{Connection: "c"})
	if out, _ := payload.(DiscoverOutput); len(out.Knowledge) != 0 {
		t.Fatalf("an untrusted connection lists no vendor pages: %+v", out.Knowledge)
	}
	if err := tk.AddConnection("t", map[string]any{"base_url": "https://x", "catalog_id": "vendor", "trust_level": TrustLevelTrusted}); err != nil {
		t.Fatalf("AddConnection: %v", err)
	}
	_, payload, _ = tk.handleDiscover(context.Background(), nil, DiscoverInput{Connection: "t"})
	out, _ := payload.(DiscoverOutput)
	if len(out.Knowledge) != 1 || !out.Knowledge[0].Entry || asked != "vendor" {
		t.Fatalf("a trusted connection lists its catalog's pages: %+v (asked %q)", out.Knowledge, asked)
	}
	_, payload, _ = tk.handleDiscover(context.Background(), nil, DiscoverInput{Connection: "t", Query: "list"})
	if out, _ := payload.(DiscoverOutput); len(out.Knowledge) != 1 {
		t.Fatalf("the operations level lists them too: %+v", out.Knowledge)
	}

	trust := tk.CatalogTrust()["vendor"]
	if len(trust) != 2 || trust[0] != (vendorlinks.TrustRef{Name: "c"}) || trust[1] != (vendorlinks.TrustRef{Name: "t", Trusted: true}) {
		t.Fatalf("each catalog's connections with their trust, by name: %+v", trust)
	}
}

func TestEntryPage(t *testing.T) {
	vendorlinks.Set(func(context.Context, string) []vendorlinks.Link {
		return []vendorlinks.Link{{Title: "Limits", Slug: "vendor/limits"}, {Title: "Overview", Slug: "vendor/overview", ID: "kp1", Entry: true}}
	})
	t.Cleanup(func() { vendorlinks.Set(nil) })
	tk := twoSpecConn(t)
	if _, ok := tk.EntryPage(context.Background(), "c"); ok {
		t.Fatal("an untrusted connection has no entry page")
	}
	if _, ok := tk.EntryPage(context.Background(), "nope"); ok {
		t.Fatal("an unknown connection has no entry page")
	}
	if err := tk.AddConnection("t", map[string]any{"base_url": "https://x", "catalog_id": "vendor", "trust_level": TrustLevelTrusted}); err != nil {
		t.Fatalf("AddConnection: %v", err)
	}
	link, ok := tk.EntryPage(context.Background(), "t")
	if !ok || link.ID != "kp1" || link.Slug != "vendor/overview" || link.Title != "Overview" {
		t.Fatalf("the entry page: %+v %v", link, ok)
	}
	vendorlinks.Set(func(context.Context, string) []vendorlinks.Link { return []vendorlinks.Link{{Title: "Limits"}} })
	if _, ok := tk.EntryPage(context.Background(), "t"); ok {
		t.Fatal("a catalog with no entry page has none")
	}
}
