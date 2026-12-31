package worklog

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/closeddays"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
)

// ProjectLog is a logbook as a project's settings show it.
type ProjectLog struct {
	Log          string   `json:"log" example:"time"`
	Label        string   `json:"label" example:"Time"`
	Description  string   `json:"description"`
	On           []string `json:"on"`
	EveryProject bool     `json:"every_project"`
	IsOn         bool     `json:"is_on"`
	// Closed is up to which day it is closed in the project, nil for none.
	Closed *ClosedDays `json:"closed,omitempty"`
}

// InProject is every logbook and whether it is on in a project the actor opens.
func (s *Service) InProject(ctx context.Context, actor project.Actor, id string) ([]ProjectLog, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.Opens(id) {
		return nil, ErrNotFound
	}
	return s.switches(ctx, r.Logs, id)
}

// switches is every one of logbooks, whether it is on in a project and up to which
// day it is closed there.
func (s *Service) switches(ctx context.Context, logs []logdef.Log, id string) ([]ProjectLog, error) {
	on, err := s.Logs.Where(ctx, logs, []string{id})
	if err != nil {
		return nil, err
	}
	closed, err := s.closedLogs(ctx, logs, id)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectLog, 0, len(logs))
	for _, l := range logs {
		shown := ProjectLog{Log: l.Key, Label: l.Label, Description: l.Description, On: l.On, EveryProject: l.EveryProject, IsOn: on[l.ID][id]}
		if c, ok := closed[l.Key]; ok {
			shown.Closed = &c
		}
		out = append(out, shown)
	}
	return out, nil
}

// Turn turns a logbook on or off for a project and the ones below it that do not
// say otherwise. Its Lead does. Turned off, a logbook takes no more entries, and the
// ones it has stay and count.
func (s *Service) Turn(ctx context.Context, actor project.Actor, id, key string, on bool) ([]ProjectLog, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.Opens(id) {
		return nil, ErrNotFound
	}
	if !r.Leads(id) {
		return nil, notAllowed("a Lead of this project turns its logbooks on or off")
	}
	l, err := r.Log(key)
	if err != nil {
		return nil, err
	}
	was, err := s.Logs.Where(ctx, r.Logs, []string{id})
	if err != nil {
		return nil, err
	}
	if was[l.ID][id] != on {
		if err := s.Logs.Turn(ctx, actor.Email, id, l, on); err != nil {
			return nil, err
		}
		s.record(ctx, actor, "turn_log", map[string]any{"project": id, detailLog: l.Key, "on": on})
	}
	return s.switches(ctx, r.Logs, id)
}

// ClosedDays is up to which day a logbook is closed on a project, that day too, and
// who closed it (#3737).
type ClosedDays struct {
	UpTo string    `json:"up_to" example:"2027-01-31"`
	By   Person    `json:"by"`
	At   time.Time `json:"at"`
}

// stillOpen refuses the drafts of a closed day. Its items are held already.
func (s *Service) stillOpen(ctx context.Context, tx *sql.Tx, drafts ...*draft) error {
	days, err := heldDays(ctx, tx, drafts)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if c := days.Covers(d.place.Project, d.log.ID, d.day); c != nil {
			return s.closedDay(ctx, d.log, c)
		}
	}
	return nil
}

// heldDays is what is closed for some drafts until tx ends.
func heldDays(ctx context.Context, tx *sql.Tx, drafts []*draft) (closeddays.Closes, error) {
	logs, in := make([]string, 0, len(drafts)), make([]string, 0, len(drafts))
	for _, d := range drafts {
		logs, in = append(logs, d.log.ID), append(in, d.place.Project)
	}
	if err := closeddays.Hold(ctx, tx, logs...); err != nil {
		return nil, err
	}
	return closeddays.Of(ctx, tx, in)
}

// closedDay refuses an entry of a closed day, with who closed it.
func (s *Service) closedDay(ctx context.Context, l *logdef.Log, c *closeddays.Close) error {
	said, err := s.sayClosed(ctx, l, c)
	if err != nil {
		return err
	}
	return refused("%s. An entry of a closed day cannot be added, changed, deleted or restored until a Lead opens the days again", said)
}

func (s *Service) sayClosed(ctx context.Context, l *logdef.Log, c *closeddays.Close) (string, error) {
	names, err := s.names(ctx, []string{c.By})
	return fmt.Sprintf("%s is closed up to %s by %s", l.Label, date(c.UpTo).Format("January 2, 2006"), cmp.Or(names[c.By], c.By)), err
}

// closedLogs is up to which day each logbook is closed on a project, by the logbook's
// key.
func (s *Service) closedLogs(ctx context.Context, logs []logdef.Log, in string) (map[string]ClosedDays, error) {
	of, err := closeddays.Of(ctx, s.DB, []string{in})
	if err != nil || len(of[in]) == 0 {
		return nil, err
	}
	by := make([]string, 0, len(of[in]))
	for _, c := range of[in] {
		by = append(by, c.By)
	}
	names, err := s.names(ctx, by)
	if err != nil {
		return nil, err
	}
	out := map[string]ClosedDays{}
	for _, l := range logs {
		if c, ok := of[in][l.ID]; ok {
			out[l.Key] = ClosedDays{UpTo: c.UpTo, By: Person{Email: c.By, Name: names[c.By]}, At: c.At}
		}
	}
	return out, nil
}

