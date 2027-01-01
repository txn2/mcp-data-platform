package timeline

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/span"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// KindWork is a project's epics and work items, which the Timeline page shows
// as a kind of their own (#3322).
const KindWork = change.KindWork

// LineKinds is what a line can be of, in the order the page draws them.
var LineKinds = slices.Insert(slices.Clone(Kinds), 1, KindWork)

const (
	// Automations is who did it where nobody did: a run, or a change without a
	// person.
	Automations = "-"
	// maxLines is the most lines one answer holds, which is what a copy takes.
	maxLines = 2000
	// maxSearched is how many changes of the time asked for a search reads, the
	// newest first.
	maxSearched = 50000
)

// Ask is what the Timeline page asks for.
type Ask struct {
	Project string
	// From is inclusive and To is not. Without one the time is from the first
	// change the reader sees, or to the end of today.
	From, To time.Time
	Kinds    []string
	// What is kinds of change, each as "<kind>:<what>".
	What []string
	// People is who did it, by address, with Automations for nobody.
	People []string
	// Wrong keeps failed runs and what was rolled back.
	Wrong bool
	// AllRuns lists the days on which every run did well. They are counted
	// either way.
	AllRuns            bool
	Text               string
	IncludeSubProjects bool
	Limit              int
	Cursor             string
	Zone               *time.Location
	// Columns is how many pieces of time a table has room for.
	Columns int
}

// Line is one change as a sentence, or one automation's runs of one day.
type Line struct {
	ID   string    `json:"id" example:"p1042"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind" example:"work"`
	What string    `json:"what" example:"due"`
	// Actor is who did it, by address, and Agent whether with an assistant.
	// Automation is the automation that did it, in place of a person.
	Actor      string `json:"actor,omitempty" example:"dana@example.com"`
	Agent      bool   `json:"agent,omitempty"`
	Automation *By    `json:"automation,omitempty"`
	// Said is what the line says after their name.
	Said []Part `json:"said,omitempty"`
	// Note is what was written with it, or how a comment begins (#3735). It is
	// text, to be shown as it is.
	Note     string    `json:"note,omitempty" example:"The map did not open on phones."`
	Pictures []Picture `json:"pictures,omitempty"`
	// Versions is the versions the line stands for, the newest first, and
	// VersionCount how many there are when that is more than are listed.
	Versions     []Version `json:"versions,omitempty"`
	VersionCount int       `json:"version_count,omitempty" example:"1440"`
	// Wrong marks failed runs and what was rolled back.
	Wrong bool `json:"wrong,omitempty"`
	// Whole is a line whose sentence says who did it itself, as a notification's
	// does (#3598).
	Whole       bool   `json:"whole,omitempty"`
	Project     string `json:"project" example:"prj_7c1f"`
	ProjectName string `json:"project_name" example:"Acme website"`
	BeforeLink  bool   `json:"before_link,omitempty"`
	Runs        *Ran   `json:"runs,omitempty"`
}

// Ran is one automation's runs of one day, or of the part of it asked for.
type Ran struct {
	Automation string `json:"automation" example:"scr_1"`
	Name       string `json:"name" example:"Stock alerts"`
	Path       string `json:"path" example:"/portal/automations/scr_1"`
	Day        string `json:"day" example:"2026-12-18"`
	Runs       int    `json:"runs" example:"24"`
	Failed     int    `json:"failed" example:"3"`
	// First is when the first of them started, and FailedFrom and FailedTo when
	// the first and the last failed one did.
	First      time.Time  `json:"first_at"`
	FailedFrom *time.Time `json:"failed_from,omitempty"`
	FailedTo   *time.Time `json:"failed_to,omitempty"`
}

// Sum is how much happened.
type Sum struct {
	Changes    int `json:"changes" example:"31"`
	Runs       int `json:"runs" example:"52"`
	Failed     int `json:"failed" example:"3"`
	RolledBack int `json:"rolled_back" example:"1"`
}

// Lines is one page of the list, newest first.
type Lines struct {
	Lines      []Line `json:"lines"`
	NextCursor string `json:"next_cursor,omitempty"`
	// Total is how many lines the list has, and Sum what they stand for with the
	// runs that are only counted.
	Total int `json:"total" example:"34"`
	Sum   Sum `json:"sum"`
	// QuietRuns is how many runs without a problem are left out of the lines.
	QuietRuns int `json:"quiet_runs" example:"49"`
	Period
	// Searched is there when a search read only the newest changes of the time,
	// and says how many.
	Searched int `json:"searched,omitempty" example:"50000"`
}

