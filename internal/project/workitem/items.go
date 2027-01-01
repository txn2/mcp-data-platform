package workitem

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workpage"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

// Limits on what a person writes.
const (
	maxTitle  = 200
	maxText   = 100_000
	maxReason = 500
)

// Writer changes work items as one person, for one call: the projects they
// open are read when it is made, and every item it changes is checked against
// them (#3263). It is never kept past the call that made it, so a person taken
// off a team is refused on their next one.
type Writer struct {
	s *Service
	r *reader
	// epics is the epics new items were placed in, by what named them. Whether
	// one still takes work is read again under its lock when an item is added.
	epics map[[2]string]*Epic
}

// Writing is a Writer for actor.
func (s *Service) Writing(ctx context.Context, actor project.Actor) (*Writer, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	return &Writer{s: s, r: r, epics: map[[2]string]*Epic{}}, nil
}

// ItemInput is a new work item.
type ItemInput struct {
	// Project, Epic or both say where it goes: an epic by reference or id, or a
	// project's ongoing epic when only the project is named.
	Project string
	Epic    string
	Title   string
	Text    string
	// State is backlog when left out.
	State         string
	Assignee      string
	Start         string
	Due           string
	BlockedReason string
	BlockedBy     string
	Outcome       string
	// Attributes is its values by group and attribute (#3711).
	Attributes json.RawMessage
}

// ItemChange is a change to a work item. A nil field is left as it is; an
// empty string clears it.
type ItemChange struct {
	Title *string
	Text  *string
	// BaseVersion is the version the change was made against: one that is no
	// longer current refuses it with ConflictError. 0 checks nothing.
	BaseVersion   int
	State         *string
	BlockedReason *string
	BlockedBy     *string
	Outcome       *string
	Assignee      *string
	Start         *string
	Due           *string
	// Epic moves the item to another epic of its project.
	Epic *string
	// Rank places it in its column; Before and After place it beside another
	// item of its project, by reference or id.
	Rank          *float64
	Before, After string
	// Attributes is new values by group and attribute; null clears one.
	Attributes json.RawMessage
}

// textChange reports whether the change edits the text.
func (c *ItemChange) textChange() bool { return c.Title != nil || c.Text != nil }

// placeFor is the epic a new item goes in: the one named, or the project's
// active ongoing epic.
func (s *Service) placeFor(ctx context.Context, r *reader, projectID, epicRef string) (*Epic, error) {
	if epicRef == "" && projectID == "" {
		return nil, refused("name the project or the epic the work item goes in")
	}
	if projectID != "" && !r.opens(projectID) {
		return nil, project.ErrNotFound
	}
	var e *Epic
	var err error
	if epicRef != "" {
		e, err = s.epicAt(ctx, r, refIn{ref: epicRef, in: projectID}, " is a work item; name an epic", false)
	} else {
		e, err = s.ongoingOf(ctx, r, projectID)
	}
	if err != nil {
		return nil, err
	}
	if e.Status == EpicClosed || e.Status == EpicArchived {
		return nil, refused(e.Title + " is " + e.Status + "; reopen it or name another epic")
	}
	return e, nil
}

// ongoingOf is a project's active ongoing epic.
func (s *Service) ongoingOf(ctx context.Context, r *reader, projectID string) (*Epic, error) {
	list, err := s.epicList(ctx, r, EpicFilter{Projects: []string{projectID}, Open: true})
	if err != nil {
		return nil, err
	}
	if e := ongoing(list); e != nil {
		return e, nil
	}
	return nil, refused("the project has no active ongoing epic; name an epic")
}

// ongoing is the first active perpetual epic of a list.
func ongoing(list []Epic) *Epic {
	for i := range list {
		if list[i].Perpetual && list[i].Status == EpicActive {
			return &list[i]
		}
	}
	return nil
}

// viewerRefusal refuses a change to work by someone who only reads it.
func viewerRefusal(projectName string) error {
	return fmt.Errorf("changing work needs Member or Lead on project %s: %w", projectName, ErrNotAllowed)
}

// checkText checks a title and a text, and refuses a credential in either.
func (s *Service) checkText(ctx context.Context, title, text string, needTitle bool) (checkedTitle, checkedText string, err error) {
	title = strings.TrimSpace(title)
	switch {
	case needTitle && title == "":
		return "", "", refused("a title is needed")
	case utf8.RuneCountInString(title) > maxTitle:
		return "", "", refused(fmt.Sprintf("a title is at most %d characters", maxTitle))
	case strings.ContainsAny(title, "\r\n"):
		return "", "", refused("a title is one line")
	case len(text) > maxText:
		return "", "", refused(fmt.Sprintf("the text is at most %d bytes", maxText))
	}
	return title, text, s.scan(ctx, secretscan.Field{Name: "title", Value: title}, secretscan.Field{Name: "text", Value: text})
}

