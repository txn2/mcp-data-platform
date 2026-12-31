package catalogcuration

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/editdist"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Item is a term, group, tag, domain or data product as its list shows it.
type Item struct {
	catalog.DefinitionSummary
	ParentName string `json:"parent_name,omitempty" example:"Sales"`
	// Path is the names of the groups it is in, the outermost first.
	Path []string `json:"path"`
	// Tables and Columns are how many the caller reaches that have it.
	Tables  int `json:"tables"`
	Columns int `json:"columns"`
	// Hidden is how many more there are on connections the caller does not
	// reach.
	Hidden int `json:"hidden"`
	// Declared is false for a tag that is on tables and that nobody wrote an
	// entry for. Changing it makes one.
	Declared  bool      `json:"declared"`
	ChangedBy string    `json:"changed_by"`
	ChangedAt time.Time `json:"changed_at"`

	groups []string
}

func (i *Item) uses() int { return i.Tables + i.Columns }

// count adds uses to the number they belong to.
func (i *Item) count(u useCount, reach Reach) {
	switch {
	case !reach.has(u.connectionKind, u.connection):
		i.Hidden += u.n
	case u.on == string(catalog.KindDataset):
		i.Tables += u.n
	default:
		i.Columns += u.n
	}
}

// Values of the lists' filters.
const (
	valueWritten = "written"
	valueNothing = "nothing"
	valueYes     = "yes"
	valueNo      = "no"
)

// Fields that lists are filtered and ordered by.
const (
	fieldKind    = "kind"
	fieldName    = "name"
	fieldChanged = "changed"
)

func choice(is bool, yes, no string) []string {
	if is {
		return []string{yes}
	}
	return []string{no}
}

func definitionList(groups map[string]string) listquery.Memory[*Item] {
	byName := func(a, b *Item) int {
		return cmp.Or(namesort.Compare(a.Name, b.Name), strings.Compare(a.Reference, b.Reference))
	}
	groupName := func(ref string) string { return groups[ref] }
	return listquery.Memory[*Item]{
		Text: func(i *Item) []string { return []string{i.Name, i.Slug, i.Description} },
		Name: func(i *Item) []string { return []string{i.Name, i.Slug} },
		Filters: map[string]func(*Item) []string{
			fieldKind:    func(i *Item) []string { return []string{string(i.Kind)} },
			"parent":     func(i *Item) []string { return []string{i.Parent} },
			"group":      func(i *Item) []string { return i.groups },
			"meaning":    func(i *Item) []string { return choice(i.Description != "", valueWritten, valueNothing) },
			"used":       func(i *Item) []string { return choice(i.uses() > 0, valueYes, valueNo) },
			"changed_by": func(i *Item) []string { return []string{i.ChangedBy} },
		},
		Times: map[string]func(*Item) time.Time{fieldChanged: func(i *Item) time.Time { return i.ChangedAt }},
		Sorts: map[string]func(a, b *Item) int{
			fieldName:    byName,
			"used":       func(a, b *Item) int { return cmp.Compare(a.uses(), b.uses()) },
			fieldChanged: func(a, b *Item) int { return a.ChangedAt.Compare(b.ChangedAt) },
			"children":   func(a, b *Item) int { return cmp.Compare(a.Children, b.Children) },
		},
		Default: byName,
		Labels:  map[string]func(string) string{"group": groupName, "parent": groupName},
	}
}

// DefinitionFields are the filters and orders of Definitions.
func DefinitionFields() listquery.Fields { return definitionList(nil).Fields() }

// Definitions is a page of the definitions of some kinds, with where each is
// used as far as the caller reaches.
func (s *Store) Definitions(ctx context.Context, kinds []catalog.Kind, reach Reach, req listquery.Request) ([]*Item, listquery.Counts, error) {
	items, paths, err := s.items(ctx, kinds, reach)
	if err != nil {
		return nil, listquery.Counts{}, err
	}
	labels := make(map[string]string, len(paths))
	for ref, p := range paths {
		labels[ref] = strings.Join(p, " › ")
	}
	page, counts := definitionList(labels).Of(items, req)
	return page, counts, nil
}

