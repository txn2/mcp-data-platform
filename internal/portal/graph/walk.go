package graph

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// How the thing an item names stands.
const (
	// Deleted is something that was there: a deleted page, a table that is no
	// longer on its connection, an asset of the caller's in Trash.
	Deleted = "deleted"
	// Unknown is a table the catalog never listed.
	Unknown = "unknown"
)

const (
	// maxNodes bounds one drawing, and how far a way, and what is before and
	// after an item, are looked for; maxPages the pages everything starts from.
	maxNodes = 1500
	maxPages = 1000
	maxWay   = 10
)

// Node is one item.
type Node struct {
	Ref string `json:"ref" example:"mcp:knowledge_page:kp_1"`
	// Kind is knowledge_page, dataset, column, glossary_term, tag, domain,
	// data_product, schema_document, asset, collection, resource, script,
	// prompt or connection.
	Kind string `json:"kind" example:"knowledge_page"`
	Name string `json:"name" example:"How we count a sale"`
	// State is empty, deleted, or unknown for a table the catalog never listed.
	State string   `json:"state,omitempty" example:"deleted"`
	Tags  []string `json:"tags,omitempty" example:"sales"`
	// Step is how many steps it is away from the item in the middle, and in
	// everything 0 for a page the drawing starts from.
	Step int `json:"step" example:"1"`
	// Hidden is how many items are linked with it that the caller cannot open.
	// It is counted for the items whose links were followed.
	Hidden int `json:"hidden" example:"4"`
}

// Edge is what links one item to another. From refers to, reads or makes To.
type Edge struct {
	From string `json:"from" example:"mcp:knowledge_page:kp_1"`
	To   string `json:"to" example:"mcp:glossary_term:sale"`
	// How is text, hand, insight, reads, made_from, makes or uses: every way
	// the two are linked.
	How []string `json:"how" example:"text"`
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

// walk is one reading of the graph.
type walk struct {
	*Store
	r      *http.Request
	who    Caller
	nodes  map[string]*Node
	order  []string
	hidden map[string]bool
	edges  map[[2]string][]string
	cut    bool
}

func (s *Store) walk(r *http.Request, who Caller) *walk {
	return &walk{Store: s, r: r, who: who, nodes: map[string]*Node{}, hidden: map[string]bool{}, edges: map[[2]string][]string{}}
}

// add resolves references not seen before and keeps the ones the caller may
// see, up to the most a drawing holds.
func (w *walk) add(refs []string, step int) error {
	fresh := []string{}
	for _, ref := range refs {
		if w.nodes[ref] == nil && !w.hidden[ref] {
			fresh = append(fresh, ref)
		}
	}
	slices.Sort(fresh)
	fresh = slices.Compact(fresh)
	if room := maxNodes - len(w.nodes); len(fresh) > room {
		w.cut, fresh = true, fresh[:room]
	}
	if len(fresh) == 0 {
		return nil
	}
	known, gone, err := w.resolve(fresh)
	if err != nil {
		return err
	}
	for _, ref := range fresh {
		n, ok := known[ref]
		switch {
		case ok:
			n.Ref, n.Step = ref, step
			w.nodes[ref], w.order = &n, append(w.order, ref)
		case !gone[ref]:
			w.hidden[ref] = true
		}
	}
	return nil
}

// step reads the links of the items in from, adds what they lead to, and
// answers the items that are new.
func (w *walk) step(direction string, from []string, step int) ([]string, error) {
	if len(from) == 0 {
		return nil, nil
	}
	found, more, err := w.links(w.r.Context(), direction, from, nil)
	if err != nil {
		return nil, err
	}
	w.cut = w.cut || more
	refs := []string{}
	for _, l := range found {
		refs = append(refs, l.from, l.to)
	}
	before := len(w.order)
	if err := w.add(refs, step); err != nil {
		return nil, err
	}
	w.count(from, found)
	w.keep(found)
	return slices.Clone(w.order[before:]), nil
}

// count notes for each followed item how many of its neighbors are hidden.
func (w *walk) count(from []string, found []link) {
	hidden := map[string]map[string]bool{}
	note := func(item, other string) {
		if w.hidden[other] {
			if hidden[item] == nil {
				hidden[item] = map[string]bool{}
			}
			hidden[item][other] = true
		}
	}
	for _, l := range found {
		note(l.from, l.to)
		note(l.to, l.from)
	}
	for _, ref := range from {
		if n := w.nodes[ref]; n != nil {
			n.Hidden = max(n.Hidden, len(hidden[ref]))
		}
	}
}

// keep adds the links between items that are kept.
func (w *walk) keep(found []link) {
	for _, l := range found {
		key := [2]string{l.from, l.to}
		if w.nodes[l.from] != nil && w.nodes[l.to] != nil && !slices.Contains(w.edges[key], l.how) {
			w.edges[key] = append(w.edges[key], l.how)
		}
	}
}

func (w *walk) result() Drawing {
	out := Drawing{Nodes: make([]Node, 0, len(w.order)), Edges: make([]Edge, 0, len(w.edges)), Cut: w.cut}
	for _, ref := range w.order {
		out.Nodes = append(out.Nodes, *w.nodes[ref])
	}
	for key, how := range w.edges {
		slices.Sort(how)
		out.Edges = append(out.Edges, Edge{From: key[0], To: key[1], How: how})
	}
	sort.Slice(out.Edges, func(i, j int) bool {
		a, b := out.Edges[i], out.Edges[j]
		return a.From < b.From || (a.From == b.From && a.To < b.To)
	})
	return out
}

// Drawing is a part of the graph.
type Drawing struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	// Cut is true when there is more than a drawing holds.
	Cut bool `json:"cut"`
}

