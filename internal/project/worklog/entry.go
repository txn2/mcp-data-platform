package worklog

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/closeddays"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Entry is one entry as its reader sees it.
type Entry struct {
	ID       string  `json:"id" example:"ent_91b2..."`
	Log      string  `json:"log" example:"time"`
	LogLabel string  `json:"log_label" example:"Time"`
	On       On      `json:"on"`
	Person   Person  `json:"person"`
	Day      string  `json:"day" example:"2027-01-15"`
	Note     string  `json:"note"`
	Values   []Value `json:"values"`
	// By is who recorded it, and ByAgent that their assistant did.
	By        Person    `json:"by"`
	ByAgent   bool      `json:"by_agent"`
	Version   int       `json:"version" example:"1"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// CanChange is a reader who may change and delete it: the person it is of,
	// or a Lead, and nobody on an archived work item or on a closed day.
	CanChange bool `json:"can_change"`
	Archived  bool `json:"archived,omitempty"`
	// Closed is an entry of a day that is closed on its project.
	Closed bool `json:"closed,omitempty"`

	def     *logdef.Log
	place   *Place
	held    []attribute.Entry
	closing *closeddays.Close
}

// Person is somebody by address, with their name where one is known.
type Person struct {
	Email string `json:"email" example:"sam@example.com"`
	Name  string `json:"name" example:"Sam Ortiz"`
}

// Value is what an entry holds for one field.
type Value struct {
	Field string `json:"field" example:"hours"`
	Label string `json:"label" example:"Hours"`
	Type  string `json:"type" example:"duration"`
	Value any    `json:"value" swaggertype:"string" example:"1h 30m"`
	Text  string `json:"text" example:"1h 30m"`
	// Number is the value of a type that adds up as a number, for a file.
	Number float64 `json:"-"`
}

// Page is some of the entries a filter keeps, how many there are and what they
// add up to.
type Page struct {
	Entries []Entry          `json:"entries"`
	Total   int              `json:"total" example:"42"`
	Totals  []logview.Logged `json:"totals"`
}

// The number of entries a page has: MaxPage at most, and usualPage when the
// caller names none.
const (
	MaxPage   = 1000
	usualPage = 50
)

// Part is which of a list's entries are read.
type Part struct{ Offset, Limit int }

// Size is how many a page has.
func (p Part) Size() int {
	if p.Limit <= 0 {
		return usualPage
	}
	return min(p.Limit, MaxPage)
}

func (p Part) sql(k Kept) string {
	return " LIMIT " + k.Arg(p.Size()) + " OFFSET " + k.Arg(max(p.Offset, 0))
}

// entriesSQL reads the entries a statement keeps, as they are read with what
// each is on. tail is the order and the limit.
func entriesSQL(k Kept, tail string) string {
	return `
	SELECT e.id, e.log_id, e.item_kind, e.item_id, ` + ProjectOf + `, COALESCE(w.epic_id, ''), COALESCE(w.archived_at IS NOT NULL, FALSE),
	       COALESCE((SELECT pr.work_key FROM projects pr WHERE pr.id = w.project_id), ''), COALESCE(w.number, 0),
	       COALESCE((SELECT pg.title FROM portal_knowledge_pages pg WHERE pg.id = w.page_id), ''),
	       e.person, to_char(e.day, 'YYYY-MM-DD'), e.note, e.recorded_by, e.by_agent, e.version, e.created_at, e.updated_at` +
		k.Rows() + tail
}

// newest is the order entries are listed in.
const newest = ` ORDER BY e.day DESC, e.created_at DESC, e.id`

// Wanted is which entries a caller asks for, in the words they ask in.
type Wanted struct {
	// Kind and ID are a project, an epic or a work item, both "" for no matter
	// what, and Under keeps those beneath it too.
	Kind, ID string
	Under    bool
	Log      string
	// Person is an address, or "me".
	Person   string
	From, To string
}

// Find is the entries an actor asks for, with their totals.
func (s *Service) Find(ctx context.Context, actor project.Actor, in Wanted, part Part) (*Page, error) {
	if err := Days(in.From, in.To); err != nil {
		return nil, err
	}
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	f := Filter{Under: in.Under, Person: strings.ToLower(in.Person), From: in.From, To: in.To}
	if f.Person == "me" {
		f.Person = r.Actor.Email
	}
	if in.Log != "" {
		if f.Log, err = r.Log(in.Log); err != nil {
			return nil, err
		}
	}
	if in.Kind != "" || in.ID != "" {
		if f.On, err = s.Place(ctx, r, in.Kind, in.ID); err != nil {
			return nil, err
		}
	}
	return s.Search(ctx, r, f, part)
}

// Search is the entries of a filter, the newest day first, with their totals.
func (s *Service) Search(ctx context.Context, r *Reader, f Filter, part Part) (*Page, error) {
	totals, err := s.Totals(ctx, r, f)
	if err != nil {
		return nil, err
	}
	out := &Page{Totals: totals}
	for _, t := range totals {
		out.Total += t.Count
	}
	out.Entries, err = s.Page(ctx, r, r.Keep(f), part)
	return out, err
}

// Page is part of the entries a statement keeps, the newest day first.
func (s *Service) Page(ctx context.Context, r *Reader, k Kept, part Part) ([]Entry, error) {
	return s.Entries(ctx, r, k, newest+part.sql(k))
}

// Entries reads the entries a statement keeps, with everything r sees of them.
func (s *Service) Entries(ctx context.Context, r *Reader, k Kept, tail string) ([]Entry, error) {
	return s.entriesIn(ctx, s.DB, r, k, tail)
}

func (s *Service) entriesIn(ctx context.Context, db querier, r *Reader, k Kept, tail string) ([]Entry, error) {
	out := []Entry{}
	err := Reading{db, "the entries"}.Each(ctx, entriesSQL(k, tail), func(scan scanner) error {
		e, err := r.scan(scan)
		out = append(out, e)
		return err
	}, k.Args...)
	if err != nil || len(out) == 0 {
		return out, err
	}
	if err := closedEntries(ctx, db, out); err != nil {
		return nil, err
	}
	return out, s.fill(ctx, db, r, out)
}

func (r *Reader) scan(scan scanner) (Entry, error) {
	var e Entry
	var log, key string
	var number int
	p := &Place{}
	err := scan(&e.ID, &log, &p.Kind, &p.ID, &p.Project, &p.Epic, &p.Archived, &key, &number, &p.Title,
		&e.Person.Email, &e.Day, &e.Note, &e.By.Email, &e.ByAgent, &e.Version, &e.CreatedAt, &e.UpdatedAt)
	if number > 0 {
		p.Reference = workref.New(key, number)
	} else {
		p.Title = r.Name(p.Project)
	}
	e.place, e.def, e.On, e.Archived = p, r.logByID(log), r.on(p), p.Archived
	if e.def != nil {
		e.Log, e.LogLabel = e.def.Key, e.def.Label
	}
	e.CanChange = !p.Archived && (r.Leads(p.Project) || (r.Writes(p.Project) && e.Person.Email == r.Actor.Email))
	return e, err
}

// fill reads the values of entries and the names of their people.
func (s *Service) fill(ctx context.Context, db querier, r *Reader, list []Entry) error {
	ids := make([]string, 0, len(list))
	people := make([]string, 0, len(list))
	for _, e := range list {
		ids = append(ids, e.ID)
		people = append(people, e.Person.Email, e.By.Email)
	}
	values := map[string][]attribute.Entry{}
	if err := (Reading{db, "the values of the entries"}).Each(ctx, attrstore.HeldSQL, func(scan scanner) error {
		v, err := attrstore.Scan(scan)
		values[v.ItemID] = append(values[v.ItemID], v)
		return err
	}, attribute.KindLogEntry, pq.Array(ids)); err != nil {
		return err
	}
	names, err := s.names(ctx, people)
	if err != nil {
		return err
	}
	for i := range list {
		e := &list[i]
		e.held = values[e.ID]
		e.Values = s.values(ctx, r, e)
		e.Person.Name, e.By.Name = names[e.Person.Email], names[e.By.Email]
	}
	return nil
}

// noName is what is shown of a connection its reader does not see.
const noName = "A connection"

// values is what an entry holds as r reads it, in the order of the logbook's
// fields. One that is for Leads only is left out for anyone else.
func (s *Service) values(ctx context.Context, r *Reader, e *Entry) []Value {
	out := []Value{}
	if e.def == nil {
		return out
	}
	for i := range e.def.Fields {
		f := &e.def.Fields[i]
		at := slices.IndexFunc(e.held, func(v attribute.Entry) bool { return v.AttributeID == f.ID })
		if at < 0 || !r.sees(f, e.place.Project) {
			continue
		}
		shown := s.Fields.Show(ctx, attribute.Who(r.Actor), f, e.held[at])
		if shown.Hidden {
			shown.Text = noName
		}
		out = append(out, Value{Field: f.Key, Label: f.Label, Type: f.Type, Value: shown.Value, Text: shown.Text, Number: number(shown.Value, e.held[at].Number)})
	}
	return out
}

// askNames is how many people's names are read at once.
const askNames = 100

func (s *Service) names(ctx context.Context, emails []string) (map[string]string, error) {
	out := map[string]string{}
	if s.Names == nil {
		return out, nil
	}
	slices.Sort(emails)
	for some := range slices.Chunk(slices.Compact(emails), askNames) {
		of, err := s.Names(ctx, some)
		if err != nil {
			return nil, fmt.Errorf("read the names of people: %w", err)
		}
		maps.Copy(out, of)
	}
	return out, nil
}

// PeopleNames is the names of people by address, for a figure about them.
func (s *Service) PeopleNames(ctx context.Context, emails []string) (map[string]string, error) {
	return s.names(ctx, slices.Clone(emails))
}

// one is an entry r reads, ErrNotFound when there is none.
func (s *Service) one(ctx context.Context, db querier, r *Reader, id string) (*Entry, error) {
	k := r.Keep(Filter{})
	k.Where("e.id = ", id, "")
	list, err := s.entriesIn(ctx, db, r, k, "")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || list[0].def == nil {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// Mine is what one person recorded, by day.
type Mine struct {
	Days   []OnDay          `json:"days"`
	Totals []logview.Logged `json:"totals"`
}

// OnDay is one day of a person's entries.
type OnDay struct {
	Day     string           `json:"day" example:"2027-01-15"`
	Totals  []logview.Amount `json:"totals"`
	Entries []Entry          `json:"entries"`
}

// maxDays is the most days a person's own entries are read for at once.
const maxDays = 100

// MyEntries is what the actor recorded from one day to another, the newest day
// first, in the projects they still open.
func (s *Service) MyEntries(ctx context.Context, actor project.Actor, from, to string) (*Mine, error) {
	if err := span(from, to); err != nil {
		return nil, err
	}
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	f := Filter{Person: r.Actor.Email, From: from, To: to}
	out := &Mine{Days: []OnDay{}}
	if out.Totals, err = s.Totals(ctx, r, f); err != nil {
		return nil, err
	}
	by, err := s.tally(ctx, r, r.Keep(f), keyDay)
	if err != nil {
		return nil, err
	}
	list, err := s.Entries(ctx, r, r.Keep(f), newest)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if n := len(out.Days); n == 0 || out.Days[n-1].Day != e.Day {
			day := OnDay{Day: e.Day, Totals: []logview.Amount{}}
			for _, l := range s.sums(ctx, r, by[e.Day]) {
				day.Totals = append(day.Totals, l.Totals...)
			}
			out.Days = append(out.Days, day)
		}
		last := &out.Days[len(out.Days)-1]
		last.Entries = append(last.Entries, e)
	}
	return out, nil
}

// span checks the days a person's own entries are read for: both are named, and
// no more than maxDays apart.
func span(from, to string) error {
	if err := Days(from, to); err != nil {
		return err
	}
	if from == "" || to == "" {
		return refused("name the first and the last day, as from and to")
	}
	if date(to).After(date(from).AddDate(0, 0, maxDays)) {
		return refused("choose at most %d days", maxDays)
	}
	return nil
}

func date(day string) time.Time { t, _ := time.Parse(time.DateOnly, day); return t }

// Filter is which entries are read.
type Filter struct {
	Log *logdef.Log
	// On keeps the entries of one project, epic or work item, and with Under also
	// those of everything beneath it that the reader opens.
	On     *Place
	Under  bool
	Person string
	// From and To are the first and the last day, "" for no end.
	From, To string
}

// Kept is the entries a filter keeps of those a reader reads: a statement of
// them ends in its Rows, over its Args, with e the entry and w the epic or the
// work item it is on.
type Kept struct {
	*worksql.Statement
	// Joins is what a figure needs beside them, one row at most for each entry.
	Joins string
}

// Rows is the entries kept, from FROM on.
func (k Kept) Rows() string { return tables + k.Joins + inOpened + k.And() }

// Keep starts a statement about the entries r reads under f.
func (r *Reader) Keep(f Filter) Kept {
	projects := r.ids
	st := &worksql.Statement{}
	if f.On != nil && f.On.Kind == attribute.KindProject && f.Under {
		projects = r.Under(f.On.ID)
	}
	f.keepPlace(st, st.Arg(pq.Array(projects)))
	if f.Log != nil {
		st.Where("e.log_id = ", f.Log.ID, "")
	}
	if f.Person != "" {
		st.Where("e.person = ", f.Person, "")
	}
	if f.From != "" {
		st.Where("e.day >= ", f.From, "::date")
	}
	if f.To != "" {
		st.Where("e.day <= ", f.To, "::date")
	}
	return Kept{Statement: st}
}

// keepPlace keeps the entries of what f is on, with all the argument that holds
// its projects.
func (f *Filter) keepPlace(st *worksql.Statement, all string) {
	switch {
	case f.On == nil:
	case !f.Under || f.On.Kind == attribute.KindWorkItem:
		st.Where("e.item_id = ", f.On.ID, "")
	case f.On.Kind == attribute.KindEpic:
		id := st.Arg(f.On.ID)
		st.Keep("e.item_id = ANY(ARRAY(SELECT page_id FROM project_work WHERE page_id = " + id + " OR epic_id = " + id + "))")
	default:
		// The ids of the project's work are found first, by index, rather than
		// each entry of every project being looked up.
		st.Keep("e.item_id = ANY(ARRAY(SELECT page_id FROM project_work WHERE project_id = ANY(" + all + ") UNION ALL SELECT unnest(" + all + "::text[])))")
	}
}

// Day is a day as it is written, or a refusal that names what.
func Day(what, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if _, err := time.Parse(time.DateOnly, raw); err != nil {
		return "", refused("%s is a day written YYYY-MM-DD", what)
	}
	return raw, nil
}

// Days checks the first and the last day of a filter.
func Days(from, to string) error {
	if _, err := Day("from", from); err != nil {
		return err
	}
	if _, err := Day("to", to); err != nil {
		return err
	}
	if from != "" && to != "" && from > to {
		return refused("the first day comes after the last")
	}
	return nil
}
