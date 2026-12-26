package linkfilter

import (
	"context"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Row is what projects say about one item of a list: the projects it is in and
// the attributes a list shows, both only as far as the caller sees them (#3584).
type Row struct {
	Projects   []project.Ref
	Attributes []RowAttribute
}

// RowAttribute is one attribute of a row with its values.
type RowAttribute struct {
	// Filter is the name a list filters by it under.
	Filter string   `json:"filter" example:"attr.client-project.region"`
	Label  string   `json:"label" example:"Region"`
	Values []string `json:"values" example:"North"`
}

// ByRow reads the rows of the named items of kind for the caller on ctx.
type ByRow func(ctx context.Context, kind string, ids []string) (map[string]Row, error)

// One process-wide source, installed at startup.
var byRow atomic.Pointer[ByRow]

// InstallRows sets where rows are read; nil removes it.
func InstallRows(s ByRow) {
	install(&byRow, s, s == nil)
}

// Rows is the row of each named item of kind. A deployment with no projects
// has none, and an item the caller does not open is left out.
func Rows(ctx context.Context, kind string, ids []string) (map[string]Row, error) {
	s := byRow.Load()
	if s == nil || len(ids) == 0 {
		return map[string]Row{}, nil
	}
	return (*s)(ctx, kind, ids)
}

// RowAttributes is the attributes of an item's groups that lists show and that
// hold a value the caller sees.
func RowAttributes(groups []attribute.GroupView) []RowAttribute {
	out := []RowAttribute{}
	for _, g := range groups {
		for i := range g.Attributes {
			a := &g.Attributes[i]
			if values := rowValues(a); a.ShowInLists && len(values) > 0 {
				out = append(out, RowAttribute{Filter: "attr." + g.Key + "." + a.Key, Label: a.Label, Values: values})
			}
		}
	}
	return out
}

// rowValues is a's values as text, without one whose name is kept from the
// caller.
func rowValues(a *attribute.View) []string {
	out := []string{}
	for _, v := range a.Values {
		if !v.Hidden && v.Text != "" {
			out = append(out, v.Text)
		}
	}
	return out
}