// items reads every definition of some kinds with its uses, and the path to each
// group when there are terms or groups among them.
func (s *Store) items(ctx context.Context, kinds []catalog.Kind, reach Reach) (items []*Item, paths map[string][]string, err error) {
	names := make([]string, 0, len(kinds))
	for _, k := range kinds {
		names = append(names, string(k))
	}
	read := names
	if slices.Contains(kinds, catalog.KindGlossaryTerm) && !slices.Contains(kinds, catalog.KindGlossaryNode) {
		read = append(slices.Clone(names), string(catalog.KindGlossaryNode)) // a term is found by the groups it is in
	}
	var uses []useCount
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { items, err = s.readItems(gctx, read); return err })
	g.Go(func() (err error) { uses, err = s.useCounts(gctx, names); return err })
	if err := g.Wait(); err != nil {
		return nil, nil, fmt.Errorf("reading the definitions: %w", err)
	}
	items = countUses(items, uses, reach)
	placeInGroups(items)
	paths = groupPaths(items)
	return slices.DeleteFunc(items, func(i *Item) bool { return !slices.Contains(kinds, i.Kind) }), paths, nil
}

func (s *Store) readItems(ctx context.Context, kinds []string) ([]*Item, error) {
	var items []*Item
	err := s.each(ctx, `
		SELECT e.reference, e.kind, e.slug, e.name, COALESCE(d.value #>> '{}', ''), COALESCE(p.reference, ''), COALESCE(p.name, ''),
		       COALESCE(k.n, 0), COALESCE(c.written_by, ''), COALESCE(c.written_at, e.created_at)
		  FROM catalog_entities e
		  LEFT JOIN catalog_entities p ON p.id = e.parent_id
		  LEFT JOIN catalog_aspects d ON d.entity_id = e.id AND d.aspect = 'description'
		  LEFT JOIN (SELECT parent_id, count(*) AS n FROM catalog_entities
		              WHERE kind IN ('glossary_term', 'glossary_node') GROUP BY parent_id) k ON k.parent_id = e.id
		  LEFT JOIN LATERAL (
		        SELECT written_by, written_at FROM (
		            SELECT h.written_by, h.written_at FROM catalog_aspect_history h WHERE h.entity_id = e.id
		            UNION ALL
		            SELECT h.written_by, h.written_at FROM catalog_definition_changes h WHERE h.entity_id = e.id) h
		         ORDER BY written_at DESC LIMIT 1) c ON TRUE
		 WHERE e.kind = ANY($1::text[])`, func(rows *sql.Rows) error {
		i := &Item{Declared: true, Path: []string{}}
		if err := rows.Scan(&i.Reference, &i.Kind, &i.Slug, &i.Name, &i.Description, &i.Parent, &i.ParentName,
			&i.Children, &i.ChangedBy, &i.ChangedAt); err != nil {
			return fmt.Errorf("reading a definition: %w", err)
		}
		items = append(items, i)
		return nil
	}, pq.Array(kinds))
	return items, err
}

// useCount is how many tables, or columns, of one connection have something.
type useCount struct {
	reference, on, connectionKind, connection string
	n                                         int
}

func (s *Store) useCounts(ctx context.Context, kinds []string) ([]useCount, error) {
	var out []useCount
	err := s.each(ctx, `
		SELECT u.reference, e.kind, e.connection_kind, e.connection_name, count(*) FROM (
		    SELECT a.entity_id, CASE a.aspect WHEN 'tags' THEN 'mcp:tag:' || v ELSE v END AS reference
		      FROM catalog_aspects a
		     CROSS JOIN LATERAL jsonb_array_elements_text(CASE jsonb_typeof(a.value) WHEN 'array' THEN a.value ELSE jsonb_build_array(a.value) END) v
		     WHERE a.aspect = ANY($1::text[])
		    UNION ALL
		    SELECT m.entity_id, p.reference FROM catalog_product_members m JOIN catalog_entities p ON p.id = m.product_id WHERE $2
		  ) u JOIN catalog_entities e ON e.id = u.entity_id AND e.kind IN ('dataset', 'column')
		 GROUP BY 1, 2, 3, 4`, func(rows *sql.Rows) error {
		var u useCount
		if err := rows.Scan(&u.reference, &u.on, &u.connectionKind, &u.connection, &u.n); err != nil {
			return fmt.Errorf("reading where definitions are used: %w", err)
		}
		out = append(out, u)
		return nil
	}, pq.Array(carryingAspects(kinds)), slices.Contains(kinds, string(catalog.KindDataProduct)))
	return out, err
}