// ClosedUpTo is up to which day a logbook is closed on each of some projects, by
// the project's id: nothing for one where every day is open.
func (s *Service) ClosedUpTo(ctx context.Context, l *logdef.Log, projects []string) (map[string]string, error) {
	of, err := closeddays.Of(ctx, s.DB, projects)
	out := make(map[string]string, len(of))
	for in, by := range of {
		if c, ok := by[l.ID]; ok {
			out[in] = c.UpTo
		}
	}
	return out, err
}

// Closing is what a close covers, as the one who closes sees it before.
type Closing struct {
	Entries int              `json:"entries" example:"42"`
	Totals  []logview.Amount `json:"totals"`
	// More is set when there are entries in sub-projects that they cannot open.
	// How many there are is not said.
	More bool `json:"more"`
}

// errLeadCloses is for whoever is not a Lead of the project.
var errLeadCloses = notAllowed("a Lead of this project closes and opens the days of its logbooks")

// leading is a Lead of a project with one of its logbooks, whose days they close
// and open there.
type leading struct {
	*Reader
	log     *logdef.Log
	project string
}

// leadOn is a project's Lead with one of the logbooks. It refuses anyone else.
func (s *Service) leadOn(ctx context.Context, actor project.Actor, id, key string) (*leading, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.Opens(id) {
		return nil, ErrNotFound
	}
	if !r.Leads(id) {
		return nil, errLeadCloses
	}
	l, err := r.Log(key)
	if err != nil {
		return nil, err
	}
	return &leading{r, l, id}, nil
}

// closingDay checks the day a logbook is closed up to.
func (s *Service) closingDay(sent string) (string, error) {
	day, err := Day("up_to", strings.TrimSpace(sent))
	if err != nil {
		return "", err
	}
	if day == "" {
		return "", refused("name the last day to close, as up_to")
	}
	if !s.past(day) {
		return "", refused("the last day to close is today or one before it")
	}
	return day, nil
}

// belowSQL is a project and everything below it.
const belowSQL = `
	WITH RECURSIVE below(id, depth) AS (
	    SELECT $1::text, 0
	    UNION ALL
	    SELECT p.id, below.depth + 1 FROM projects p JOIN below ON p.parent_id = below.id WHERE below.depth < 16)
	SELECT DISTINCT id FROM below`

// covered is the entries a close up to a day covers: the ones the Lead reads, and
// as more the ones they do not.
func (w *leading) covered(ctx context.Context, db querier, day string) (mine, more Kept, err error) {
	var opened, others []string
	err = Reading{db, "the projects below"}.Each(ctx, belowSQL, func(scan scanner) error {
		var p string
		err := scan(&p)
		if w.Opens(p) {
			opened = append(opened, p)
		} else {
			others = append(others, p)
		}
		return err
	}, w.project)
	in := func(projects []string) Kept {
		return (&Reader{Actor: w.Actor, Logs: w.Logs, opens: w.opens, ids: projects}).Keep(Filter{Log: w.log, To: day})
	}
	return in(opened), in(others), err
}

func countSQL(k Kept) string { return `SELECT COUNT(*)` + k.Rows() }

// anySQL is whether anything is kept.
func anySQL(k Kept) string { return `SELECT EXISTS (SELECT 1` + k.Rows() + `)` }

// Closing is what closing a logbook on a project up to a day would cover. Its Lead
// asks.
func (s *Service) Closing(ctx context.Context, actor project.Actor, id, key, upTo string) (*Closing, error) {
	w, err := s.leadOn(ctx, actor, id, key)
	if err != nil {
		return nil, err
	}
	day, err := s.closingDay(upTo)
	if err != nil {
		return nil, err
	}
	mine, more, err := w.covered(ctx, s.DB, day)
	if err != nil {
		return nil, err
	}
	out := &Closing{Totals: []logview.Amount{}}
	if err := s.DB.QueryRowContext(ctx, anySQL(more), more.Args...).Scan(&out.More); err != nil {
		return nil, fmt.Errorf("read what a close covers: %w", err)
	}
	by, err := s.tally(ctx, w.Reader, mine, keyAll)
	if err != nil {
		return nil, err
	}
	for _, of := range s.sums(ctx, w.Reader, by[""]) {
		out.Entries, out.Totals = of.Count, of.Totals
	}
	return out, nil
}

// Close is a request to close a logbook on a project.
type Close struct {
	// UpTo is the last day that is closed.
	UpTo string `json:"up_to" example:"2027-01-31"`
	// Expected is how many entries the caller was told it covers. With another
	// number by now nothing is closed.
	Expected *int `json:"expected" example:"42"`
}

// RecountedError refuses a close that covers another number of entries than the
// caller was told.
type RecountedError struct{ Entries int }

