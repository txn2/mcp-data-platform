package logreport

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// What every logbook's entries are grouped by. A field of the logbook and an attribute
// of what an entry is on follow their name's kind.
const (
	byPerson    = "person"
	byProject   = "project"
	byEpic      = "epic"
	byWorkItem  = "work_item"
	byMonth     = "month"
	ofField     = "field:"
	ofAttribute = "attribute:"
)

// none is what the entries without a value are called.
const none = "None"

// dimension is one thing a report is by.
type dimension struct {
	Choice
	// none is what those without one are called, and order the order its keys
	// have of their own: nil for the most first, and by name across.
	none  string
	order func(a, b string) int
	// kind is what an attribute is of, in a report over work items.
	kind string
	// field is a field of the logbook.
	field *attribute.Attribute
	// group and of are an attribute of an item, its epic or its project, and
	// values what each item with entries has of it.
	group  *attribute.Group
	of     *attribute.Attribute
	values map[string]string
	// stored is what is stored for each key that was named.
	stored map[string]string
}

// The types of a field and of an attribute that entries are grouped by.
var (
	fieldTypes     = []string{attribute.TypeChoice, attribute.TypeYesNo}
	attributeTypes = []string{attribute.TypeChoice, attribute.TypeYesNo, attribute.TypeText, attribute.TypePerson}
)

// What a project and an epic are called, over a report's rows and in its file.
const (
	labelProject = "Project"
	labelEpic    = "Epic"
)

// dimensions finds what the reader groups the logbook by.
func (p *plan) dimensions(ctx context.Context) error {
	for _, c := range []Choice{{byPerson, "Person"}, {byProject, labelProject}, {byEpic, labelEpic}, {byWorkItem, "Work item"}, {byMonth, "Month"}} {
		p.add(c.Key, c.Label)
	}
	p.dimension(byMonth).order = inTime
	for i := range p.log.Fields {
		if f := &p.log.Fields[i]; slices.Contains(fieldTypes, f.Type) && p.reads(f) {
			p.add(ofField+f.Key, f.Label).field = f
		}
	}
	groups, err := p.s.Entries.Attributes.Repo.Groups(ctx)
	if err != nil {
		return err
	}
	p.attributes(groups)
	p.tellApart()
	return nil
}

func (t *table) add(key, label string) *dimension {
	d := &dimension{Key: key, Label: label, none: none, stored: map[string]string{}}
	t.dims = append(t.dims, d)
	return d
}