// Period is the time an answer is of.
type Period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// RunsKeptDays is how long a run is kept; before that there are none.
	RunsKeptDays int `json:"runs_kept_days" example:"365"`
}

// scope is an Ask made ready: what its reader sees, and the changes a search
// found.
type scope struct {
	Ask
	*view
	base Query
	// found is the changes a search found, the newest first, nil without a search.
	found    []row
	searched int
	// scripts is the automations whose runs are asked for.
	scripts []string
}

// check reads the page's own errors and gives what is left out its usual value.
func (a *Ask) check() error {
	if err := oneOf("kinds", a.Kinds, LineKinds); err != nil {
		return err
	}
	if !a.From.IsZero() && !a.To.IsZero() && !a.From.Before(a.To) {
		return refused("The end date is before the start date.")
	}
	if a.Zone == nil {
		a.Zone = time.UTC
	}
	if a.To.IsZero() {
		a.To = span.EndOf(time.Now().In(a.Zone))
	}
	if a.Limit <= 0 {
		a.Limit = defaultLimit
	}
	a.Limit = min(a.Limit, maxLines)
	for i, p := range a.People {
		a.People[i] = strings.ToLower(strings.TrimSpace(p))
	}
	return nil
}

// sourceKinds is the kinds whose histories hold the asked for ones: the
// project's own holds its work, and what becomes of its pages.
func (a *Ask) sourceKinds() []string {
	out := []string{}
	for _, k := range a.Kinds {
		if (k == KindWork || k == project.KindKnowledgePage) && !slices.Contains(a.Kinds, KindProject) {
			out = append(out, KindProject)
		}
		if k != KindWork {
			out = append(out, k)
		}
	}
	return out
}

// open resolves what actor sees of a, and finds what its search names.
func (s *Service) scope(ctx context.Context, actor project.Actor, a Ask) (*scope, error) {
	if err := a.check(); err != nil {
		return nil, err
	}
	q := Query{Project: a.Project, Kinds: a.sourceKinds(), IncludeSubProjects: a.IncludeSubProjects, To: a.To, Zone: a.Zone}
	if err := q.check(); err != nil {
		return nil, err
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	sc := &scope{Ask: a, view: v, base: q}
	sc.base.From, sc.base.lines = a.From, true
	words := strings.Fields(strings.ToLower(a.Text))
	for _, it := range v.items {
		if it.Kind == project.KindAutomation && holds(v.names[ref(it.Kind, it.Item)].Name, words) {
			sc.scripts = append(sc.scripts, it.Item)
		}
	}
	err = both(ctx, func(ctx context.Context) error { return s.begin(ctx, sc, q) }, func(ctx context.Context) error {
		if len(words) == 0 {
			return nil
		}
		return s.search(ctx, sc, words)
	})
	if err != nil {
		return nil, err
	}
	return sc, nil
}

// begin gives a time without a start the day of the first change its reader sees.
// No statement has it for a condition, since nothing is before it: the search need
// not wait for it, and the planner, which takes a condition on two ends of a time
// for one that few changes meet, is not misled.
func (s *Service) begin(ctx context.Context, sc *scope, q Query) error {
	if !sc.From.IsZero() {
		return nil
	}
	first, err := s.first(ctx, sc.view, &q)
	first = first.In(sc.Zone)
	sc.From = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, sc.Zone)
	return err
}

