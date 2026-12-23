package workitem

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// change runs fn in one transaction, with the project events it returns
// written in it.
func (s *Service) change(ctx context.Context, fn func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin work change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	events, err := fn(tx)
	if err != nil {
		return err
	}
	if err := projectevent.Write(ctx, tx, events...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit work change: %w", err)
	}
	return nil
}

// next takes the next count numbers of a project's work and answers the first.
func next(ctx context.Context, tx *sql.Tx, projectID string, count int) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `UPDATE projects SET work_next = work_next + $2 WHERE id = $1 RETURNING work_next - $2`, projectID, count).
		Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &NotFoundError{Ref: projectID}
	}
	if err != nil {
		return 0, fmt.Errorf("number work: %w", err)
	}
	return n, nil
}

// page is a new epic's or work item's page.
type page struct {
	id, project, title, body, epic string
	number                         int
}

// pages is new pages of one kind, by one person.
type pages struct {
	kind, by  string
	perpetual bool
	list      []page
}

// insert writes the pages, their first versions, their places in project_work
// and the built-in group they carry: a statement each, however many pages.
func insert(ctx context.Context, tx *sql.Tx, p pages) error {
	n := len(p.list)
	ids, projects, titles, bodies := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	epics, versions, numbers := make([]string, n), make([]string, n), make([]int64, n)
	for i, x := range p.list {
		ids[i], projects[i], titles[i], bodies[i], epics[i], numbers[i] = x.id, x.project, x.title, x.body, x.epic, int64(x.number)
		versions[i] = "kpv_" + uuid.NewString()
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_pages (id, title, summary, body, created_by, created_email, updated_by, current_version, project_id, work_kind)
		SELECT n.id, n.title, '', n.body, $5, $5, $5, 1, n.project, $6
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]) AS n(id, title, body, project)`,
		pq.Array(ids), pq.Array(titles), pq.Array(bodies), pq.Array(projects), p.by, p.kind); err != nil {
		return fmt.Errorf("write work page: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary, by_agent)
		SELECT n.id, n.page, 1, n.title, '', n.body, '[]'::jsonb, $5, 'Created', $6
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[]) AS n(id, page, title, body)`,
		pq.Array(versions), pq.Array(ids), pq.Array(titles), pq.Array(bodies), p.by, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("write work version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_work (page_id, project_id, kind, number, epic_id, perpetual, created_by, rank)
		SELECT n.id, n.project, $5, n.number, NULLIF(n.epic, ''), $6, $7,
		       COALESCE(m.top, 0) + ROW_NUMBER() OVER (PARTITION BY n.project ORDER BY n.number)
		  FROM unnest($1::text[], $2::text[], $3::int[], $4::text[]) AS n(id, project, number, epic)
		  LEFT JOIN (SELECT project_id, MAX(rank) AS top FROM project_work WHERE project_id = ANY($2) GROUP BY project_id) m
		    ON m.project_id = n.project`,
		pq.Array(ids), pq.Array(projects), pq.Array(numbers), pq.Array(epics), p.kind, p.perpetual, p.by); err != nil {
		return fmt.Errorf("place work: %w", err)
	}
	group := groupItem
	if p.kind == KindEpic {
		group = groupEpic
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_attribute_groups (item_kind, item_id, group_id, added_by)
		SELECT 'knowledge_page', id, $2, $3 FROM unnest($1::text[]) AS id
		ON CONFLICT DO NOTHING`, pq.Array(ids), group, p.by); err != nil {
		return fmt.Errorf("add work group: %w", err)
	}
	return nil
}

// pageWrite is the page a write changes and who changes it.
type pageWrite struct{ page, by string }

// pageText is one version of a page's text and what changed it.
type pageText struct{ title, body, summary string }

