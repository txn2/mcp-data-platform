package worklog

import (
	"context"
	"maps"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
)

// LoggedOn is what is recorded on one project, epic or work item and beneath
// it, with what the reader may record there.
type LoggedOn struct {
	Logs []logview.Logged `json:"logs"`
	// Recordable is the logbooks the reader records in here, by key, ForOthers the
	// ones of those where they record for somebody else, and Fields the fields of
	// each that they fill in.
	Recordable []string            `json:"recordable"`
	ForOthers  []string            `json:"for_others"`
	Fields     map[string][]string `json:"fields"`
	// Above is the budget of a work item's epic, for an item without its own.
	Above *logview.Budget `json:"above,omitempty"`
	// Archived is a work item in the archive, which takes no entries.
	Archived bool `json:"archived"`
	// Closed is up to which day a logbook is closed here, by the logbook's key, for the
	// ones that are.
	Closed map[string]ClosedDays `json:"closed,omitempty"`
}

// Logged is what is recorded on a project, an epic or a work item, ErrNotFound
// for one the actor does not open. A project counts everything beneath it that
// they open, its sub-projects too, and an epic its work items.
func (s *Service) Logged(ctx context.Context, actor project.Actor, kind, id string) (*LoggedOn, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	p, err := s.Place(ctx, r, kind, id)
	if err != nil {
		return nil, err
	}
	logs, err := s.loggedAt(ctx, r, p)
	if err != nil {
		return nil, err
	}
	out := &LoggedOn{Logs: logs, Recordable: []string{}, ForOthers: []string{}, Fields: map[string][]string{}, Archived: p.Archived}
	if err := s.recordable(ctx, r, p, out); err != nil {
		return nil, err
	}
	if out.Closed, err = s.closedLogs(ctx, r.Logs, p.Project); err != nil {
		return nil, err
	}
	return out, s.above(ctx, r, p, out)
}

// loggedAt is what is recorded on a place and beneath it, with its budgets.
func (s *Service) loggedAt(ctx context.Context, r *Reader, p *Place) ([]logview.Logged, error) {
	if len(r.Logs) == 0 {
		return []logview.Logged{}, nil
	}
	by, err := s.tally(ctx, r, r.Keep(Filter{On: p, Under: true}), keyAll)
	if err != nil {
		return nil, err
	}
	by[p.ID] = by[""]
	out := map[string][]logview.Logged{p.ID: s.sums(ctx, r, by[""])}
	err = s.addBudgets(ctx, r, []*Place{p}, by, out)
	return out[p.ID], err
}

// recordable fills in what the reader may record on a place.
func (s *Service) recordable(ctx context.Context, r *Reader, p *Place, out *LoggedOn) error {
	if p.Archived || !r.Writes(p.Project) {
		return nil
	}
	on, err := s.Logs.Where(ctx, r.Logs, []string{p.Project})
	if err != nil {
		return err
	}
	for i := range r.Logs {
		l := &r.Logs[i]
		if !on[l.ID][p.Project] || !slices.Contains(l.On, p.Kind) {
			continue
		}
		out.Recordable = append(out.Recordable, l.Key)
		if r.forOthers(l, p.Project) {
			out.ForOthers = append(out.ForOthers, l.Key)
		}
		out.Fields[l.Key] = r.fillsIn(l, p.Project)
	}
	return nil
}

// fillsIn is the keys of the fields r fills in for an entry in a project.
func (r *Reader) fillsIn(l *logdef.Log, in string) []string {
	out := []string{}
	for i := range l.Fields {
		if f := &l.Fields[i]; !f.Retired && r.sees(f, in) {
			out = append(out, f.Key)
		}
	}
	return out
}

// sees reports whether r reads a field of an entry in a project.
func (r *Reader) sees(f *attribute.Attribute, in string) bool {
	return !logdef.ForLeads(f) || r.Leads(in)
}

// forOthers reports whether r records for somebody else in a project.
func (r *Reader) forOthers(l *logdef.Log, in string) bool {
	return r.Leads(in) || (l.Others == logdef.Members && r.Writes(in))
}

// above fills in the budget of a work item's epic, when the item has none.
func (s *Service) above(ctx context.Context, r *Reader, p *Place, out *LoggedOn) error {
	if p.Kind != attribute.KindWorkItem || p.Epic == "" || slices.ContainsFunc(out.Logs, hasBudget) {
		return nil
	}
	logs, err := s.loggedAt(ctx, r, &Place{Kind: attribute.KindEpic, ID: p.Epic, Project: p.Project})
	if err != nil {
		return err
	}
	if at := slices.IndexFunc(logs, hasBudget); at >= 0 {
		out.Above = logs[at].Budget
	}
	return nil
}

func hasBudget(l logview.Logged) bool { return l.Budget != nil }

const ofWorkSQL = `SELECT page_id, project_id FROM project_work WHERE page_id = ANY($1) AND kind = $2 AND project_id = ANY($3)`

// LoggedEach is what is recorded on each of a list's epics or work items, by
// id: an empty list for one without entries and without a budget, and nothing
// at all on a deployment without logbooks. An epic counts its work items.
func (s *Service) LoggedEach(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string][]logview.Logged, error) {
	out := make(map[string][]logview.Logged, len(ids))
	logs, err := s.Logs.All(ctx)
	if err != nil || len(logs) == 0 {
		return out, err
	}
	for _, id := range ids {
		out[id] = []logview.Logged{}
	}
	r, err := s.readerOf(ctx, actor, logs)
	if err != nil {
		return nil, err
	}
	places := []*Place{}
	if err := s.each(ctx, "whose work this is", ofWorkSQL, func(scan scanner) error {
		p := Place{Kind: kind}
		err := scan(&p.ID, &p.Project)
		places = append(places, &p)
		return err
	}, pq.Array(ids), kind, pq.Array(r.ids)); err != nil {
		return nil, err
	}
	by, err := s.tallyEach(ctx, r, kind, places)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		out[p.ID] = s.sums(ctx, r, by[p.ID])
	}
	return out, s.addBudgets(ctx, r, places, by, out)
}

// tallyEach adds up what is on each place, and beneath each epic.
func (s *Service) tallyEach(ctx context.Context, r *Reader, kind string, places []*Place) (tallies, error) {
	in := map[string]bool{}
	ids := make([]string, 0, len(places))
	for _, p := range places {
		in[p.Project] = true
		ids = append(ids, p.ID)
	}
	of := &Reader{Actor: r.Actor, Logs: r.Logs, opens: r.opens, ids: slices.Collect(maps.Keys(in))}
	k := of.Keep(Filter{})
	list := k.Arg(pq.Array(ids))
	if kind == attribute.KindWorkItem {
		k.Keep("e.item_id = ANY(" + list + ")")
		return s.tally(ctx, of, k, keyItem)
	}
	k.Keep("e.item_id = ANY(ARRAY(SELECT page_id FROM project_work WHERE page_id = ANY(" + list + ") OR epic_id = ANY(" + list + ")))")
	return s.tally(ctx, of, k, "CASE WHEN w.kind = 'epic' THEN e.item_id ELSE w.epic_id END")
}
