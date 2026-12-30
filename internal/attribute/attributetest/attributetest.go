// Package attributetest keeps attributes in memory, for the tests of what
// reads and writes them. attrstore's own tests hold PostgreSQL to the same
// answers.
package attributetest

import (
	"context"
	"database/sql"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/usecount"
)

// Memory is attribute.Repo in memory. Err, when set, is what every call
// answers.
type Memory struct {
	Err    error
	groups []attribute.Group
	added  map[[2]string][]string
	held   []attribute.Entry

	// In is the project each epic and work item is in, by kind and id, and
	// Under the project each project is in.
	In       map[[2]string]string
	Under    map[string]string
	switches []attribute.Switch
}

// At is when every value is set.
var At = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// Groups is every group.
func (m *Memory) Groups(context.Context) ([]attribute.Group, error) {
	out := slices.Clone(m.groups)
	for i := range out {
		out[i].Attributes = slices.Clone(out[i].Attributes)
		slices.SortStableFunc(out[i].Attributes, func(a, b attribute.Attribute) int { return a.Position - b.Position })
		for j := range out[i].Attributes {
			out[i].Attributes[j].Options = slices.Clone(out[i].Attributes[j].Options)
		}
	}
	slices.SortStableFunc(out, func(a, b attribute.Group) int { return a.Position - b.Position })
	return out, m.Err
}

func (m *Memory) group(id string) *attribute.Group {
	i := slices.IndexFunc(m.groups, func(g attribute.Group) bool { return g.ID == id })
	return &m.groups[i]
}

func (m *Memory) attribute(id string) *attribute.Attribute {
	for i := range m.groups {
		for j := range m.groups[i].Attributes {
			if m.groups[i].Attributes[j].ID == id {
				return &m.groups[i].Attributes[j]
			}
		}
	}
	return &attribute.Attribute{}
}

// InsertGroup adds a group.
func (m *Memory) InsertGroup(_ context.Context, g *attribute.Group, _ string) error {
	if m.Err == nil {
		m.groups = append(m.groups, *g)
	}
	return m.Err
}

// UpdateGroup changes a group.
func (m *Memory) UpdateGroup(_ context.Context, g *attribute.Group) error {
	if m.Err == nil {
		*m.group(g.ID) = *g
	}
	return m.Err
}

// DeleteGroup deletes a group nothing uses, and answers what does.
func (m *Memory) DeleteGroup(_ context.Context, id string) (usecount.Usage, error) {
	used := usecount.Usage{Added: map[string]int{}, Holding: map[string]int{}}
	seen := map[[2]string]bool{}
	for item, groups := range m.added {
		if slices.Contains(groups, id) {
			used.Added[item[0]]++
			seen[item] = true
		}
	}
	for _, e := range m.held {
		item := [2]string{e.Kind, e.ItemID}
		if m.attribute(e.AttributeID).GroupID == id && !seen[item] {
			used.Holding[e.Kind]++
			seen[item] = true
		}
	}
	if m.Err == nil && len(seen) == 0 {
		m.groups = slices.DeleteFunc(m.groups, func(g attribute.Group) bool { return g.ID == id })
	}
	return used, m.Err
}

// InsertAttribute adds an attribute.
func (m *Memory) InsertAttribute(_ context.Context, a *attribute.Attribute, _ string) error {
	if m.Err == nil {
		g := m.group(a.GroupID)
		g.Attributes = append(g.Attributes, *a)
	}
	return m.Err
}

// UpdateAttribute changes an attribute.
func (m *Memory) UpdateAttribute(_ context.Context, a *attribute.Attribute, moved []attribute.Moved) error {
	if m.Err == nil {
		m.move(a.ID, moved)
		*m.attribute(a.ID) = *a
	}
	return m.Err
}

// Merge moves an option's values to another.
func (m *Memory) Merge(_ context.Context, attributeID, from string, into attribute.Option) error {
	if m.Err != nil {
		return m.Err
	}
	a := m.attribute(attributeID)
	a.Options = slices.DeleteFunc(a.Options, func(o attribute.Option) bool { return o.ID == from })
	for i := range a.Options {
		if a.Options[i].ID == into.ID {
			a.Options[i] = into
		}
	}
	m.move(attributeID, []attribute.Moved{{From: from, Into: into.ID}})
	return nil
}