// version records version n of a page's text.
func version(ctx context.Context, tx *sql.Tx, w pageWrite, n int, t pageText) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary, by_agent)
		VALUES ($1, $2, $3, $4, '', $5, '[]'::jsonb, $6, $7, $8)`,
		"kpv_"+uuid.NewString(), w.page, n, t.title, t.body, w.by, t.summary, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("write work version: %w", err)
	}
	return nil
}

// retext saves a page's new title, text or both as its next page version;
// nil keeps what the row holds, so a change naming only the title never puts
// back text read before another change saved it. The item's own version,
// which bump checks, guards it.
func retext(ctx context.Context, tx *sql.Tx, w pageWrite, newTitle, newBody *string) error {
	var (
		n           int
		title, body string
	)
	err := tx.QueryRowContext(ctx, `
		UPDATE portal_knowledge_pages SET title = COALESCE($2, title), body = COALESCE($3, body),
		       current_version = current_version + 1, updated_by = $4, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL
		RETURNING current_version, title, body`, w.page, newTitle, newBody, w.by).Scan(&n, &title, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return &NotFoundError{Ref: w.page}
	}
	if err != nil {
		return fmt.Errorf("save work text: %w", err)
	}
	return version(ctx, tx, w, n, pageText{title: title, body: body, summary: "Edited"})
}

// lockEpic locks an epic's row until the transaction ends. A change that adds
// an item to an epic, moves one into it or closes it takes this lock first and
// reads the epic after, so none of them commits on a status or a count the
// other just changed.
func lockEpic(ctx context.Context, tx *sql.Tx, epicID string) error {
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM project_work WHERE page_id = $1 FOR UPDATE`, epicID); err != nil {
		return fmt.Errorf("lock epic: %w", err)
	}
	return nil
}

// openUnder is how many of an epic's work items are open, read under its lock.
func openUnder(ctx context.Context, tx *sql.Tx, epicID string) (int, error) {
	if err := lockEpic(ctx, tx, epicID); err != nil {
		return 0, err
	}
	var open int
	if err := tx.QueryRowContext(ctx, epicOpenSQL(), epicID).Scan(&open); err != nil {
		return 0, fmt.Errorf("read epic: %w", err)
	}
	return open, nil
}

// takesWork refuses a work item going into an epic closed or archived, as the
// epic stands under its lock.
func takesWork(ctx context.Context, tx *sql.Tx, epicID string) error {
	if err := lockEpic(ctx, tx, epicID); err != nil {
		return err
	}
	var id string
	if err := tx.QueryRowContext(ctx, epicStatusSQL(), epicID).Scan(&id); err != nil {
		return fmt.Errorf("read epic: %w", err)
	}
	if status := optionKey(optionPrefixEpic, id, EpicOpen); status == EpicClosed || status == EpicArchived {
		return refused("the epic is " + status + "; reopen it or name another epic")
	}
	return nil
}

// given is the checked value of a field a change names, nil for one it
// leaves out.
func given(named *string, checked string) *string {
	if named == nil {
		return nil
	}
	return &checked
}

// Actions a change records as the last one besides the history's: a new
// place in a column, and an edit of the title or text.
const (
	changedRank = "ranked"
	changedText = "edited"
)

// lastChange is the change a version records: who made it, what and to what.
type lastChange struct{ by, action, to string }

// bump raises a page's version for a change, recording it as the last one. A
// base other than 0 that is no longer the version refuses the change, saying
// who changed it since and what they changed.
func bump(ctx context.Context, tx *sql.Tx, pageID string, base int, c lastChange) error {
	var n int
	err := tx.QueryRowContext(ctx, `
		UPDATE project_work SET version = version + 1, changed_by = $3, changed_action = $4, changed_to = $5
		 WHERE page_id = $1 AND ($2 = 0 OR version = $2)
		RETURNING version`, pageID, base, c.by, c.action, c.to).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return stale(ctx, tx, pageID)
	}
	if err != nil {
		return fmt.Errorf("version work: %w", err)
	}
	return nil
}

