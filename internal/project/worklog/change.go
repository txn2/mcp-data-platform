package worklog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Patch is a change of an entry: what is left out stays as it is, and a field
// sent as null or "" is cleared.
type Patch struct {
	Kind *string `json:"kind,omitempty"`
	ID   *string `json:"id,omitempty"`
	// Project is a project named without an item: an entry of another project
	// goes to it, and one of this project stays on what it is on.
	Project string                     `json:"-"`
	Person  *string                    `json:"person,omitempty"`
	Day     *string                    `json:"day,omitempty"`
	Note    *string                    `json:"note,omitempty"`
	Values  map[string]json.RawMessage `json:"values,omitempty" swaggertype:"object"`
	// Version is the one the change began from; another one by then is
	// refused. Left out, nothing is compared.
	Version int `json:"base_version" example:"1"`
}

const (
	notYours      = "you change your own entries, and a Lead changes any"
	changeArchive = "%s is archived, so its entries are only read; a Lead restores it first"
)

// changeable is an entry the actor may change, and refuses the others.
func (s *Service) changeable(ctx context.Context, db querier, r *Reader, id string) (*Entry, error) {
	e, err := s.one(ctx, db, r, id)
	if err != nil {
		return nil, err
	}
	switch {
	case e.Archived:
		return nil, refused(changeArchive, e.place.name())
	case e.Closed:
		return nil, s.closedDay(ctx, e.def, e.closing)
	case !e.CanChange:
		return nil, notAllowed(notYours)
	}
	return e, nil
}

// Update changes an entry and keeps what it held before.
func (s *Service) Update(ctx context.Context, actor project.Actor, id string, in Patch) (*Entry, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	was, err := s.changeable(ctx, s.DB, r, id)
	if err != nil {
		return nil, err
	}
	if in.Version != 0 && in.Version != was.Version {
		return nil, s.stale(ctx, was, in.Version)
	}
	d, err := s.changed(ctx, r, was, in)
	if err != nil {
		return nil, err
	}
	if was.is(d) {
		return was, nil
	}
	err = s.within(ctx, func(tx *sql.Tx) error {
		if err := r.steady(ctx, tx, []*draft{was.draft(), d}); err != nil {
			return err
		}
		if err := s.stillOpen(ctx, tx, was.draft(), d); err != nil {
			return err
		}
		return s.save(ctx, tx, actor.Email, was, d)
	})
	if err != nil {
		return nil, err
	}
	s.record(ctx, actor, "log_update", map[string]any{"entry": id, detailLog: was.Log, "fields_set": slices.Sorted(maps.Keys(in.Values))})
	return s.one(ctx, s.DB, r, id)
}

// draft is an entry as it stands.
func (e *Entry) draft() *draft {
	return &draft{id: e.ID, log: e.def, place: e.place, person: e.Person.Email, day: e.Day, note: e.Note, values: e.held}
}

// is reports whether an entry holds what a draft does already.
func (e *Entry) is(d *draft) bool {
	return e.place.ID == d.place.ID && e.Person.Email == d.person && e.Day == d.day && e.Note == d.note &&
		slices.EqualFunc(e.draft().sorted(), d.sorted(), func(a, b attribute.Entry) bool {
			return a.AttributeID == b.AttributeID && a.Text == b.Text && rat(a.Number).Cmp(rat(b.Number)) == 0 && a.Currency == b.Currency && a.Label == b.Label && a.Display == b.Display
		})
}

func (d *draft) sorted() []attribute.Entry {
	return slices.SortedFunc(slices.Values(d.values), func(a, b attribute.Entry) int { return strings.Compare(a.AttributeID, b.AttributeID) })
}

