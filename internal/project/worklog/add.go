package worklog

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/closeddays"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

const (
	// MaxAtOnce is the most entries one request records.
	MaxAtOnce = 50
	maxNote   = 1000
	maxKey    = 200
)

// NewEntry is an entry as it is sent.
type NewEntry struct {
	Log  string `json:"log" example:"time"`
	Kind string `json:"kind" example:"work_item"`
	ID   string `json:"id" example:"kp_9a10..."`
	// Person is who it is of, the caller when it is left out, and Day the day it
	// was, today when that is.
	Person string `json:"person,omitempty" example:"sam@example.com"`
	Day    string `json:"day,omitempty" example:"2027-01-15"`
	Note   string `json:"note,omitempty"`
	// Values is what the entry holds, by the field's key.
	Values map[string]json.RawMessage `json:"values" swaggertype:"object"`
	// Key names the entry in the system it comes from: a logbook has one entry with
	// a key, however often it is sent.
	Key string `json:"key,omitempty" example:"timesheet-1042"`
}

// Added is what became of the entries sent: the ones that were recorded, and
// those that were there already.
type Added struct {
	Entries  []Entry `json:"entries"`
	Existing []Entry `json:"existing"`
}

// draft is an entry that was checked.
type draft struct {
	id     string
	log    *logdef.Log
	place  *Place
	person string
	day    string
	note   string
	key    string
	values []attribute.Entry
}

// same is what two entries that may be the same one have in common.
func (d *draft) same() string {
	return strings.Join([]string{d.log.ID, d.place.ID, d.person, d.day}, "\x00")
}

