// Package work finds the platform's items by the attributes they carry
// (#3156, #3157): the items holding a value themselves, the projects holding
// it, and everything linked to those projects and to the sub-projects below
// them, each with how it matched.
//
// An item reached through a project is found only by someone who sees the value
// on the project and may open the item; either alone finds nothing.
package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Finder finds items by their attributes.
type Finder struct {
	Projects   *project.Service
	Attributes *attribute.Service
	// DB is where the epics and work items of projects are read, which the list
	// of everything with one value holds (#3330).
	DB *sql.DB
}

// Reason is how an item matched: a value it holds, or one a project it is
// linked to holds.
type Reason struct {
	Attribute string `json:"attribute" example:"client-project.billing-code"`
	Label     string `json:"label" example:"Billing code"`
	Text      string `json:"text,omitempty" example:"ACME-2041"`
	// Project is the project the item is there through, "" when the item holds
	// the value itself.
	Project     string `json:"project,omitempty" example:"prj_7c1f"`
	ProjectName string `json:"project_name,omitempty" example:"Acme website"`
}

// Item is a found item with how it matched.
type Item struct {
	project.Item
	Reasons []Reason `json:"reasons"`
}

// Query is what to look for.
type Query struct {
	Terms []attribute.Term
	// Sub also finds what is linked to the sub-projects of a matching project.
	Sub bool
	// Kinds narrows to these kinds; none is every kind.
	Kinds []string
}

// key names an item.
type key struct{ kind, id string }

// matched is the items found, in the order found, with their reasons.
type matched struct {
	order   []key
	reasons map[key][]Reason
}

func (m *matched) add(k key, r Reason) {
	if !slices.Contains(m.reasons[k], r) {
		if len(m.reasons[k]) == 0 {
			m.order = append(m.order, k)
		}
		m.reasons[k] = append(m.reasons[k], r)
	}
}

// and is the items in both, with the reasons of both.
func (m *matched) and(o *matched) *matched {
	if m == nil {
		return o
	}
	out := &matched{reasons: map[key][]Reason{}}
	for _, k := range m.order {
		if len(o.reasons[k]) == 0 {
			continue
		}
		for _, r := range slices.Concat(m.reasons[k], o.reasons[k]) {
			out.add(k, r)
		}
	}
	return out
}

// find is the items every term matches.
func (f *Finder) find(ctx context.Context, actor project.Actor, q Query) (*matched, error) {
	tree, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *matched
	for _, t := range q.Terms {
		holding, err := f.Attributes.Holding(ctx, attribute.Who(actor), t)
		if err != nil {
			return nil, err
		}
		found, err := f.reach(ctx, tree, holding, q.Sub)
		if err != nil {
			return nil, err
		}
		out = out.and(found)
	}
	if out == nil {
		out = &matched{reasons: map[key][]Reason{}}
	}
	return out, nil
}

// tree is the projects actor sees, by id.
type tree struct {
	projects map[string]project.Summary
	children map[string][]string
}

func (f *Finder) tree(ctx context.Context, actor project.Actor) (tree, error) {
	list, err := f.Projects.List(ctx, actor, project.ListFilter{Status: project.StatusAny})
	out := tree{projects: map[string]project.Summary{}, children: map[string][]string{}}
	for _, p := range list {
		out.projects[p.ID] = p
		out.children[p.ParentID] = append(out.children[p.ParentID], p.ID)
	}
	return out, err
}

