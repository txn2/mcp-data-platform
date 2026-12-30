// Package listquery is how a list of the portal is asked for and answered
// (#3584): one search, filters that each take several values, an order, pages,
// and a number beside each value of a filter.
//
// The query string is the one the portal keeps in the address of a list page:
// q, f.<filter> once for each chosen value, sort with a leading minus for the
// other direction, page and per_page, and tz for the days of a filter by time. Two values of one filter widen the list
// and two filters narrow it. The numbers beside a filter's values count what
// that value would show with everything else as it is, so a person can see what
// a further choice brings before making it.
//
// SQL answers a list held in the database and Of one held in memory, by the
// same rules. Each is given only what the caller may see: nothing here decides
// that, and every number is taken from what it was given.
package listquery

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Page sizes.
const (
	DefaultPerPage = 50
	MaxPerPage     = 200
)

// Bounds on what one request may ask for.
const (
	maxSearch = 200
	maxValues = 100
	maxPage   = 100_000
)

const filterPrefix = "f."

// Request is what a list was asked for.
type Request struct {
	Query string
	// Filters are the chosen values of each filter that has any.
	Filters map[string][]string
	// Sort is the chosen order, empty for the list's own.
	Sort string
	Desc bool
	// Page is from 1.
	Page, PerPage int
	// Skip is how many items stand before the first page, for a caller that
	// counts items and not pages.
	Skip int
	// Zone is the caller's time zone, which the days of a filter are in.
	Zone *time.Location
	// past is how many items after the page are read too (PastPage).
	past int
}

// TooMuch is the Code of a request that is right and takes too long to answer.
const TooMuch = "too-much-to-read"

// RefusedError is a request the list cannot answer, in words for its caller.
type RefusedError struct {
	Msg string
	// Code names the problem for a page that does something about it, empty for
	// a request that is wrong.
	Code string
}

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Fields are the filters and orders a list has.
type Fields struct {
	Filters []string
	Sorts   []string
	// Times are the filters by time.
	Times []string
	// MaxSearch is the longest search, 200 characters unless it is set.
	MaxSearch int
}

// Read reads a request and refuses a filter or an order the list does not
// have: an address that filters by a misspelled name would otherwise show the
// whole list as if it were the answer.
func Read(r *http.Request, has Fields) (Request, error) { return ReadQuery(r.URL.Query(), has) }

// ReadQuery is Read for a caller that is not a request, such as a tool.
func ReadQuery(in url.Values, has Fields) (Request, error) {
	out := Request{Query: strings.TrimSpace(in.Get("q")), PerPage: DefaultPerPage, Page: 1}
	if longest := cmp.Or(has.MaxSearch, maxSearch); len([]rune(out.Query)) > longest {
		return out, refused("the search has more than %d characters", longest)
	}
	var err error
	if out.Filters, err = readFilters(in, has.Filters); err != nil {
		return out, err
	}
	if out.Zone, err = zone(in.Get("tz")); err != nil {
		return out, err
	}
	if err := out.checkTimes(has.Times); err != nil {
		return out, err
	}
	out.Sort, out.Desc = strings.CutPrefix(in.Get("sort"), "-")
	if out.Sort != "" && !slices.Contains(has.Sorts, out.Sort) {
		return out, refused("this list has no order %q: use %s", out.Sort, strings.Join(has.Sorts, ", "))
	}
	if out.Page, err = number(in.Get("page"), 1, maxPage, "page"); err != nil {
		return out, err
	}
	out.PerPage, err = number(in.Get("per_page"), DefaultPerPage, MaxPerPage, "per_page")
	return out, err
}

// readFilters are the chosen values of each filter, of those the list has.
func readFilters(in url.Values, has []string) (map[string][]string, error) {
	out := map[string][]string{}
	for key, values := range in {
		name, ok := strings.CutPrefix(key, filterPrefix)
		if !ok || len(values) == 0 {
			continue
		}
		if !slices.Contains(has, name) {
			return out, refused("this list has no filter %q: use %s", name, strings.Join(has, ", "))
		}
		if len(values) > maxValues {
			return out, refused("filter %q takes at most %d values", name, maxValues)
		}
		out[name] = distinct(values)
	}
	return out, nil
}

func (r Request) checkTimes(names []string) error {
	for _, name := range names {
		for _, v := range r.Filters[name] {
			if _, err := Within(v, r.Zone, time.Now()); err != nil {
				return err
			}
		}
	}
	return nil
}

func distinct(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func number(raw string, usual, most int, name string) (int, error) {
	if raw == "" {
		return usual, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > most {
		return usual, refused("%s is a number from 1 to %d", name, most)
	}
	return n, nil
}

// Narrowed reports whether the request shows only part of the list.
func (r Request) Narrowed() bool { return r.Query != "" || len(r.Filters) > 0 }

func (r Request) offset() int { return (r.Page-1)*r.PerPage + r.Skip }

// without is the request with one filter left open.
func (r Request) without(filter string) Request {
	out := r
	out.Filters = make(map[string][]string, len(r.Filters))
	for k, v := range r.Filters {
		if k != filter {
			out.Filters[k] = v
		}
	}
	return out
}

// Value is one value of a filter and how many items the list would show with
// it chosen. A chosen value that matches nothing is still listed, with 0.
type Value struct {
	Value string `json:"value" example:"finance"`
	// Label is what a person reads, when it is not the value itself.
	Label string `json:"label,omitempty" example:"Finance"`
	Count int    `json:"count" example:"12"`
}

// Counts is what a list says about itself beside its rows.
type Counts struct {
	// Total is how many items match.
	Total int `json:"total" example:"42"`
	// Capped says that more match than Total, which is where counting stopped.
	Capped bool `json:"capped,omitempty"`
	// All is how many there are without the search and the filters.
	All int `json:"all" example:"310"`
	// Filters are the values of each filter, the most frequent first.
	Filters map[string][]Value `json:"filters"`
	Page    int                `json:"page" example:"1"`
	PerPage int                `json:"per_page" example:"50"`
}

// keepChosen adds the chosen values nothing matched, so that a filter in use
// never disappears from its own list.
func keepChosen(values []Value, chosen []string) []Value {
	if values == nil {
		values = []Value{}
	}
	for _, c := range chosen {
		if !slices.ContainsFunc(values, func(v Value) bool { return v.Value == c }) {
			values = append(values, Value{Value: c})
		}
	}
	return values
}
