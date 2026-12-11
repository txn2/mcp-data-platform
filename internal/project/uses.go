package project

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Use is one thing a project's linked work depends on, as the platform
// records it (#2996): a webhook source an automation's handler names, a
// connection a script calls or an application declares, a table a script's
// runs read. By is the linked work using it.
type Use struct {
	Kind string
	ID   string
	By   []ItemRef
}

// ItemRef names a linked item.
type ItemRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// UsesFinder works out what linked work uses. It is handed only the work
// the reader may open, and returns what each item uses, named or not: the
// service decides what the reader is told.
type UsesFinder interface {
	Uses(ctx context.Context, actor Actor, work []Item) ([]Use, error)
}

// Dependency is one dependency of the project's work the project has not
// linked, as a reader who may open it sees it.
type Dependency struct {
	Item
	UsedBy []ItemRef `json:"used_by"`
}

// Uses is what the project's work uses and the project does not link:
// those the reader may open, and how many more they may not, which are
// counted and never named.
type Uses struct {
	Unlinked []Dependency `json:"unlinked"`
	Hidden   int          `json:"hidden"`
}

// workKinds are the kinds whose items use other things.
var workKinds = []string{KindAutomation, KindApplication, KindSite} //nolint:gochecknoglobals // a fixed list

// linkedKey marks a context resolving the items linked to a project its
// reader opens.
type linkedKey struct{}

// Linked reports whether ctx resolves items linked to a project the reader
// opens: a webhook source shows its summary to the team of a project an
// administrator linked it to, and to nobody else but an administrator.
func Linked(ctx context.Context) bool {
	v, _ := ctx.Value(linkedKey{}).(bool)
	return v
}

// WithLinked marks ctx as resolving the items linked to a project its
// reader opens, which is what Linked reads.
func WithLinked(ctx context.Context) context.Context {
	return context.WithValue(ctx, linkedKey{}, true)
}

// workUses fills in what each linked work item uses and what the project's
// work uses that it does not link. items is the linked items the reader
// opens, by kind; links every link of the project.
func (s *Service) workUses(ctx context.Context, actor Actor, items map[string][]Item, links []Link) (*Uses, error) {
	out := &Uses{Unlinked: []Dependency{}}
	if s.Uses == nil || s.Items == nil {
		return out, nil
	}
	work := workOf(items)
	if len(work) == 0 {
		return out, nil
	}
	uses, err := s.Uses.Uses(ctx, actor, work)
	if err != nil {
		return nil, fmt.Errorf("working out what the project's work uses: %w", err)
	}
	opens, err := s.opensUses(ctx, actor, uses, items)
	if err != nil {
		return nil, err
	}
	out.tally(uses, opens, linkedKeys(links), workByKey(items))
	sortDependencies(out.Unlinked)
	return out, nil
}

// workOf is the linked items whose kinds use other things.
func workOf(items map[string][]Item) []Item {
	var work []Item
	for _, k := range workKinds {
		work = append(work, items[k]...)
	}
	return work
}

// linkedKeys is the key of every item a project links.
func linkedKeys(links []Link) map[string]bool {
	out := make(map[string]bool, len(links))
	for _, l := range links {
		out[itemKey(l.Kind, l.ItemID)] = true
	}
	return out
}

// tally notes each use on the work using it, and lists it as unlinked when
// the reader may open it or counts it when they may not; a use the project
// links is neither.
func (out *Uses) tally(uses []Use, opens map[string]Item, linked map[string]bool, perItem map[string]*Item) {
	for _, u := range uses {
		dep, open := opens[itemKey(u.Kind, u.ID)]
		noteUses(perItem, u, dep, open)
		switch {
		case linkedUse(linked, u):
		case open:
			out.Unlinked = append(out.Unlinked, Dependency{Item: dep, UsedBy: namedBy(u.By, perItem)})
		default:
			out.Hidden++
		}
	}
}