// stale is the refusal of a change made against an older version.
func stale(ctx context.Context, tx *sql.Tx, pageID string) error {
	var c lastChange
	err := tx.QueryRowContext(ctx, `SELECT changed_by, changed_action, changed_to FROM project_work WHERE page_id = $1`, pageID).
		Scan(&c.by, &c.action, &c.to)
	if errors.Is(err, sql.ErrNoRows) {
		return &NotFoundError{Ref: pageID}
	}
	if err != nil {
		return fmt.Errorf("read work version: %w", err)
	}
	who := c.by
	if who == "" {
		who = "someone"
	}
	return &ConflictError{Msg: "It changed since you opened the board: " + who + " " + changedWords(c.action, c.to) + "."}
}

// changedWords is what a change did, as the refusal of a stale one says it.
func changedWords(action, to string) string {
	switch action {
	case projectevent.WorkState:
		return "moved it to " + stateWords(to)
	case projectevent.EpicStatus:
		return "marked it " + stateWords(to)
	case projectevent.WorkAssigned:
		return personWords("assigned it to ", "unassigned it", to)
	case projectevent.EpicOwner:
		return personWords("made the owner ", "removed its owner", to)
	case projectevent.WorkDue, projectevent.EpicDue:
		return personWords("set its due date to ", "cleared its due date", to)
	case projectevent.WorkMoved:
		return "moved it to another epic"
	case changedRank:
		return "moved it in its column"
	case changedText:
		return "edited it"
	}
	return "changed it"
}

func personWords(set, cleared, to string) string {
	if to == "" {
		return cleared
	}
	return set + to
}

