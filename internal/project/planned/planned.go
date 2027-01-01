// Package planned is what is ahead in projects (#3594): the epics and work items
// that have a start or a due date, and the dates of the projects, in a time
// asked for. It is read for a project, or for a person over every project they
// open (#3598). Nothing of it is stored: the days are the ones the work and the
// dates have now, and each read starts from the projects its reader opens now.
package planned

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
)

// The kinds of a line.
const (
	KindEpic = "epic"
	KindItem = "work_item"
	// lineWork is the kind of a Timeline's changes planned work is with, so a
	// choice of others leaves it out.
	lineWork = "work"

	stateClosed = "closed"
)

// Line is an epic or a work item with a start date, a due date or both.
type Line struct {
	ID        string `json:"id" example:"kp_9a10"`
	Kind      string `json:"kind" enums:"epic,work_item" example:"work_item"`
	Reference string `json:"reference" example:"WEB-42"`
	Title     string `json:"title" example:"Order the tills"`
	Path      string `json:"path" example:"/portal/projects/prj_7c1f/work/WEB-42"`
	Start     string `json:"start,omitempty" example:"2027-02-01"`
	Due       string `json:"due,omitempty" example:"2027-02-05"`
	// State is a work item's.
	State string `json:"state,omitempty" enums:"backlog,todo,blocked,closed" example:"todo"`
	// Assignee is who does a work item, or owns an epic.
	Assignee string `json:"assignee,omitempty" example:"dana@example.com"`
	// Epic is the epic of a work item.
	Epic string `json:"epic,omitempty" example:"kp_51b2"`
	// Counts is how many work items an epic has.
	Counts *Counts `json:"counts,omitempty"`
	// Ongoing is an epic without an end, and Closed one that is closed.
	Ongoing bool `json:"ongoing,omitempty"`
	Closed  bool `json:"closed,omitempty"`
	// Late is one that is open after its due date.
	Late        bool   `json:"late"`
	Project     string `json:"project" example:"prj_7c1f"`
	ProjectName string `json:"project_name" example:"Harbor Street"`
}

// Counts is how many of an epic's work items there are and are closed.
type Counts struct {
	Closed int `json:"closed" example:"5"`
	Total  int `json:"total" example:"8"`
}

// Planned is what is planned in a time.
type Planned struct {
	// Lines is the epics and then the work items, each by the day it starts. An
	// epic is there with its work items when it has no day in the time itself.
	Lines []Line             `json:"lines"`
	Dates []projectdate.Date `json:"dates"`
	// Undated is how many open work items have no date at all, of the project and
	// of those below it when they were asked for.
	Undated int `json:"undated" example:"3"`
	// UndatedIn is the projects those items are in.
	UndatedIn []string `json:"undated_in,omitempty"`
}

// Ask is what a caller asks for.
type Ask struct {
	// Project is the project, "" for the caller's own work everywhere.
	Project            string
	IncludeSubProjects bool
	// First and Last are the days of the time. First may be "".
	First, Last string
	// Kinds, What, People, Wrong and Text are the filters of a Timeline.
	Kinds, What, People []string
	Wrong               bool
	Text                string
}

// changesOnly reports whether the filters keep only things that happened.
func (a *Ask) changesOnly() bool {
	return a.Wrong || len(a.What) > 0 || (len(a.Kinds) > 0 && !slices.Contains(a.Kinds, lineWork))
}

// narrowed reports whether a filter is chosen.
func (a *Ask) narrowed() bool {
	return len(a.Kinds)+len(a.People) > 0 || strings.TrimSpace(a.Text) != ""
}

// Projects says what a person opens now.
type Projects interface {
	Reading(ctx context.Context, actor project.Actor, id string, sub bool) (*project.Reading, error)
	List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
}

// Service reads it.
type Service struct {
	DB       *sql.DB
	Projects Projects
	Dates    *projectdate.Service
	// Now is the time, time.Now when nil.
	Now func() time.Time
}

func (s *Service) today() string {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return now().UTC().Format(time.DateOnly)
}

// within is where a caller's planned work is.
type within struct {
	// work is the projects whose work is read, and dated the ones whose dates are.
	work, dated []string
	// own is the address whose work alone is read, "" for everybody's.
	own string
}

