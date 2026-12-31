package worklog

import (
	"context"
	"maps"
	"math"
	"math/big"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
)

// held is what one item holds for the attribute a logbook is compared with.
type held struct {
	number, currency string
}

// budgets is what each place holds for an attribute, by the place's id: nothing
// for a place that does not have the attribute's group, now that it may have
// been turned off.
func (s *Service) budgets(ctx context.Context, b *logdef.Budget, places []*Place) (map[string]held, error) {
	out := map[string]held{}
	byKind := map[string][]string{}
	for _, p := range places {
		byKind[p.Kind] = append(byKind[p.Kind], p.ID)
	}
	for kind, ids := range byKind {
		if !slices.Contains(b.Group.Kinds, kind) {
			continue
		}
		of, err := s.heldBy(ctx, b, kind, ids)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, of)
	}
	return out, nil
}

// heldBy is budgets for places of one kind.
func (s *Service) heldBy(ctx context.Context, b *logdef.Budget, kind string, ids []string) (map[string]held, error) {
	on, err := s.Attributes.Repo.Carried(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	entries, err := s.Attributes.Repo.Entries(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]held{}
	for id, list := range entries {
		at := slices.IndexFunc(list, func(e attribute.Entry) bool { return e.AttributeID == b.Of.ID })
		if at >= 0 && b.Group.On(kind, on[id]) {
			out[id] = held{number: list[at].Number, currency: list[at].Currency}
		}
	}
	return out, nil
}

// budget is what a logbook has used of what a place holds, in the budget's own
// currency: amounts in another are in the totals and not here.
func (s *Service) budget(ctx context.Context, l *logdef.Log, kind string, has held, t *tally) *logview.Budget {
	b, f := l.Compares(kind)
	of, used := rat(has.number), t.of(f.ID, has.currency)
	amount := func(n *big.Rat) logview.Amount {
		return s.Amount(ctx, shownAs(f, b.Of), logview.Decimal(n), has.currency)
	}
	out := &logview.Budget{
		Attribute: b.Attribute, Label: b.Label, Of: kind,
		Budget: amount(of), Used: amount(used), Percent: percent(used, of),
	}
	rest := new(big.Rat).Sub(of, used)
	if rest.Sign() < 0 {
		over := amount(rest.Neg(rest))
		out.Over = &over
		return out
	}
	left := amount(rest)
	out.Left = &left
	return out
}

// shownAs is the field of a budget's figures: the logbook's, in the attribute's own
// unit where the field has none.
func shownAs(f, of *attribute.Attribute) *attribute.Attribute {
	if f.Unit != "" || of.Unit == "" {
		return f
	}
	out := *f
	out.Unit = of.Unit
	return &out
}

const whole = 100

// percent is how much of a budget is used: 100 once all of it is, not before.
// What is used of a budget of nothing is all of it.
func percent(used, of *big.Rat) int {
	if of.Sign() <= 0 {
		if used.Sign() > 0 {
			return whole
		}
		return 0
	}
	part, _ := new(big.Rat).Mul(new(big.Rat).Quo(used, of), big.NewRat(whole, 1)).Float64()
	n := int(math.Round(part))
	if used.Cmp(of) < 0 {
		return min(n, whole-1)
	}
	return n
}

// compared reports whether r reads a logbook's budgets in a project: both the field
// and the attribute, each of which may be for Leads only. t is what is added up
// there: with a part r does not lead, a field for Leads only has no figure.
func (r *Reader) compared(b *logdef.Budget, f *attribute.Attribute, in string, t *tally) bool {
	if logdef.ForLeads(f) && t != nil && t.partial {
		return false
	}
	return r.Leads(in) || (!logdef.ForLeads(b.Of) && !logdef.ForLeads(f))
}

// addBudgets puts each place's budgets beside what is logged there, by the
// place's id, for the logbooks that have one. by holds what was added up.
func (s *Service) addBudgets(ctx context.Context, r *Reader, places []*Place, by tallies, out map[string][]logview.Logged) error {
	for i := range r.Logs {
		l := &r.Logs[i]
		if l.Budget == nil {
			continue
		}
		has, err := s.budgets(ctx, l.Budget, places)
		if err != nil {
			return err
		}
		given, err := s.givenOut(ctx, l, places)
		if err != nil {
			return err
		}
		for _, p := range places {
			b, f := l.Compares(p.Kind)
			of, holds := has[p.ID]
			t := by[p.ID][l.ID]
			if b == nil || !holds || !r.compared(b, f, p.Project, t) {
				continue
			}
			shown := s.budget(ctx, l, p.Kind, of, t)
			shown.GivenOut = s.spentOf(ctx, shownAs(f, b.Of), given[p.ID][of.currency], of.currency)
			out[p.ID] = withBudget(out[p.ID], r.Logs, l, shown)
		}
	}
	return nil
}

// spentOf is a sum as it is shown, nil for none.
func (s *Service) spentOf(ctx context.Context, f *attribute.Attribute, sum *big.Rat, currency string) *logview.Amount {
	if sum == nil {
		return nil
	}
	n := s.Amount(ctx, f, logview.Decimal(sum), currency)
	return &n
}

// withBudget is what is logged with a logbook's budget, the logbook added in its place
// when it has no entries there.
func withBudget(list []logview.Logged, logs []logdef.Log, l *logdef.Log, b *logview.Budget) []logview.Logged {
	at := slices.IndexFunc(list, func(x logview.Logged) bool { return x.Log == l.Key })
	if at < 0 {
		order := func(key string) int { return slices.IndexFunc(logs, func(o logdef.Log) bool { return o.Key == key }) }
		at = 0
		for at < len(list) && order(list[at].Log) < order(l.Key) {
			at++
		}
		list = slices.Insert(list, at, logview.Logged{Log: l.Key, Label: l.Label, Totals: []logview.Amount{}})
	}
	list[at].Budget = b
	return list
}

// givenSQL is the work items of the epics in $1 that hold a value of the
// attribute $2. One archived before it was closed is not counted: it is work
// nobody does.
const givenSQL = `
	SELECT w.epic_id, w.page_id, v.number_value::text, v.currency
	  FROM project_work w
	  JOIN project_work ep ON ep.page_id = w.epic_id AND ep.project_id = w.project_id
	  JOIN LATERAL (SELECT i.number_value, i.currency FROM item_attribute_values i
	        WHERE i.item_kind = 'work_item' AND i.item_id = w.page_id AND i.attribute_id || '' = $2 AND i.number_value IS NOT NULL LIMIT 1) v ON TRUE
	 WHERE w.epic_id = ANY($1) AND w.kind = 'work_item' AND (w.archived_at IS NULL OR w.archived_closed)`

func epicsOf(places []*Place) []string {
	out := []string{}
	for _, p := range places {
		if p.Kind == attribute.KindEpic {
			out = append(out, p.ID)
		}
	}
	return out
}

// givenOut is what the budgets of each epic's work items add up to, by epic and
// currency.
func (s *Service) givenOut(ctx context.Context, l *logdef.Log, places []*Place) (map[string]map[string]*big.Rat, error) {
	out := map[string]map[string]*big.Rat{}
	epics := epicsOf(places)
	b, _ := l.Compares(attribute.KindWorkItem)
	if b == nil || len(epics) == 0 {
		return out, nil
	}
	type given struct{ epic, item, number, currency string }
	list, items := []given{}, []string{}
	err := s.each(ctx, "what an epic gave out", givenSQL, func(scan scanner) error {
		var g given
		err := scan(&g.epic, &g.item, &g.number, &g.currency)
		list, items = append(list, g), append(items, g.item)
		return err
	}, pq.Array(epics), b.Of.ID)
	if err != nil || len(list) == 0 {
		return out, err
	}
	on, err := s.Attributes.Repo.Carried(ctx, attribute.KindWorkItem, items)
	if err != nil {
		return nil, err
	}
	for _, g := range list {
		if !b.Group.On(attribute.KindWorkItem, on[g.item]) {
			continue
		}
		if out[g.epic] == nil {
			out[g.epic] = map[string]*big.Rat{}
		}
		if out[g.epic][g.currency] == nil {
			out[g.epic][g.currency] = new(big.Rat)
		}
		out[g.epic][g.currency].Add(out[g.epic][g.currency], rat(g.number))
	}
	return out, nil
}

// Standing is how much of its budget one item has used as one reader sees it,
// in exact numbers beside the ones that are shown.
type Standing struct {
	Place  *Place
	Budget *logview.Budget
	// Of is the budget and Used what is recorded against it, as a number is
	// stored, both in Currency when they are money.
	Of, Used, Currency string
}

// Reached reports whether percent of the budget is used. Of a budget of nothing
// every percentage is, once anything is recorded.
func (st *Standing) Reached(percent int) bool {
	used := rat(st.Used)
	mark := new(big.Rat).Mul(rat(st.Of), big.NewRat(int64(percent), whole))
	return used.Sign() > 0 && used.Cmp(mark) >= 0
}

// Standings is where the budgets of one logbook stand on the items of a kind, by
// the item's id: nothing for one r does not open, for one without a budget and
// for a budget r does not read.
func (s *Service) Standings(ctx context.Context, r *Reader, l *logdef.Log, kind string, ids []string) (map[string]*Standing, error) {
	out := map[string]*Standing{}
	b, f := l.Compares(kind)
	if b == nil {
		return out, nil
	}
	places, err := s.placesOf(ctx, r, kind, ids)
	if err != nil {
		return nil, err
	}
	has, err := s.budgets(ctx, b, places)
	if err != nil || len(has) == 0 {
		return out, err
	}
	only := &Reader{Actor: r.Actor, Logs: []logdef.Log{*l}, ids: r.ids, opens: r.opens}
	by, err := s.recordedOn(ctx, only, kind, places)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		of, holds := has[p.ID]
		t := by[p.ID][l.ID]
		if !holds || !r.compared(b, f, p.Project, t) {
			continue
		}
		out[p.ID] = &Standing{
			Place: p, Budget: s.budget(ctx, l, kind, of, t),
			Of: logview.Plain(of.number), Used: logview.Decimal(t.of(f.ID, of.currency)), Currency: of.currency,
		}
	}
	return out, nil
}

// placesOf is the ones of ids that r opens and that are of a kind.
func (s *Service) placesOf(ctx context.Context, r *Reader, kind string, ids []string) ([]*Place, error) {
	found, err := r.places(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*Place, 0, len(found))
	for _, p := range found {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out, nil
}

// recordedOn adds up what is on each place and beneath it.
func (s *Service) recordedOn(ctx context.Context, r *Reader, kind string, places []*Place) (tallies, error) {
	if kind != attribute.KindProject {
		return s.tallyEach(ctx, r, kind, places)
	}
	out := tallies{}
	for _, p := range places {
		by, err := s.tally(ctx, r, r.Keep(Filter{On: p, Under: true}), keyAll)
		if err != nil {
			return nil, err
		}
		out[p.ID] = by[""]
	}
	return out, nil
}