var errNotThere = errors.New("this item is not there, or you cannot open it")

// Around is what is within some steps of an item, with every link between the
// items it holds.
func (s *Store) Around(r *http.Request, who Caller, ref string, steps int) (*Drawing, error) {
	w := s.walk(r, who)
	if err := w.add([]string{ref}, 0); err != nil {
		return nil, err
	}
	if w.nodes[ref] == nil {
		return nil, errNotThere
	}
	return w.grow([]string{ref}, steps)
}

// grow follows the links both ways and closes the drawing with the links
// between the items of its last step.
func (w *walk) grow(from []string, steps int) (*Drawing, error) {
	for i := 1; i <= steps; i++ {
		next, err := w.step(both, from, i)
		if err != nil {
			return nil, err
		}
		from = next
	}
	if len(from) > 0 {
		found, more, err := w.links(w.r.Context(), both, from, w.order)
		if err != nil {
			return nil, err
		}
		w.cut = w.cut || more
		w.keep(found)
	}
	out := w.result()
	return &out, nil
}

// Whole is everything, or what belongs to one tag.
type Whole struct {
	Drawing
	// Pages is how many knowledge pages it starts from, of all the caller reads.
	Pages int `json:"pages" example:"10"`
	// Alone is how many pages are linked with nothing, and Deleted how many
	// items are gone while something still refers to them.
	Alone   int `json:"alone" example:"2"`
	Deleted int `json:"deleted" example:"1"`
}