// inTime orders weeks and months from the first to the last, with none last.
func inTime(a, b string) int {
	if a == "" || b == "" {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// attributes adds the attributes of what entries are on.
func (p *plan) attributes(groups []attribute.Group) {
	for i := range groups {
		g := &groups[i]
		if g.Builtin || !slices.ContainsFunc(g.Kinds, func(k string) bool { return slices.Contains(logdef.On, k) }) {
			continue
		}
		for j := range g.Attributes {
			if a := &g.Attributes[j]; !a.Multiple && slices.Contains(attributeTypes, a.Type) && p.reads(a) {
				d := p.add(ofAttribute+g.Key+"."+a.Key, a.Label)
				d.group, d.of = g, a
			}
		}
	}
}

// tellApart puts the group beside the name of an attribute that another choice of
// the same list has too.
func (t *table) tellApart() {
	n := map[string]int{}
	for _, d := range t.dims {
		n[d.Label]++
	}
	for _, s := range t.shows {
		n[s.Label]++
	}
	for _, d := range t.dims {
		if d.group != nil && n[d.Label] > 1 {
			d.Label += " (" + d.group.Label + ")"
		}
	}
	for _, s := range t.shows {
		if s.group != nil && n[s.Label] > 1 {
			s.Label += " (" + s.group.Label + ")"
		}
	}
}

// sql is the value of an entry for the dimension, joined as alias where it is
// not on the entry itself: "" for none.
func (d *dimension) sql(k *reading, alias string) string {
	switch {
	case d.field != nil:
		return `COALESCE(` + k.holds(d.field, "text_value", alias) + `, '')`
	case d.of != nil:
		ids := slices.Sorted(maps.Keys(d.values))
		values := make([]string, 0, len(ids))
		for _, id := range ids {
			values = append(values, d.values[id])
		}
		k.Joins += `
	  LEFT JOIN unnest(` + k.Arg(pq.Array(ids)) + `::text[], ` + k.Arg(pq.Array(values)) + `::text[]) AS ` + alias + `(item_id, held) ON ` + alias + `.item_id = e.item_id`
		return `COALESCE(` + alias + `.held, '')`
	}
	return builtin[d.Key]
}

// builtin is what every entry is grouped by, over the entry and the work it is
// on.
var builtin = map[string]string{
	byPerson:   `e.person`,
	byProject:  worklog.ProjectOf,
	byEpic:     `CASE w.kind WHEN 'epic' THEN e.item_id WHEN 'work_item' THEN COALESCE(w.epic_id, '') ELSE '' END`,
	byWorkItem: `CASE w.kind WHEN 'work_item' THEN e.item_id ELSE '' END`,
	byMonth:    `to_char(e.day, 'YYYY-MM')`,
}

// definition is the field or the attribute of a dimension, nil for the others.
func (d *dimension) definition() *attribute.Attribute { return cmp.Or(d.field, d.of) }

// key is how a stored value is named: an option by its key, whose id is nobody's
// to know.
func (d *dimension) key(stored string) string {
	if a := d.definition(); a != nil && a.Type == attribute.TypeChoice {
		for _, o := range a.Options {
			if o.ID == stored {
				return o.Key
			}
		}
	}
	return stored
}

// storedAs is the stored value a key names.
func (d *dimension) storedAs(key string) string {
	if a := d.definition(); a != nil && a.Type == attribute.TypeChoice {
		for _, o := range a.Options {
			if o.Key == key {
				return o.ID
			}
		}
	}
	return key
}

// resolve finds what the entries' items have of the attributes the report is by.
func (p *plan) resolve(ctx context.Context) error {
	for _, d := range []*dimension{p.rows, p.columns} {
		if d == nil || d.of == nil || d.values != nil {
			continue
		}
		if err := p.valuesOf(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// place is what an entry is on, with the epic and the project it counts in.
type place struct{ kind, id, epic, project string }

func placesSQL(k worklog.Kept) string {
	return `SELECT DISTINCT e.item_kind, e.item_id, COALESCE(w.epic_id, ''), ` + worklog.ProjectOf + k.Rows()
}

// valuesOf reads an attribute of everything with entries: a work item's own
// value, its epic's for an item without one, and the project's for both.
func (p *plan) valuesOf(ctx context.Context, d *dimension) error {
	k := p.r.Keep(p.filter)
	list, ids := []place{}, map[string]map[string]bool{attribute.KindProject: {}, attribute.KindEpic: {}, attribute.KindWorkItem: {}}
	if err := p.s.each(ctx, placesSQL(k), func(scan scanner) error {
		var at place
		err := scan(&at.kind, &at.id, &at.epic, &at.project)
		list = append(list, at)
		ids[at.kind][at.id], ids[attribute.KindProject][at.project] = true, true
		if at.epic != "" {
			ids[attribute.KindEpic][at.epic] = true
		}
		return err
	}, k.Args...); err != nil {
		return err
	}
	held := map[string]string{}
	for kind, of := range ids {
		if len(of) == 0 || !slices.Contains(d.group.Kinds, kind) {
			continue
		}
		if err := p.held(ctx, d, kind, slices.Collect(maps.Keys(of)), held); err != nil {
			return err
		}
	}
	d.values = map[string]string{}
	for _, at := range list {
		if v := cmp.Or(held[at.id], held[at.epic], held[at.project]); v != "" {
			d.values[at.id] = v
		}
	}
	return nil
}

const heldSQL = `
	SELECT item_id, text_value FROM item_attribute_values
	 WHERE attribute_id = $1 AND item_kind = $2 AND item_id = ANY($3) AND position = 0 AND text_value <> ''`

// held adds what the items of a kind hold of an attribute, by item, to out. An
// item that no longer has the attribute's group holds nothing.
func (t *table) held(ctx context.Context, d *dimension, kind string, ids []string, out map[string]string) error {
	on, err := t.s.Entries.Attributes.Repo.Carried(ctx, kind, ids)
	if err != nil {
		return err
	}
	return t.s.each(ctx, heldSQL, func(scan scanner) error {
		var id, v string
		err := scan(&id, &v)
		if d.group.On(kind, on[id]) {
			out[id] = v
		}
		return err
	}, d.of.ID, kind, pq.Array(ids))
}

// named is the keys and labels of a dimension's values, in their order: its own,
// or else by name with none last.
func (t *table) named(ctx context.Context, d *dimension, of map[string]*sum) ([]Choice, error) {
	labels, err := t.labels(ctx, d, slices.Sorted(maps.Keys(of)))
	if err != nil {
		return nil, err
	}
	out := make([]Choice, 0, len(of))
	for stored := range of {
		key := d.key(stored)
		d.stored[key] = stored
		out = append(out, Choice{Key: key, Label: labels[stored]})
	}
	slices.SortFunc(out, func(a, b Choice) int {
		switch {
		case d.order != nil:
			return d.order(a.Key, b.Key)
		case a.Key == "" || b.Key == "":
			return cmp.Compare(b.Key, a.Key)
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), cmp.Compare(a.Key, b.Key))
	})
	return out, nil
}

// labels is what stored values are called, by value.
func (t *table) labels(ctx context.Context, d *dimension, stored []string) (map[string]string, error) {
	out := make(map[string]string, len(stored))
	switch {
	case d.Key == byPerson, d.of != nil && d.of.Type == attribute.TypePerson:
		names, err := t.s.Entries.PeopleNames(ctx, stored)
		if err != nil {
			return nil, err
		}
		for _, v := range stored {
			out[v] = cmp.Or(names[v], v)
		}
	case d.Key == byEpic, d.Key == byWorkItem:
		titles, err := t.s.Entries.Titles(ctx, t.r, stored)
		if err != nil {
			return nil, err
		}
		for id, on := range titles {
			out[id] = titled(d.Key, on)
		}
	default:
		for _, v := range stored {
			out[v] = t.label(ctx, d, v)
		}
	}
	out[""] = d.none
	return out, nil
}

// titled is an epic with its project, or a work item with its number.
func titled(by string, on worklog.On) string {
	if by == byEpic {
		return on.Title + ", " + on.Project.Name
	}
	return on.Reference + " " + on.Title
}

func (t *table) label(ctx context.Context, d *dimension, v string) string {
	switch d.Key {
	case byProject:
		return t.r.Name(v)
	case byState:
		return workversion.State(v)
	case byMonth, byCreatedMonth, byClosedMonth:
		return dated(monthForm, v, "January 2006")
	case byCreatedWeek, byClosedWeek:
		return dated(time.DateOnly, v, "Week of January 2, 2006")
	}
	return t.s.Entries.Fields.Show(ctx, attribute.Who{}, d.definition(), attribute.Entry{Text: v}).Text
}

// monthForm is the key of a month.
const monthForm = "2006-01"

// dated is a time that is kept in one form as people read it.
func dated(form, v, words string) string {
	at, err := time.Parse(form, v)
	if err != nil {
		return v
	}
	return at.Format(words)
}