// Add records entries, all of them or, when one is refused, none. An entry equal
// to one there is, on the same item, by the same person and day and with the
// same values, is answered with that one unless again is set; so is one whose
// key the logbook has.
func (s *Service) Add(ctx context.Context, actor project.Actor, sent []NewEntry, again bool) (*Added, error) {
	if len(sent) == 0 || len(sent) > MaxAtOnce {
		return nil, refused("send 1 to %d entries at once", MaxAtOnce)
	}
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	drafts, err := s.drafts(ctx, r, sent)
	if err != nil {
		return nil, err
	}
	made, there := []string{}, []string{}
	err = s.within(ctx, func(tx *sql.Tx) error {
		w := &adding{s: s, tx: tx, by: actor.Email, r: r, again: again}
		if err := w.all(ctx, drafts); err != nil {
			return err
		}
		made, there = w.made, w.there
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &Added{}
	if out.Entries, err = s.byID(ctx, r, made); err != nil {
		return nil, err
	}
	if out.Existing, err = s.byID(ctx, r, there); err != nil {
		return nil, err
	}
	if len(made) > 0 {
		s.record(ctx, actor, "log_add", map[string]any{"entry_ids": made, "logs": logsOf(drafts), "fields_set": fieldsOf(sent)})
	}
	return out, nil
}

func logsOf(drafts []*draft) []string {
	out := make([]string, 0, len(drafts))
	for _, d := range drafts {
		out = append(out, d.log.Key)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// fieldsOf is the fields some entries fill in, by key: what the audit log keeps
// of what they hold.
func fieldsOf(sent []NewEntry) []string {
	keys := map[string]bool{}
	for _, e := range sent {
		for k := range e.Values {
			keys[k] = true
		}
	}
	return slices.Sorted(maps.Keys(keys))
}

// byID is entries in the order of their ids.
func (s *Service) byID(ctx context.Context, r *Reader, ids []string) ([]Entry, error) {
	if len(ids) == 0 {
		return []Entry{}, nil
	}
	k := r.Keep(Filter{})
	k.Where("e.id = ANY(", pq.Array(ids), ")")
	list, err := s.Entries(ctx, r, k, "")
	slices.SortFunc(list, func(a, b Entry) int { return cmp.Compare(slices.Index(ids, a.ID), slices.Index(ids, b.ID)) })
	return list, err
}

// drafts checks what is sent, and refuses all of it for the first that is not
// right.
func (s *Service) drafts(ctx context.Context, r *Reader, sent []NewEntry) ([]*draft, error) {
	ids := make([]string, 0, len(sent))
	for _, n := range sent {
		ids = append(ids, n.ID)
	}
	places, err := r.places(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	c := &checking{service: s, r: r, on: map[string]map[string]map[string]bool{}, team: map[[2]string]bool{}}
	out := make([]*draft, 0, len(sent))
	for i, n := range sent {
		d, err := c.draft(ctx, places[n.ID], n)
		if err != nil {
			return nil, atEntry(err, i)
		}
		out = append(out, d)
	}
	return out, nil
}

// atEntry says which of the entries sent a refusal is about.
func atEntry(err error, i int) error {
	if no, ok := errors.AsType[*RefusedError](err); ok {
		return &RefusedError{Msg: no.Msg, Field: no.Field, Entry: i}
	}
	return err
}

// checking is the checks of one request's entries, with what they read once.
type checking struct {
	service *Service
	r       *Reader
	on      map[string]map[string]map[string]bool
	team    map[[2]string]bool
}

// errNoPlace refuses what is not there and what the caller does not open alike.
const errNoPlace = "there is no project, epic or work item by that id that you can open"

func (c *checking) draft(ctx context.Context, p *Place, n NewEntry) (*draft, error) {
	if p == nil || (n.Kind != "" && n.Kind != p.Kind) {
		return nil, refused(errNoPlace)
	}
	l, err := c.r.Log(n.Log)
	if err != nil {
		return nil, err
	}
	d := &draft{log: l, place: p, person: c.r.Actor.Email, note: strings.TrimSpace(n.Note), key: strings.TrimSpace(n.Key)}
	if err := c.mayRecord(ctx, l, p); err != nil {
		return nil, err
	}
	if n.Person != "" {
		d.person = strings.ToLower(strings.TrimSpace(n.Person))
	}
	if err := c.person(ctx, d); err != nil {
		return nil, err
	}
	if d.day, err = c.day(n.Day); err != nil {
		return nil, err
	}
	if err := c.text(ctx, d); err != nil {
		return nil, err
	}
	d.values, err = c.values(ctx, d, n.Values, nil)
	return d, err
}

// mayRecord refuses an entry where the logbook takes none.
func (c *checking) mayRecord(ctx context.Context, l *logdef.Log, p *Place) error {
	if !c.r.Writes(p.Project) {
		return notAllowed("you read " + c.r.Name(p.Project) + " as a Viewer, and a Member records in it")
	}
	if p.Archived {
		return refused("%s is archived, so it takes no entries; a Lead restores it first", p.name())
	}
	if c.on[p.Project] == nil {
		on, err := c.service.Logs.Where(ctx, c.r.Logs, []string{p.Project})
		if err != nil {
			return err
		}
		c.on[p.Project] = on
	}
	if !c.on[p.Project][l.ID][p.Project] {
		return refused("%s is not turned on for this project", l.Label)
	}
	if !slices.Contains(l.On, p.Kind) {
		words := make([]string, 0, len(l.On))
		for _, k := range l.On {
			words = append(words, attribute.KindWord(k))
		}
		return refused("%s is recorded on %s", l.Label, strings.Join(words, ", "))
	}
	return nil
}

// person refuses an entry for somebody else where the caller records only their
// own, and for someone who does not open the project.
func (c *checking) person(ctx context.Context, d *draft) error {
	in := d.place.Project
	if d.person == c.r.Actor.Email {
		return nil
	}
	if !c.r.forOthers(d.log, in) {
		return notAllowed("in " + d.log.Label + " you record your own entries, and a Lead records for others")
	}
	key := [2]string{in, d.person}
	on, asked := c.team[key]
	if !asked {
		on = c.service.Team != nil && c.service.Team(ctx, in, d.person)
		c.team[key] = on
	}
	if !on {
		return refused("the person is somebody who can open the project, by their email address")
	}
	return nil
}

// earliest is the first day an entry can be of.
const earliest = "1970-01-01"

// ahead is how far a day can begin before the deployment's own does.
const ahead = 24 * time.Hour

func (c *checking) day(sent string) (string, error) {
	today := c.service.thisDay()
	day, err := Day("the day", strings.TrimSpace(sent))
	if err != nil {
		return "", err
	}
	if day == "" {
		return today, nil
	}
	if day < earliest || !c.service.past(day) {
		return "", refused("the day is today or one before it")
	}
	return day, nil
}

// past reports whether a day is not after today. It may be tomorrow already
// where the person is.
func (s *Service) past(day string) bool { return date(day).Sub(date(s.thisDay())) <= ahead }

// text checks the note and the key.
func (c *checking) text(ctx context.Context, d *draft) error {
	if len([]rune(d.note)) > maxNote {
		return refused("a note is at most %d characters", maxNote)
	}
	if len([]rune(d.key)) > maxKey {
		return refused("a key is at most %d characters", maxKey)
	}
	found, err := c.service.Secrets.Scan(ctx, []secretscan.Field{{Name: "the note", Value: d.note}, {Name: "the key", Value: d.key}})
	if err != nil {
		return fmt.Errorf("check the note for credentials: %w", err)
	}
	if len(found) > 0 {
		return refused("%s holds %s; an entry is not a place for a credential", found[0].Field, found[0].Kind)
	}
	return nil
}

// values is what an entry holds once what is sent is set on what it held. A
// field sent empty is cleared and one left out is kept.
func (c *checking) values(ctx context.Context, d *draft, sent map[string]json.RawMessage, held []attribute.Entry) ([]attribute.Entry, error) {
	for key := range sent {
		if f := d.log.Field(key); f == nil || !c.r.sees(f, d.place.Project) {
			return nil, atField(refused("%s has no field by that name", d.log.Label), key)
		}
	}
	out := []attribute.Entry{}
	for i := range d.log.Fields {
		f := &d.log.Fields[i]
		kept, err := c.value(ctx, f, sent, held)
		if err != nil {
			return nil, atField(err, f.Key)
		}
		if len(kept) == 0 && f.Required && !f.Retired && c.r.sees(f, d.place.Project) {
			return nil, atField(refused("%s is required", f.Label), f.Key)
		}
		out = append(out, kept...)
	}
	return out, nil
}

// value is what an entry holds for one field: what is sent, or what it held.
func (c *checking) value(ctx context.Context, f *attribute.Attribute, sent map[string]json.RawMessage, held []attribute.Entry) ([]attribute.Entry, error) {
	kept := slices.DeleteFunc(slices.Clone(held), func(e attribute.Entry) bool { return e.AttributeID != f.ID })
	raw, ok := sent[f.Key]
	if !ok {
		return kept, nil
	}
	if f.Retired {
		return nil, refused("%s is no longer in use", f.Label)
	}
	return c.service.Fields.Read(ctx, f, raw, kept)
}

// atField says which field a refusal is about.
func atField(err error, field string) error {
	if no, ok := errors.AsType[*RefusedError](err); ok {
		return &RefusedError{Msg: no.Msg, Entry: no.Entry, Field: field}
	}
	if of, ok := errors.AsType[*attribute.RefusedError](err); ok {
		return &RefusedError{Msg: of.Msg, Entry: -1, Field: field}
	}
	return err
}

func (s *Service) within(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	if err := producedby.InTx(ctx, tx); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// errMoved refuses entries whose item went elsewhere, was archived or was
// deleted since they were checked.
var errMoved = refused("the item was changed while this was being saved; try again")

// steady holds the items of drafts as they were checked until tx ends.
func (r *Reader) steady(ctx context.Context, tx *sql.Tx, drafts []*draft) error {
	ids := make([]string, 0, len(drafts))
	for _, d := range drafts {
		ids = append(ids, d.place.ID)
	}
	if err := hold(ctx, tx, ids); err != nil {
		return err
	}
	now, err := r.places(ctx, tx, ids)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if p := now[d.place.ID]; p == nil || p.Project != d.place.Project || p.Archived != d.place.Archived {
			return errMoved
		}
	}
	return nil
}

// adding writes the entries of one request in tx.
type adding struct {
	s           *Service
	tx          *sql.Tx
	by          string
	r           *Reader
	again       bool
	days        closeddays.Closes
	made, there []string
}

func (w *adding) all(ctx context.Context, drafts []*draft) error {
	err := w.r.steady(ctx, w.tx, drafts)
	if err != nil {
		return err
	}
	if w.days, err = heldDays(ctx, w.tx, drafts); err != nil {
		return err
	}
	if err := w.alone(ctx, drafts); err != nil {
		return err
	}
	// Keys are written in one order, so two imports of the same entries wait for
	// each other rather than each for the other.
	ordered := slices.Clone(drafts)
	slices.SortStableFunc(ordered, func(a, b *draft) int {
		return cmp.Or(cmp.Compare(a.log.ID, b.log.ID), cmp.Compare(a.key, b.key))
	})
	was := make(map[*draft]string, len(drafts))
	for _, d := range ordered {
		id, err := w.one(ctx, d)
		if err != nil {
			return atEntry(err, slices.Index(drafts, d))
		}
		was[d] = id
	}
	for _, d := range drafts {
		if id := was[d]; id != "" {
			w.there = append(w.there, id)
		} else {
			w.made = append(w.made, d.id)
		}
	}
	slices.Sort(w.there)
	w.there = slices.Compact(w.there)
	return nil
}

// alone makes two requests with entries that may be the same follow each other,
// on whichever replica they came to.
func (w *adding) alone(ctx context.Context, drafts []*draft) error {
	if w.again {
		return nil
	}
	keys := make([]string, 0, len(drafts))
	for _, d := range drafts {
		if d.key == "" {
			keys = append(keys, d.same())
		}
	}
	slices.Sort(keys)
	for _, k := range slices.Compact(keys) {
		// A zero byte is not in a text of the database.
		if _, err := w.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('log_entry:' || $1, 0))`, strings.ReplaceAll(k, "\x00", "|")); err != nil {
			return fmt.Errorf("hold the entries of the day: %w", err)
		}
	}
	return nil
}

// one records an entry, or answers the id of the one there is already.
func (w *adding) one(ctx context.Context, d *draft) (there string, err error) {
	if d.key == "" && !w.again {
		if there, err = equal(ctx, w.tx, d); err != nil || there != "" {
			return there, err
		}
	}
	if c := w.days.Covers(d.place.Project, d.log.ID, d.day); c != nil {
		return w.late(ctx, d, c)
	}
	d.id = newID()
	res, err := w.tx.ExecContext(ctx, insertSQL, d.id, d.log.ID, d.place.Kind, d.place.ID, d.person, d.day, d.note,
		sql.NullString{String: d.key, Valid: d.key != ""}, w.by, producedby.ByAgent(ctx))
	if err != nil {
		return "", writing(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return "", fmt.Errorf("record the entry: %w", err)
		}
		return w.keyed(ctx, d)
	}
	if err := writeValues(ctx, w.tx, d.id, w.by, d.values); err != nil {
		return "", err
	}
	now, err := json.Marshal(w.s.held(ctx, d))
	if err != nil {
		return "", fmt.Errorf("say what the entry holds: %w", err)
	}
	return "", projectevent.Write(ctx, w.tx, event(projectevent.LogEntryAdded, w.by, &told{entry: d.id, log: d.log.ID, on: d.place, now: now}))
}

// late is the entry that a draft of a closed day is already, or a refusal: an
// import that is sent again is answered as before.
func (w *adding) late(ctx context.Context, d *draft, c *closeddays.Close) (there string, err error) {
	if d.key != "" {
		err = w.tx.QueryRowContext(ctx, `SELECT id FROM project_log_entries WHERE log_id = $1 AND import_key = $2`, d.log.ID, d.key).Scan(&there)
	}
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("read the entry with the key: %w", err)
	case there != "":
		return w.keyed(ctx, d)
	}
	return "", w.s.closedDay(ctx, d.log, c)
}

func newID() string { return "ent_" + strings.ToLower(rand.Text()) }

const insertSQL = `
	INSERT INTO project_log_entries (id, log_id, item_kind, item_id, person, day, note, import_key, recorded_by, by_agent)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	ON CONFLICT (log_id, import_key) WHERE import_key IS NOT NULL DO NOTHING`

// keyed is the entry that has a draft's key, for a caller who reads it. The
// insert waited for whoever was writing it.
func (w *adding) keyed(ctx context.Context, d *draft) (string, error) {
	k := w.r.Keep(Filter{Log: d.log})
	k.Where("e.import_key = ", d.key, "")
	var id string
	err := w.tx.QueryRowContext(ctx, `SELECT e.id`+k.Rows(), k.Args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", refused("the key is in use already, for an entry you cannot open")
	}
	if err != nil {
		return "", fmt.Errorf("read the entry with the key: %w", err)
	}
	return id, nil
}

// equalSQL is the entries of one logbook, item, person and day, with what each
// holds.
const equalSQL = `
	SELECT e.id, COALESCE(v.attribute_id, ''), COALESCE(v.text_value, ''), COALESCE(v.number_value::text, ''), COALESCE(v.currency, '')
	  FROM project_log_entries e LEFT JOIN item_attribute_values v ON v.item_kind = 'log_entry' AND v.item_id = e.id
	 WHERE e.log_id = $1 AND e.item_id = $2 AND e.person = $3 AND e.day = $4::date
	 ORDER BY e.created_at, e.id, v.attribute_id`

// equal is the first entry that holds what a draft does, "" for none.
func equal(ctx context.Context, tx *sql.Tx, d *draft) (string, error) {
	order := []string{}
	holds := map[string][]string{}
	err := Reading{tx, "the entries of the day"}.Each(ctx, equalSQL, func(scan scanner) error {
		var id, field, text, number, currency string
		err := scan(&id, &field, &text, &number, &currency)
		if _, seen := holds[id]; !seen {
			order, holds[id] = append(order, id), []string{}
		}
		if field != "" {
			holds[id] = append(holds[id], valueKey(field, text, number, currency))
		}
		return err
	}, d.log.ID, d.place.ID, d.person, d.day)
	if err != nil {
		return "", err
	}
	want := make([]string, 0, len(d.values))
	for _, v := range d.values {
		want = append(want, valueKey(v.AttributeID, v.Text, v.Number, v.Currency))
	}
	slices.Sort(want)
	for _, id := range order {
		slices.Sort(holds[id])
		if slices.Equal(holds[id], want) {
			return id, nil
		}
	}
	return "", nil
}

func valueKey(field, text, number, currency string) string {
	if number != "" {
		number = logview.Decimal(rat(number))
	}
	return strings.Join([]string{field, text, number, currency}, "\x00")
}

// writeValues writes what an entry holds. Neither a search nor a match by value
// finds them.
func writeValues(ctx context.Context, tx *sql.Tx, id, by string, values []attribute.Entry) error {
	for _, v := range values {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, number_value, currency, display, label, set_by)
			VALUES ($1, 'log_entry', $2, $3, 0, $4, $5, $6, $7, $8, $9)`,
			attribute.NewValueID(), id, v.AttributeID, v.Text, sql.NullString{String: v.Number, Valid: v.Number != ""}, v.Currency, v.Display, v.Label, by); err != nil {
			return writing(err)
		}
	}
	return nil
}

// writing is what failed about an entry: a logbook or a field that was deleted
// meanwhile is said as such.
func writing(err error) error {
	if attrstore.Gone(err) {
		return refused("the logbook was changed while this was being saved; try again")
	}
	return fmt.Errorf("record the entry: %w", err)
}

// told is a change of an entry: which one, of which logbook, on what, and what it
// held and holds, a Held each.
type told struct {
	entry, log string
	on         *Place
	was, now   []byte
}

// event is a change of an entry in the history of its project. It names the
// entry, the item and the logbook; what it held and holds reach the automations
// that run for it and not the history.
func event(action, by string, t *told) projectevent.Event {
	return projectevent.Event{
		Project: t.on.Project, Action: action, Actor: by, SubjectKind: projectevent.SubjectLogEntry, SubjectID: t.entry, From: t.on.page(), To: t.log,
		Before: string(t.was), After: string(t.now),
	}
}
