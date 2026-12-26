package listquery

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
)

// Memory describes a list held in memory.
type Memory[T any] struct {
	// Text is what the search looks through. Every word of a search has to be
	// in it, in any order and in any letters.
	Text func(T) []string
	// Filters gives the values an item has for each filter.
	Filters map[string]func(T) []string
	// Times gives an item's time for each filter by time.
	Times map[string]func(T) time.Time
	// Sorts compares two items for each order, the smaller first.
	Sorts map[string]func(a, b T) int
	// Default is the order without one being chosen, and between items that
	// the chosen order holds equal. It has to tell any two items apart.
	Default func(a, b T) int
	// Labels names a filter's value, when it is not the value itself.
	Labels map[string]func(value string) string
}

// Fields are the filters and orders the list has.
func (m Memory[T]) Fields() Fields {
	times := keys(m.Times)
	return Fields{Filters: append(keys(m.Filters), times...), Sorts: keys(m.Sorts), Times: times}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Of answers a request from items, which are only what the caller may see.
func (m Memory[T]) Of(items []T, req Request) ([]T, Counts) {
	timed := m.at(req)
	found := timed.matching(items, req)
	order := timed.order(req)
	slices.SortStableFunc(found, order)
	counts := Counts{Total: len(found), All: len(items), Filters: map[string][]Value{}, Page: req.Page, PerPage: req.PerPage}
	for name := range timed.Filters {
		counts.Filters[name] = timed.values(items, req, name)
	}
	from := min(req.offset(), len(found))
	return found[from:min(from+req.PerPage, len(found))], counts
}

// Every is all items the request finds, in its order, whatever its page: what
// a download of the list holds.
func (m Memory[T]) Every(items []T, req Request) []T {
	req.Page, req.PerPage = 1, max(len(items), 1)
	found, _ := m.Of(items, req)
	return found
}

// Place is where the item with this id stands in the list the request asks
// for, in its order.
func (m Memory[T]) Place(items []T, req Request, id func(T) string, item string) Place {
	listed := m.Every(items, req)
	ids := make([]string, len(listed))
	for i, one := range listed {
		ids[i] = id(one)
	}
	return PlaceOf(ids, item)
}

// at is m with its filters by time among the others, as the request reads them.
func (m Memory[T]) at(req Request) Memory[T] {
	all := maps.Clone(m.Filters)
	if all == nil {
		all = map[string]func(T) []string{}
	}
	for name, of := range m.Times {
		all[name] = func(item T) []string { return req.spansOf(name, of(item)) }
	}
	m.Filters = all
	return m
}

func (m Memory[T]) order(req Request) func(a, b T) int {
	by, ok := m.Sorts[req.Sort]
	if !ok {
		return m.Default
	}
	return func(a, b T) int {
		n := by(a, b)
		if req.Desc {
			n = -n
		}
		return cmp.Or(n, m.Default(a, b))
	}
}

func (m Memory[T]) matching(items []T, req Request) []T {
	words := strings.Fields(strings.ToLower(req.Query))
	out := make([]T, 0, len(items))
	for _, item := range items {
		if m.hasWords(item, words) && m.hasValues(item, req.Filters) {
			out = append(out, item)
		}
	}
	return out
}

func (m Memory[T]) hasWords(item T, words []string) bool {
	if len(words) == 0 {
		return true
	}
	if m.Text == nil {
		return false
	}
	text := strings.ToLower(strings.Join(m.Text(item), "\n"))
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

func (m Memory[T]) hasValues(item T, chosen map[string][]string) bool {
	for name, values := range chosen {
		of, ok := m.Filters[name]
		if !ok || !slices.ContainsFunc(of(item), func(v string) bool { return slices.Contains(values, v) }) {
			return false
		}
	}
	return true
}

func (m Memory[T]) values(items []T, req Request, name string) []Value {
	n := map[string]int{}
	for _, item := range m.matching(items, req.without(name)) {
		for _, v := range distinct(m.Filters[name](item)) {
			n[v]++
		}
	}
	out := make([]Value, 0, len(n))
	for v, count := range n {
		out = append(out, Value{Value: v, Count: count})
	}
	out = keepChosen(out, req.Filters[name])
	if label := m.Labels[name]; label != nil {
		for i := range out {
			out[i].Label = label(out[i].Value)
		}
	}
	slices.SortFunc(out, func(a, b Value) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Value, b.Value))
	})
	return out
}
