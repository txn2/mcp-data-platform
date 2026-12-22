package workitem

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Standing is how a project's work, or one epic's, stands (#3261): what an
// agent answers "how is this going" with and the project's Work tab heads
// with.
type Standing struct {
	Project     string `json:"project"`
	ProjectName string `json:"project_name"`
	Key         string `json:"key"`
	// Epic is the epic asked about, when one was.
	Epic *Epic `json:"epic,omitempty"`
	// Epics is the project's open epics, or the one asked about.
	Epics  []Epic `json:"epics"`
	Totals Counts `json:"totals"`
	// Late, Blocked and ClosedLately are the work items in each, the most
	// pressing first.
	Late         []Item `json:"late"`
	Blocked      []Item `json:"blocked"`
	ClosedLately []Item `json:"closed_lately"`
	// AtRisk is the open work due after its epic is.
	AtRisk []Ref `json:"at_risk"`
	// OffTeam is the open work assigned to someone who can no longer open the
	// project, listed for its leads; [] for anyone else.
	OffTeam []Item `json:"off_team"`
	// Summary is the standing in one sentence.
	Summary string `json:"summary"`
}

// StandingOf is how a project's work stands, or one epic's when epicRef names
// one.
func (s *Service) StandingOf(ctx context.Context, actor project.Actor, projectID, epicRef string) (*Standing, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := &Standing{}
	f := ItemFilter{ClosedSince: s.now().Add(-LatelyDays * 24 * time.Hour)}
	if projectID, err = s.standingScope(ctx, r, out, &f, refIn{ref: epicRef, in: projectID}); err != nil {
		return nil, err
	}
	f.Projects = []string{projectID}
	items, err := s.items(ctx, r, f)
	if err != nil {
		return nil, err
	}
	if out.Key, err = s.key(ctx, projectID); err != nil {
		return nil, err
	}
	out.Project, out.ProjectName = projectID, r.projects[projectID].Name
	out.fill(items, s.now())
	out.OffTeam = []Item{}
	if r.leads(projectID) {
		out.OffTeam = s.offTeam(ctx, items)
	}
	return out, nil
}

// standingScope sets what a standing is of: one epic when at names one,
// else the open epics of the project at is read in. It answers the project.
func (s *Service) standingScope(ctx context.Context, r *reader, out *Standing, f *ItemFilter, at refIn) (string, error) {
	if at.ref == "" {
		if at.in == "" || !r.opens(at.in) {
			return "", project.ErrNotFound
		}
		var err error
		out.Epics, err = s.epicList(ctx, r, EpicFilter{Projects: []string{at.in}, Open: true})
		return at.in, err
	}
	e, err := s.epicAt(ctx, r, at, " is a work item; name an epic or the project", false)
	if err != nil {
		return "", err
	}
	out.Epic, f.Epic, out.Epics = e, e.ID, []Epic{*e}
	return e.Project, nil
}

// offTeam is the open items assigned to someone who can no longer open their
// project.
func (s *Service) offTeam(ctx context.Context, items []Item) []Item {
	s.markOffTeam(ctx, items)
	out := []Item{}
	for _, it := range items {
		if it.AssigneeOffTeam && it.open() {
			out = append(out, it)
		}
	}
	return out
}

// fill sorts items into the standing and totals them.
func (st *Standing) fill(items []Item, now time.Time) {
	st.Late, st.Blocked, st.ClosedLately, st.AtRisk = []Item{}, []Item{}, []Item{}, []Ref{}
	since := now.Add(-LatelyDays * 24 * time.Hour)
	for _, it := range items {
		st.Totals.add(&it, since)
		switch {
		case it.Late:
			st.Late = append(st.Late, it)
		case it.State == StateBlocked:
			st.Blocked = append(st.Blocked, it)
		case it.closedSince(since):
			st.ClosedLately = append(st.ClosedLately, it)
		}
	}
	for _, e := range st.Epics {
		st.AtRisk = append(st.AtRisk, e.AtRisk...)
	}
	st.Summary = st.sentence()
}

// add counts one item.
func (c *Counts) add(it *Item, since time.Time) {
	c.Total++
	switch {
	case it.open():
		c.Open++
	case it.closedSince(since):
		c.Closed++
		c.ClosedLately++
	default:
		c.Closed++
	}
	if it.Late {
		c.Late++
	}
	switch it.State {
	case StateBlocked:
		c.Blocked++
	case StateDoing:
		c.Doing++
	}
}

// sentence is the standing as a person says it.
func (st *Standing) sentence() string {
	what := st.ProjectName
	if st.Epic != nil {
		what = st.Epic.Title
	}
	c := st.Totals
	parts := []string{fmt.Sprintf("%d open", c.Open), fmt.Sprintf("%d in progress", c.Doing)}
	for _, p := range []struct {
		n    int
		word string
	}{{c.Late, "late"}, {c.Blocked, "blocked"}, {len(st.AtRisk), "due after their epic"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.word))
		}
	}
	return fmt.Sprintf("%s: %s; %d closed in the last %d days.", what, strings.Join(parts, ", "), c.ClosedLately, LatelyDays)
}

