// Package projectdate is the days and ranges a project's work is planned around
// (#3592), such as a launch, an audit or the weeks an office is closed. A date
// belongs to one project and is changed there, and the projects under it show it
// to whoever opens the project it is of. It can be about an epic, a work item or
// a page of its project, which is read where it is and never copied, so one that
// is gone leaves the date.
package projectdate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	// MaxName is the most characters a name has.
	MaxName = 120
	// MaxNote is the most characters a note has.
	MaxNote = 500
	// MaxDates is the most dates one project holds.
	MaxDates = 500

	idPrefix = "dat_"
)

// Date is a day or a range of days of a project.
type Date struct {
	ID   string `json:"id" example:"dat_7c1f02aa91"`
	Name string `json:"name" example:"Opening day"`
	// First is the day, or the first of several, and Last the last of several.
	First string `json:"first" example:"2027-02-01"`
	Last  string `json:"last,omitempty" example:"2027-02-05"`
	Note  string `json:"note,omitempty" example:"Nothing is delivered in these days."`
	// Link is what it is about, left out for nothing and for what is gone.
	Link *Link `json:"link,omitempty"`
	// Project is the project it is of, where it is changed.
	Project     string `json:"project" example:"prj_7c1f"`
	ProjectName string `json:"project_name" example:"Harbor Street"`
	Version     int    `json:"version" example:"3"`
}

// Link is the epic, the work item or the page of the project a date is about.
type Link struct {
	Kind      string `json:"kind" enums:"epic,work_item,page" example:"epic"`
	ID        string `json:"id" example:"kp_01HK7R8Z"`
	Reference string `json:"reference,omitempty" example:"WEB-3"`
	Title     string `json:"title" example:"Fit out the store"`
	Path      string `json:"path" example:"/portal/projects/prj_7c1f/work/WEB-3"`
}

// Input is a date as it is added, or what is changed of one: what is left out
// stays as it is, and "" clears the last day, the note and the link.
type Input struct {
	Name  *string `json:"name,omitempty" example:"Opening day"`
	First *string `json:"first,omitempty" example:"2027-02-01"`
	Last  *string `json:"last,omitempty" example:"2027-02-05"`
	Note  *string `json:"note,omitempty"`
	// Link is an epic or a work item by its reference or id, or a page by its
	// id. The kind may stand before it, as in epic:<id>.
	Link *string `json:"link,omitempty" example:"WEB-3"`
	// BaseVersion is the version the change began from; 0 is not checked.
	BaseVersion int `json:"base_version,omitempty" example:"3"`
	// Restore also changes a date the caller deleted in the last ten minutes: it
	// is put back with the change, whatever version that began from.
	Restore bool `json:"restore,omitempty"`
}

// List is the dates a reader of a project sees.
type List struct {
	Dates []Date `json:"dates"`
	// CanWrite is a reader who adds and changes the project's own.
	CanWrite bool `json:"can_write"`
}