// itemAt is a work item's project and its page id, "" for a new item.
type itemAt struct{ project, id string }

// checkValues checks a work item's values against the rules, filling in what
// follows from them: a reason for Blocked, an outcome for Closed, and neither
// in another state.
func (s *Service) checkValues(ctx context.Context, r *reader, at itemAt, v *values, was values) error {
	projectID, self := at.project, at.id
	v.state = strings.ToLower(strings.TrimSpace(v.state))
	if !validState(v.state) {
		return stateRefusal()
	}
	if err := s.blocked(ctx, r, projectID, self, v); err != nil {
		return err
	}
	if err := closed(v); err != nil {
		return err
	}
	v.assignee = strings.ToLower(strings.TrimSpace(v.assignee))
	if v.assignee != was.assignee {
		if err := s.canHold(ctx, r, projectID, v.assignee); err != nil {
			return err
		}
	}
	return nil
}

// checkReason checks a Blocked item's reason: one line, no credential, and
// given unless the item it waits on is.
func (s *Service) checkReason(ctx context.Context, v *values) error {
	v.reason = strings.TrimSpace(v.reason)
	if v.reason == "" && v.blockedBy == "" {
		return refused("Blocked needs a reason: what it waits on")
	}
	if utf8.RuneCountInString(v.reason) > maxReason || strings.ContainsAny(v.reason, "\r\n") {
		return refused(fmt.Sprintf("a reason is one line of at most %d characters", maxReason))
	}
	return s.scan(ctx, secretscan.Field{Name: "reason", Value: v.reason})
}

// blocked checks a Blocked item's reason and the item it waits on.
func (s *Service) blocked(ctx context.Context, r *reader, projectID, self string, v *values) error {
	if v.state != StateBlocked {
		v.reason, v.blockedBy = "", ""
		return nil
	}
	if err := s.checkReason(ctx, v); err != nil {
		return err
	}
	if v.blockedBy == "" {
		return nil
	}
	f, err := s.locate(ctx, r, v.blockedBy, projectID)
	if err != nil {
		return err
	}
	if f.kind != KindItem || f.id == self {
		return refused("an item is blocked by another work item of its project")
	}
	v.blockedBy = f.id
	return nil
}

// closed checks a Closed item's outcome.
func closed(v *values) error {
	v.outcome = strings.ToLower(strings.TrimSpace(v.outcome))
	if v.state != StateClosed {
		v.outcome = ""
		return nil
	}
	if v.outcome != OutcomeDone && v.outcome != OutcomeDropped {
		return refused("Closed needs an outcome: done or dropped")
	}
	return nil
}

// UpdateItem changes a work item, as Writer.UpdateItem does.
func (s *Service) UpdateItem(ctx context.Context, actor project.Actor, ref, in string, c ItemChange) (*Item, error) {
	w, err := s.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	return w.UpdateItem(ctx, ref, in, c)
}

// UpdateItem changes a work item. Member or Lead; a Viewer is refused.
func (w *Writer) UpdateItem(ctx context.Context, ref, in string, c ItemChange) (*Item, error) {
	s, r := w.s, w.r
	f, err := s.locate(ctx, r, ref, in)
	if err != nil {
		return nil, err
	}
	if f.kind != KindItem {
		return nil, refused(workref.Quoted(ref) + " is an epic; change it with epic_update")
	}
	cur, err := s.item(ctx, r, f.id, true)
	if err != nil {
		return nil, err
	}
	if !r.writes(cur.Project) {
		return nil, viewerRefusal(cur.ProjectName)
	}
	if cur.ArchivedAt != nil {
		return nil, archivedRefusal(cur.Reference)
	}
	return s.applyItem(ctx, r, cur, c)
}

