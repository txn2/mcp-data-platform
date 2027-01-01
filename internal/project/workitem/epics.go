package workitem

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
	"github.com/txn2/mcp-data-platform/internal/project/workpage"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// EpicInput is a new epic. It is dated: open until it is closed.
type EpicInput struct {
	Project string
	Title   string
	Text    string
	// Owner is the caller when left out.
	Owner string
	Start string
	Due   string
	// Ongoing makes an epic with no due date that is never closed, active or
	// archived, as Ongoing work is.
	Ongoing bool
	// Attributes is its values by group and attribute (#3711).
	Attributes json.RawMessage
}

// EpicChange is a change to an epic. A nil field is left as it is; an empty
// string clears it.
type EpicChange struct {
	Title       *string
	Text        *string
	BaseVersion int
	// Status is open or closed for a dated epic, active or archived for a
	// perpetual one.
	Status *string
	Owner  *string
	Start  *string
	Due    *string
	// SubProject is the sub-project the epic led to, by id; empty clears it.
	SubProject *string
	// MoveOpenTo closes or archives the epic with its open work items moved to
	// another epic of its project, by reference or id, as one change (#3321).
	// Open is how many the person was shown: another number now changes nothing.
	MoveOpenTo string
	Open       int
	// Attributes is new values by group and attribute; null clears one.
	Attributes json.RawMessage
}

func (c *EpicChange) textChange() bool { return c.Title != nil || c.Text != nil }

// CreateEpic adds a dated epic to a project. Member or Lead.
func (s *Service) CreateEpic(ctx context.Context, actor project.Actor, in EpicInput) (*Epic, error) {
	r, err := s.writer(ctx, actor, in.Project)
	if err != nil {
		return nil, err
	}
	title, text, err := s.checkText(ctx, in.Title, in.Text, true)
	if err != nil {
		return nil, err
	}
	v, err := s.newEpicValues(ctx, r, actor, in)
	if err != nil {
		return nil, err
	}
	id := s.newID()
	p := workpage.Pages{
		Kind: KindEpic, Group: worksql.GroupEpic, By: actor.Email, Perpetual: in.Ongoing,
		List: []workpage.Page{{ID: id, Project: in.Project, Title: title, Body: text}},
	}
	sets, err := s.Attributes.PlanNew(ctx, actor, attribute.NewWork{Kind: KindEpic, ID: id, Project: in.Project}, in.Attributes)
	if err != nil {
		return nil, err
	}
	if err := s.addEpic(ctx, p, v, sets); err != nil {
		return nil, err
	}
	sets.Written(ctx)
	return s.wholeEpic(ctx, r, id)
}

// newEpicValues is a new epic's status, owner and dates: open and dated, or
// active and with no due date when it is ongoing.
func (s *Service) newEpicValues(ctx context.Context, r *reader, actor project.Actor, in EpicInput) (epicValues, error) {
	v := epicValues{status: EpicOpen, owner: strings.ToLower(strings.TrimSpace(in.Owner)), start: in.Start, due: in.Due}
	if v.owner == "" {
		v.owner = actor.Email
	}
	if err := s.canHold(ctx, r, in.Project, v.owner); err != nil {
		return v, err
	}
	if err := v.check(); err != nil {
		return v, err
	}
	if in.Ongoing {
		if v.due != "" {
			return v, refused("an ongoing epic has no due date")
		}
		v.status = EpicActive
	}
	return v, nil
}

// addEpic writes a new epic, its values and its history.
func (s *Service) addEpic(ctx context.Context, p workpage.Pages, v epicValues, sets *attribute.Planned) error {
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		e := &p.List[0]
		n, err := workpage.Numbers(ctx, tx, e.Project, 1)
		if err != nil {
			return nil, err
		}
		e.Number = n
		if err := workpage.Insert(ctx, tx, p); err != nil {
			return nil, err
		}
		if err := v.write(ctx, tx, workpage.Edit{Page: e.ID, By: p.By}, epicValues{}); err != nil {
			return nil, err
		}
		if err := sets.WriteIn(ctx, tx); err != nil {
			return nil, err
		}
		base := projectevent.Event{Project: e.Project, Actor: p.By, SubjectKind: projectevent.SubjectEpic, SubjectID: e.ID}
		created := base
		created.Action, created.To = projectevent.EpicCreated, v.status
		return append([]projectevent.Event{created}, v.events(base, epicValues{status: v.status})...), nil
	})
}

