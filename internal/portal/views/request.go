package views

import (
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// A view is a request for the portal's asset list (GET /portal/assets/list)
// that was given a name (#3358, #3359). The first views held one field for
// each filter, which still holds what it can, so a view reads the same to an
// agent, to the portal and to the release before.

// ListRequest is the view as a request for the asset list.
type ListRequest struct {
	Query string `json:"q,omitempty" example:"quarterly revenue"`
	// Filters are the values of the list's filters by name.
	Filters map[string][]string `json:"filters"`
	// Attributes are the list's attr parameters.
	Attributes []string `json:"attributes"`
	// Sort is the list's order; a leading minus turns it around.
	Sort string `json:"sort" example:"-updated"`
	// Names are what a person reads for the collections and projects among
	// the filters.
	Names map[string]string `json:"names"`
	// HiddenCollections is how many of the view's collections the reader
	// cannot open. One value of the collection filter stands for them.
	HiddenCollections int `json:"hidden_collections" example:"0"`
}

// The filters of the list that a field of a view holds.
const (
	listScope      = "scope"
	listEveryTag   = "every_tag"
	listOwner      = "owner"
	listStatus     = "status"
	listVerified   = "verified"
	listType       = "content_type"
	listCreated    = "created"
	listUpdated    = "updated"
	listConnection = "connection"
	listSource     = "source"
	// ListCollection is the filter by collection.
	ListCollection = "collection"

	yes       = "yes"
	dayLayout = "2006-01-02"
	halfDay   = 12 * time.Hour
)

// The orders of the list a view keeps under the names it always had, and the
// ones it did not have.
var (
	oldSort   = map[string]string{"updated": "updated_at", "created": "created_at", "size": "size_bytes"}
	moreSorts = map[string]bool{"kind": true, "owner": true, "status": true, "opens": true, "last_opened": true}
)

// trimmed is filters without blanks and without those that name no value.
func trimmed(filters map[string][]string) map[string][]string {
	out := map[string][]string{}
	for name, values := range filters {
		if values = trimList(values); len(values) > 0 {
			out[strings.TrimSpace(name)] = values
		}
	}
	return out
}

// fold moves what a field of the view can hold out of More.
func (f *Filters) fold() {
	more := trimmed(f.More)
	list := func(name string, into *[]string) {
		*into = append(*into, more[name]...)
		delete(more, name)
	}
	one := func(name string, into *string) {
		if v := more[name]; len(v) == 1 && *into == "" {
			*into = v[0]
			delete(more, name)
		}
	}
	list(listEveryTag, &f.Tags)
	list(listOwner, &f.Authors)
	list(listType, &f.ContentTypes)
	one(listStatus, &f.Status)
	one(ListCollection, &f.CollectionID)
	// A table is one of a connection, so the two are held together.
	if len(more[listConnection]) == 1 && len(more[listSource]) < 2 {
		one(listConnection, &f.SourceConnection)
		one(listSource, &f.SourceTarget)
	}
	if len(more[listVerified]) > 0 {
		f.Verified = true
		delete(more, listVerified)
	}
	if v := more[listScope]; len(v) > 0 {
		f.Scope = portaldomain.ScopeAll
		if len(v) == 1 {
			f.Scope = portaldomain.Scope(v[0])
		}
		delete(more, listScope)
	}
	f.More, f.Attributes = more, trimList(f.Attributes)
	if len(more) == 0 {
		f.More = nil
	}
}

// Collections are the ids of the collections the view is narrowed to.
func (f *Filters) Collections() []string {
	return append(holding(f.CollectionID), f.More[ListCollection]...)
}

func holding(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

// beyond is whether the view asks for more than its fields hold, which only
// the list answers.
func (v *View) beyond() bool {
	by, _ := SortParts(v.Sort)
	return len(v.Filters.More) > 0 || len(v.Filters.Attributes) > 0 || moreSorts[by]
}

// Request is the view as a request for the list, for a reader who can open
// all it names.
func (v *View) Request() ListRequest {
	f := &v.Filters
	out := ListRequest{Query: f.Query, Filters: map[string][]string{}, Attributes: []string{}, Names: map[string]string{}}
	for name, values := range f.More {
		out.Filters[name] = slices.Clone(values)
	}
	add := func(name string, values ...string) {
		if len(values) > 0 {
			out.Filters[name] = append(out.Filters[name], values...)
		}
	}
	if f.Scope == portaldomain.ScopeMine || f.Scope == portaldomain.ScopeShared {
		add(listScope, string(f.Scope))
	}
	add(listEveryTag, f.Tags...)
	add(listOwner, f.Authors...)
	add(listType, f.ContentTypes...)
	add(listStatus, holding(f.Status)...)
	add(ListCollection, holding(f.CollectionID)...)
	add(listConnection, holding(f.SourceConnection)...)
	add(listSource, holding(f.SourceTarget)...)
	add(listCreated, days(f.CreatedFrom, f.CreatedTo)...)
	add(listUpdated, days(f.UpdatedFrom, f.UpdatedTo)...)
	if f.Verified {
		add(listVerified, yes)
	}
	out.Attributes = append(out.Attributes, f.Attributes...)
	by, dir := SortParts(v.Sort)
	for name, old := range oldSort {
		if by == old {
			by = name
		}
	}
	if out.Sort = by; !strings.EqualFold(dir, sortAsc) {
		out.Sort = "-" + by
	}
	return out
}

// Set makes the view the one a request for the list asks for.
func (v *View) Set(req ListRequest) {
	v.Filters = Filters{Query: req.Query, More: req.Filters, Attributes: req.Attributes}
	v.Sort = ""
	if by, desc := strings.CutPrefix(strings.TrimSpace(req.Sort), "-"); by != "" {
		v.Sort = by + ":" + sortAsc
		if desc {
			v.Sort = by + ":" + sortDesc
		}
	}
}

// days is a range of times as the days a person chose. A view of an earlier
// release holds the midnights of their zone, the last one left out, so the
// middle of the day beside each names it.
func days(from, to *time.Time) []string {
	if from == nil && to == nil {
		return nil
	}
	first, last := "", ""
	if from != nil {
		first = from.UTC().Add(halfDay).Format(dayLayout)
	}
	if to != nil {
		last = to.UTC().Add(-halfDay).Format(dayLayout)
	}
	return []string{first + ".." + last}
}

func sortedNames(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func longest(m map[string][]string) []string {
	var out []string
	for _, values := range m {
		if len(values) > len(out) {
			out = values
		}
	}
	return out
}