func (s *Service) applyItem(ctx context.Context, r *reader, cur *Item, c ItemChange) (*Item, error) {
	if err := formedDays(&c.Start, &c.Due); err != nil {
		return nil, err
	}
	was := values{state: cur.State, assignee: cur.Assignee, start: cur.Start, due: cur.Due, reason: cur.BlockedReason, outcome: cur.Outcome}
	if cur.BlockedBy != nil {
		was.blockedBy = cur.BlockedBy.ID
	}
	v := was
	apply(&v.state, c.State)
	apply(&v.reason, c.BlockedReason)
	apply(&v.blockedBy, c.BlockedBy)
	apply(&v.outcome, c.Outcome)
	apply(&v.assignee, c.Assignee)
	apply(&v.start, c.Start)
	apply(&v.due, c.Due)
	if err := s.checkValues(ctx, r, itemAt{project: cur.Project, id: cur.ID}, &v, was); err != nil {
		return nil, err
	}
	epic, err := s.moveTo(ctx, r, cur, c.Epic)
	if err != nil {
		return nil, err
	}
	rank, err := s.rankFor(ctx, r, cur, v.state, c)
	if err != nil {
		return nil, err
	}
	title, text, err := s.changedText(ctx, cur.Title, cur.Text, c.Title, c.Text)
	if err != nil {
		return nil, err
	}
	sets, err := s.Attributes.Plan(ctx, r.actor, KindItem, cur.ID, c.Attributes)
	if err != nil {
		return nil, err
	}
	if err := s.saveItem(ctx, cur, c, itemSave{title: title, text: text, by: r.actor.Email, epic: epic, v: v, was: was, rank: rank, sets: sets}); err != nil {
		return nil, err
	}
	sets.Written(ctx)
	return s.wholeItem(ctx, r, cur.ID)
}

// itemSave is what a change writes to a work item.
type itemSave struct {
	title, text, by, epic string
	v, was                values
	rank                  *float64
	sets                  *attribute.Planned
}

// events is the history a change to cur records, but for a change of its text.
func (e *itemSave) events(cur *Item, base projectevent.Event) []projectevent.Event {
	events := e.v.events(base, e.was)
	if e.moves(cur) {
		moved := base
		moved.Action, moved.From, moved.To = projectevent.WorkMoved, cur.Epic, e.epic
		events = append(events, moved)
	}
	return append(events, workattr.Events(base, e.sets.Sets())...)
}

// made is the history a change to cur records, but for one of the text, the change
// it is known by, and false for one that changes nothing.
func (e *itemSave) made(cur *Item, base projectevent.Event, text bool) ([]projectevent.Event, workversion.Change, bool) {
	events := e.events(cur, base)
	last, changed := workversion.Last(e.by, events, workversion.When(e.v.reason != e.was.reason || e.v.blockedBy != e.was.blockedBy, workversion.Waits),
		workversion.When(e.rank != nil, workversion.Ranked), workversion.When(text, workversion.Edited))
	return events, last, changed
}

// saveItem writes a change to a work item and its history in one
// transaction, raising its version; a change that changes nothing writes
// nothing.
func (s *Service) saveItem(ctx context.Context, cur *Item, c ItemChange, e itemSave) error {
	base := projectevent.Event{Project: cur.Project, Actor: e.by, SubjectKind: projectevent.SubjectWorkItem, SubjectID: cur.ID}
	made := func() ([]projectevent.Event, workversion.Change, bool) { return e.made(cur, base, c.textChange()) }
	if _, _, changed := made(); !changed {
		return nil
	}
	days := dateChange{page: cur.ID, startAttr: worksql.Start, dueAttr: worksql.Due, start: c.Start, due: c.Due, was: &e.was.dates, now: &e.v.dates}
	return s.changeAssigning(ctx, e.by, e.assigns(), func(tx *sql.Tx) ([]projectevent.Event, error) {
		if e.moves(cur) {
			if err := takesWork(ctx, tx, e.epic); err != nil {
				return nil, err
			}
		}
		events, changed, err := days.settle(ctx, tx, c.BaseVersion, made)
		if err != nil || !changed {
			return nil, err
		}
		if c.textChange() {
			n, err := retext(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, given(c.Title, e.title), given(c.Text, e.text))
			if err != nil {
				return nil, err
			}
			events = append(events, workversion.Text(base, n, e.title != cur.Title, e.text != cur.Text)...)
		}
		if err := e.v.write(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, e.was); err != nil {
			return nil, err
		}
		if err := e.sets.WriteIn(ctx, tx); err != nil {
			return nil, err
		}
		return events, e.place(ctx, tx, cur)
	})
}

// moves reports whether the change puts the item in another epic, whose row is
// locked before the item's.
func (e *itemSave) moves(cur *Item) bool { return e.epic != "" && e.epic != cur.Epic }