// stateWords is a state or an epic's status as the board names it.
func stateWords(s string) string {
	if s == "" {
		return "none"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// lastOf is the change a save records: its first event, else a new place,
// else an edit. ok is false when the save changes nothing.
func lastOf(by string, events []projectevent.Event, ranked, edited bool) (lastChange, bool) {
	switch {
	case len(events) > 0:
		return lastChange{by: by, action: events[0].Action, to: events[0].To}, true
	case ranked:
		return lastChange{by: by, action: changedRank}, true
	case edited:
		return lastChange{by: by, action: changedText}, true
	}
	return lastChange{}, false
}

// setValue writes one built-in value of a page, or clears it. A value that is
// already held keeps when it was set, which is what "closed lately" reads.
// None is searchable as an attribute: search_text stays empty, so the
// attribute search never answers with a work item.
func setValue(ctx context.Context, tx *sql.Tx, w pageWrite, attr, text string) error {
	if text == "" {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM item_attribute_values WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id = $2`, w.page, attr); err != nil {
			return fmt.Errorf("clear work value: %w", err)
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, match_text, set_by)
		VALUES ($1, 'knowledge_page', $2, $3, $4, $5, $6)
		ON CONFLICT (item_kind, item_id, attribute_id, position) DO UPDATE
		   SET text_value = EXCLUDED.text_value, match_text = EXCLUDED.match_text, set_by = EXCLUDED.set_by, set_at = NOW()
		 WHERE item_attribute_values.text_value IS DISTINCT FROM EXCLUDED.text_value`,
		"atv_"+uuid.NewString(), w.page, attr, text, matchOf(attr, text), w.by); err != nil {
		return fmt.Errorf("write work value: %w", err)
	}
	return nil
}

// held is one built-in value of a page.
type held struct{ page, attr, text string }

// setValues writes the values of new pages, which hold none yet.
func setValues(ctx context.Context, tx *sql.Tx, by string, list []held) error {
	n := len(list)
	if n == 0 {
		return nil
	}
	ids, pages, attrs, texts, matches := make([]string, n), make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	for i, h := range list {
		ids[i], pages[i], attrs[i], texts[i], matches[i] = "atv_"+uuid.NewString(), h.page, h.attr, h.text, matchOf(h.attr, h.text)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, match_text, set_by)
		SELECT n.id, 'knowledge_page', n.page, n.attr, n.text, n.match, $6
		  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[]) AS n(id, page, attr, text, match)`,
		pq.Array(ids), pq.Array(pages), pq.Array(attrs), pq.Array(texts), pq.Array(matches), by); err != nil {
		return fmt.Errorf("write work values: %w", err)
	}
	return nil
}

// matchOf is a value as the attribute finder matches it: a choice or a date as
// it is, anything else in lower case.
func matchOf(attr, text string) string {
	switch attr {
	case attrState, attrOutcome, attrEpicStatus, attrDue, attrEpicDue:
		return text
	}
	return strings.ToLower(text)
}

// values is what a work item holds besides its text, by key.
type values struct {
	state, assignee, due, reason, blockedBy, outcome string
}

// held is the values a new item starts with.
func (v values) held(pageID string) []held {
	out := []held{}
	for _, x := range []held{
		{attr: attrState, text: optionPrefixWork + v.state},
		{attr: attrAssignee, text: v.assignee},
		{attr: attrDue, text: v.due},
		{attr: attrBlockedReason, text: v.reason},
		{attr: attrBlockedBy, text: v.blockedBy},
		{attr: attrOutcome, text: optional(optionPrefixWork, v.outcome)},
	} {
		if x.text != "" {
			x.page = pageID
			out = append(out, x)
		}
	}
	return out
}

// write sets every value of v that differs from was.
func (v values) write(ctx context.Context, tx *sql.Tx, pw pageWrite, was values) error {
	for _, w := range []struct{ attr, now, then string }{
		{attrState, optionPrefixWork + v.state, optionPrefixWork + was.state},
		{attrAssignee, v.assignee, was.assignee},
		{attrDue, v.due, was.due},
		{attrBlockedReason, v.reason, was.reason},
		{attrBlockedBy, v.blockedBy, was.blockedBy},
		{attrOutcome, optional(optionPrefixWork, v.outcome), optional(optionPrefixWork, was.outcome)},
	} {
		if w.now == w.then && was.state != "" {
			continue
		}
		if err := setValue(ctx, tx, pw, w.attr, w.now); err != nil {
			return err
		}
	}
	return nil
}

// optional is an option id, "" for no option.
func optional(prefix, key string) string {
	if key == "" {
		return ""
	}
	return prefix + key
}

// events is the history v's change from was makes: before and after values of
// the state, the assignee and the due date only.
func (v values) events(e projectevent.Event, was values) []projectevent.Event {
	out := []projectevent.Event{}
	for _, c := range []struct{ action, now, then string }{
		{projectevent.WorkState, v.state, was.state},
		{projectevent.WorkAssigned, v.assignee, was.assignee},
		{projectevent.WorkDue, v.due, was.due},
	} {
		if c.now != c.then {
			ev := e
			ev.Action, ev.From, ev.To = c.action, c.then, c.now
			out = append(out, ev)
		}
	}
	return out
}

// epicValues is what an epic holds besides its text.
type epicValues struct {
	status, owner, due string
}

// write sets every value of v that differs from was, or every one when fresh.
func (v epicValues) write(ctx context.Context, tx *sql.Tx, pw pageWrite, was epicValues, fresh bool) error {
	for _, w := range []struct{ attr, now, then string }{
		{attrEpicStatus, optionPrefixEpic + v.status, optionPrefixEpic + was.status},
		{attrEpicOwner, v.owner, was.owner},
		{attrEpicDue, v.due, was.due},
	} {
		if w.now == w.then && !fresh {
			continue
		}
		if err := setValue(ctx, tx, pw, w.attr, w.now); err != nil {
			return err
		}
	}
	return nil
}

func (v epicValues) events(e projectevent.Event, was epicValues) []projectevent.Event {
	out := []projectevent.Event{}
	for _, c := range []struct{ action, now, then string }{
		{projectevent.EpicStatus, v.status, was.status},
		{projectevent.EpicOwner, v.owner, was.owner},
		{projectevent.EpicDue, v.due, was.due},
	} {
		if c.now != c.then {
			ev := e
			ev.Action, ev.From, ev.To = c.action, c.then, c.now
			out = append(out, ev)
		}
	}
	return out
}
