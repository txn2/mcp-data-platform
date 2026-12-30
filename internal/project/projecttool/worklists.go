package projecttool

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
)

// Bounds of work_list and work_counts.
const (
	// pageAcross is how many work items work_list answers when no limit is
	// given: across projects, and in one it is as many as a page holds.
	pageAcross = 50
	// lately is how far back work_counts counts closed items.
	lately = 14
	// longest is the furthest back it counts them.
	longest = 3650
)

// WorkLists is the arguments of work_list and work_counts beside those a work
// item has.
type WorkLists struct {
	States    names `json:"states,omitempty"`
	Assignees names `json:"assignees,omitempty"`
	Projects  names `json:"projects,omitempty"`
	Late      bool  `json:"late,omitempty"`
	// DueWhen is late, today, 7d, 30d or none.
	DueWhen string `json:"due_when,omitempty"`
	// By is what work_counts counts by, and ClosedDays how far back it counts
	// closed items.
	By         string `json:"by,omitempty"`
	ClosedDays int    `json:"closed_days,omitempty"`
}

func (t *Tool) workLists() *worklist.Service {
	return &worklist.Service{DB: t.Work.DB, Work: t.Work, Now: t.Work.Now}
}

// workList answers work items a page at a time: of one project, of several, or
// of every project the caller opens. archived ones are of one project.
func (t *Tool) workList(ctx context.Context, a project.Actor, in Input) (any, error) {
	if in.Archived {
		f := workitem.ItemFilter{Epic: in.Epic, States: in.States, Assignee: deref(in.Assignee), Late: in.Late, Query: in.Query, Limit: in.Limit, Attributes: workitem.AttributeFilter{JSON: in.Attributes}}
		f.Archive.Offset = in.Offset
		page, err := t.Work.ArchiveOf(ctx, a, in.Project, f)
		return archived(t, page, err)
	}
	q, err := t.listed(ctx, a, in)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 && in.Project == "" {
		limit = pageAcross
	}
	if limit <= 0 || limit > worklist.MaxPage {
		limit = worklist.MaxPage
	}
	q.Set("per_page", strconv.Itoa(limit))
	offset := max(in.Offset, 0)
	page, err := t.workLists().List(ctx, a, in.scope(offset), q)
	if err != nil {
		return nil, err
	}
	return t.itemsPage(page.Items, page.Total, limit, offset), nil
}

// itemsPage is a page of work items as the tool answers it.
func (t *Tool) itemsPage(items []workitem.Item, total, limit, offset int) map[string]any {
	return map[string]any{"work_items": t.linked(items), "total": total, "limit": limit, "offset": offset}
}

// workCounts answers how much each person or each project has, by state.
func (t *Tool) workCounts(ctx context.Context, a project.Actor, in Input) (any, error) {
	q, err := t.listed(ctx, a, in)
	if err != nil {
		return nil, err
	}
	days := in.ClosedDays
	if days <= 0 {
		days = lately
	}
	q.Set("closed_in", strconv.Itoa(min(days, longest))+"d")
	out, err := t.workLists().Summarize(ctx, a, in.scope(0), in.By, q)
	if err != nil {
		return nil, err
	}
	return map[string]any{"by": out.By, "rows": out.Rows, "total": out.Total, "closed_days": min(days, longest)}, nil
}

// scope is the list a call asks for beside its filters.
func (in Input) scope(offset int) worklist.Scope {
	s := worklist.Scope{Skip: offset, Attributes: workitem.AttributeFilter{JSON: in.Attributes}}
	if in.Project != "" {
		s.Named = []string{in.Project}
	}
	return s
}

// listed is the filters of a call in the words of a list's address. An epic is
// resolved among the projects the caller opens.
func (t *Tool) listed(ctx context.Context, a project.Actor, in Input) (url.Values, error) {
	for _, state := range in.States {
		if !slices.Contains(workitem.States, state) {
			return nil, &project.RefusedError{Msg: "a state is one of " + strings.Join(workitem.States, ", ")}
		}
	}
	q := url.Values{"f.state": in.States, "f.project": in.Projects, "f.person": people(in), "f.due": days(in)}
	if in.Project == "" {
		q.Set("sort", "due") // the order of a board means nothing across projects
	} else {
		q.Add("f.project", in.Project)
	}
	if in.IncludeSubProjects {
		q.Set("sub_projects", "true")
	}
	if in.Query != "" {
		q.Set("q", in.Query)
	}
	if in.Epic != "" {
		_, id, err := t.Work.KindOf(ctx, a, in.Epic, in.Project)
		if err != nil {
			return nil, err
		}
		q.Set("f.epic", id)
	}
	return q, nil
}

// people is whose work a call asks for: an address, "me", or "" for nobody's,
// which a call names "none".
func people(in Input) []string {
	out := []string{}
	for _, who := range append(slices.Clone(in.Assignees), deref(in.Assignee)) {
		switch who = strings.ToLower(strings.TrimSpace(who)); who {
		case "":
		case "none":
			out = append(out, "")
		default:
			out = append(out, who)
		}
	}
	return out
}

// days is the due dates a call asks for.
func days(in Input) []string {
	out := []string{}
	if in.Late {
		out = append(out, "late")
	}
	if in.DueWhen != "" {
		out = append(out, in.DueWhen)
	}
	return out
}

// listProperties are the arguments of work_list and work_counts in the schema.
func listProperties() map[string]any {
	several := func(what string, items map[string]any) map[string]any {
		return map[string]any{kType: []string{tArray, tString}, kItems: items, kDescription: "work_list, work_counts: " + what + "; a list, the list as a string of JSON, or one."}
	}
	word := map[string]any{kType: tString}
	return map[string]any{
		"states":    several("only items in these states", map[string]any{kType: tString, kEnum: workitem.States}),
		"assignees": several("only these people's items, by email, \"me\" for yours, \"none\" for unassigned", word),
		"projects":  several("only these projects, by id, in place of project, without any you cannot open; include_sub_projects adds the ones below each", word),
		"late":      map[string]any{kType: tBoolean, kDescription: "work_list, work_counts: only open items past their due date."},
		"due_when":  map[string]any{kType: tString, kEnum: []string{"late", "today", "7d", "30d", "none"}, kDescription: "work_list, work_counts: only open items past their due date, due today, due in the next 7 or 30 days counted from today, or items with no due date."},
		"by":        map[string]any{kType: tString, kEnum: []string{"person", "project"}, kDescription: "work_counts: a row for each person and one, with no key, for unassigned work (when omitted), or a row for each project."},
		"closed_days": map[string]any{
			kType: tInteger, kMinimum: 1, "maximum": longest, kDescription: "work_counts: how many days back closed items are counted (14 when omitted).",
		},
	}
}