// assigns is who the change makes the assignee, none when it leaves that as it is.
func (e *itemSave) assigns() []string {
	if e.v.assignee == e.was.assignee || e.v.assignee == "" {
		return nil
	}
	return []string{e.v.assignee}
}

// place writes the item's new epic and rank.
func (e *itemSave) place(ctx context.Context, tx *sql.Tx, cur *Item) error {
	if e.moves(cur) {
		if _, err := tx.ExecContext(ctx, `UPDATE project_work SET epic_id = $2 WHERE page_id = $1`, cur.ID, e.epic); err != nil {
			return fmt.Errorf("move work: %w", err)
		}
	}
	if e.rank != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE project_work SET rank = $2 WHERE page_id = $1`, cur.ID, *e.rank); err != nil {
			return fmt.Errorf("order work: %w", err)
		}
	}
	return nil
}

// apply sets *dst to *v when v is given.
func apply(dst, v *string) {
	if v != nil {
		*dst = *v
	}
}

// moveTo is the epic an item moves to: one of its own project's, open.
func (s *Service) moveTo(ctx context.Context, r *reader, cur *Item, to *string) (string, error) {
	if to == nil || strings.TrimSpace(*to) == "" {
		return "", nil
	}
	f, err := s.locate(ctx, r, *to, "")
	if err != nil {
		return "", err
	}
	if f.kind != KindEpic {
		return "", refused(workref.Quoted(*to) + " is a work item; name an epic")
	}
	if f.project != cur.Project {
		return "", refused("a work item moves only between epics of its own project")
	}
	e, err := s.epic(ctx, r, f.id, false)
	if err != nil {
		return "", err
	}
	if f.id != cur.Epic && (e.Status == EpicClosed || e.Status == EpicArchived) {
		return "", refused(e.Title + " is " + e.Status + "; reopen it first")
	}
	return f.id, nil
}

// rankFor is where a change puts an item in its column: the rank it names,
// beside the item Before or After names, or the end of the column it moves to.
// nil leaves it where it is.
func (s *Service) rankFor(ctx context.Context, r *reader, cur *Item, state string, c ItemChange) (*float64, error) {
	before, after := strings.TrimSpace(c.Before), strings.TrimSpace(c.After)
	switch {
	case c.Rank != nil:
		return c.Rank, nil
	case before != "" && after != "":
		return nil, refused("place it before one work item or after one, not both")
	case before != "":
		return s.beside(ctx, r, cur, before, true)
	case after != "":
		return s.beside(ctx, r, cur, after, false)
	case state != cur.State:
		return s.endRank(ctx, cur.Project)
	}
	return c.Rank, nil // names no place: nil, and the item stays
}

// rankStep is the gap a rank placed first or last in a column leaves.
const rankStep = 1.0

// beside is the rank between the item ref names and its neighbor in its
// column, on the side asked.
func (s *Service) beside(ctx context.Context, r *reader, cur *Item, ref string, before bool) (*float64, error) {
	f, err := s.locate(ctx, r, ref, cur.Project)
	if err != nil {
		return nil, err
	}
	if f.kind != KindItem || f.id == cur.ID {
		return nil, refused("place it before or after another work item of its project")
	}
	x, err := s.item(ctx, r, f.id, false)
	if err != nil {
		return nil, err
	}
	if x.ArchivedAt != nil {
		return nil, refused(x.Reference + " is archived; place it beside an item on the board")
	}
	near, op, step := "MAX", "<", -rankStep
	if !before {
		near, op, step = "MIN", ">", rankStep
	}
	var n sql.NullFloat64
	if err := s.DB.QueryRowContext(ctx, worksql.BesideSQL(near, op),
		cur.Project, cur.ID, worksql.OptionWork+x.State, x.Rank).Scan(&n); err != nil {
		return nil, fmt.Errorf("read work order: %w", err)
	}
	rank := x.Rank + step
	if n.Valid {
		rank = (x.Rank + n.Float64) / 2
	}
	return &rank, nil
}

// endRank is a rank after every item of the project.
func (s *Service) endRank(ctx context.Context, projectID string) (*float64, error) {
	var rank float64
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(rank), 0) + 1 FROM project_work WHERE project_id = $1`, projectID).
		Scan(&rank); err != nil {
		return nil, fmt.Errorf("read work order: %w", err)
	}
	return &rank, nil
}

// Changed is what one of several changes to work items came to: the item, or
// why it was refused.
type Changed struct {
	Item *Item
	Err  error
}

// newItem is a checked work item not yet written, and its place among the
// ones asked for.
type newItem struct {
	at int
	workpage.Page
	values values
	sets   *attribute.Planned
}

