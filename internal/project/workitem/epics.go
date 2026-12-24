package workitem

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workpage"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
)

// EpicInput is a new epic. It is dated: open until it is closed.
type EpicInput struct {
	Project string
	Title   string
	Text    string
	// Owner is the caller when left out.
	Owner string
	Due   string
	// Ongoing makes an epic with no due date that is never closed, active or
	// archived, as Ongoing work is.
	Ongoing bool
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
	Due    *string
	// SubProject is the sub-project the epic led to, by id; empty clears it.
	SubProject *string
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
		Kind: KindEpic, Group: groupEpic, By: actor.Email, Perpetual: in.Ongoing,
		List: []workpage.Page{{ID: id, Project: in.Project, Title: title, Body: text}},
	}
	if err := s.addEpic(ctx, p, v); err != nil {
		return nil, err
	}
	return s.epic(ctx, r, id, true)
}

// newEpicValues is a new epic's status, owner and due date: open and dated, or
// active and with no due date when it is ongoing.
func (s *Service) newEpicValues(ctx context.Context, r *reader, actor project.Actor, in EpicInput) (epicValues, error) {
	v := epicValues{status: EpicOpen, owner: strings.ToLower(strings.TrimSpace(in.Owner))}
	if v.owner == "" {
		v.owner = actor.Email
	}
	if err := s.canHold(ctx, r, in.Project, v.owner); err != nil {
		return v, err
	}
	var err error
	if v.due, err = parseDue(in.Due); err != nil {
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
func (s *Service) addEpic(ctx context.Context, p workpage.Pages, v epicValues) error {
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		e := &p.List[0]
		n, err := next(ctx, tx, e.Project, 1)
		if err != nil {
			return nil, err
		}
		e.Number = n
		if err := workpage.Insert(ctx, tx, p); err != nil {
			return nil, err
		}
		if err := v.write(ctx, tx, workpage.Edit{Page: e.ID, By: p.By}, epicValues{}, true); err != nil {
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
	was := epicValues{status: cur.Status, owner: cur.Owner, due: cur.Due}
	v := was
	apply(&v.status, c.Status)
	apply(&v.owner, c.Owner)
	apply(&v.due, c.Due)
	if err := s.checkEpic(ctx, r, cur, &v, was); err != nil {
		return nil, err
	}
	var sub *string
	if c.SubProject != nil {
		id, err := subProjectFor(r, cur, *c.SubProject)
		if err != nil {
			return nil, err
		}
		sub = &id
	}
	title, text, err := s.changedText(ctx, cur.Title, cur.Text, c.Title, c.Text)
	if err != nil {
		return nil, err
	}
	if err := s.saveEpic(ctx, cur, c, epicSave{title: title, text: text, by: r.actor.Email, v: v, was: was, sub: sub}); err != nil {
		return nil, err
	}
	return s.epic(ctx, r, cur.ID, true)
}

// epicSave is what a change writes to an epic.
type epicSave struct {
	title, text, by string
	v, was          epicValues
	sub             *string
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
		return refused(fmt.Sprintf("%s holds %d open work items; close them or move them to another epic first", cur.Title, open))
	}
	return nil
}

// saveEpic writes a change to an epic and its history in one transaction,
// raising its version; a change that changes nothing writes nothing.
func (s *Service) saveEpic(ctx context.Context, cur *Epic, c EpicChange, e epicSave) error {
	events := e.v.events(projectevent.Event{Project: cur.Project, Actor: e.by, SubjectKind: projectevent.SubjectEpic, SubjectID: cur.ID}, e.was)
	last, changed := lastOf(e.by, events, false, c.textChange() || e.sub != nil)
	if !changed {
		return nil
	}
	return s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		if err := bump(ctx, tx, cur.ID, c.BaseVersion, last); err != nil {
			return nil, err
		}
		if err := e.closable(ctx, tx, cur); err != nil {
			return nil, err
		}
		if c.textChange() {
			if err := retext(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, given(c.Title, e.title), given(c.Text, e.text)); err != nil {
				return nil, err
			}
		}
		if err := e.v.write(ctx, tx, workpage.Edit{Page: cur.ID, By: e.by}, e.was, false); err != nil {
			return nil, err
		}
		return events, e.subTo(ctx, tx, cur.ID)
	})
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
	var err error
	if v.due, err = parseDue(v.due); err != nil {
		return err
	}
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
			return refused(fmt.Sprintf("%s holds %d open work items; close them or move them to another epic first", cur.Title, cur.Counts.Open))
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
		return refused("a project keeps one active ongoing epic; " + cur.Title + " is the last")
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