// UpdateEpic changes an epic. Member or Lead.
func (s *Service) UpdateEpic(ctx context.Context, actor project.Actor, ref, in string, c EpicChange) (*Epic, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	cur, err := s.epicAt(ctx, r, refIn{ref: ref, in: in}, " is a work item; change it with work_update", true)
	if err != nil {
		return nil, err
	}
	if !r.writes(cur.Project) {
		return nil, viewerRefusal(cur.ProjectName)
	}
	save, err := s.changedEpic(ctx, r, cur, &c)
	if err != nil {
		return nil, err
	}
	if save.sub, err = subProjectOf(r, cur, c); err != nil {
		return nil, err
	}
	if save.title, save.text, err = s.changedText(ctx, cur.Title, cur.Text, c.Title, c.Text); err != nil {
		return nil, err
	}
	if save.sets, err = s.Attributes.Plan(ctx, r.actor, KindEpic, cur.ID, c.Attributes); err != nil {
		return nil, err
	}
	moved, err := s.saveEpic(ctx, cur, c, save)
	if err != nil {
		return nil, err
	}
	save.sets.Written(ctx)
	out, err := s.wholeEpic(ctx, r, cur.ID)
	if err != nil {
		return nil, err
	}
	out.Moved = moved
	return out, nil
}

// changedEpic is what c makes of the values of an epic, checked, and the epic its
// open work moves to.
func (s *Service) changedEpic(ctx context.Context, r *reader, cur *Epic, c *EpicChange) (save epicSave, err error) {
	if err := formedDays(&c.Start, &c.Due); err != nil {
		return save, err
	}
	save.by, save.was = r.actor.Email, epicValues{status: cur.Status, owner: cur.Owner, start: cur.Start, due: cur.Due}
	save.v = save.was
	apply(&save.v.status, c.Status)
	apply(&save.v.owner, c.Owner)
	apply(&save.v.start, c.Start)
	apply(&save.v.due, c.Due)
	if save.to, err = s.moveOpenTo(ctx, r, cur, save.v.status, *c); err != nil {
		return save, err
	}
	return save, s.checkEpic(ctx, r, cur, &save.v, save.was)
}

// subProjectOf is the sub-project a change gives an epic, nil for one that says
// nothing of it.
func subProjectOf(r *reader, cur *Epic, c EpicChange) (id *string, err error) {
	if c.SubProject == nil {
		return id, nil
	}
	sub, err := subProjectFor(r, cur, *c.SubProject)
	return &sub, err
}

// epicSave is what a change writes to an epic.
type epicSave struct {
	title, text, by string
	v, was          epicValues
	sub             *string
	// to is the epic the open work moves to, "" to move none.
	to   string
	sets *attribute.Planned
}

// openItems is a number of open work items in words.
func openItems(n int) string {
	if n == 1 {
		return "1 open work item"
	}
	return fmt.Sprintf("%d open work items", n)
}

// stillOpen is why an epic with open work items is not closed or archived.
func stillOpen(title string, open int) string {
	if open == 1 {
		return title + " has 1 open work item; close it or move it to another epic first"
	}
	return fmt.Sprintf("%s has %s; close them or move them to another epic first", title, openItems(open))
}

// closable refuses closing an epic that holds an open work item, counted
// under the epic's lock, so an item added or moved in at the same moment is
// counted.
func (e *epicSave) closable(ctx context.Context, tx *sql.Tx, cur *Epic) error {
	if e.v.status != EpicClosed || e.was.status == EpicClosed {
		return nil
	}
	open, err := openUnder(ctx, tx, cur.ID)
	if err != nil {
		return err
	}
	if open > 0 {
		return refused(stillOpen(cur.Title, open))
	}
	return nil
}

// leavesOngoing refuses archiving the last active ongoing epic of a project,
// read again under the project's lock, since another may be archived at the
// same moment.
func (e *epicSave) leavesOngoing(ctx context.Context, tx *sql.Tx, cur *Epic) error {
	if !cur.Perpetual || e.v.status != EpicArchived || e.was.status == EpicArchived {
		return nil
	}
	other, err := worklock.OtherOngoing(ctx, tx, cur.Project, cur.ID)
	if err == nil && !other {
		return lastOngoing(cur)
	}
	return err
}

