package graph

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// The state of an item.
const (
	// Deleted is something that was there: a deleted page, a table that is no
	// longer on its connection, an asset of the caller's in Trash.
	Deleted = "deleted"
	// Unknown is a table the catalog never listed.
	Unknown = "unknown"
)

const (
	// maxNodes bounds the items of a network, maxPages the pages it starts from.
	maxNodes = 1500
	maxPages = 1000
	// maxRounds bounds how often more items are named in place of those the
	// caller cannot open.
	maxRounds = 3
)

// Node is one item.
type Node struct {
	Ref string `json:"ref" example:"mcp:knowledge_page:kp_1"`
	// Kind is knowledge_page, dataset, column, glossary_term, tag, domain,
	// data_product, schema_document, asset, collection, resource, script,
	// prompt or connection.
	Kind string `json:"kind" example:"knowledge_page"`
	// Name of a table has its schema, as in sales.orders.
	Name string `json:"name" example:"How we count a sale"`
	// State is empty, deleted, or unknown for a table the catalog never listed.
	State string `json:"state,omitempty" example:"deleted"`
	// Hidden is how many items are linked with it that the caller cannot open.
	Hidden int `json:"hidden,omitempty" example:"4"`
}

// Edge is what links one item to another. From refers to, reads or makes To.
type Edge struct {
	From string `json:"from" example:"mcp:knowledge_page:kp_1"`
	To   string `json:"to" example:"mcp:glossary_term:sale"`
	// How is text, hand, insight, reads, made_from, makes, uses or contains:
	// every way the two are linked.
	How []string `json:"how" example:"text"`
}

// Network is the items the caller can open and the links between them.
type Network struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	// Cut is true when there are more items or links than are answered.
	Cut bool `json:"cut"`
}

// Named resolves references as the caller of r: each one the caller may open
// with its kind and name.
type Named func(r *http.Request, refs []string) (map[string]Node, error)

// Store reads the links and the names.
type Store struct {
	DB    *sql.DB
	Named Named
}

// Caller is who asks.
type Caller struct {
	UserID, Email string
	Admin         bool
}

// errNotThere is the answer for a missing item and for one the caller cannot
// open.
var errNotThere = errors.New("this item is not there, or you cannot open it")

// reading is one reading of the network.
type reading struct {
	*Store
	r      *http.Request
	who    Caller
	nodes  map[string]*Node
	order  []string
	hidden map[string]bool
}

// Network reads the caller's knowledge pages and everything that is linked,
// what is near a page first when there is too much. ref, when given, is in it
// with its links, also when nothing is linked with it.
func (s *Store) Network(r *http.Request, who Caller, ref string) (*Network, error) {
	pages, morePages, err := s.newest(r.Context())
	if err != nil {
		return nil, err
	}
	links, moreLinks, err := s.links(r.Context())
	if err != nil {
		return nil, err
	}
	rd := &reading{Store: s, r: r, who: who, nodes: map[string]*Node{}, hidden: map[string]bool{}}
	left, err := rd.fill(nearest(pages, links, ref))
	if err != nil {
		return nil, err
	}
	if ref != "" && rd.nodes[ref] == nil {
		return nil, errNotThere
	}
	rd.count(links)
	return &Network{Nodes: rd.list(), Edges: rd.edges(links), Cut: morePages || moreLinks || left}, nil
}

// newest is the caller's pages, the last changed first, and whether there are
// more.
func (s *Store) newest(ctx context.Context) (pages []string, more bool, err error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("p.id").From("portal_knowledge_pages p").
		Where("p.deleted_at IS NULL AND p."+knowledgepage.OrdinaryPages).OrderBy("p.updated_at DESC", "p.id").Limit(maxPages + 1)
	if rule := knowledgepage.ReadableJoined(ctx, "p.id"); rule != nil {
		q = q.Where(rule)
	}
	rows, err := q.RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("reading the pages of the graph: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, false, fmt.Errorf("reading the pages of the graph: %w", err)
		}
		out = append(out, refscheme.KnowledgePage+id)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("reading the pages of the graph: %w", err)
	}
	return out[:min(len(out), maxPages)], len(out) > maxPages, nil
}

// nearest orders all items by what matters most when not all fit: ref and what
// is linked with it, the pages, then the rest by the steps to a page and by the
// number of links.
func nearest(pages []string, links []link, ref string) []string {
	beside := map[string][]string{}
	for _, l := range links {
		beside[l.from] = append(beside[l.from], l.to)
		beside[l.to] = append(beside[l.to], l.from)
	}
	all := make([]string, 0, len(beside))
	for item := range beside {
		all = append(all, item)
	}
	slices.SortFunc(all, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(beside[b]), len(beside[a])), cmp.Compare(a, b))
	})
	seen, out := map[string]bool{}, make([]string, 0, len(all))
	add := func(items []string) {
		for _, item := range items {
			if !seen[item] {
				seen[item], out = true, append(out, item)
			}
		}
	}
	if ref != "" {
		add([]string{ref})
		add(beside[ref])
	}
	add(pages)
	for level := out; len(level) > 0; {
		next := map[string]bool{}
		for _, item := range level {
			for _, other := range beside[item] {
				next[other] = !seen[other]
			}
		}
		from := len(out)
		add(slices.DeleteFunc(slices.Clone(all), func(item string) bool { return !next[item] }))
		level = out[from:]
	}
	add(all)
	return out
}

// fill names the items in their order and keeps those the caller may see, up to
// the most a network holds. It reports whether some were left out.
func (rd *reading) fill(refs []string) (bool, error) {
	for round := 0; round < maxRounds && len(refs) > 0 && len(rd.order) < maxNodes; round++ {
		some := refs[:min(len(refs), maxNodes-len(rd.order))]
		refs = refs[len(some):]
		known, gone, err := rd.resolve(some)
		if err != nil {
			return false, err
		}
		for _, ref := range some {
			if n, ok := known[ref]; ok {
				n.Ref = ref
				rd.nodes[ref], rd.order = &n, append(rd.order, ref)
			} else if !gone[ref] {
				rd.hidden[ref] = true
			}
		}
	}
	return len(refs) > 0, nil
}

// count notes for each item how many of its neighbors are hidden.
func (rd *reading) count(links []link) {
	seen := map[[2]string]bool{}
	note := func(item, other string) {
		if n, key := rd.nodes[item], [2]string{item, other}; n != nil && rd.hidden[other] && !seen[key] {
			seen[key] = true
			n.Hidden++
		}
	}
	for _, l := range links {
		note(l.from, l.to)
		note(l.to, l.from)
	}
}

func (rd *reading) list() []Node {
	out := make([]Node, 0, len(rd.order))
	for _, ref := range rd.order {
		out = append(out, *rd.nodes[ref])
	}
	return out
}

// edges are the links between items that are both there, one for each pair and
// direction.
func (rd *reading) edges(links []link) []Edge {
	out, at := []Edge{}, map[[2]string]int{}
	for _, l := range links {
		if rd.nodes[l.from] == nil || rd.nodes[l.to] == nil {
			continue
		}
		key := [2]string{l.from, l.to}
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key], out = i, append(out, Edge{From: l.from, To: l.to})
		}
		out[i].How = append(out[i].How, l.how)
	}
	slices.SortFunc(out, func(a, b Edge) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To)) })
	for i := range out {
		slices.Sort(out[i].How)
	}
	return out
}