// Everything starts from the caller's knowledge pages, the newest first, or
// those with a tag. Pages with a tag are drawn with what they are linked with;
// without one it goes a step further, to what an automation or an asset on a
// page is linked with.
func (s *Store) Everything(r *http.Request, who Caller, tag string) (*Whole, error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("p.id", "COUNT(*) OVER ()").From("portal_knowledge_pages p").
		Where("p.deleted_at IS NULL AND p."+knowledgepage.OrdinaryPages).OrderBy("p.updated_at DESC", "p.id").Limit(maxPages)
	if rule := knowledgepage.ReadableJoined(r.Context(), "p.id"); rule != nil {
		q = q.Where(rule)
	}
	if tag != "" {
		q = q.Where("p.tags @> to_jsonb(ARRAY[?::text])", tag)
	}
	rows, err := q.RunWith(s.DB).QueryContext(r.Context())
	if err != nil {
		return nil, fmt.Errorf("reading the pages of the graph: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, start := &Whole{}, []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &out.Pages); err != nil {
			return nil, fmt.Errorf("reading the pages of the graph: %w", err)
		}
		start = append(start, refscheme.KnowledgePage+id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the pages of the graph: %w", err)
	}
	w := s.walk(r, who)
	w.cut = out.Pages > len(start)
	if err := w.add(start, 0); err != nil {
		return nil, err
	}
	steps := 1
	if tag == "" {
		steps++
	}
	drawn, err := w.grow(start, steps)
	if err != nil {
		return nil, err
	}
	out.Drawing = *drawn
	out.tally()
	return out, nil
}

func (g *Whole) tally() {
	linked := map[string]bool{}
	for _, e := range g.Edges {
		linked[e.From], linked[e.To] = true, true
	}
	for i := range g.Nodes {
		if n := &g.Nodes[i]; n.State == Deleted {
			g.Deleted++
		} else if n.Kind == knowledgepage.RefTargetKnowledgePage && !linked[n.Ref] && n.Hidden == 0 {
			g.Alone++
		}
	}
}

// Way is how two items are connected.
type Way struct {
	// Found is false when nothing links them, or, with Cut, when nothing was
	// found within the 10 steps and 1,500 items that are looked through.
	Found bool   `json:"found"`
	Nodes []Node `json:"nodes"`
	// Edges go along the way: each links the item at its place to the next one,
	// in the direction the link has.
	Edges []Edge `json:"edges"`
	Cut   bool   `json:"cut"`
}

// Between finds a shortest way between two items, through items the caller can
// open.
func (s *Store) Between(r *http.Request, who Caller, from, to string) (*Way, error) {
	w := s.walk(r, who)
	if err := w.add([]string{from, to}, 0); err != nil {
		return nil, err
	}
	if w.nodes[from] == nil || w.nodes[to] == nil {
		return nil, errNotThere
	}
	came := map[string]string{from: ""}
	level := []string{from}
	for i := 1; i <= maxWay && len(level) > 0; i++ {
		if _, err := w.step(both, level, i); err != nil {
			return nil, err
		}
		level = w.reached(came, level)
		if _, ok := came[to]; ok {
			return w.along(came, to), nil
		}
	}
	return &Way{Nodes: []Node{}, Edges: []Edge{}, Cut: w.cut || len(level) > 0}, nil
}

// reached notes from which item each item next to level is first reached.
func (w *walk) reached(came map[string]string, level []string) []string {
	at := map[string]bool{}
	for _, ref := range level {
		at[ref] = true
	}
	next := map[string]string{}
	try := func(a, b string) {
		if _, seen := came[b]; at[a] && !seen && (next[b] == "" || a < next[b]) {
			next[b] = a
		}
	}
	for key := range w.edges {
		try(key[0], key[1])
		try(key[1], key[0])
	}
	out := make([]string, 0, len(next))
	for ref, by := range next {
		came[ref] = by
		out = append(out, ref)
	}
	slices.Sort(out)
	return out
}

func (w *walk) along(came map[string]string, to string) *Way {
	refs := []string{}
	for ref := to; ref != ""; ref = came[ref] {
		refs = append(refs, ref)
	}
	slices.Reverse(refs)
	out := &Way{Found: true, Nodes: []Node{}, Edges: []Edge{}}
	for i, ref := range refs {
		n := *w.nodes[ref]
		n.Step, n.Hidden = i, 0
		out.Nodes = append(out.Nodes, n)
		if i == 0 {
			continue
		}
		e := Edge{From: refs[i-1], To: ref, How: w.edges[[2]string{refs[i-1], ref}]}
		if e.How == nil {
			e = Edge{From: ref, To: refs[i-1], How: w.edges[[2]string{ref, refs[i-1]}]}
		}
		out.Edges = append(out.Edges, e)
	}
	return out
}

// Reach is how many items are before and after one, through any number of
// steps.
type Reach struct {
	Before int `json:"before" example:"5"`
	After  int `json:"after" example:"1"`
	// More is true when the counting stopped before the end.
	More bool `json:"more"`
}

// follow counts the items one direction leads to.
func (s *Store) follow(r *http.Request, who Caller, ref, direction string) (count int, more bool, err error) {
	w := s.walk(r, who)
	if err := w.add([]string{ref}, 0); err != nil {
		return 0, false, err
	}
	if w.nodes[ref] == nil {
		return 0, false, errNotThere
	}
	level, i := []string{ref}, 1
	for ; i <= maxWay && len(level) > 0; i++ {
		if level, err = w.step(direction, level, i); err != nil {
			return 0, false, err
		}
	}
	return len(w.nodes) - 1, w.cut || len(level) > 0, nil
}