func carryingAspects(kinds []string) []string {
	out := []string{}
	for _, k := range kinds {
		if name, _ := carriedIn(entry{kind: catalog.Kind(k)}); name != "" {
			out = append(out, string(name))
		}
	}
	return out
}

// countUses adds the uses to the items. A tag that is used and has no entry
// becomes an item, when the caller reaches a table that has it.
func countUses(items []*Item, uses []useCount, reach Reach) []*Item {
	by := make(map[string]*Item, len(items))
	for _, i := range items {
		by[i.Reference] = i
	}
	for _, u := range uses {
		i := by[u.reference]
		if i == nil {
			name, isTag := strings.CutPrefix(u.reference, tagPrefix)
			if !isTag {
				continue // it names a term or a domain that is gone
			}
			i = &Item{Path: []string{}}
			i.Reference, i.Kind, i.Slug, i.Name = u.reference, catalog.KindTag, name, name
			by[u.reference] = i
		}
		i.count(u, reach)
	}
	for _, i := range by {
		if !i.Declared && i.uses() > 0 {
			items = append(items, i)
		}
	}
	return items
}

var tagPrefix = catalog.KeyRef(catalog.KindTag, "").String()

// groupPaths gives the names from the outermost group to each group, itself
// the last.
func groupPaths(items []*Item) map[string][]string {
	out := map[string][]string{"": {}}
	for _, i := range items {
		if i.Kind == catalog.KindGlossaryNode {
			out[i.Reference] = append(slices.Clone(i.Path), i.Name)
		}
	}
	return out
}

// placeInGroups fills in the path of each entry and every group it is in.
func placeInGroups(items []*Item) {
	nodes := map[string]*Item{}
	for _, i := range items {
		if i.Kind == catalog.KindGlossaryNode {
			nodes[i.Reference] = i
		}
	}
	for _, i := range items {
		for up := nodes[i.Parent]; up != nil && !slices.Contains(i.groups, up.Reference); up = nodes[up.Parent] {
			i.groups = append(i.groups, up.Reference)
			i.Path = append(i.Path, up.Name)
		}
		slices.Reverse(i.Path)
		if len(i.groups) == 0 {
			i.groups = []string{""}
		}
	}
}

// Like is another definition whose name is the same, or almost.
type Like struct {
	Reference string `json:"reference"`
	Name      string `json:"name"`
	// Parent is the group it is in, empty for none.
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	Uses       int    `json:"uses"`
}

// Alike finds the definitions of a kind that have the same name, and those
// written almost like it, which may be a typing mistake. except is left out.
func (s *Store) Alike(ctx context.Context, kind catalog.Kind, name, except string, reach Reach) (equal, near []Like, err error) {
	items, _, err := s.items(ctx, []catalog.Kind{kind}, reach)
	if err != nil {
		return nil, nil, err
	}
	equal, near = []Like{}, []Like{}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, i := range items {
		if i.Reference == except {
			continue
		}
		l := Like{Reference: i.Reference, Name: i.Name, Parent: i.Parent, ParentName: i.ParentName, Uses: i.uses()}
		switch has := strings.ToLower(i.Name); {
		case has == want:
			equal = append(equal, l)
		case almost(has, want):
			near = append(near, l)
		}
	}
	slices.SortFunc(near, func(a, b Like) int { return cmp.Or(cmp.Compare(b.Uses, a.Uses), strings.Compare(a.Name, b.Name)) })
	return equal, near[:min(len(near), maxNear)], nil
}

const (
	maxNear = 3
	// Names shorter than this differ too easily by one letter to be a mistake.
	minNear = 4
	// longNear is where a name may differ by two letters.
	longNear = 9
)

func almost(a, b string) bool {
	n := min(len([]rune(a)), len([]rune(b)))
	switch d := editdist.Between(a, b); {
	case n < minNear:
		return false
	case n < longNear:
		return d == 1
	default:
		return d <= 2
	}
}

// UndeclaredTag is a tag that tables the caller reaches have and that has no
// entry of its own, or catalog.ErrNotFound.
func (s *Store) UndeclaredTag(ctx context.Context, name string, reach Reach) (*catalog.Definition, error) {
	ids, _, err := s.carriers(ctx, entry{kind: catalog.KindTag, name: name}, reach)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, catalog.ErrNotFound
	}
	return &catalog.Definition{Reference: tagPrefix + name, Kind: catalog.KindTag, Slug: name, Name: name}, nil
}