// within is what actor opens of what is asked for: a project with the projects
// under it, and the dates of the ones above it; or every active project of
// theirs, and the dates of those they are on the team of.
func (s *Service) within(ctx context.Context, actor project.Actor, projectID string, sub bool) (*within, error) {
	out := &within{work: []string{}, dated: []string{}}
	if projectID == "" {
		return out, s.everywhere(ctx, actor, out)
	}
	r, err := s.Projects.Reading(ctx, actor, projectID, sub)
	if err != nil {
		return nil, fmt.Errorf("read the projects of a plan: %w", err)
	}
	for _, p := range r.Projects {
		out.work = append(out.work, p.ID)
	}
	above, err := s.Dates.Above(ctx, actor, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the projects above: %w", err)
	}
	out.dated = slices.Concat(above, out.work)
	return out, nil
}

func (s *Service) everywhere(ctx context.Context, actor project.Actor, out *within) error {
	if out.own = strings.ToLower(strings.TrimSpace(actor.Email)); out.own == "" {
		return nil
	}
	all, err := s.Projects.List(ctx, actor, project.ListFilter{})
	if err != nil {
		return fmt.Errorf("read the projects of a person: %w", err)
	}
	for _, p := range all {
		out.work = append(out.work, p.ID)
		if p.Role != "" { // an administrator opens projects that are not theirs
			out.dated = append(out.dated, p.ID)
		}
	}
	return nil
}

// Of is what is planned in the time a asks for.
func (s *Service) Of(ctx context.Context, actor project.Actor, a Ask) (*Planned, error) {
	in, err := s.within(ctx, actor, a.Project, a.IncludeSubProjects)
	if err != nil {
		return nil, err
	}
	out := &Planned{Lines: []Line{}, Dates: []projectdate.Date{}}
	if a.changesOnly() {
		return out, nil
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Lines, err = s.lines(gctx, in, &a)
		return err
	})
	if len(a.Kinds)+len(a.People) == 0 {
		g.Go(func() (err error) {
			out.Dates, err = s.dates(gctx, in, &a)
			return err
		})
	}
	if a.Project != "" && !a.narrowed() {
		g.Go(func() (err error) {
			out.Undated, out.UndatedIn, err = s.undated(gctx, in.work)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("read what is planned: %w", err)
	}
	return out, nil
}

func (s *Service) dates(ctx context.Context, in *within, a *Ask) ([]projectdate.Date, error) {
	found, err := s.Dates.Of(ctx, in.dated, a.First, a.Last)
	words := wordsOf(a.Text)
	return slices.DeleteFunc(found, func(d projectdate.Date) bool { return !holds(d.Name, words) }), err
}

// lines is the work items in the time that the filters keep, after the epics that
// are in it too or hold one of them.
func (s *Service) lines(ctx context.Context, in *within, a *Ask) ([]Line, error) {
	items, err := s.items(ctx, in, a)
	if err != nil {
		return nil, err
	}
	words := wordsOf(a.Text)
	kept := func(l *Line) bool {
		return holds(l.Reference+" "+l.Title, words) && (len(a.People) == 0 || slices.ContainsFunc(a.People, func(p string) bool { return strings.EqualFold(p, l.Assignee) }))
	}
	items = slices.DeleteFunc(items, func(l Line) bool { return !kept(&l) })
	over := map[string]bool{}
	for i := range items {
		over[items[i].Epic] = true
	}
	epics, err := s.epics(ctx, in, a, over)
	if err != nil {
		return nil, err
	}
	epics = slices.DeleteFunc(epics, func(l Line) bool { return !over[l.ID] && !kept(&l) })
	return append(epics, items...), nil
}

// NextDay is the last day after today on which open work starts or is due, or a
// date is, "" for none. today is the day where the reader is.
func (s *Service) NextDay(ctx context.Context, actor project.Actor, projectID string, sub bool, today string) (string, error) {
	in, err := s.within(ctx, actor, projectID, sub)
	if err != nil {
		return "", err
	}
	var work, date string
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		work, err = s.lastDay(gctx, in, today)
		return err
	})
	g.Go(func() (err error) {
		date, err = s.Dates.NextDay(gctx, in.dated, today)
		return err
	})
	if err := g.Wait(); err != nil {
		return "", fmt.Errorf("read how far is planned: %w", err)
	}
	return max(work, date), nil
}

func wordsOf(text string) []string { return strings.Fields(strings.ToLower(text)) }

func holds(text string, words []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}