// changed is an entry with a patch, checked as a new one is.
func (s *Service) changed(ctx context.Context, r *Reader, was *Entry, in Patch) (*draft, error) {
	c := &checking{service: s, r: r, on: map[string]map[string]map[string]bool{}, team: map[[2]string]bool{}}
	d := was.draft()
	if err := c.place(ctx, d, in); err != nil {
		return nil, err
	}
	if err := c.personAndDay(ctx, d, was, in); err != nil {
		return nil, err
	}
	if in.Note != nil {
		d.note = strings.TrimSpace(*in.Note)
		if err := c.text(ctx, d); err != nil {
			return nil, err
		}
	}
	if len(in.Values) == 0 {
		return d, nil
	}
	var err error
	d.values, err = c.values(ctx, d, in.Values, was.held)
	return d, err
}

// place puts an entry on another item where a patch says so.
func (c *checking) place(ctx context.Context, d *draft, in Patch) error {
	id := in.ID
	if id == nil && in.Project != "" && in.Project != d.place.Project {
		id = &in.Project
	}
	if id == nil || *id == d.place.ID {
		return nil
	}
	to, err := c.r.places(ctx, c.service.DB, []string{*id})
	if err != nil {
		return err
	}
	p := to[*id]
	if p == nil || (in.Kind != nil && *in.Kind != p.Kind) {
		return refused(errNoPlace)
	}
	if err := c.mayRecord(ctx, d.log, p); err != nil {
		return err
	}
	if err := c.leaves(ctx, d, p); err != nil {
		return err
	}
	d.place = p
	return nil
}