// under is a project and, with sub, every one below it.
func (t tree) under(id string, sub bool) []string {
	out := []string{id}
	for i := 0; sub && i < len(out); i++ {
		for _, c := range t.children[out[i]] {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// reach is the holders of a value and what the projects among them reach.
func (f *Finder) reach(ctx context.Context, t tree, holding []attribute.Match, sub bool) (*matched, error) {
	out := &matched{reasons: map[key][]Reason{}}
	through, ids := t.holders(out, holding, sub)
	if len(ids) == 0 {
		return out, nil
	}
	links, err := f.Projects.Repo.Links(ctx, ids)
	if err != nil {
		return nil, err
	}
	out.linked(links, through)
	return out, nil
}

// linked adds the items linked to the projects of through.
func (m *matched) linked(links []project.Link, through map[string][]Reason) {
	for _, l := range links {
		if l.Kind == project.KindSecret {
			continue // a secret's name is told only where a project's secrets are (#3158)
		}
		for _, r := range through[l.ProjectID] {
			m.add(key{l.Kind, l.ItemID}, r)
		}
	}
}

// holders adds the items holding a value to out, and the projects below one
// that does, and answers why each project's links match, with the projects in
// the order they were found.
func (t tree) holders(out *matched, holding []attribute.Match, sub bool) (through map[string][]Reason, ids []string) {
	through = map[string][]Reason{}
	for _, h := range holding {
		r := Reason{Attribute: h.Attribute, Label: h.Label, Text: h.Text}
		out.add(key{h.Kind, h.ItemID}, r)
		if h.Kind != attribute.KindProject {
			continue
		}
		r.Project, r.ProjectName = h.ItemID, t.projects[h.ItemID].Name
		for _, id := range t.under(h.ItemID, sub) {
			if id != h.ItemID {
				out.add(key{attribute.KindProject, id}, r)
			}
			via := r
			via.Project, via.ProjectName = id, t.projects[id].Name
			if through[id] == nil {
				ids = append(ids, id)
			}
			through[id] = append(through[id], via)
		}
	}
	return through, ids
}

// Work is the items q finds that actor may open, by kind.
func (f *Finder) Work(ctx context.Context, actor project.Actor, q Query) (map[string][]Item, error) {
	ctx = project.WithReadMemo(ctx)
	found, err := f.find(ctx, actor, q)
	if err != nil {
		return nil, err
	}
	return f.resolve(ctx, actor, found, q.Kinds)
}

// ForValue is the items a value found by a search reaches, as Work finds them.
func (f *Finder) ForValue(ctx context.Context, actor project.Actor, holding []attribute.Match) (map[string][]Item, error) {
	ctx = project.WithReadMemo(ctx)
	t, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	found, err := f.reach(ctx, t, holding, true)
	if err != nil {
		return nil, err
	}
	return f.resolve(ctx, actor, found, nil)
}

func (f *Finder) resolve(ctx context.Context, actor project.Actor, found *matched, kinds []string) (map[string][]Item, error) {
	byKind := map[string][]string{}
	for _, k := range found.order {
		if len(kinds) == 0 || slices.Contains(kinds, k.kind) {
			byKind[k.kind] = append(byKind[k.kind], k.id)
		}
	}
	out := map[string][]Item{}
	for kind, ids := range byKind {
		items, err := f.items(ctx, actor, kind, ids)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if it, ok := items[id]; ok {
				out[kind] = append(out[kind], Item{Item: it, Reasons: found.reasons[key{kind, id}]})
			}
		}
	}
	return out, nil
}

// items is the named items of kind that actor may open.
func (f *Finder) items(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	if isWork(kind) {
		return f.workItems(ctx, actor, ids)
	}
	if kind != attribute.KindProject {
		if f.Projects.Items == nil {
			return map[string]project.Item{}, nil
		}
		return f.Projects.Items.Resolve(project.WithLinked(ctx), actor, kind, ids)
	}
	t, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	members, err := f.Projects.Repo.Members(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]project.Item{}
	for _, id := range ids {
		if p, ok := t.projects[id]; ok {
			out[id] = project.Item{
				Kind: kind, ID: id, Name: p.Name, Path: "/portal/projects/" + id,
				Facts: map[string]any{"status": p.Status, "description": p.Description, factOwner: firstLead(members[id]), factUpdatedAt: p.UpdatedAt},
			}
		}
	}
	return out, nil
}

// workItems is the epics or the work items with ids, of the projects actor opens.
func (f *Finder) workItems(ctx context.Context, actor project.Actor, ids []string) (map[string]project.Item, error) {
	t, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	found, err := f.workOf(ctx, t, pageID, ids)
	out := make(map[string]project.Item, len(found))
	for _, p := range found {
		out[p.item.ID] = p.item
	}
	return out, err
}

// firstLead is the address of the first Lead a project names, "" for none.
func firstLead(team []project.Member) string {
	for _, m := range team {
		if m.Role == project.RoleLead && m.Email != "" {
			return m.Email
		}
	}
	return ""
}

// The facts a list is sorted by.
const (
	factOwner     = "owner"
	factUpdatedAt = "updated_at"
)

// IDs is the ids of the items of kind a caller's attribute filter keeps: the
// ones holding the values themselves and the ones reached through a project,
// its sub-projects' included. The list that reads them applies its own rule.
// A list of strings is the filters of a portal address (attribute.Address).
func (f *Finder) IDs(ctx context.Context, actor project.Actor, kind string, filter json.RawMessage) ([]string, error) {
	var address []string
	var terms []attribute.Term
	var err error
	if json.Unmarshal(filter, &address) == nil && len(address) > 0 {
		terms, err = f.Attributes.Address(ctx, attribute.Who(actor), address)
	} else {
		terms, err = f.Attributes.Filter(ctx, attribute.Who(actor), filter)
	}
	if err != nil {
		return nil, err
	}
	matches, err := f.Reasons(ctx, actor, kind, terms)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(matches))
	for id := range matches {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// Reasons is, by id, how each item of kind matches every term.
func (f *Finder) Reasons(ctx context.Context, actor project.Actor, kind string, terms []attribute.Term) (map[string][]Reason, error) {
	found, err := f.find(project.WithReadMemo(ctx), actor, Query{Terms: terms, Sub: true})
	if err != nil {
		return nil, err
	}
	out := map[string][]Reason{}
	for k, r := range found.reasons {
		if k.kind == kind {
			out[k.id] = r
		}
	}
	return out, nil
}

// Matches is Reasons for the items actor may open, and how many more there are:
// an item's id can be its name, which only those who open it learn.
func (f *Finder) Matches(ctx context.Context, actor project.Actor, kind string, terms []attribute.Term) (open map[string][]Reason, hidden int, err error) {
	ctx = project.WithReadMemo(ctx)
	found, err := f.Reasons(ctx, actor, kind, terms)
	if err != nil || len(found) == 0 {
		return found, 0, err
	}
	items, err := f.items(ctx, actor, kind, slices.Sorted(maps.Keys(found)))
	if err != nil {
		return nil, 0, err
	}
	open = map[string][]Reason{}
	for id := range items {
		open[id] = found[id]
	}
	return open, len(found) - len(open), nil
}

// Says is a reason as a sentence a person reads: "Billing code ACME-2041,
// through Acme website".
func (r Reason) Says() string {
	out := strings.TrimSpace(r.Label + " " + r.Text)
	if r.Project != "" {
		out += ", through " + r.ProjectName
	}
	return out
}