func (m *Memory) move(attributeID string, moved []attribute.Moved) {
	for _, to := range moved {
		for i := range m.held {
			if m.held[i].AttributeID == attributeID && m.held[i].Text == to.From {
				m.held[i].Text = to.Into
			}
		}
	}
}

// OrderGroups orders the groups.
func (m *Memory) OrderGroups(_ context.Context, ids []string) error {
	for i := range m.groups {
		m.groups[i].Position = slices.Index(ids, m.groups[i].ID)
	}
	return m.Err
}

// OrderAttributes orders a group's attributes.
func (m *Memory) OrderAttributes(_ context.Context, groupID string, ids []string) error {
	for i := range m.group(groupID).Attributes {
		a := &m.group(groupID).Attributes[i]
		a.Position = slices.Index(ids, a.ID)
	}
	return m.Err
}

// Counts counts the items holding a value.
func (m *Memory) Counts(context.Context) (attribute.Counts, error) {
	out := attribute.Counts{Groups: map[string]map[string]int{}, Attributes: map[string]int{}, Options: map[string]int{}}
	seen := map[string]bool{}
	first := func(key string) int {
		if seen[key] {
			return 0
		}
		seen[key] = true
		return 1
	}
	for _, e := range m.held {
		g, item := m.attribute(e.AttributeID).GroupID, e.Kind+"/"+e.ItemID
		if out.Groups[g] == nil {
			out.Groups[g] = map[string]int{}
		}
		out.Groups[g][e.Kind] += first(g + item)
		out.Attributes[e.AttributeID] += first(e.AttributeID + item)
		out.Options[e.Text] += first(e.Text + item)
	}
	return out, m.Err
}

// Carried is the groups added to items.
func (m *Memory) Carried(ctx context.Context, kind string, ids []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range ids {
		item := [2]string{kind, id}
		if g := m.added[item]; len(g) > 0 {
			out[id] = slices.Clone(g)
		}
		for i := range m.groups {
			if in, there := m.In[item]; there && m.on(ctx, in, kind, m.groups[i].ID) {
				out[id] = append(out[id], m.groups[i].ID)
			}
		}
	}
	return out, m.Err
}

// Switches is the nearest choice for each group and kind of a project.
func (m *Memory) Switches(_ context.Context, project string) ([]attribute.Switch, error) {
	out := []attribute.Switch{}
	for at := project; at != ""; at = m.Under[at] {
		for _, s := range m.switches {
			if s.Project == at && !slices.ContainsFunc(out, func(o attribute.Switch) bool { return o.GroupID == s.GroupID && o.Kind == s.Kind }) {
				out = append(out, s)
			}
		}
	}
	return out, m.Err
}

// Turn records a choice.
func (m *Memory) Turn(ctx context.Context, to attribute.Switch, _ string, then func(context.Context, *sql.Tx) error) error {
	if m.Err != nil {
		return m.Err
	}
	m.switches = append(slices.DeleteFunc(m.switches, func(s attribute.Switch) bool {
		return s.Project == to.Project && s.GroupID == to.GroupID && s.Kind == to.Kind
	}), to)
	if then != nil {
		return then(ctx, nil)
	}
	return nil
}

// on reports whether a group is on for a project's items of kind.
func (m *Memory) on(ctx context.Context, project, kind, groupID string) bool {
	chosen, _ := m.Switches(ctx, project)
	return slices.ContainsFunc(chosen, func(s attribute.Switch) bool { return s.GroupID == groupID && s.Kind == kind && s.On })
}

// OnIn is the projects a group is on in.
func (m *Memory) OnIn(ctx context.Context, groupID string) (map[string][]string, error) {
	out := map[string][]string{}
	for item, project := range m.In {
		if m.on(ctx, project, item[0], groupID) && !slices.Contains(out[item[0]], project) {
			out[item[0]] = append(out[item[0]], project)
		}
	}
	return out, m.Err
}

// Work is the epics or the work items of the projects a group is on in.
func (m *Memory) Work(ctx context.Context, kind, groupID string) ([]string, error) {
	out := []string{}
	for item, project := range m.In {
		if item[0] == kind && (groupID == "" || m.on(ctx, project, kind, groupID)) {
			out = append(out, item[1])
		}
	}
	slices.Sort(out)
	return out, m.Err
}

