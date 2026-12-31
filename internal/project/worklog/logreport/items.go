package logreport

import (
	"context"
	"errors"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// What work items are grouped by beside their person, their project and their
// epic, and an attribute of the item's project, which follows ofProject.
const (
	byState        = worklist.ByState
	byCreatedWeek  = worklist.ByCreatedWeek
	byCreatedMonth = worklist.ByCreatedMonth
	byClosedWeek   = worklist.ByClosedWeek
	byClosedMonth  = worklist.ByClosedMonth
	ofProject      = "project:"
)

// notClosed is what the items without a day they were closed on are called, and
// unassigned those that nobody has.
const (
	notClosed  = "Not closed"
	unassigned = "Unassigned"
)

// itemPlan is a report over work items that was asked, with everything it names
// found.
type itemPlan struct {
	table
	of *worklist.Reported
	// groups is the groups of attributes there are.
	groups []attribute.Group
	count  worklist.Counting
}

func (s *Service) planItems(ctx context.Context, actor project.Actor, a Asked) (*itemPlan, error) {
	if err := worklog.Days(a.From, a.To); err != nil {
		return nil, err
	}
	if a.States == "" {
		a.States = worklist.StatesOpen
	}
	if a.Zone == "" && s.Entries.Zone != nil {
		a.Zone = s.Entries.Zone.String()
	}
	p := &itemPlan{s: s, counted: "Number of items", lacks: "Work items have no field by that name to show or to group by"}
	if err := p.find(ctx, actor, a); err != nil {
		return nil, err
	}
	if err := p.offer(ctx); err != nil {
		return nil, err
	}
	if err := p.choose(a); err != nil {
		return nil, err
	}
	if err := p.counting(ctx, a.Currency); err != nil {
		return nil, err
	}
	return p, nil
}

// find reads who asks, the work items and whether the reader leads every project
// they are in. One who opens no project leads none.
func (p *itemPlan) find(ctx context.Context, actor project.Actor, a Asked) error {
	var err error
	p.of, err = p.s.Items.Report(ctx, actor, worklist.Reporting{Project: a.Project, States: a.States, From: a.From, To: a.To, Zone: a.Zone})
	var no *listquery.RefusedError
	switch {
	case errors.Is(err, project.ErrNotFound):
		return missing(PartProject, noProject)
	case errors.As(err, &no):
		return &RefusedError{Msg: no.Msg}
	case err != nil:
		return err
	}
	if p.r, err = p.s.Entries.Read(ctx, actor); err != nil {
		return err
	}
	in := p.of.Projects()
	others := slices.DeleteFunc(slices.Clone(in), p.r.Leads)
	if len(others) == 0 || len(others) == len(in) {
		p.whole = len(in) > 0 && len(others) == 0
		return nil
	}
	elsewhere, err := p.of.AnyIn(ctx, others)
	p.whole = !elsewhere
	return err
}

// offer finds what the reader groups the work items by, and what can be added
// up: the attributes of the items, and of the projects they are in.
func (p *itemPlan) offer(ctx context.Context) error {
	for _, d := range []dimension{
		{Choice: Choice{byPerson, "Assignee"}, none: unassigned},
		{Choice: Choice{byProject, labelProject}},
		{Choice: Choice{byEpic, labelEpic}},
		{Choice: Choice{byState, "State"}, order: inStates},
		{Choice: Choice{byCreatedWeek, "Week created"}, order: inTime},
		{Choice: Choice{byCreatedMonth, "Month created"}, order: inTime},
		{Choice: Choice{byClosedWeek, "Week closed"}, order: inTime, none: notClosed},
		{Choice: Choice{byClosedMonth, "Month closed"}, order: inTime, none: notClosed},
	} {
		to := p.add(d.Key, d.Label)
		to.order = d.order
		if d.none != "" {
			to.none = d.none
		}
	}
	if len(p.of.Projects()) == 0 {
		return nil
	}
	var err error
	if p.groups, err = p.s.Entries.Attributes.Repo.Groups(ctx); err != nil {
		return err
	}
	for i := range p.groups {
		p.group(&p.groups[i])
	}
	p.tellApart()
	return nil
}

// states are the states of a work item in the order of the board's columns.
var states = []string{"backlog", "todo", "blocked", "closed"}

func inStates(a, b string) int { return slices.Index(states, a) - slices.Index(states, b) }

// group adds what the reader reads of a group.
func (p *itemPlan) group(g *attribute.Group) {
	if g.Builtin {
		return
	}
	for j := range g.Attributes {
		a := &g.Attributes[j]
		if a.Multiple || !p.reads(a) {
			continue
		}
		key := g.Key + "." + a.Key
		if slices.Contains(g.Kinds, attribute.KindWorkItem) {
			if logdef.Adds(a) {
				p.adds(key, a, g)
			}
			p.by(attribute.KindWorkItem, ofAttribute+key, a.Label, g, a)
		}
		if slices.Contains(g.Kinds, attribute.KindProject) {
			p.by(attribute.KindProject, ofProject+key, a.Label+" of the project", g, a)
		}
	}
}

// by adds an attribute that things are grouped by.
func (p *itemPlan) by(kind, key, label string, g *attribute.Group, a *attribute.Attribute) {
	if slices.Contains(fieldTypes, a.Type) {
		d := p.add(key, label)
		d.kind, d.group, d.of = kind, g, a
	}
}

// counting finds how the items are counted for what was chosen.
func (p *itemPlan) counting(ctx context.Context, currency string) error {
	var err error
	if p.count.Row, err = p.countedBy(ctx, p.rows); err != nil {
		return err
	}
	if p.columns != nil {
		if p.count.Column, err = p.countedBy(ctx, p.columns); err != nil {
			return err
		}
	}
	if p.show == nil {
		return nil
	}
	if p.count.Sum, err = p.where(ctx, p.show.group, p.show.of); err != nil || !p.ofMoney() {
		return err
	}
	if p.currencies, err = p.of.Currencies(ctx, p.count.Sum); err != nil {
		return err
	}
	err = p.chooseCurrency(currency)
	p.count.Currency = p.currency
	return err
}

// countedBy is a dimension as the items are counted by it.
func (p *itemPlan) countedBy(ctx context.Context, d *dimension) (worklist.By, error) {
	switch d.kind {
	case "":
		return worklist.By{Key: d.Key}, nil
	case attribute.KindWorkItem:
		held, err := p.where(ctx, d.group, d.of)
		return worklist.By{Held: held}, err
	}
	of := map[string]string{}
	err := p.held(ctx, d, attribute.KindProject, p.of.Projects(), of)
	return worklist.By{Of: of}, err
}

// where is an attribute of work items with the projects whose items have it.
func (p *itemPlan) where(ctx context.Context, g *attribute.Group, a *attribute.Attribute) (*worklist.Held, error) {
	if g.EveryWorkItem {
		return &worklist.Held{ID: a.ID, Everywhere: true}, nil
	}
	on, err := p.s.Entries.Attributes.Repo.OnIn(ctx, g.ID)
	return &worklist.Held{ID: a.ID, On: on[attribute.KindWorkItem]}, err
}

func (s *Service) readItems(ctx context.Context, actor project.Actor, a Asked) (*Report, error) {
	p, err := s.planItems(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	g := newGrid()
	if err := p.of.Sums(ctx, p.count, func(at worklist.Sum) {
		s := zero()
		s.count = at.Count
		s.of.SetString(at.Added)
		g.add(at.Row, at.Column, s)
	}); err != nil {
		return nil, err
	}
	return p.answer(ctx, WorkItems, g)
}

func (s *Service) itemsBehind(ctx context.Context, actor project.Actor, a Asked, b Behind, part worklog.Part) (*Page, error) {
	p, err := s.planItems(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	at := worklist.At{}
	if b.Column != nil {
		if p.columns == nil {
			return nil, errNoColumns
		}
		at.Column = new(p.columns.storedAs(*b.Column))
	}
	if b.Row != nil {
		at.Row = new(p.rows.storedAs(*b.Row))
	}
	out := &Page{}
	out.Items, out.Total, err = p.of.Page(ctx, p.count, at, part.Offset, part.Size())
	return out, err
}