func holds(text string, words []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

// lineSQL is every change the scope's reader sees in its time, each with the
// line's kind and what it is, and what else it is where it stands for several.
// OFFSET 0 keeps the filters on those out of the reads below it: the planner
// takes them to leave next to nothing, and then reads each table once for every
// change.
func (s *scope) lineSQL(a *change.Args) string {
	return `(SELECT c.*, CASE WHEN c.kind = 'project' AND c.subject IN ('work_item', 'epic', 'log_entry') THEN 'work' WHEN c.subject = 'project_page' THEN 'knowledge_page' ELSE c.kind END AS line, ` + change.WhatSQL + ` AS what, ` + change.AlsoSQL + ` AS also
		FROM (` + s.base.changes(a) + `) c OFFSET 0) l`
}

// wanted is the condition the scope's filters put on lineSQL.
func (s *scope) wanted(a *change.Args) string {
	cond := []string{always}
	list := func(expr, name string, values []string) {
		if len(values) > 0 {
			cond = append(cond, expr+" "+change.Among(a.Add(name, pq.Array(values))+"::text[]"))
		}
	}
	list("l.line", "line_kinds", s.Kinds)
	if len(s.What) > 0 {
		whats := change.Among(a.Add("whats", pq.Array(s.What)) + "::text[]")
		cond = append(cond, "(l.line || ':' || l.what "+whats+" OR (l.also <> '' AND l.line || ':' || l.also "+whats+"))")
	}
	list("COALESCE(NULLIF(lower(l.actor), ''), '"+Automations+"')", "people", s.People)
	if s.Wrong {
		cond = append(cond, "l.action = 'rolled_back'")
	}
	return strings.Join(cond, " AND ")
}

// ran reports whether the scope's filters keep runs.
func (s *scope) ran() bool {
	return len(s.scripts) > 0 && holdsAny(s.Kinds, project.KindAutomation) && holdsAny(s.What, project.KindAutomation+":"+change.WhatRan) &&
		holdsAny(s.People, Automations)
}

// holdsAny reports whether a filter keeps v: one nothing is chosen in does.
func holdsAny(chosen []string, v string) bool { return len(chosen) == 0 || slices.Contains(chosen, v) }

// search finds the changes whose sentence, note or person holds every word, and
// the comments that do, however long. It reads them as the page shows them,
// since a sentence is stored nowhere.
func (s *Service) search(ctx context.Context, sc *scope, words []string) error {
	a, with := statement(sc.view)
	rows, err := s.rows(ctx, with+` SELECT `+change.Columns+`, line, what, versions FROM `+sc.lineSQL(a)+` WHERE `+sc.wanted(a)+` ORDER BY at DESC, key COLLATE "C" DESC LIMIT `+a.Add("searched", maxSearched), a.Values, (*row).lineColumns)
	if err != nil {
		return err
	}
	sc.found = []row{}
	if err := both(ctx, func(ctx context.Context) error { return s.holding(ctx, rows, words) }, func(ctx context.Context) error { return s.facts(ctx, sc.view, rows) }); err != nil {
		return err
	}
	if len(rows) == maxSearched {
		sc.searched = maxSearched
	}
	said := make([][]Part, len(rows))
	people := map[string]string{}
	for n := range rows {
		said[n] = sc.sentence(&rows[n])
		people[strings.ToLower(rows[n].actor)] = ""
		for i := range said[n] {
			said[n][i].Person = strings.ToLower(said[n][i].Person)
			people[said[n][i].Person] = ""
		}
	}
	if err := s.name(ctx, people); err != nil {
		return err
	}
	for n := range rows {
		r := &rows[n]
		who := people[strings.ToLower(r.actor)] + space + r.actor
		if r.agent {
			who += " with an assistant"
		}
		if r.by != nil {
			who = r.by.Name
		}
		if holds(who+space+spoken(said[n], people)+space+r.wrote()+space+r.note, words) {
			sc.found = append(sc.found, *r)
		}
	}
	return nil
}

// name fills in the names behind addresses, as many at once as the directory
// answers.
func (s *Service) name(ctx context.Context, people map[string]string) error {
	if s.Names == nil {
		return nil
	}
	for some := range slices.Chunk(slices.Sorted(maps.Keys(people)), namesAtOnce) {
		found, err := s.Names(ctx, some)
		if err != nil {
			return fmt.Errorf("read names: %w", err)
		}
		maps.Copy(people, found)
	}
	return nil
}

// Lines is one page of what happened, newest first.
func (s *Service) Lines(ctx context.Context, actor project.Actor, a Ask) (*Lines, error) {
	after, err := readCursor(a.Cursor)
	if err != nil {
		return nil, err
	}
	sc, err := s.scope(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	out := &Lines{Lines: []Line{}, Period: s.period(sc), Searched: sc.searched}
	var changes, runs []Line
	var days ranDays
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { changes, err = s.changeLines(gctx, sc, after); return err })
	g.Go(func() (err error) { out.Sum.Changes, out.Sum.RolledBack, err = s.sumChanges(gctx, sc); return err })
	g.Go(func() (err error) { runs, err = s.runLines(gctx, sc, after); return err })
	g.Go(func() (err error) { days, err = s.sumRuns(gctx, sc); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("read the timeline: %w", err)
	}
	out.Sum.Runs, out.Sum.Failed = days.runs, days.failed
	out.Total = out.Sum.Changes + days.days
	if !sc.AllRuns && !sc.Wrong {
		out.QuietRuns, out.Total = days.quiet, out.Total-days.quietDays
	}
	if sc.Wrong {
		out.Sum.Runs, out.Total = days.failed, out.Sum.Changes+days.days-days.quietDays
	}
	out.Lines = slices.Concat(changes, runs)
	slices.SortFunc(out.Lines, func(a, b Line) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(b.ID, a.ID)) })
	if len(out.Lines) > sc.Limit {
		out.Lines = out.Lines[:sc.Limit]
		last := out.Lines[sc.Limit-1]
		out.NextCursor = (&row{at: last.At, key: last.ID}).cursor()
	}
	return out, nil
}

