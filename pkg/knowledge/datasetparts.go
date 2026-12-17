package knowledge

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// The parts of a dataset record fetch's include names (#3111).
const (
	PartDescription = "description"
	PartColumns     = "columns"
	PartIncidents   = "incidents"
	PartTags        = "tags"
	PartGlossary    = "glossary"
	PartOwners      = "owners"
	PartLineage     = "lineage"
	// partColumnPrefix names one column: columns:<name>.
	partColumnPrefix = PartColumns + ":"
)

// DatasetParts is every part include accepts, in the order the record lists
// them; columns:<name> narrows columns to the one named.
var DatasetParts = []string{PartDescription, PartColumns, PartIncidents, PartTags, PartGlossary, PartOwners, PartLineage}

// maxLineageEdges is how many lineage edges a fetched dataset carries each
// way (#3111); the total walked is reported beside them.
const maxLineageEdges = 200

// datasetParts is what one fetch asked of a dataset record: the parts, and the
// columns named by columns:<name>. The zero value is the whole record.
type datasetParts struct {
	parts   []string
	columns []string
}

func (p datasetParts) whole() bool { return len(p.parts) == 0 && len(p.columns) == 0 }

func (p datasetParts) has(part string) bool { return slices.Contains(p.parts, part) }

// datasetPartsKey carries the parts a fetch names.
type datasetPartsKey struct{}

// WithDatasetParts marks a fetch as reading only these parts of a dataset
// record. An empty list reads the whole record. A value that is not a part is
// refused naming the accepted ones.
func WithDatasetParts(ctx context.Context, include []string) (context.Context, error) {
	var p datasetParts
	for _, raw := range include {
		v := strings.TrimSpace(raw)
		switch {
		case slices.Contains(DatasetParts, v):
			if !p.has(v) {
				p.parts = append(p.parts, v)
			}
		case strings.HasPrefix(v, partColumnPrefix) && strings.TrimSpace(v[len(partColumnPrefix):]) != "":
			p.columns = append(p.columns, strings.TrimSpace(v[len(partColumnPrefix):]))
		default:
			return ctx, &RefusedError{Msg: fmt.Sprintf("include: %q is not a part of a dataset record; use %s, or columns:<name> for one column",
				raw, strings.Join(DatasetParts, ", "))}
		}
	}
	if p.whole() {
		return ctx, nil
	}
	return context.WithValue(ctx, datasetPartsKey{}, p), nil
}

// datasetPartsOf is the parts a fetch names, the whole record when none.
func datasetPartsOf(ctx context.Context) datasetParts {
	p, _ := ctx.Value(datasetPartsKey{}).(datasetParts)
	return p
}

// partial is d cut to the parts p names, as the fetched document's content:
// its identity always, and each part asked for, an empty one as [] (#3111).
// lineage is the walk already made, the zero document when lineage was not
// asked for.
func (p datasetParts) partial(d *catalog.Dataset, lineage datasetDocument) (map[string]any, error) {
	out := map[string]any{"reference": d.Reference, "name": d.Name, "type": d.Type, "include": p.names()}
	cols, err := p.pickColumns(d)
	if err != nil {
		return nil, err
	}
	if cols != nil {
		out[PartColumns] = cols
	}
	parts := map[string]func() any{
		PartDescription: func() any { return d.Aspects.Description },
		PartIncidents:   func() any { return orEmpty(d.Aspects.Incidents) },
		PartTags:        func() any { return orEmpty(d.Aspects.Tags) },
		PartGlossary:    func() any { return orEmpty(d.Aspects.GlossaryTerms) },
		PartOwners:      func() any { return orEmpty(d.Aspects.Owners) },
	}
	keys := map[string]string{PartGlossary: "glossary_terms"}
	for part, value := range parts {
		if p.has(part) {
			out[cmpOr(keys[part], part)] = value()
		}
	}
	if p.has(PartLineage) {
		out["upstream"], out["downstream"] = lineage.Upstream, lineage.Downstream
		out["upstream_total"], out["downstream_total"] = lineage.UpstreamTotal, lineage.DownstreamTotal
	}
	return out, nil
}

// cmpOr is a when it is not empty, else b.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// names is the include list as the answer echoes it.
func (p datasetParts) names() []string {
	out := slices.Clone(p.parts)
	for _, c := range p.columns {
		out = append(out, partColumnPrefix+c)
	}
	return out
}

// pickColumns is every column when columns is asked for, else the ones
// columns:<name> names, refused naming any the dataset does not have.
func (p datasetParts) pickColumns(d *catalog.Dataset) ([]catalog.Column, error) {
	if p.has(PartColumns) {
		return orEmpty(d.Columns), nil
	}
	if len(p.columns) == 0 {
		return nil, nil
	}
	out := make([]catalog.Column, 0, len(p.columns))
	for _, name := range p.columns {
		i := slices.IndexFunc(d.Columns, func(c catalog.Column) bool { return strings.EqualFold(c.Name, name) })
		if i < 0 {
			return nil, &RefusedError{Msg: fmt.Sprintf("include: %s has no column %q; fetch it with include [\"columns\"] to list its columns", d.Name, name)}
		}
		out = append(out, d.Columns[i])
	}
	return out, nil
}

// orEmpty returns s, or an empty slice for nil, so JSON carries [] not null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// capHops keeps the first maxLineageEdges hops and reports how many there
// were.
func capHops(hops []catalog.Hop) (kept []catalog.Hop, total int) {
	if len(hops) <= maxLineageEdges {
		return hops, len(hops)
	}
	return hops[:maxLineageEdges], len(hops)
}