// CreateItem adds a work item to an epic. Member or Lead.
func (s *Service) CreateItem(ctx context.Context, actor project.Actor, in ItemInput) (*Item, error) {
	w, err := s.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	made := w.CreateItems(ctx, []ItemInput{in})[0]
	return made.Item, made.Err
}

// CreateItems adds each of list and answers each one's result in its place:
// one refused leaves the others as they would be without it. Member or Lead.
func (w *Writer) CreateItems(ctx context.Context, list []ItemInput) []Changed {
	out := make([]Changed, len(list))
	ready := make([]newItem, 0, len(list))
	for i, in := range list {
		if in.BlockedBy != "" {
			// It may wait on an item earlier in the list, which has its number
			// only once it is written.
			w.add(ctx, ready, out)
			ready = ready[:0]
		}
		n, err := w.check(ctx, in)
		if err != nil {
			out[i].Err = err
			continue
		}
		n.at = i
		ready = append(ready, *n)
	}
	w.add(ctx, ready, out)
	return out
}

// check is in as an item ready to write.
func (w *Writer) check(ctx context.Context, in ItemInput) (*newItem, error) {
	epic, err := w.placeFor(ctx, in.Project, in.Epic)
	if err != nil {
		return nil, err
	}
	if !w.r.writes(epic.Project) {
		return nil, viewerRefusal(epic.ProjectName)
	}
	title, text, err := w.s.checkText(ctx, in.Title, in.Text, true)
	if err != nil {
		return nil, err
	}
	v := values{
		state: in.State, assignee: in.Assignee, start: in.Start, due: in.Due, reason: in.BlockedReason, blockedBy: in.BlockedBy, outcome: in.Outcome,
	}
	if v.state == "" {
		v.state = StateBacklog
	}
	if err := w.s.checkValues(ctx, w.r, itemAt{project: epic.Project}, &v, values{}); err != nil {
		return nil, err
	}
	if err := v.check(); err != nil {
		return nil, err
	}
	id := w.s.newID()
	sets, err := w.s.Attributes.PlanNew(ctx, w.r.actor, attribute.NewWork{Kind: KindItem, ID: id, Project: epic.Project}, in.Attributes)
	if err != nil {
		return nil, err
	}
	return &newItem{ID: id, Project: epic.Project, Title: title, Body: text, Epic: epic.ID, values: v, sets: sets}, nil
}

// placeFor is the epic a new item goes in, read once for the entries that
// name the same one.
func (w *Writer) placeFor(ctx context.Context, projectID, epicRef string) (*Epic, error) {
	k := [2]string{projectID, epicRef}
	if e, ok := w.epics[k]; ok {
		return e, nil
	}
	e, err := w.s.placeFor(ctx, w.r, projectID, epicRef)
	if err != nil {
		return nil, err
	}
	w.epics[k] = e
	return e, nil
}

// add writes ready in one transaction and answers each item in out. When that
// is refused, as when one of their epics was closed meanwhile, each is written
// alone, so the refusal reaches only the items it is about.
func (w *Writer) add(ctx context.Context, ready []newItem, out []Changed) {
	if len(ready) == 0 {
		return
	}
	if err := w.s.addItems(ctx, w.r.actor.Email, ready); err != nil {
		if len(ready) == 1 {
			out[ready[0].at].Err = err
			return
		}
		for i := range ready {
			w.add(ctx, ready[i:i+1], out)
		}
		return
	}
	for _, n := range ready {
		n.sets.Written(ctx)
	}
	w.read(ctx, ready, out)
}

// read answers each item written with how it now reads.
func (w *Writer) read(ctx context.Context, written []newItem, out []Changed) {
	ids := make([]string, len(written))
	for i, n := range written {
		ids[i] = n.ID
	}
	byID, err := w.ByID(ctx, ids)
	if err == nil {
		err = w.whole(ctx, byID, ids)
	}
	for _, n := range written {
		it, ok := byID[n.ID]
		switch {
		case err != nil:
			out[n.at].Err = err
		case !ok:
			out[n.at].Err = &NotFoundError{Ref: n.ID}
		default:
			out[n.at].Item = it
		}
	}
}

// whole fills in what each of the items holds.
func (w *Writer) whole(ctx context.Context, byID map[string]*Item, ids []string) error {
	of, err := w.s.Attributes.Of(ctx, w.r.actor, KindItem, ids)
	for id, it := range byID {
		it.Groups = of[id]
	}
	return err
}