// Carriers is the items a group was added to.
func (m *Memory) Carriers(_ context.Context, groupID string) (map[string][]string, error) {
	out := map[string][]string{}
	for item, groups := range m.added {
		if slices.Contains(groups, groupID) {
			out[item[0]] = append(out[item[0]], item[1])
		}
	}
	for kind := range out {
		slices.Sort(out[kind])
	}
	return out, m.Err
}

// Entries is what items hold.
func (m *Memory) Entries(_ context.Context, kind string, ids []string) (map[string][]attribute.Entry, error) {
	out := map[string][]attribute.Entry{}
	for _, e := range m.held {
		if e.Kind == kind && slices.Contains(ids, e.ItemID) {
			out[e.ItemID] = append(out[e.ItemID], e)
		}
	}
	return out, m.Err
}

// Entry is one value.
func (m *Memory) Entry(_ context.Context, id string) (*attribute.Entry, error) {
	if m.Err != nil {
		return nil, m.Err
	}
	for _, e := range m.held {
		if e.ID == id {
			return &e, nil
		}
	}
	return nil, attribute.ErrNotFound
}

// Holders is the values a test matches.
func (m *Memory) Holders(_ context.Context, t attribute.Test) ([]attribute.Entry, error) {
	out := []attribute.Entry{}
	for _, e := range m.held {
		if e.AttributeID == t.AttributeID && holds(t, e) {
			out = append(out, e)
		}
	}
	return out, m.Err
}

func holds(t attribute.Test, e attribute.Entry) bool {
	switch {
	case t.Equal != nil && !slices.Contains(t.Equal, e.Match(t.Type)):
		return false
	case !strings.Contains(strings.ToLower(e.Text), t.Contains):
		return false
	case t.Currency != "" && e.Currency != t.Currency:
		return false
	}
	return within(t, e)
}

func within(t attribute.Test, e attribute.Entry) bool {
	compare := func(bound string) int {
		x, number := new(big.Rat).SetString(e.Number)
		if !number {
			return strings.Compare(e.Text, bound)
		}
		y, _ := new(big.Rat).SetString(bound)
		return x.Cmp(y)
	}
	if t.From != "" && (compare(t.From) < 0 || (t.Open && compare(t.From) == 0)) {
		return false
	}
	return t.To == "" || (compare(t.To) <= 0 && (!t.Open || compare(t.To) != 0))
}

// Found is the readers-level values a search names.
func (m *Memory) Found(_ context.Context, words string, options []string, limit int) ([]attribute.Entry, error) {
	said := " " + strings.ToLower(words) + " "
	out := []attribute.Entry{}
	for _, e := range m.held {
		a := m.attribute(e.AttributeID)
		named := e.Text != "" && strings.Contains(said, " "+strings.ToLower(e.Text)+" ")
		if a.Visibility == attribute.Readers && (named || slices.Contains(options, e.Text)) && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, m.Err
}

// WriteIn is Write: memory has no transactions.
func (m *Memory) WriteIn(ctx context.Context, _ *sql.Tx, w attribute.Change) error {
	return m.Write(ctx, w)
}

// Write applies a change.
func (m *Memory) Write(_ context.Context, w attribute.Change) error {
	if m.Err != nil {
		return m.Err
	}
	if m.added == nil {
		m.added = map[[2]string][]string{}
	}
	item := [2]string{w.Kind, w.ItemID}
	if w.AddGroup != "" {
		m.added[item] = append(m.added[item], w.AddGroup)
	}
	m.added[item] = slices.DeleteFunc(m.added[item], func(g string) bool { return g == w.RemoveGroup })
	of := func(e attribute.Entry) bool { return e.Kind == w.Kind && e.ItemID == w.ItemID }
	if w.Clear {
		m.held = slices.DeleteFunc(m.held, func(e attribute.Entry) bool {
			return of(e) && m.attribute(e.AttributeID).GroupID == w.RemoveGroup
		})
	}
	for id, entries := range w.Set {
		m.held = slices.DeleteFunc(m.held, func(e attribute.Entry) bool { return of(e) && e.AttributeID == id })
		for _, e := range entries {
			e.ID, e.Kind, e.ItemID, e.AttributeID, e.SetBy, e.SetAt = attribute.NewValueID(), w.Kind, w.ItemID, id, w.By, At
			m.held = append(m.held, e)
		}
	}
	return nil
}