// Saved is a date that was added or changed, and what takes that back.
type Saved struct {
	Date
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// ErrDeleted is a date of the project that was deleted, and ErrNotThere one that
// is not of the project at all.
var (
	ErrDeleted  = errors.New("this date was deleted")
	ErrNotThere = errors.New("there is no such date in this project")
)

// Projects says who reads and who changes a project now.
type Projects interface {
	Open(ctx context.Context, actor project.Actor, id, role, what string) (*project.Opened, error)
	Note(ctx context.Context, actor project.Actor, action, projectID string, detail map[string]any)
}

// Service reads and changes the dates of projects.
type Service struct {
	DB       *sql.DB
	Projects Projects
	Steps    *undo.Steps
	Secrets  secretscan.Detector
}

// What somebody is told they may not do.
const (
	reading  = "reading its dates"
	changing = "changing dates"
)

// List is the dates of a project and of the projects above it that actor opens,
// by day.
func (s *Service) List(ctx context.Context, actor project.Actor, projectID string) (*List, error) {
	p, err := s.Projects.Open(ctx, actor, projectID, project.RoleViewer, reading)
	if err != nil {
		return nil, err
	}
	above, err := s.openAbove(ctx, actor, p)
	if err != nil {
		return nil, err
	}
	dates, err := s.Of(ctx, append(above, projectID), "", "")
	if err != nil {
		return nil, err
	}
	return &List{Dates: dates, CanWrite: actor.Admin || project.AtLeast(p.Role, project.RoleMember)}, nil
}

// Above is the projects above a project that actor opens.
func (s *Service) Above(ctx context.Context, actor project.Actor, projectID string) ([]string, error) {
	p, err := s.Projects.Open(ctx, actor, projectID, project.RoleViewer, reading)
	if err != nil {
		return nil, err
	}
	return s.openAbove(ctx, actor, p)
}

func (s *Service) openAbove(ctx context.Context, actor project.Actor, p *project.Opened) ([]string, error) {
	out := []string{}
	for _, id := range p.Chain {
		if id == p.Project.ID {
			continue
		}
		_, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, reading)
		if errors.Is(err, project.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// named is what the audit row of a change says of a date: its id alone.
func named(id string) map[string]any { return map[string]any{"date": id} }

// Add adds a date to a project.
func (s *Service) Add(ctx context.Context, actor project.Actor, projectID string, in Input) (*Saved, error) {
	if _, err := s.Projects.Open(ctx, actor, projectID, project.RoleMember, changing); err != nil {
		return nil, err
	}
	in, err := s.ready(ctx, projectID, in)
	if err != nil {
		return nil, err
	}
	d := stored{ID: project.NewID(idPrefix), Project: projectID}
	if err := d.take(in); err != nil {
		return nil, err
	}
	t, err := s.insert(ctx, actor.Email, &d)
	if err != nil {
		return nil, err
	}
	s.Projects.Note(ctx, actor, "date_added", projectID, named(d.ID))
	return s.saved(ctx, projectID, d.ID, t)
}

// Change changes what in holds of a date of a project.
func (s *Service) Change(ctx context.Context, actor project.Actor, projectID, id string, in Input) (*Saved, error) {
	if _, err := s.Projects.Open(ctx, actor, projectID, project.RoleMember, changing); err != nil {
		return nil, err
	}
	in, err := s.ready(ctx, projectID, in)
	if err != nil {
		return nil, err
	}
	t, back, err := s.write(ctx, actor.Email, projectID, id, in)
	if err != nil {
		return nil, err
	}
	if back {
		s.Projects.Note(ctx, actor, "date_restored", projectID, named(id))
	}
	if t != nil {
		s.Projects.Note(ctx, actor, "date_changed", projectID, named(id))
	}
	return s.saved(ctx, projectID, id, t)
}

// Remove deletes a date of a project, and answers what puts it back.
func (s *Service) Remove(ctx context.Context, actor project.Actor, projectID, id string) (*undo.Ticket, error) {
	if _, err := s.Projects.Open(ctx, actor, projectID, project.RoleMember, changing); err != nil {
		return nil, err
	}
	t, err := s.takeAway(ctx, actor.Email, projectID, id)
	if err != nil {
		return nil, err
	}
	s.Projects.Note(ctx, actor, "date_removed", projectID, named(id))
	return t, nil
}

func (s *Service) saved(ctx context.Context, projectID, id string, t *undo.Ticket) (*Saved, error) {
	d, err := s.one(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	return &Saved{Date: *d, Undo: t}, nil
}

func refused(format string, args ...any) error {
	return &project.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// ready is in with its text trimmed and its link as the page it is, and refuses
// a credential in the name or the note.
func (s *Service) ready(ctx context.Context, projectID string, in Input) (Input, error) {
	for _, f := range []**string{&in.Name, &in.First, &in.Last, &in.Note, &in.Link} {
		if *f != nil {
			*f = new(strings.TrimSpace(**f))
		}
	}
	found, err := s.Secrets.Scan(ctx, []secretscan.Field{{Name: "name", Value: text(in.Name)}, {Name: "note", Value: text(in.Note)}})
	if err != nil {
		return in, fmt.Errorf("check a date: %w", err)
	}
	if len(found) > 0 {
		return in, refused("the %s contains %s; store credentials in the project's secrets instead", found[0].Field, found[0].Kind)
	}
	if in.Link == nil {
		return in, nil
	}
	page, err := s.pageOf(ctx, projectID, *in.Link)
	in.Link = &page
	return in, err
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// take puts what in, which is ready, holds into d, and refuses what cannot be a
// date.
func (d *stored) take(in Input) error {
	for _, f := range []struct{ to, from *string }{{&d.Name, in.Name}, {&d.First, in.First}, {&d.Last, in.Last}, {&d.Note, in.Note}, {&d.Link, in.Link}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	return d.check()
}

// check refuses a date whose text or days cannot be one. A range of one day is
// that day.
func (d *stored) check() error {
	switch {
	case d.Name == "":
		return refused("a date needs a name, such as “Opening day”")
	case utf8.RuneCountInString(d.Name) > MaxName:
		return refused("the name of a date has at most %d characters", MaxName)
	case utf8.RuneCountInString(d.Note) > MaxNote:
		return refused("the note of a date has at most %d characters", MaxNote)
	case !isDay(d.First):
		return refused("the first day of a date is written as YYYY-MM-DD")
	case d.Last != "" && !isDay(d.Last):
		return refused("the last day of a date is written as YYYY-MM-DD")
	case d.Last != "" && d.Last < d.First:
		return refused("The last day, %s, is before the first, %s.", d.Last, d.First)
	}
	if d.Last == d.First {
		d.Last = ""
	}
	return nil
}

// deletedBy reports whether by deleted the date, and can still take that back.
func (d *stored) deletedBy(by string) bool {
	return d.Deleted && by != "" && strings.EqualFold(d.By, by) && time.Since(d.At) < undo.Window
}

func isDay(day string) bool {
	at, err := time.Parse(time.DateOnly, day)
	return err == nil && at.Year() > 0
}

// stale refuses a change that began from another version than the one there is.
func (d *stored) stale(base int) error {
	if base == 0 || base == d.Version {
		return nil
	}
	return &basedon.StaleError{By: d.By, At: d.At, Asked: fmt.Sprint(base), Current: fmt.Sprint(d.Version)}
}