// ByID is the work items with ids as they stand now, by id. One the caller does
// not open is left out.
func (w *Writer) ByID(ctx context.Context, ids []string) (map[string]*Item, error) {
	list, err := w.s.items(ctx, w.r, ItemFilter{IDs: ids, Body: true})
	byID := make(map[string]*Item, len(list))
	for i := range list {
		byID[list[i].ID] = &list[i]
	}
	return byID, err
}

// Projects is the projects the caller opens.
func (w *Writer) Projects() []project.Summary {
	return slices.Collect(maps.Values(w.r.projects))
}

// May is what the caller may do with the work of a project they open: change it
// as a Member, and archive it as a Lead.
func (w *Writer) May(projectID string) (write, archive bool) {
	return w.r.writes(projectID), w.r.leads(projectID)
}

// Page is the work items with ids that the caller opens, in that order, for a
// list: without their text, each marked when its assignee left the team.
func (w *Writer) Page(ctx context.Context, ids []string) ([]Item, error) {
	if len(ids) == 0 {
		return []Item{}, nil
	}
	list, err := w.s.items(ctx, w.r, ItemFilter{IDs: ids})
	slices.SortFunc(list, func(a, b Item) int { return slices.Index(ids, a.ID) - slices.Index(ids, b.ID) })
	if err != nil {
		return nil, err
	}
	w.s.markOffTeam(ctx, list)
	return list, w.s.shown(ctx, w.r, list)
}

// Found is what a filter by attributes keeps of a list of the caller's work,
// of one project or, with "", of every one they open (#3711).
func (w *Writer) Found(ctx context.Context, projectID string, f workattr.Filter) (workattr.Held, error) {
	of := []string{}
	if projectID != "" {
		of = append(of, projectID)
	}
	return w.s.Attributes.Find(ctx, w.r.actor, w.r.listOf(KindItem, of), f)
}

// addItems writes new work items, their values and their history. Epics are
// locked in the order of their ids, so two calls adding to the same ones wait
// for each other rather than deadlock.
func (s *Service) addItems(ctx context.Context, by string, list []newItem) error {
	people := map[string]bool{}
	for _, n := range list {
		if n.values.assignee != "" {
			people[n.values.assignee] = true
		}
	}
	return s.changeAssigning(ctx, by, slices.Collect(maps.Keys(people)), func(tx *sql.Tx) ([]projectevent.Event, error) {
		epics, perProject := map[string]bool{}, map[string]int{}
		for _, n := range list {
			epics[n.Epic] = true
			perProject[n.Project]++
		}
		for _, id := range slices.Sorted(maps.Keys(epics)) {
			if err := takesWork(ctx, tx, id); err != nil {
				return nil, err
			}
		}
		number, err := numbers(ctx, tx, perProject)
		if err != nil {
			return nil, err
		}
		added := workpage.Pages{Kind: KindItem, Group: worksql.GroupItem, By: by, List: make([]workpage.Page, len(list))}
		start := []workpage.Value{}
		events := []projectevent.Event{}
		for i, n := range list {
			n.Number = number[n.Project]
			number[n.Project]++
			added.List[i] = n.Page
			start = append(start, n.values.first(n.ID)...)
			events = append(events, n.created(by)...)
		}
		if err := workpage.Insert(ctx, tx, added); err != nil {
			return nil, err
		}
		if err := workpage.SetValues(ctx, tx, by, start); err != nil {
			return nil, err
		}
		for _, n := range list {
			if err := n.sets.WriteIn(ctx, tx); err != nil {
				return nil, err
			}
		}
		return events, nil
	})
}

// numbers takes as many item numbers in each project as it gains items, and is
// the first of each.
func numbers(ctx context.Context, tx *sql.Tx, perProject map[string]int) (map[string]int, error) {
	first := make(map[string]int, len(perProject))
	for _, id := range slices.Sorted(maps.Keys(perProject)) {
		n, err := workpage.Numbers(ctx, tx, id, perProject[id])
		if err != nil {
			return nil, err
		}
		first[id] = n
	}
	return first, nil
}

// created is the history of a new item: its state, and its assignee and dates
// when it has them.
func (n *newItem) created(by string) []projectevent.Event {
	base := projectevent.Event{Project: n.Project, Actor: by, SubjectKind: projectevent.SubjectWorkItem, SubjectID: n.ID}
	out := n.values.events(base, values{})
	out[0].Action = projectevent.WorkCreated // a new item has a state
	return out
}