// linkedUse reports whether the project links what u uses: a connection
// used by kind and name is linked by that id or, linked before connections
// were told apart by kind, by its name alone (#2999).
func linkedUse(linked map[string]bool, u Use) bool {
	if linked[itemKey(u.Kind, u.ID)] {
		return true
	}
	if u.Kind != KindConnection {
		return false
	}
	_, name := SplitConnectionID(u.ID)
	return linked[itemKey(u.Kind, name)]
}

// sortDependencies orders dependencies by kind, then name.
func sortDependencies(deps []Dependency) {
	sort.SliceStable(deps, func(i, j int) bool {
		if deps[i].Kind != deps[j].Kind {
			return kindRank(deps[i].Kind) < kindRank(deps[j].Kind)
		}
		return deps[i].Name < deps[j].Name
	})
}

// itemKey is the key an item is held under by kind and id.
func itemKey(kind, id string) string { return kind + "\x00" + id }

// workByKey is the linked work items by key, each pointing into items so a
// use noted on one is on the item the reader is answered.
func workByKey(items map[string][]Item) map[string]*Item {
	out := map[string]*Item{}
	for _, k := range workKinds {
		for i := range items[k] {
			it := &items[k][i]
			out[itemKey(it.Kind, it.ID)] = it
		}
	}
	return out
}

// noteUses adds a use to each work item using it.
func noteUses(perItem map[string]*Item, u Use, dep Item, open bool) {
	for _, by := range u.By {
		if it := perItem[itemKey(by.Kind, by.ID)]; it != nil {
			noteUse(it, u, dep, open)
		}
	}
}

// noteUse adds a use to the work item using it: named when the reader may
// open it, counted otherwise.
func noteUse(it *Item, u Use, dep Item, open bool) {
	if !open {
		it.UsesHidden++
		return
	}
	it.Uses = append(it.Uses, ItemRef{Kind: u.Kind, ID: u.ID, Name: dep.Name})
}

// namedBy names the work items using a dependency.
func namedBy(by []ItemRef, perItem map[string]*Item) []ItemRef {
	out := make([]ItemRef, 0, len(by))
	for _, b := range by {
		if it := perItem[itemKey(b.Kind, b.ID)]; it != nil {
			out = append(out, ItemRef{Kind: b.Kind, ID: b.ID, Name: it.Name})
		}
	}
	return out
}

// opensUses is each use the reader may open, resolved by its kind's own
// rule, by kind and id. A linked item the reader already sees counts as
// open under the name the project shows; nothing else is named because
// the project links it.
func (s *Service) opensUses(ctx context.Context, actor Actor, uses []Use, items map[string][]Item) (map[string]Item, error) {
	out := map[string]Item{}
	byKind := map[string][]string{}
	for _, u := range uses {
		key := itemKey(u.Kind, u.ID)
		if it, ok := find(items[u.Kind], u.ID); ok {
			out[key] = it
			continue
		}
		byKind[u.Kind] = append(byKind[u.Kind], u.ID)
	}
	for _, k := range Kinds {
		if len(byKind[k]) == 0 {
			continue
		}
		got, err := s.Items.Resolve(ctx, actor, k, byKind[k])
		if err != nil {
			return nil, fmt.Errorf("reading what the project's work uses: %w", err)
		}
		for id, it := range got {
			out[itemKey(k, id)] = it
		}
	}
	return out, nil
}

func find(items []Item, id string) (Item, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

// kindRank is a kind's place in the Overview's order.
func kindRank(k string) int {
	for i, kk := range Kinds {
		if kk == k {
			return i
		}
	}
	return len(Kinds)
}

// ConnectionID is the id a connection is named by where its kind is known:
// "<kind>/<name>" (#2999). Connection identity is the pair, and two
// connections of different kinds may share a name; a connection name holds
// no "/", being a path segment of the connection routes. A connection
// linked by its name alone keeps that id.
func ConnectionID(kind, name string) string { return kind + "/" + name }

// SplitConnectionID is a connection id's kind and name, kind "" for an id
// that is a name alone.
func SplitConnectionID(id string) (kind, name string) {
	if k, n, ok := strings.Cut(id, "/"); ok {
		return k, n
	}
	return "", id
}
