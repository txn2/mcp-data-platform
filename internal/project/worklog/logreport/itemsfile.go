package logreport

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/duration"
	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// itemFile is the file of a report over work items.
type itemFile struct {
	p     *itemPlan
	actor project.Actor
	zone  *time.Location
	held  []column
}

// column is an attribute of work items that has a column.
type column struct {
	group string
	of    *attribute.Attribute
}

func (s *Service) itemFile(ctx context.Context, actor project.Actor, a Asked) (*File, error) {
	p, err := s.planItems(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	of := &itemFile{p: p, actor: actor, zone: p.of.Zone()}
	f := &File{Name: "work-items", Columns: []string{"Number", "Title", labelProject, labelEpic, "State", "Assignee", "Due", "Created", "Closed"}, lines: of.lines}
	for i := range p.groups {
		if err := of.group(ctx, &p.groups[i]); err != nil {
			return nil, err
		}
	}
	for _, c := range of.held {
		f.Columns = append(f.Columns, headings(c.of)...)
	}
	return f, nil
}

// group gives each attribute of a group a column, where an item of the report
// can have it and the reader reads it.
func (f *itemFile) group(ctx context.Context, g *attribute.Group) error {
	if g.Builtin || !slices.Contains(g.Kinds, attribute.KindWorkItem) {
		return nil
	}
	for i := range g.Attributes {
		a := &g.Attributes[i]
		if !f.p.reads(a) {
			continue
		}
		at, err := f.p.where(ctx, g, a)
		if err != nil {
			return err
		}
		if !at.Everywhere && !slices.ContainsFunc(f.p.of.Projects(), func(id string) bool { return slices.Contains(at.On, id) }) {
			return nil
		}
		f.held = append(f.held, column{g.Key, a})
	}
	return nil
}

func (f *itemFile) lines(ctx context.Context, line csvcell.Line) error {
	ids, err := f.p.of.IDs(ctx, f.p.count)
	if err != nil {
		return err
	}
	for some := range slices.Chunk(ids, inFile) {
		if err := f.some(ctx, some, line); err != nil {
			return err
		}
	}
	return nil
}

func (f *itemFile) some(ctx context.Context, ids []string, line csvcell.Line) error {
	items, err := f.p.of.ByID(ctx, ids)
	if err != nil {
		return err
	}
	held, err := f.p.s.Entries.Attributes.Views(ctx, attribute.Who(f.actor), attribute.KindWorkItem, ids)
	if err != nil {
		return err
	}
	who := make([]string, 0, len(items))
	for i := range items {
		who = append(who, items[i].Assignee)
	}
	names, err := f.p.s.Entries.PeopleNames(ctx, who)
	if err != nil {
		return err
	}
	for i := range items {
		it := &items[i]
		if err := line(f.cells(it, cmp.Or(names[it.Assignee], it.Assignee), held[it.ID])...); err != nil {
			return err
		}
	}
	return nil
}

func (f *itemFile) cells(it *workitem.Item, assignee string, held []attribute.GroupView) []string {
	closed := ""
	if it.State == worklist.StatesClosed {
		closed = f.day(it.StateAt)
	}
	out := append(make([]string, 0, len(f.held)), it.Reference, it.Title, it.ProjectName, it.EpicTitle, workversion.State(it.State), assignee, it.Due, f.day(it.CreatedAt), closed)
	for _, c := range f.held {
		out = append(out, c.cells(held)...)
	}
	return out
}

func (f *itemFile) day(at time.Time) string { return at.In(f.zone).Format(time.DateOnly) }

// values is what an item holds of the attribute.
func (c column) values(held []attribute.GroupView) []attribute.ValueView {
	for _, g := range held {
		at := slices.IndexFunc(g.Attributes, func(a attribute.View) bool { return g.Key == c.group && a.Key == c.of.Key })
		if at >= 0 {
			return g.Attributes[at].Values
		}
	}
	return nil
}

// cells is what an item holds of the attribute in its columns. Several values
// are in one cell.
func (c column) cells(held []attribute.GroupView) []string {
	values := c.values(held)
	if len(values) == 1 {
		return written(c.of, valueOf(values[0]))
	}
	texts := make([]string, 0, len(values))
	for _, v := range values {
		texts = append(texts, v.Text)
	}
	out := make([]string, len(headings(c.of)))
	out[0] = strings.Join(texts, "; ")
	return out
}

// valueOf is a value of an attribute as one of an entry is written.
func valueOf(v attribute.ValueView) worklog.Value {
	out := worklog.Value{Text: v.Text, Value: v.Value}
	if n, ok := v.Value.(json.Number); ok {
		out.Number, _ = n.Float64()
	} else if minutes, err := duration.Parse(v.Text); err == nil {
		out.Number = float64(minutes)
	}
	return out
}