// leaves refuses to take an entry to another project where the Leads of the one
// it is in read more of it than the caller does: who leads the other would read
// it there.
func (c *checking) leaves(ctx context.Context, d *draft, to *Place) error {
	if to.Project == d.place.Project || c.r.Leads(d.place.Project) {
		return nil
	}
	more := slices.ContainsFunc(d.log.Fields, func(f attribute.Attribute) bool { return logdef.ForLeads(&f) })
	if !more {
		// A field that is gone, or is for everyone now, is in what the entry held.
		if err := c.service.DB.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM project_log_entry_versions WHERE entry_id = $1 AND held->'values' @> '[{"leads": true}]')`, d.id).Scan(&more); err != nil {
			return fmt.Errorf("read what the entry held: %w", err)
		}
	}
	if more {
		return notAllowed("in " + d.log.Label + " a Lead moves an entry to another project; you can delete yours and record it there")
	}
	return nil
}

// personAndDay sets whose an entry is and its day. The person is checked again
// in another project.
func (c *checking) personAndDay(ctx context.Context, d *draft, was *Entry, in Patch) error {
	if in.Person != nil && *in.Person != "" {
		d.person = strings.ToLower(strings.TrimSpace(*in.Person))
	}
	if d.person != was.Person.Email || d.place.Project != was.place.Project {
		if err := c.person(ctx, d); err != nil {
			return err
		}
	}
	if in.Day == nil || *in.Day == "" || *in.Day == was.Day {
		return nil
	}
	day, err := c.day(*in.Day)
	if err != nil {
		return err
	}
	d.day = day
	return nil
}

// detailLog is the key of a logbook in an audit row.
const detailLog = "log"

// Held is what an entry held at one of its versions, kept as a change is
// made. A value is kept as it was shown, with its field, so that it reads the
// same after the field was renamed or an option merged.
type Held struct {
	Day    string `json:"day"`
	Person string `json:"person"`
	Note   string `json:"note,omitempty"`
	// On is the id of what the entry was on.
	On     string      `json:"on"`
	Values []HeldValue `json:"values"`
}

// HeldValue is what an entry holds for one field, in words.
type HeldValue struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Text  string `json:"text"`
	// Leads marks a value for Leads only.
	Leads bool `json:"leads,omitempty"`
}

// held is what an entry holds, whoever reads it.
func (s *Service) held(ctx context.Context, d *draft) Held {
	out := Held{Day: d.day, Person: d.person, Note: d.note, On: d.place.ID, Values: []HeldValue{}}
	for i := range d.log.Fields {
		f := &d.log.Fields[i]
		for _, v := range d.values {
			if v.AttributeID != f.ID {
				continue
			}
			text := noName
			if f.Type != attribute.TypeConnection {
				text = s.Fields.Show(ctx, attribute.Who{}, f, v).Text
			}
			out.Values = append(out.Values, HeldValue{Field: f.ID, Label: f.Label, Text: text, Leads: logdef.ForLeads(f)})
		}
	}
	return out
}

// save writes a checked change of an entry whose items are held, with what it
// held before and the change's entries in the history.
func (s *Service) save(ctx context.Context, tx *sql.Tx, by string, was *Entry, d *draft) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE project_log_entries SET item_kind = $3, item_id = $4, person = $5, day = $6, note = $7, version = version + 1, updated_at = NOW()
		 WHERE id = $1 AND version = $2`, was.ID, was.Version, d.place.Kind, d.place.ID, d.person, d.day, d.note)
	if err != nil {
		return writing(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return fmt.Errorf("change the entry: %w", err)
		}
		return s.stale(ctx, was, was.Version)
	}
	held, err := json.Marshal(s.held(ctx, was.draft()))
	if err != nil {
		return fmt.Errorf("keep what the entry held: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_log_entry_versions (entry_id, version, held, changed_by, by_agent) VALUES ($1, $2, $3, $4, $5)`,
		was.ID, was.Version, held, by, producedby.ByAgent(ctx)); err != nil {
		return fmt.Errorf("keep what the entry held: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM item_attribute_values WHERE item_kind = 'log_entry' AND item_id = $1`, was.ID); err != nil {
		return fmt.Errorf("change the entry: %w", err)
	}
	if err := writeValues(ctx, tx, was.ID, by, d.values); err != nil {
		return err
	}
	now, err := json.Marshal(s.held(ctx, d))
	if err != nil {
		return fmt.Errorf("say what the entry holds: %w", err)
	}
	if was.place.ID == d.place.ID {
		return projectevent.Write(ctx, tx, event(projectevent.LogEntryChanged, by, &told{entry: was.ID, log: was.def.ID, on: was.place, was: held, now: now}))
	}
	// An entry that goes elsewhere leaves one item and arrives on another.
	return projectevent.Write(ctx, tx,
		event(projectevent.LogEntryRemoved, by, &told{entry: was.ID, log: was.def.ID, on: was.place, was: held}),
		event(projectevent.LogEntryAdded, by, &told{entry: was.ID, log: was.def.ID, on: d.place, now: now}))
}

// stale refuses a change made against what stood before, with who changed it.
func (s *Service) stale(ctx context.Context, e *Entry, asked int) error {
	out := &basedon.StaleError{Asked: strconv.Itoa(asked), Current: strconv.Itoa(e.Version), At: e.UpdatedAt}
	err := s.DB.QueryRowContext(ctx, `
		SELECT COALESCE(v.changed_by, ''), COALESCE(v.changed_at, e.updated_at), e.version::text
		  FROM project_log_entries e LEFT JOIN project_log_entry_versions v ON v.entry_id = e.id AND v.version = e.version - 1
		 WHERE e.id = $1`, e.ID).Scan(&out.By, &out.At, &out.Current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read who changed the entry: %w", err)
	}
	return out
}

// Change is one change of an entry: what it held before and after, of what the
// change was of.
type Change struct {
	At      time.Time `json:"at"`
	By      Person    `json:"by"`
	ByAgent bool      `json:"by_agent"`
	Was     []Said    `json:"was"`
	Now     []Said    `json:"now"`
}

// Said is a value by its name.
type Said struct {
	Label string `json:"label" example:"Hours"`
	Text  string `json:"text" example:"1h 30m"`
}

// The names of what an entry has beside its fields.
const (
	saidDay    = "Day"
	saidPerson = "Person"
	saidNote   = "Note"
	saidOn     = "Recorded on"
)

type step struct {
	held    Held
	by      string
	byAgent bool
	at      time.Time
}

// History is the changes of an entry, the oldest first, each with what the
// reader reads of the values before and after it.
func (s *Service) History(ctx context.Context, actor project.Actor, id string) ([]Change, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	e, err := s.one(ctx, s.DB, r, id)
	if err != nil {
		return nil, err
	}
	steps := []step{}
	err = s.each(ctx, "the entry's history", `
		SELECT held, changed_by, by_agent, changed_at FROM project_log_entry_versions WHERE entry_id = $1 ORDER BY version`,
		func(scan scanner) error {
			var v step
			var raw []byte
			if err := scan(&raw, &v.by, &v.byAgent, &v.at); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v.held); err != nil {
				return fmt.Errorf("one of its versions: %w", err)
			}
			steps = append(steps, v)
			return nil
		}, id)
	if err != nil {
		return nil, err
	}
	return s.changes(ctx, r, e, steps)
}

