package listquery

import "net/http"

// OnlyRows is the part of a list that is its rows, as the parameter "only"
// names it. The numbers beside the filters are counted over every item, which
// costs more than the rows, and a place that shows a few items needs none.
const OnlyRows = "rows"

// ReadOnly reads the parameter "only" of r: whether the rows alone are asked for.
func ReadOnly(r *http.Request) (bool, error) {
	switch only := r.URL.Query().Get("only"); only {
	case "":
		return false, nil
	case OnlyRows:
		return true, nil
	default:
		return false, refused("only is rows")
	}
}

// PastPage is req with one item read past the page, which says whether others
// follow it. Cut takes that item off again.
func (r Request) PastPage() Request {
	r.past = 1
	return r
}

// Cut is the items of a page read with PastPage, and what a list says beside
// them without counting: Total is as far as this page, Capped when more follow.
func Cut[T any](items []T, req Request) ([]T, Counts) {
	out := Counts{Filters: map[string][]Value{}, Page: req.Page, PerPage: req.PerPage, Total: req.offset() + len(items)}
	if len(items) > req.PerPage {
		items, out.Capped = items[:req.PerPage], true
	}
	return items, out
}
