package listcut

import (
	"fmt"
	"maps"
)

// Some APIs answer a list of batches, and a short query returns one batch
// holding every row: [{"results": [...], "fieldMask": "..."}]. Not even
// the outer list's first item fits a budget then, so a cut on the outer
// list hands back nothing. The cut descends into that item's largest array
// and cuts it on whole elements, keeping the item's other fields (#3015).

// Inner is the list a list body's first item holds.
type Inner struct {
	// listPath is where the outer list sits in the body.
	listPath []string
	// Outer is the number of items in the outer list.
	Outer int
	first map[string]any
	// Key is the first item's member holding the list.
	Key   string
	items []any
}

// FindInner locates the largest array the first item of body's list holds,
// the first key in order on a tie. It reports false for a body with no
// list, a first item that is not an object, or one holding no array of two
// or more elements.
func FindInner(body any) (Inner, bool) {
	path, list, ok := findList(body, 0)
	if !ok || len(list) == 0 {
		return Inner{}, false
	}
	first, ok := list[0].(map[string]any)
	if !ok {
		return Inner{}, false
	}
	in := Inner{listPath: path, Outer: len(list), first: first}
	for k, v := range first {
		if arr, ok := v.([]any); ok && (len(arr) > len(in.items) || (len(arr) == len(in.items) && k < in.Key)) {
			in.Key, in.items = k, arr
		}
	}
	return in, len(in.items) > 1
}

// Keep is the body holding only the first item, its list cut to n
// elements. The body handed in is not changed.
func (in Inner) Keep(body any, n int) any {
	item := maps.Clone(in.first)
	item[in.Key] = in.items[:n]
	return replaceAt(body, in.listPath, []any{item})
}

// replaceAt is v with the value at path replaced by with, copying each
// object on the path.
func replaceAt(v any, path []string, with any) any {
	if len(path) == 0 {
		return with
	}
	obj, _ := v.(map[string]any)
	out := maps.Clone(obj)
	out[path[0]] = replaceAt(obj[path[0]], path[1:], with)
	return out
}

// Hint is the steer on an inner cut: which list was cut, that the item's
// other fields are whole, what was left out, and, when exportTool is not
// empty, the call that gets everything.
func (in Inner) Hint(shown, budget int, exportTool string) string {
	hint := fmt.Sprintf("the response's first item holds %d items in %q and the first %d are shown: that list is cut at an "+
		"item boundary to fit this client's context budget on a tool result (%d, tools.result_budget), and the item's "+
		"other fields are kept whole.", len(in.items), in.Key, shown, budget)
	if in.Outer > 1 {
		hint += fmt.Sprintf(" The response's other %d items are left out.", in.Outer-1)
	}
	hint += " The items after these cannot be read inline."
	if exportTool != "" {
		hint += fmt.Sprintf(" To get the whole response in one call, use %s with export_arguments plus a name "+
			"(it streams into a portal asset, no model-context cost).", exportTool)
	}
	return hint
}

// FitInner cuts the list the body's first item holds to the most elements for
// which fits reports the rendered result within the budget; the last call
// is made with the cut returned. It reports false when there is no such
// list or not even one element fits.
func FitInner(body any, fits func(Cut, Inner) bool) (Cut, bool) {
	in, ok := FindInner(body)
	if !ok {
		return Cut{}, false
	}
	at := func(n int) Cut { return Cut{Body: in.Keep(body, n), Shown: n, Total: len(in.items)} }
	n, ok := FitItems(len(in.items), func(n int) bool { return fits(at(n), in) })
	if !ok {
		return Cut{}, false
	}
	c := at(n)
	return c, fits(c, in)
}
