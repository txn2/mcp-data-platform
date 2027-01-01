package workitem

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// reader is who reads and the projects they open at this moment, with their
// role on each.
type reader struct {
	actor    project.Actor
	ids      []string
	role     map[string]string
	projects map[string]project.Summary
	// team is whether each person asked about can open a project, by project
	// and address, judged once for the call.
	team map[[2]string]bool
}

// opens reports whether the reader opens a project.
func (r *reader) opens(id string) bool { _, ok := r.projects[id]; return ok }

// writes reports whether the reader changes work in a project: Member or Lead,
// or an administrator.
func (r *reader) writes(id string) bool {
	return r.opens(id) && (r.actor.Admin || project.AtLeast(r.role[id], project.RoleMember))
}

// leads reports whether the reader leads a project, or administers.
func (r *reader) leads(id string) bool {
	return r.opens(id) && (r.actor.Admin || project.AtLeast(r.role[id], project.RoleLead))
}

// readable is the projects actor opens now: read on every request, never
// held, so a person taken off a team sees nothing on their next one.
func (s *Service) readable(ctx context.Context, actor project.Actor) (*reader, error) {
	list, err := s.Projects.List(ctx, actor, project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, err
	}
	r := &reader{actor: actor, ids: make([]string, 0, len(list)), role: map[string]string{}, projects: map[string]project.Summary{}, team: map[[2]string]bool{}}
	for _, p := range list {
		r.ids = append(r.ids, p.ID)
		r.role[p.ID] = p.Role
		r.projects[p.ID] = p
	}
	return r, nil
}