func (e *RecountedError) Error() string {
	n := fmt.Sprintf("there are %d entries", e.Entries)
	if e.Entries == 1 {
		n = "there is 1 entry"
	}
	return n + " up to that day now, so nothing was closed. Look at the total again, then close the days"
}

// Close closes a logbook on a project and everything below it up to a day. Its Lead
// does.
func (s *Service) Close(ctx context.Context, actor project.Actor, id, key string, in Close) ([]ProjectLog, error) {
	w, err := s.leadOn(ctx, actor, id, key)
	if err != nil {
		return nil, err
	}
	day, err := s.closingDay(in.UpTo)
	if err != nil {
		return nil, err
	}
	if in.Expected == nil {
		return nil, refused("send as expected how many entries there are up to that day, as they were shown before")
	}
	done := false
	err = s.within(ctx, func(tx *sql.Tx) error {
		if err := closeddays.HoldToChange(ctx, tx, w.log.ID); err != nil {
			return err
		}
		done, err = s.closeIn(ctx, tx, w, day, *in.Expected)
		return err
	})
	if err != nil {
		return nil, err
	}
	if done {
		s.record(ctx, actor, "close_log", map[string]any{"project": id, detailLog: w.log.Key, "up_to": day})
	}
	return s.switches(ctx, w.Logs, id)
}

// closeIn closes the days under the lock, and reports whether they were not
// closed so before.
func (s *Service) closeIn(ctx context.Context, tx *sql.Tx, w *leading, day string, expected int) (bool, error) {
	of, err := closeddays.Of(ctx, tx, []string{w.project})
	if err != nil {
		return false, err
	}
	was := of[w.project][w.log.ID]
	switch {
	case was.Above && day <= was.UpTo:
		said, err := s.sayClosed(ctx, w.log, &was)
		if err != nil {
			return false, err
		}
		return false, refused("%s already, with a project above this one", said)
	case day == was.UpTo:
		return false, nil
	}
	mine, _, err := w.covered(ctx, tx, day)
	if err != nil {
		return false, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, countSQL(mine), mine.Args...).Scan(&n); err != nil {
		return false, fmt.Errorf("count what a close covers: %w", err)
	}
	if n != expected {
		return false, &RecountedError{Entries: n}
	}
	if err := closeddays.Set(ctx, tx, w.project, w.log.ID, closeddays.Close{UpTo: day, By: w.Actor.Email}); err != nil {
		return false, writing(err)
	}
	return true, projectevent.Write(ctx, tx, w.event(projectevent.LogClosed, was.UpTo, day))
}

// event is a close or an opening in the project's history. The logbook is a group
// of attributes there, as where it is turned on.
func (w *leading) event(action, from, to string) projectevent.Event {
	return projectevent.Event{
		Project: w.project, Actor: w.Actor.Email, Action: action, SubjectKind: projectevent.SubjectGroup, SubjectID: w.log.ID, From: from, To: to,
	}
}

// Open opens every day of a logbook on a project again. Its Lead does. What a
// project above closed stays closed: a Lead of that one opens it.
func (s *Service) Open(ctx context.Context, actor project.Actor, id, key string) ([]ProjectLog, error) {
	w, err := s.leadOn(ctx, actor, id, key)
	if err != nil {
		return nil, err
	}
	was := ""
	err = s.within(ctx, func(tx *sql.Tx) error {
		if err := closeddays.HoldToChange(ctx, tx, w.log.ID); err != nil {
			return err
		}
		was, err = s.openIn(ctx, tx, w)
		return err
	})
	if err != nil {
		return nil, err
	}
	if was != "" {
		s.record(ctx, actor, "open_log", map[string]any{"project": id, detailLog: w.log.Key, "up_to": was})
	}
	return s.switches(ctx, w.Logs, id)
}

// openIn opens the days under the lock, and answers up to which one the project
// had closed them, "" when it had not.
func (s *Service) openIn(ctx context.Context, tx *sql.Tx, w *leading) (was string, err error) {
	if was, err = closeddays.Clear(ctx, tx, w.project, w.log.ID); err != nil {
		return "", err
	}
	if was != "" {
		return was, projectevent.Write(ctx, tx, w.event(projectevent.LogOpened, was, ""))
	}
	of, err := closeddays.Of(ctx, tx, []string{w.project})
	if err != nil {
		return "", err
	}
	if c, ok := of[w.project][w.log.ID]; ok {
		said, err := s.sayClosed(ctx, w.log, &c)
		if err != nil {
			return "", err
		}
		return "", refused("%s, with a project above this one: a Lead of that project opens it", said)
	}
	return "", nil
}

// closedEntries marks the entries of a closed day, which nobody changes.
func closedEntries(ctx context.Context, db querier, list []Entry) error {
	in := []string{}
	for i := range list {
		if p := list[i].place.Project; !slices.Contains(in, p) {
			in = append(in, p)
		}
	}
	days, err := closeddays.Of(ctx, db, in)
	for i := range list {
		e := &list[i]
		if e.def == nil {
			continue
		}
		if e.closing = days.Covers(e.place.Project, e.def.ID, e.Day); e.closing != nil {
			e.Closed, e.CanChange = true, false
		}
	}
	return err
}