func (s *Service) changes(ctx context.Context, r *Reader, e *Entry, steps []step) ([]Change, error) {
	say := &saying{r: r, entry: e}
	ids, people := make([]string, 0, len(steps)), make([]string, 0, len(steps))
	now := s.held(ctx, e.draft())
	for _, v := range append(slices.Clone(steps), step{held: now}) {
		ids, people = append(ids, v.held.On), append(people, v.held.Person, v.by)
	}
	var err error
	if say.places, err = r.places(ctx, s.DB, ids); err != nil {
		return nil, err
	}
	if say.names, err = s.names(ctx, people); err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(steps))
	for i, v := range steps {
		after := now
		if i+1 < len(steps) {
			after = steps[i+1].held
		}
		c := Change{At: v.at, By: Person{Email: v.by, Name: say.names[v.by]}, ByAgent: v.byAgent}
		c.Was, c.Now = differ(say.all(v.held), say.all(after))
		out = append(out, c)
	}
	return out, nil
}

// differ is what two states of an entry do not have in common.
func differ(was, now []Said) (before, after []Said) {
	without := func(list, other []Said) []Said {
		return slices.DeleteFunc(slices.Clone(list), func(v Said) bool { return slices.Contains(other, v) })
	}
	return without(was, now), without(now, was)
}

// saying puts the versions of an entry in words for one reader.
type saying struct {
	r      *Reader
	entry  *Entry
	places map[string]*Place
	names  map[string]string
}

// all is what a version held that the reader reads: not a value for Leads only
// unless they lead the entry's project, then as now, and no item elsewhere that
// they cannot open.
func (y *saying) all(v Held) []Said {
	out := []Said{}
	leads := y.r.Leads(y.entry.place.Project)
	for _, h := range v.Values {
		f := y.entry.def.FieldByID(h.Field)
		if (h.Leads || (f != nil && logdef.ForLeads(f))) && !leads {
			continue
		}
		label := h.Label
		if f != nil {
			label = f.Label
		}
		out = append(out, Said{Label: label, Text: h.Text})
	}
	name := y.names[v.Person]
	if name == "" {
		name = v.Person
	}
	out = append(out, Said{Label: saidDay, Text: v.Day}, Said{Label: saidPerson, Text: name})
	if v.Note != "" {
		out = append(out, Said{Label: saidNote, Text: v.Note})
	}
	if p := y.places[v.On]; p != nil {
		out = append(out, Said{Label: saidOn, Text: strings.TrimSpace(p.Reference + " " + p.Title)})
	}
	return out
}

// kindRemoved is the undo of deleting an entry.
const kindRemoved = "log_entry_removed"

// removed is a deleted entry as it can be put back.
type removed struct {
	Row      json.RawMessage `json:"row"`
	Values   json.RawMessage `json:"values"`
	Versions json.RawMessage `json:"versions"`
	Held     json.RawMessage `json:"held,omitempty"`
	Project  string          `json:"project"`
	Person   string          `json:"person"`
}

