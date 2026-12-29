package portal

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// listedCollection is one collection as list_collections reports it (#3017):
// its sections with how many items each holds, and the items in all, so a
// collection that holds items never reads as empty. The items themselves are
// get_collection's.
type listedCollection struct {
	portal.Collection
	Sections  []listedSection `json:"sections"`
	ItemCount int             `json:"item_count"`
}

// listedSection is one section of a listed collection.
type listedSection struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ItemCount int    `json:"item_count"`
}

// sectionSummarizer is the store side of a listing's section counts: one
// query for the whole page. The PostgreSQL store implements it; a store that
// does not is read one collection at a time.
type sectionSummarizer interface {
	SectionSummaries(ctx context.Context, ids []string, assetID string) (map[string][]portaldomain.SectionSummary, error)
}

// listedCollections is a page of collections with their section counts.
func (t *Toolkit) listedCollections(ctx context.Context, page []portal.Collection) ([]listedCollection, error) {
	out := make([]listedCollection, 0, len(page))
	summaries, err := t.sectionSummaries(ctx, page)
	if err != nil {
		return nil, err
	}
	for _, c := range page {
		lc := listedCollection{Collection: c, Sections: []listedSection{}}
		for _, s := range summaries[c.ID] {
			lc.Sections = append(lc.Sections, listedSection{ID: s.ID, Title: s.Title, ItemCount: s.ItemCount})
			lc.ItemCount += s.ItemCount
		}
		out = append(out, lc)
	}
	return out, nil
}

// sectionSummaries reads the page's sections with their item counts.
func (t *Toolkit) sectionSummaries(ctx context.Context, page []portal.Collection) (map[string][]portaldomain.SectionSummary, error) {
	ids := make([]string, 0, len(page))
	for _, c := range page {
		ids = append(ids, c.ID)
	}
	if s, ok := t.collectionStore.(sectionSummarizer); ok {
		got, err := s.SectionSummaries(ctx, ids, "")
		if err != nil {
			return nil, fmt.Errorf("reading the collections' sections: %w", err)
		}
		return got, nil
	}
	out := make(map[string][]portaldomain.SectionSummary, len(ids))
	for _, id := range ids {
		c, err := t.collectionStore.Get(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("reading collection %s: %w", id, err)
		}
		for _, s := range c.Sections {
			out[id] = append(out[id], portaldomain.SectionSummary{ID: s.ID, Title: s.Title, ItemCount: len(s.Items)})
		}
	}
	return out, nil
}