// MyWork is the open work assigned to one person across every project they
// open (#3261).
type MyWork struct {
	// Count is the open work assigned to them, Late how much of it is late and
	// Due how much is late or due today.
	Count  int         `json:"count"`
	Late   int         `json:"late"`
	Due    int         `json:"due"`
	Groups []WorkGroup `json:"groups"`
}

// WorkGroup is one heading of My work.
type WorkGroup struct {
	Key   string `json:"key" example:"late"`
	Label string `json:"label" example:"Late"`
	Items []Item `json:"items"`
}

// The headings of My work, in order: an item is under the first that fits.
const (
	groupLate = "late"
	groupWeek = "due_this_week"
	groupRest = "rest"
)

var myGroups = []WorkGroup{
	{Key: groupLate, Label: "Late"},
	{Key: groupWeek, Label: "Due this week"},
	{Key: StateDoing, Label: "Doing"},
	{Key: StateBlocked, Label: "Blocked"},
	{Key: groupRest, Label: "Everything else"},
}

// openStates is every state but Closed.
var openStates = []string{StateBacklog, StateTodo, StateDoing, StateBlocked}

// MyWorkOf is the open work assigned to actor.
func (s *Service) MyWorkOf(ctx context.Context, actor project.Actor) (*MyWork, error) {
	out := &MyWork{Groups: make([]WorkGroup, len(myGroups))}
	at := map[string]int{}
	for i, g := range myGroups {
		out.Groups[i] = WorkGroup{Key: g.Key, Label: g.Label, Items: []Item{}}
		at[g.Key] = i
	}
	if actor.Email == "" {
		return out, nil
	}
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	items, err := s.items(ctx, r, ItemFilter{Assignee: actor.Email, States: openStates})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, byDue)
	today := day(s.now())
	for _, it := range items {
		key := groupOf(&it, today)
		out.Count++
		if it.Late {
			out.Late++
		}
		if it.Late || it.Due == today.Format(dateForm) {
			out.Due++
		}
		g := &out.Groups[at[key]]
		g.Items = append(g.Items, it)
	}
	return out, nil
}

// byDue orders items by due date, the undated last.
func byDue(a, b Item) int {
	switch {
	case a.Due == b.Due:
		return 0
	case a.Due == "":
		return 1
	case b.Due == "":
		return -1
	}
	return strings.Compare(a.Due, b.Due)
}

// weekDays is how far ahead "This week" reaches.
const weekDays = 7

// groupOf is the heading an open item is under.
func groupOf(it *Item, today time.Time) string {
	due, err := time.Parse(dateForm, it.Due)
	switch {
	case it.Late:
		return groupLate
	case err == nil && due.Before(today.AddDate(0, 0, weekDays)):
		return groupWeek
	case it.State == StateDoing || it.State == StateBlocked:
		return it.State
	}
	return groupRest
}

// Count is how much open work is assigned to a person, and how much of it is
// late: the number beside My work in the portal's menu.
type Count struct {
	Open int `json:"open"`
	Late int `json:"late"`
	// Due is the open work late or due today: the number the menu shows.
	Due int `json:"due"`
}

// CountOf is actor's open, late and due work, of the projects they open now.
func (s *Service) CountOf(ctx context.Context, actor project.Actor) (*Count, error) {
	out := &Count{}
	if actor.Email == "" {
		return out, nil
	}
	r, err := s.readable(ctx, actor)
	if err != nil || len(r.ids) == 0 {
		return out, err
	}
	err = s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value < $3),
		       COUNT(*) FILTER (WHERE due.text_value <> '' AND due.text_value <= $3)`+
		itemFrom+` AND asg.text_value = $2 AND COALESCE(st.text_value, '') <> 'ato_work_closed'`,
		pq.Array(r.ids), strings.ToLower(actor.Email), day(s.now()).Format(dateForm)).
		Scan(&out.Open, &out.Late, &out.Due)
	if err != nil {
		return nil, fmt.Errorf("count work: %w", err)
	}
	return out, nil
}