// Removed is the answer to deleting an entry.
type Removed struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Remove deletes an entry. The person who did can take it back for a few
// minutes.
func (s *Service) Remove(ctx context.Context, actor project.Actor, id string) (*Removed, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := &Removed{}
	var e *Entry
	err = s.within(ctx, func(tx *sql.Tx) error {
		if e, err = s.changeable(ctx, tx, r, id); err != nil {
			return err
		}
		if err := r.steady(ctx, tx, []*draft{e.draft()}); err != nil {
			return err
		}
		if err := s.stillOpen(ctx, tx, e.draft()); err != nil {
			return err
		}
		was := removed{Project: e.place.Project, Person: e.Person.Email}
		if err := tx.QueryRowContext(ctx, removeSQL, id, e.Version).Scan(&was.Row, &was.Values, &was.Versions); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return s.stale(ctx, e, e.Version)
			}
			return fmt.Errorf("delete the entry: %w", err)
		}
		if was.Held, err = json.Marshal(s.held(ctx, e.draft())); err != nil {
			return fmt.Errorf("say what the entry held: %w", err)
		}
		if err := projectevent.Write(ctx, tx, event(projectevent.LogEntryRemoved, actor.Email, &told{entry: id, log: e.def.ID, on: e.place, was: was.Held})); err != nil {
			return err
		}
		if s.Steps == nil {
			return nil
		}
		out.Undo, err = s.Steps.Keep(ctx, tx, undo.Step{Kind: kindRemoved, Subject: id, By: actor.Email, Before: was})
		return err
	})
	if err != nil {
		return nil, err
	}
	s.record(ctx, actor, "log_remove", map[string]any{"entry": id, detailLog: e.Log})
	return out, nil
}

// removeSQL deletes an entry as it was read, since its day and its item were checked
// for that, and answers everything there was of it.
const removeSQL = `
	WITH gone AS (DELETE FROM project_log_entries WHERE id = $1 AND version = $2 RETURNING *)
	SELECT to_jsonb(gone),
	       COALESCE((SELECT jsonb_agg(to_jsonb(v) - 'search_tsv') FROM item_attribute_values v WHERE v.item_kind = 'log_entry' AND v.item_id = gone.id), '[]'),
	       COALESCE((SELECT jsonb_agg(to_jsonb(h)) FROM project_log_entry_versions h WHERE h.entry_id = gone.id), '[]')
	  FROM gone`

// RegisterUndo names what puts a deleted entry back. It is called while the
// server is put together.
func (s *Service) RegisterUndo(steps *undo.Steps, caller func(ctx context.Context) (project.Actor, bool)) {
	s.Steps = steps
	steps.Register(kindRemoved, undo.Route("DELETE", "/api/v1/portal/log-entries/{id}"), func(ctx context.Context, _, _ string, before json.RawMessage) error {
		return s.mayPutBack(ctx, caller, before)
	}, s.putBack)
}

// PutsBack is the step that puts back an entry by deleted in the last minutes.
// Whether they still may is asked when it is taken.
func (s *Service) PutsBack(ctx context.Context, entry, by string) (string, error) {
	if s.Steps == nil {
		return "", &RefusedError{Msg: notPutBack, Entry: -1}
	}
	id, err := s.Steps.Of(ctx, kindRemoved, entry, by)
	if errors.Is(err, undo.ErrNotThere) {
		return "", &RefusedError{Msg: notPutBack, Entry: -1}
	}
	if err != nil {
		return "", fmt.Errorf("find the deleted entry: %w", err)
	}
	return id, nil
}

const notPutBack = "you have not deleted this entry in the last ten minutes, so it cannot be put back"

