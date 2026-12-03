package apigateway

import (
	"context"
	"sort"

	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
)

// knowledgeFor is the vendor pages api_discover lists for c: none unless c
// is trusted and reads a catalog.
func knowledgeFor(ctx context.Context, c *conn) []vendorlinks.Link {
	if c.cfg.TrustLevel != TrustLevelTrusted || c.cfg.CatalogID == "" {
		return nil
	}
	return vendorlinks.For(ctx, c.cfg.CatalogID)
}

// EntryPage is the entry page of the catalog the named connection reads,
// when the connection is trusted and the caller may read the page: what
// list_connections lists first among the pages documenting it (#2880).
func (t *Toolkit) EntryPage(ctx context.Context, connection string) (vendorlinks.Link, bool) {
	t.mu.RLock()
	c := t.connections[connection]
	t.mu.RUnlock()
	if c == nil {
		return vendorlinks.Link{}, false
	}
	for _, l := range knowledgeFor(ctx, c) {
		if l.Entry {
			return l, true
		}
	}
	return vendorlinks.Link{}, false
}

// CatalogTrust is each catalog's connections as this toolkit serves them
// now, by name, so a connection made untrusted, or removed, stops counting on
// the next call on every replica that reloaded it (#2880).
func (t *Toolkit) CatalogTrust() map[string][]vendorlinks.TrustRef {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := map[string][]vendorlinks.TrustRef{}
	for name, c := range t.connections {
		if c.cfg.CatalogID != "" {
			out[c.cfg.CatalogID] = append(out[c.cfg.CatalogID],
				vendorlinks.TrustRef{Name: name, Trusted: c.cfg.TrustLevel == TrustLevelTrusted})
		}
	}
	for _, conns := range out {
		sort.Slice(conns, func(i, j int) bool { return conns[i].Name < conns[j].Name })
	}
	return out
}
