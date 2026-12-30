package work

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Kinds is the order of the kinds of everything that holds a value: projects,
// then epics and work items, then a project's own order (#3330).
var Kinds = slices.Concat([]string{attribute.KindProject, projectevent.SubjectEpic, projectevent.SubjectWorkItem}, project.Kinds)

// Found is one of everything that holds a value.
type Found struct {
	Item
	// Below is that it is found through a sub-project alone.
	Below bool
}

// Everything is what holds every one of terms that actor may open: what Work
// finds, sub-projects included, and the epics and work items of the projects.
func (f *Finder) Everything(ctx context.Context, actor project.Actor, terms []attribute.Term) ([]Found, error) {
	ctx = project.WithReadMemo(ctx)
	t, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	var all, near *matched
	pages := map[key]project.Item{}
	for _, term := range terms {
		holding, err := f.Attributes.Holding(ctx, attribute.Who(actor), term)
		if err != nil {
			return nil, err
		}
		if err := f.asWork(ctx, t, holding, pages); err != nil {
			return nil, err
		}
		wide, narrow := &matched{reasons: map[key][]Reason{}}, &matched{reasons: map[key][]Reason{}}
		through, ids := t.holders(wide, holding, true)
		around, err := f.around(ctx, t, ids, pages)
		if err != nil {
			return nil, err
		}
		around.into(wide, through)
		through, _ = t.holders(narrow, holding, false)
		around.into(narrow, through)
		all, near = all.and(wide), near.and(narrow)
	}
	if all == nil {
		return []Found{}, nil
	}
	return f.opened(ctx, actor, all, near, pages)
}

// surroundings is what belongs to projects: the items linked to them, and their
// epics and work items.
type surroundings struct {
	links []project.Link
	work  []planned
}

// around reads what belongs to the projects ids, and adds their work to pages.
func (f *Finder) around(ctx context.Context, t tree, ids []string, pages map[key]project.Item) (*surroundings, error) {
	out := &surroundings{}
	if len(ids) == 0 {
		return out, nil
	}
	var err error
	if out.links, err = f.Projects.Repo.Links(ctx, ids); err != nil {
		return nil, err
	}
	if out.work, err = f.workOf(ctx, t, "w.project_id", ids); err != nil {
		return nil, err
	}
	for _, p := range out.work {
		pages[key{p.item.Kind, p.item.ID}] = p.item
	}
	return out, nil
}

// into adds to m what belongs to the projects of through.
func (s *surroundings) into(m *matched, through map[string][]Reason) {
	m.linked(s.links, through)
	for _, p := range s.work {
		for _, r := range through[p.project] {
			m.add(key{p.item.Kind, p.item.ID}, r)
		}
	}
}

// opened is the items of all that actor may open; the ones not in near are
// there through a sub-project alone.
func (f *Finder) opened(ctx context.Context, actor project.Actor, all, near *matched, pages map[key]project.Item) ([]Found, error) {
	kinds := slices.DeleteFunc(slices.Clone(Kinds), isWork)
	items, err := f.resolve(ctx, actor, all, kinds)
	if err != nil {
		return nil, err
	}
	out := []Found{}
	add := func(k key, it Item) {
		out = append(out, Found{Item: it, Below: len(near.reasons[k]) == 0})
	}
	for _, k := range all.order {
		if it, ok := pages[k]; ok {
			add(k, Item{Item: it, Reasons: all.reasons[k]})
		}
	}
	for kind, list := range items {
		for _, it := range list {
			add(key{kind, it.ID}, it)
		}
	}
	return out, nil
}

func isWork(kind string) bool {
	return kind == projectevent.SubjectEpic || kind == projectevent.SubjectWorkItem
}

// asWork reads the epics and work items of holding, and names by its own kind
// one that is there as the page beneath it.
func (f *Finder) asWork(ctx context.Context, t tree, holding []attribute.Match, pages map[key]project.Item) error {
	ids := []string{}
	for _, h := range holding {
		if h.Kind == project.KindKnowledgePage || isWork(h.Kind) {
			ids = append(ids, h.ItemID)
		}
	}
	found, err := f.workOf(ctx, t, pageID, ids)
	if err != nil {
		return err
	}
	kinds := map[string]string{}
	for _, p := range found {
		kinds[p.item.ID], pages[key{p.item.Kind, p.item.ID}] = p.item.Kind, p.item
	}
	for i, h := range holding {
		if kind := kinds[h.ItemID]; kind != "" && h.Kind == project.KindKnowledgePage {
			holding[i].Kind = kind
		}
	}
	return nil
}

// pageID is the page of an epic or a work item.
const pageID = "w.page_id"

// planned is an epic or a work item of a project.
type planned struct {
	item    project.Item
	project string
}

// workQuery is the epics and work items whose column is among $1, but for the
// ones in an archive.
const workQuery = `
	SELECT w.page_id, w.kind, w.project_id, pg.title, pr.work_key || '-' || w.number, COALESCE(NULLIF(asg.text_value, ''), own.text_value, ''),
	       COALESCE(due.text_value, edue.text_value, ''), GREATEST(pg.updated_at, w.changed_at)
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL%s
	 WHERE w.archived_at IS NULL AND %s = ANY($1) ORDER BY w.project_id, w.number`

// The attributes of an epic a list shows.
const (
	epicOwner = "atr_epic_owner"
	epicDue   = "atr_epic_due"
)

func workSQL(column string) string {
	joins := worksql.Value("asg", pageID, worksql.Assignee) + worksql.Value("own", pageID, epicOwner) +
		worksql.Value("due", pageID, worksql.Due) + worksql.Value("edue", pageID, epicDue)
	return fmt.Sprintf(workQuery, joins, column)
}