func (s *Service) mayPutBack(ctx context.Context, caller func(ctx context.Context) (project.Actor, bool), before json.RawMessage) error {
	var was removed
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("read the deleted entry: %w", err)
	}
	actor, ok := caller(ctx)
	if !ok {
		return undo.ErrNotAllowed
	}
	r, err := s.readerOf(ctx, actor, nil)
	if err != nil {
		return err
	}
	if !r.Leads(was.Project) && (!r.Writes(was.Project) || was.Person != actor.Email) {
		return undo.ErrNotAllowed
	}
	return nil
}

// putBack records a deleted entry again as it was, on the item it was on, unless
// that is gone, was archived or went to another project since, or the entry's
// key has another one now. One of a day that was closed since is refused, and
// can be put back once the day is open.
func (s *Service) putBack(ctx context.Context, by, id string, before json.RawMessage) error {
	var was removed
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("read the deleted entry: %w", err)
	}
	var row struct {
		Log  string `json:"log_id"`
		Kind string `json:"item_kind"`
		Item string `json:"item_id"`
		Day  string `json:"day"`
	}
	if err := json.Unmarshal(was.Row, &row); err != nil {
		return fmt.Errorf("read the deleted entry: %w", err)
	}
	logs, err := s.Logs.All(ctx)
	if err != nil {
		return err
	}
	l := (&Reader{Logs: logs}).logByID(row.Log)
	if l == nil {
		return undo.ErrChanged
	}
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := hold(ctx, tx, []string{row.Item}); err != nil {
			return err
		}
		var there bool
		if err := tx.QueryRowContext(ctx, thereSQL, row.Kind, row.Item, was.Project).Scan(&there); err != nil {
			return fmt.Errorf("read what the entry was on: %w", err)
		}
		if !there {
			return undo.ErrChanged
		}
		p := &Place{Kind: row.Kind, ID: row.Item, Project: was.Project}
		if err := s.stillOpen(ctx, tx, &draft{log: l, place: p, day: row.Day}); err != nil {
			return err
		}
		if err := was.write(ctx, tx); err != nil {
			return err
		}
		return projectevent.Write(ctx, tx, event(projectevent.LogEntryAdded, by, &told{entry: id, log: row.Log, on: p, now: was.Held}))
	})
}

// write inserts a deleted entry's rows as they were.
func (was *removed) write(ctx context.Context, tx *sql.Tx) error {
	res, err := tx.ExecContext(ctx, putBackSQL, []byte(was.Row))
	if err != nil {
		return changedSince(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return undo.ErrChanged
	}
	if _, err := tx.ExecContext(ctx, putValuesSQL, []byte(was.Values)); err != nil {
		return changedSince(err)
	}
	if _, err := tx.ExecContext(ctx, putVersionsSQL, []byte(was.Versions)); err != nil {
		return changedSince(err)
	}
	return nil
}

const (
	thereSQL = `
	SELECT CASE WHEN $1::text = 'project' THEN EXISTS (SELECT 1 FROM projects WHERE id = $2)
	            ELSE EXISTS (SELECT 1 FROM project_work WHERE page_id = $2 AND kind = $1 AND project_id = $3 AND archived_at IS NULL) END`
	putBackSQL   = `INSERT INTO project_log_entries SELECT * FROM jsonb_populate_record(NULL::project_log_entries, $1) ON CONFLICT DO NOTHING`
	putValuesSQL = `
	INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, number_value, currency, display, label, set_by, set_at)
	SELECT id, item_kind, item_id, attribute_id, position, text_value, number_value, currency, display, label, set_by, set_at
	  FROM jsonb_populate_recordset(NULL::item_attribute_values, $1)`
	putVersionsSQL = `INSERT INTO project_log_entry_versions SELECT * FROM jsonb_populate_recordset(NULL::project_log_entry_versions, $1)`
)

// changedSince is a restore that the logbook no longer takes: it was deleted, or a
// field the entry held.
func changedSince(err error) error {
	var no *RefusedError
	if err = writing(err); errors.As(err, &no) {
		return undo.ErrChanged
	}
	return err
}