// items reads the work items r opens that f keeps.
func (s *Service) items(ctx context.Context, r *reader, f ItemFilter) ([]Item, error) {
	if len(r.ids) == 0 {
		return []Item{}, nil
	}
	today := day(s.now()).Format(dateForm)
	st := &worksql.Statement{Args: []any{pq.Array(r.ids)}}
	f.Conditions(st, today)
	body := "''"
	if f.Body {
		body = "pg.body"
	}
	order, limit := f.Order(), ""
	if f.Limit > 0 {
		limit = " LIMIT " + st.Arg(f.Limit) + " OFFSET " + st.Arg(f.Archive.Offset)
	}
	rows, err := s.DB.QueryContext(ctx, worksql.ItemsSQL(body, st, order, limit), st.Args...)
	if err != nil {
		return nil, fmt.Errorf("read work items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Item{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		it.Late = it.open() && it.ArchivedAt == nil && late(it.Due, s.now())
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read work items: %w", err)
	}
	return out, s.blockers(ctx, r, out)
}

// countItems is how many items f finds among the projects r opens.
func (s *Service) countItems(ctx context.Context, r *reader, f ItemFilter) (int, error) {
	if len(r.ids) == 0 {
		return 0, nil
	}
	st := &worksql.Statement{Args: []any{pq.Array(r.ids)}}
	f.Conditions(st, day(s.now()).Format(dateForm))
	var n int
	if err := s.DB.QueryRowContext(ctx, worksql.CountSQL(st), st.Args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count work items: %w", err)
	}
	return n, nil
}

func scanItem(rows *sql.Rows) (Item, error) {
	var it Item
	var key, state, blockedBy, outcome string
	var epicN int
	if err := rows.Scan(&it.ID, &it.Project, &it.ProjectName, &key, &it.Number, &it.Epic, &epicN, &it.EpicTitle, &it.Title, &it.Text,
		&it.Version, &it.CreatedBy, &it.CreatedAt, &it.UpdatedAt, &state, &it.StateAt, &it.Assignee, &it.Start, &it.Due,
		&it.BlockedReason, &blockedBy, &outcome, &it.Rank, &it.ArchivedAt, &it.ArchivedBy); err != nil {
		return it, fmt.Errorf("read work item: %w", err)
	}
	it.Reference = workref.New(key, it.Number)
	if epicN > 0 {
		it.EpicRef = workref.New(key, epicN)
	}
	if state == worksql.Doing {
		state = worksql.OptionWork + StateTodo
	}
	it.State = optionKey(worksql.OptionWork, state, StateBacklog)
	it.Outcome = optionKey(worksql.OptionWork, outcome, "")
	if blockedBy != "" {
		it.BlockedBy = &Ref{ID: blockedBy}
	}
	return it, nil
}

// optionKey is an option id's key, or otherwise when there is none.
func optionKey(prefix, id, otherwise string) string {
	if id == "" {
		return otherwise
	}
	return strings.TrimPrefix(id, prefix)
}

// blockers names the work item each blocked item waits on, when the reader
// opens it; one they do not is left out.
func (s *Service) blockers(ctx context.Context, r *reader, items []Item) error {
	ids := []string{}
	for _, it := range items {
		if it.BlockedBy != nil {
			ids = append(ids, it.BlockedBy.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := s.items(ctx, r, ItemFilter{IDs: ids})
	if err != nil {
		return err
	}
	byID := map[string]Item{}
	for _, f := range found {
		byID[f.ID] = f
	}
	for i := range items {
		if items[i].BlockedBy == nil {
			continue
		}
		f, ok := byID[items[i].BlockedBy.ID]
		if !ok {
			items[i].BlockedBy = nil
			continue
		}
		items[i].BlockedBy = f.ref()
	}
	return nil
}

// ref is the item as another names it.
func (it *Item) ref() *Ref {
	return &Ref{ID: it.ID, Reference: it.Reference, Title: it.Title, Due: it.Due, State: it.State, Assignee: it.Assignee, Archived: it.ArchivedAt != nil}
}

// waiting is the open work items r opens that are blocked by the one with id.
func (s *Service) waiting(ctx context.Context, r *reader, id string) ([]Ref, error) {
	list, err := s.items(ctx, r, ItemFilter{WaitsFor: id})
	out := make([]Ref, 0, len(list))
	for i := range list {
		out = append(out, *list[i].ref())
	}
	return out, err
}

// epics reads the epics r opens that f keeps, with how their items stand.
func (s *Service) epicList(ctx context.Context, r *reader, f EpicFilter) ([]Epic, error) {
	if len(r.ids) == 0 {
		return []Epic{}, nil
	}
	now := s.now()
	st := &worksql.Statement{Args: []any{pq.Array(r.ids), day(now).Format(dateForm), now.Add(-LatelyDays * 24 * time.Hour)}}
	f.Conditions(st)
	body := "''"
	if f.Body {
		body = "pg.body"
	}
	limit := ""
	if f.Limit > 0 {
		limit = " LIMIT " + st.Arg(f.Limit)
	}
	rows, err := s.DB.QueryContext(ctx, worksql.EpicsSQL(body, st, limit), st.Args...)
	if err != nil {
		return nil, fmt.Errorf("read epics: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Epic{}
	for rows.Next() {
		e, err := scanEpic(rows)
		if err != nil {
			return nil, err
		}
		e.Late = e.Due != "" && e.Status == EpicOpen && late(e.Due, now)
		e.SubProject = r.subProject(e.subID)
		out = append(out, e.Epic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read epics: %w", err)
	}
	return out, s.atRisk(ctx, r, out)
}

// scannedEpic is an epic and the sub-project id it was read with.
type scannedEpic struct {
	Epic
	subID string
}

func scanEpic(rows *sql.Rows) (scannedEpic, error) {
	var e scannedEpic
	var key, status string
	c := &e.Counts
	if err := rows.Scan(&e.ID, &e.Project, &e.ProjectName, &key, &e.Number, &e.Title, &e.Text, &e.Version, &e.Perpetual,
		&e.subID, &status, &e.Owner, &e.Start, &e.Due, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt,
		&c.Total, &c.Open, &c.Closed, &c.ClosedLately, &c.Late, &c.Blocked); err != nil {
		return e, fmt.Errorf("read epic: %w", err)
	}
	e.Reference = workref.New(key, e.Number)
	fallback := EpicOpen
	if e.Perpetual {
		fallback = EpicActive
	}
	e.Status = optionKey(worksql.OptionEpic, status, fallback)
	e.AtRisk = []Ref{}
	return e, nil
}

// subProject is the sub-project an epic led to, when the reader opens it.
func (r *reader) subProject(id string) *SubProject {
	p, ok := r.projects[id]
	if id == "" || !ok {
		return nil
	}
	return &SubProject{ID: p.ID, Name: p.Name, Status: p.Status}
}

// atRisk lists, on each dated epic, the open items due after it is.
func (s *Service) atRisk(ctx context.Context, r *reader, epics []Epic) error {
	ids := []string{}
	at := map[string]int{}
	for i, e := range epics {
		if e.Due != "" && e.Status == EpicOpen {
			ids = append(ids, e.ID)
			at[e.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, worksql.AtRiskSQL(), pq.Array(ids), pq.Array(r.ids))
	if err != nil {
		return fmt.Errorf("read work at risk: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var epic, key string
		var ref Ref
		var n int
		if err := rows.Scan(&epic, &ref.ID, &key, &n, &ref.Title, &ref.Due); err != nil {
			return fmt.Errorf("read work at risk: %w", err)
		}
		ref.Reference = workref.New(key, n)
		e := &epics[at[epic]]
		e.AtRisk = append(e.AtRisk, ref)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read work at risk: %w", err)
	}
	return nil
}
