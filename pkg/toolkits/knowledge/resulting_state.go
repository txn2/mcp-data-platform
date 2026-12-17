package knowledge

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// resultingState is the target's curation as the catalog now holds it, plus,
// for a dataset, what an apply changed below its own summary (#3111): each
// column it wrote, with that column's description, tags and glossary terms,
// and the dataset's incidents when it wrote them. A change can be confirmed
// from the answer instead of a second fetch.
func (c curator) resultingState(ctx context.Context, ref catalog.Ref, meta *EntityMetadata, changes []catalog.Change) map[string]any {
	state := metadataToMap(meta)
	if ref.Kind != catalog.KindDataset {
		return state
	}
	columns, incidents := writtenParts(changes)
	if len(columns) == 0 && !incidents {
		return state
	}
	d, err := c.store.GetDataset(ctx, ref)
	if err != nil {
		return state
	}
	if len(columns) > 0 {
		state["columns"] = columnStates(d, columns)
	}
	if incidents {
		state["incidents"] = nonNilIncidents(d.Aspects.Incidents)
	}
	return state
}

// writtenParts is the columns an apply wrote, in the order first written, and
// whether it wrote the dataset's incidents.
func writtenParts(changes []catalog.Change) (columns []string, incidents bool) {
	for _, ch := range changes {
		r, err := catalog.ParseRef(ch.Reference)
		if err != nil {
			continue
		}
		switch {
		case r.Kind == catalog.KindColumn && !slices.Contains(columns, r.Column):
			columns = append(columns, r.Column)
		case r.Kind == catalog.KindDataset && ch.Aspect == catalog.AspectIncidents:
			incidents = true
		}
	}
	return columns, incidents
}

// columnStates is each named column's curation summary, keyed by its name.
func columnStates(d *catalog.Dataset, names []string) map[string]any {
	out := make(map[string]any, len(names))
	for _, col := range d.Columns {
		if !slices.Contains(names, col.Name) {
			continue
		}
		out[col.Name] = map[string]any{
			fieldDescription: col.Aspects.Description,
			"tags":           nonNil(col.Aspects.Tags),
			"glossary_terms": nonNil(col.Aspects.GlossaryTerms),
		}
	}
	return out
}

// nonNilIncidents returns s, or an empty slice for nil, so JSON carries [].
func nonNilIncidents(s []catalog.Incident) []catalog.Incident {
	if s == nil {
		return []catalog.Incident{}
	}
	return s
}