// workOf reads the epics and work items whose column names one of ids, of the
// projects in t.
func (f *Finder) workOf(ctx context.Context, t tree, column string, ids []string) ([]planned, error) {
	if f.DB == nil || len(ids) == 0 {
		return nil, nil
	}
	rows, err := f.DB.QueryContext(ctx, workSQL(column), pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the work of projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []planned
	for rows.Next() {
		var p planned
		var ref, owner, due string
		var at time.Time
		if err := rows.Scan(&p.item.ID, &p.item.Kind, &p.project, &p.item.Name, &ref, &owner, &due, &at); err != nil {
			return nil, fmt.Errorf("reading the work of projects: %w", err)
		}
		if _, opens := t.projects[p.project]; !opens {
			continue
		}
		p.item.Path = "/portal/projects/" + p.project + "/work/" + ref
		p.item.Facts = map[string]any{"reference": ref, factOwner: owner, "due": due, factUpdatedAt: at}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the work of projects: %w", err)
	}
	return out, nil
}

// InUse is one value of an attribute that something the reader opens holds.
type InUse struct {
	// ID, Value and ByID write the filter that finds it, as an item's own
	// values do: <group>.<attribute>:is:<value>, or :id:<id> with ByID.
	ID    string `json:"id" example:"atv_91b2"`
	Value any    `json:"value" swaggertype:"string" example:"OPS-4120"`
	ByID  bool   `json:"by_id,omitempty"`
	Text  string `json:"text" example:"OPS-4120"`
	// Project is the name of a project that holds it, "" when none does.
	Project string `json:"project,omitempty" example:"Harbor Street"`
	// Count is how many items the reader opens hold it or belong to a project
	// that does.
	Count int `json:"count" example:"15"`
}

// InUse is every value of the attribute named <group>.<attribute> that actor
// sees, the most used first, sub-projects counted with sub.
func (f *Finder) InUse(ctx context.Context, actor project.Actor, named string, sub bool) ([]InUse, error) {
	ctx = project.WithReadMemo(ctx)
	terms, err := f.Attributes.Address(ctx, attribute.Who(actor), []string{named + ":" + attribute.OpSet + ":"})
	if err != nil {
		return nil, err
	}
	holding, err := f.Attributes.Holding(ctx, attribute.Who(actor), terms[0])
	if err != nil {
		return nil, err
	}
	t, err := f.tree(ctx, actor)
	if err != nil {
		return nil, err
	}
	pages := map[key]project.Item{}
	if err := f.asWork(ctx, t, holding, pages); err != nil {
		return nil, err
	}
	union := &matched{reasons: map[key][]Reason{}}
	_, ids := t.holders(union, holding, sub)
	around, err := f.around(ctx, t, ids, pages)
	if err != nil {
		return nil, err
	}
	values := []*valueHeld{}
	for _, held := range byValue(holding) {
		v := &valueHeld{holding: held, found: &matched{reasons: map[key][]Reason{}}}
		through, _ := t.holders(v.found, held, sub)
		around.into(v.found, through)
		for _, k := range v.found.order {
			union.add(k, v.found.reasons[k][0])
		}
		values = append(values, v)
	}
	open, err := f.opened(ctx, actor, union, union, pages)
	if err != nil {
		return nil, err
	}
	return counted(t, values, open), nil
}

// mostLabels is how many labels in use are offered.
const mostLabels = 50

// Labels is the short words beside the values of an attribute, such as Mobile
// and Office, on the items actor reads it on, the most used first (#3328).
func (f *Finder) Labels(ctx context.Context, actor project.Actor, named string) ([]string, error) {
	terms, err := f.Attributes.Address(ctx, attribute.Who(actor), []string{named + ":" + attribute.OpSet + ":"})
	if err != nil {
		return nil, err
	}
	holding, err := f.Attributes.Holding(ctx, attribute.Who(actor), terms[0])
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	for _, h := range holding {
		if h.Beside != "" {
			used[h.Beside]++
		}
	}
	out := slices.SortedFunc(maps.Keys(used), func(a, b string) int { return cmp.Or(used[b]-used[a], strings.Compare(a, b)) })
	return append([]string{}, out[:min(len(out), mostLabels)]...), nil
}

// valueHeld is one value with who holds it and what that reaches.
type valueHeld struct {
	holding []attribute.Match
	found   *matched
}

// byValue is the holders of each value, whatever the case it was typed in.
func byValue(holding []attribute.Match) [][]attribute.Match {
	out, at := [][]attribute.Match{}, map[string]int{}
	for _, h := range holding {
		said := strings.ToLower(h.Text)
		i, ok := at[said]
		if !ok {
			i, at[said] = len(out), len(out)
			out = append(out, nil)
		}
		out[i] = append(out[i], h)
	}
	return out
}

// counted is each value with how many of open it reaches, leaving out one that
// reaches none.
func counted(t tree, values []*valueHeld, open []Found) []InUse {
	opens := map[key]bool{}
	for _, it := range open {
		opens[key{it.Kind, it.ID}] = true
	}
	out := []InUse{}
	for _, v := range values {
		h := v.holding[0]
		u := InUse{ID: h.ValueID, Value: h.Value, ByID: h.ByID, Text: h.Text, Project: t.holder(v.holding)}
		for _, k := range v.found.order {
			if opens[k] {
				u.Count++
			}
		}
		if u.Count > 0 {
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(a, b InUse) int {
		return cmp.Or(b.Count-a.Count, strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)))
	})
	return out
}

// holder is the name of a project among the holders of a value.
func (t tree) holder(holding []attribute.Match) string {
	for _, h := range holding {
		if h.Kind == attribute.KindProject && t.projects[h.ItemID].Name != "" {
			return t.projects[h.ItemID].Name
		}
	}
	return ""
}
