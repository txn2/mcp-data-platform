package knowledge

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// SourceAttributes is the provenance label for items found by the attributes
// administrators define (#3156, #3157): a project, a site, an application or
// any other item holding a value, and the work linked to a project that does.
const SourceAttributes = "attributes"

// AttributeFilter narrows a search to the items whose attributes match it: the
// filter object of the search tool, nil for one that names nothing, or the
// filters a portal address carries.
type AttributeFilter struct {
	Filter  json.RawMessage
	Address []string
}

// Empty reports whether nothing is filtered by.
func (f AttributeFilter) Empty() bool { return len(f.Filter) == 0 && len(f.Address) == 0 }

// AttributeItem is one item found by an attribute it, or a project it is
// linked to, holds.
type AttributeItem struct {
	Kind, ID, Name string
	// Reference is the item's citation, "" for a kind that has none.
	Reference string
	// URL is where a person opens the item in the portal.
	URL string
	// Matched is how it matched: "Billing code ACME-2041, through Acme website".
	Matched []string
}

// AttributeFinder finds items by their attributes for the caller on the
// context, who is shown only the items and the values they may read.
type AttributeFinder interface {
	// ByWords is the items holding a value the words match.
	ByWords(ctx context.Context, words string, limit int) ([]AttributeItem, error)
	// ByFilter is every item the filter matches, or a *RefusedError for a
	// filter the caller may not ask or that names no attribute.
	ByFilter(ctx context.Context, f AttributeFilter) ([]AttributeItem, error)
}

// SetAttributes adds attributes to the search: a source of its own, and the
// filter a search narrows by. Not safe for concurrent use with Search; call
// once at wiring time.
func (r *Router) SetAttributes(f AttributeFinder) {
	if r == nil || f == nil || r.attributes != nil {
		return
	}
	r.attributes = f
	r.providers = append(r.providers, attributesProvider{finder: f})
}

// itemSources are the sources whose hits are items that carry attributes.
var itemSources = []string{SourceAssets, SourceResources, SourcePrompts, SourceScripts, SourceKnowledgePages, SourceConnections}

// narrowed is the items a search with an attribute filter is narrowed to.
type narrowed struct {
	items      []AttributeItem
	references map[string]bool
}

// narrow reads the items q's attribute filter finds.
func (r *Router) narrow(ctx context.Context, q Query) (*narrowed, error) {
	if r.attributes == nil {
		return nil, &RefusedError{Msg: "this deployment has no attributes to filter by"}
	}
	items, err := r.attributes.ByFilter(ctx, q.Attributes)
	if err != nil {
		return nil, err
	}
	out := &narrowed{items: items, references: make(map[string]bool, len(items))}
	for _, it := range items {
		if it.Reference != "" {
			out.references[it.Reference] = true
		}
	}
	return out, nil
}

// runs reports whether a source answers a search narrowed by attributes:
// attributes itself, and with something to search for, the sources whose hits
// are items.
func (n *narrowed) runs(source string, q Query) bool {
	if n == nil || source == SourceAttributes {
		return true
	}
	return (q.Intent != "" || len(q.EntityURNs) > 0) && slices.Contains(itemSources, source)
}

// keep is the hits that are items the filter found.
func (n *narrowed) keep(source string, hits []Hit) []Hit {
	if n == nil || source == SourceAttributes {
		return hits
	}
	return slices.DeleteFunc(hits, func(h Hit) bool { return !n.references[h.Reference] })
}

// attributesProvider is the attributes source.
type attributesProvider struct{ finder AttributeFinder }

// Name is the provenance label.
func (attributesProvider) Name() string { return SourceAttributes }

// Scope is per user: every item and value is judged for the caller.
func (attributesProvider) Scope() Scope { return ScopePerUser }

// Search answers the items a filter found, those named by the intent first, or
// without a filter the items holding a value the intent's words match.
func (p attributesProvider) Search(ctx context.Context, q Query) ([]Hit, error) {
	if q.narrowed != nil {
		return attributeHits(namedFirst(q.narrowed.items, q.Intent), q.Limit), nil
	}
	if q.Intent == "" {
		return nil, nil
	}
	items, err := p.finder.ByWords(ctx, q.Intent, q.Limit)
	if err != nil {
		return nil, err
	}
	return attributeHits(items, q.Limit), nil
}

// namedFirst is items with those whose name holds a word of the intent first,
// each in the order found.
func namedFirst(items []AttributeItem, intent string) []AttributeItem {
	words := strings.Fields(strings.ToLower(intent))
	if len(words) == 0 {
		return items
	}
	named, rest := []AttributeItem{}, []AttributeItem{}
	for _, it := range items {
		name := strings.ToLower(it.Name)
		if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(name, w) }) {
			named = append(named, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(named, rest...)
}

func attributeHits(items []AttributeItem, limit int) []Hit {
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	out := make([]Hit, 0, len(items))
	for i, it := range items {
		out = append(out, Hit{
			Text: it.Name, Source: SourceAttributes, Ref: it.ID, Score: 1 / float64(i+1), Dimension: it.Kind,
			Reference: it.Reference, PortalURL: it.URL, Matched: it.Matched, Match: MatchText, Names: []string{it.Name},
		})
	}
	return out
}