// lastOngoing is the refusal to archive a project's last active ongoing epic.
func lastOngoing(cur *Epic) error {
	return refused("a project keeps one active ongoing epic; " + cur.Title + " is the last")
}

// made is the history a change records, but for one of the text, the change it is
// known by, and false for one that changes nothing.
func (e *epicSave) made(base projectevent.Event, text bool) ([]projectevent.Event, workversion.Change, bool) {
	events := append(e.v.events(base, e.was), workattr.Events(base, e.sets.Sets())...)
	last, changed := workversion.Last(e.by, events, workversion.When(text, workversion.Edited), workversion.When(e.sub != nil, workversion.LedTo))
	return events, last, changed
}

// saveEpic writes a change to an epic and its history in one transaction,
// raising its version; a change that changes nothing writes nothing. It answers
// the work items it moved.
func (s *Service) saveEpic(ctx context.Context, cur *Epic, c EpicChange, e epicSave) (moved []string, err error) {
	base := projectevent.Event{Project: cur.Project, Actor: e.by, SubjectKind: projectevent.SubjectEpic, SubjectID: cur.ID}
	made := func() ([]projectevent.Event, workversion.Change, bool) { return e.made(base, c.textChange()) }
	if _, _, changed := made(); !changed {
		return nil, nil
	}
	days := dateChange{page: cur.ID, startAttr: worksql.EpicStart, dueAttr: worksql.EpicDue, start: c.Start, due: c.Due, was: &e.was.dates, now: &e.v.dates}
	err = s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if moved, err = e.moveOpen(ctx, tx, cur, c.Open); err != nil {
			return nil, err
		}
		events, changed, err := days.settle(ctx, tx, c.BaseVersion, made)
		if err != nil || !changed {
			return nil, err
		}
		events = append(events, workversion.Moved(projectevent.Event{Project: cur.Project, Actor: e.by, From: cur.ID, To: e.to}, moved)...)
		if err := e.closable(ctx, tx, cur); err != nil {
			return nil, err
		}
		if err := e.leavesOngoing(ctx, tx, cur); err != nil {
			return nil, err
		}
		texts, err := e.writeText(ctx, tx, cur, c, base)
		if err != nil {
			return nil, err
		}
		events = append(events, texts...)
		if err := e.v.write(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, e.was); err != nil {
			return nil, err
		}
		if err := e.sets.WriteIn(ctx, tx); err != nil {
			return nil, err
		}
		return events, e.subTo(ctx, tx, cur.ID)
	})
	return moved, err
}

// writeText writes the epic's title and text, when the change has one, and
// answers the entries of it in the history that begin as base.
func (e *epicSave) writeText(ctx context.Context, tx *sql.Tx, cur *Epic, c EpicChange, base projectevent.Event) ([]projectevent.Event, error) {
	if !c.textChange() {
		return nil, nil
	}
	n, err := retext(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, given(c.Title, e.title), given(c.Text, e.text))
	if err != nil {
		return nil, err
	}
	return workversion.Text(base, n, e.title != cur.Title, e.text != cur.Text), nil
}

// moveOpenTo is the epic a closing epic's open work moves to, "" when the
// change moves none.
func (s *Service) moveOpenTo(ctx context.Context, r *reader, cur *Epic, status string, c EpicChange) (string, error) {
	if strings.TrimSpace(c.MoveOpenTo) == "" {
		return "", nil
	}
	if status != EpicClosed && status != EpicArchived || status == cur.Status {
		return "", refused("open work items move with an epic that is being closed or archived")
	}
	to, err := s.moveTo(ctx, r, &Item{Project: cur.Project}, &c.MoveOpenTo)
	if err == nil && to == cur.ID {
		return "", refused("name another epic than the one that is closed")
	}
	cur.Counts.Open = 0
	return to, err
}