func (s *Service) period(sc *scope) Period {
	return Period{From: sc.From.UTC(), To: sc.To.UTC(), RunsKeptDays: s.RunsKeptDays}
}

// following is the condition a page after another one starts at.
func following(a *change.Args, after place) string {
	if after.Key == "" {
		return always
	}
	return `(at, key COLLATE "C") < (` + a.Add("after_at", after.time()) + `::timestamptz, ` + a.Add("after_key", after.Key) + `::text COLLATE "C")`
}

func (s *scope) linesSQL(after place) (stmt string, values []any) {
	a, with := statement(s.view)
	return with + ` SELECT ` + change.Columns + `, line, what, versions FROM ` + s.lineSQL(a) + ` WHERE ` + s.wanted(a) + ` AND ` + following(a, after) + `
		ORDER BY at DESC, key COLLATE "C" DESC LIMIT ` + a.Add("limit", s.Limit+1) + `::int`, a.Values
}

// pageRows is the changes of one page and the one after it, out of what a search
// found where there was one.
func (s *Service) pageRows(ctx context.Context, sc *scope, after place) ([]row, error) {
	if sc.found == nil {
		stmt, values := sc.linesSQL(after)
		return s.rows(ctx, stmt, values, (*row).lineColumns)
	}
	rest := sc.found
	if after.Key != "" {
		n := slices.IndexFunc(rest, func(r row) bool { return cmp.Or(r.at.Compare(after.time()), strings.Compare(r.key, after.Key)) < 0 })
		if n < 0 {
			return nil, nil
		}
		rest = rest[n:]
	}
	return slices.Clone(rest[:min(len(rest), sc.Limit+1)]), nil
}

func (s *Service) changeLines(ctx context.Context, sc *scope, after place) ([]Line, error) {
	rows, err := s.pageRows(ctx, sc, after)
	if err != nil {
		return nil, err
	}
	if err := s.complete(ctx, sc.view, rows); err != nil {
		return nil, err
	}
	out := make([]Line, 0, len(rows))
	for i := range rows {
		l, err := sc.lineOf(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// lineOf is r as the page shows it.
func (v *view) lineOf(r *row) (Line, error) {
	l := Line{
		ID: r.key, At: r.at, Kind: r.line, What: r.what, Actor: r.actor, Agent: r.agent, Automation: r.by, Said: v.sentence(r), Note: r.wrote(),
		Wrong: r.action == change.RolledBack, Project: r.project, ProjectName: v.projects[r.project], BeforeLink: v.before(r),
	}
	if r.comment != nil {
		l.Pictures = pictures(r.comment.Files)
	}
	var err error
	if l.Versions, err = v.saves(r); err == nil && r.m > len(l.Versions) && len(l.Versions) > 0 {
		l.VersionCount = r.m
	}
	return l, err
}

// wrote is what somebody wrote with r: a note, how a comment begins, the note of
// an entry on the line that says it was recorded, or what a blocked item waits
// on. The versions of one line have a note each, and it has none.
func (r *row) wrote() string {
	switch {
	case r.comment != nil:
		return r.comment.Text
	case r.entry != nil && r.action == projectevent.LogEntryAdded:
		return r.entry.Note
	case r.action == projectevent.WorkState && r.to == stateBlocked:
		return r.outcome
	case r.kind == KindProject || r.several():
		return ""
	}
	return r.note
}

func (s *scope) sumSQL() (stmt string, values []any) {
	a, with := statement(s.view)
	return with + ` SELECT count(*)::int, (count(*) FILTER (WHERE action = 'rolled_back'))::int FROM ` + s.lineSQL(a) + ` WHERE ` + s.wanted(a), a.Values
}

func (s *Service) sumChanges(ctx context.Context, sc *scope) (n, back int, err error) {
	if sc.found != nil {
		for i := range sc.found {
			if sc.found[i].action == change.RolledBack {
				back++
			}
		}
		return len(sc.found), back, nil
	}
	stmt, values := sc.sumSQL()
	err = s.each(ctx, "timeline counts", stmt, values, func(scan discussed.Scan) error { return scan(&n, &back) })
	return n, back, err
}