// moveOpen moves the open work of an epic that closes to the epic chosen, both
// locked. shown is how many the person saw.
func (e *epicSave) moveOpen(ctx context.Context, tx *sql.Tx, cur *Epic, shown int) ([]string, error) {
	if e.to == "" {
		return nil, nil
	}
	ids, err := workversion.MoveOpen(ctx, tx, cur.ID, e.to, e.by)
	if err != nil {
		return nil, err
	}
	if len(ids) != shown {
		return nil, &ConflictError{Msg: fmt.Sprintf("%s now has %s, not %d. Nothing was changed.", cur.Title, openItems(len(ids)), shown)}
	}
	return ids, takesWork(ctx, tx, e.to)
}

// subTo records the epic's sub-project, when the change names one.
func (e epicSave) subTo(ctx context.Context, tx *sql.Tx, id string) error {
	if e.sub == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE project_work SET sub_project_id = NULLIF($2, '') WHERE page_id = $1`, id, *e.sub); err != nil {
		return fmt.Errorf("record sub-project: %w", err)
	}
	return nil
}

// checkEpic checks an epic's values: a perpetual epic is active or archived,
// has no due date and is never closed, and a project keeps one active; a
// dated epic is open or closed, and closes with no open work in it.
func (s *Service) checkEpic(ctx context.Context, r *reader, cur *Epic, v *epicValues, was epicValues) error {
	v.status = strings.ToLower(strings.TrimSpace(v.status))
	v.owner = strings.ToLower(strings.TrimSpace(v.owner))
	if v.owner != was.owner && v.owner != "" {
		if err := s.canHold(ctx, r, cur.Project, v.owner); err != nil {
			return err
		}
	}
	if cur.Perpetual {
		return s.checkPerpetual(ctx, r, cur, v)
	}
	switch v.status {
	case EpicOpen:
		return nil
	case EpicClosed:
		if v.status != was.status && cur.Counts.Open > 0 {
			return refused(stillOpen(cur.Title, cur.Counts.Open))
		}
		return nil
	}
	return refused("a dated epic is open or closed")
}

func (s *Service) checkPerpetual(ctx context.Context, r *reader, cur *Epic, v *epicValues) error {
	if v.due != "" {
		return refused(cur.Title + " is ongoing: it has no due date")
	}
	switch v.status {
	case EpicActive:
		return nil
	case EpicClosed:
		return refused(cur.Title + " is ongoing: it is never closed; archive it instead")
	case EpicArchived:
		if cur.Status == EpicArchived {
			return nil
		}
		list, err := s.epicList(ctx, r, EpicFilter{Projects: []string{cur.Project}, Open: true})
		if err != nil {
			return err
		}
		for _, e := range list {
			if e.Perpetual && e.ID != cur.ID {
				return nil
			}
		}
		return lastOngoing(cur)
	}
	return refused("an ongoing epic is active or archived")
}

// subProjectFor checks the sub-project an epic is said to have led to: one of
// the epic's project's own sub-projects the reader opens, or "" to clear it.
func subProjectFor(r *reader, cur *Epic, to string) (string, error) {
	id := strings.TrimSpace(to)
	if id == "" {
		return "", nil
	}
	p, ok := r.projects[id]
	if !ok || p.ParentID != cur.Project {
		return "", refused("name a sub-project of " + cur.ProjectName)
	}
	return id, nil
}

// SetKey changes the key a project's references start with. Lead. A key is
// not unique: two projects may share one, and a reference to both lists them.
func (s *Service) SetKey(ctx context.Context, actor project.Actor, projectID, key string) (string, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return "", err
	}
	if !r.opens(projectID) {
		return "", project.ErrNotFound
	}
	if !r.leads(projectID) {
		return "", fmt.Errorf("changing the work key needs Lead on project %s: %w", r.projects[projectID].Name, ErrNotAllowed)
	}
	key = strings.ToUpper(strings.TrimSpace(key))
	if !workref.ValidKey(key) {
		return "", refused("a key is 1 to 10 capital letters and digits, starting with a letter, as WEB or CPO")
	}
	was, err := s.key(ctx, projectID)
	if err != nil || was == key {
		return key, err
	}
	err = s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET work_key = $2 WHERE id = $1`, projectID, key); err != nil {
			return nil, fmt.Errorf("change work key: %w", err)
		}
		return []projectevent.Event{{
			Project: projectID, Action: projectevent.KeyChanged, Actor: actor.Email,
			SubjectKind: projectevent.SubjectProject, SubjectID: projectID, From: was, To: key,
		}}, nil
	})
	return key, err
}
