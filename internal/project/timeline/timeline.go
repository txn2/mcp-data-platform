// Package timeline is a project's history (#3159): its own changes, and the
// releases, versions and runs of the work it links, read where each kind keeps
// them and merged newest first.
//
// What one reader is shown is decided when they read it. The items they may
// open are resolved first, each by its kind's own rule, with how far that kind's
// history page shows each one; only then is any history read, and only of those.
// An entry, a count, a mark and a run band are therefore made from what the
// reader can open, and nothing has to be taken out afterwards.
package timeline

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// KindProject is the project's own changes, beside the kinds of work that keep
// a history.
const KindProject = change.KindProject

// Kinds is what an entry can be of, in the order the timeline draws them.
var Kinds = []string{
	KindProject, project.KindSite, project.KindApplication, project.KindAutomation,
	project.KindAsset, project.KindKnowledgePage, project.KindResource, project.KindPrompt,
}

// Actions is every action an entry has, a project's own first.
var Actions = change.Actions

// Limits of one page.
const (
	defaultLimit = 50
	// MaxLimit is the most entries one page holds.
	MaxLimit = 200
	// namesAtOnce is how many addresses the directory answers in one question.
	namesAtOnce = user.MaxNames
	// maxRuns is the most runs one automation's row expands to.
	maxRuns = 500
)

// Entry is one change, or one automation's runs of one day.
type Entry struct {
	ID   string    `json:"id" example:"p1042"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind" example:"site"`
	// Action is what happened; a run row's is "ran".
	Action string `json:"action" example:"promoted"`
	// Actor is the person the change was made by or for, and Agent whether a
	// tool call made it for them. Who is the two as a reader is shown them.
	Actor string `json:"actor,omitempty" example:"dana@example.com"`
	Agent bool   `json:"agent"`
	Who   string `json:"who,omitempty" example:"agent for dana@example.com"`
	// Summary is the entry in one line; Name is the part of it that is the
	// item's name.
	Summary string `json:"summary" example:"acme-preview promoted to prod, release 14"`
	Name    string `json:"name,omitempty" example:"acme-preview"`
	// Note is the note or change summary written with the change.
	Note string `json:"note,omitempty" example:"Booking form on the home page"`
	// Comment is what somebody wrote in a discussion. It is their text, and none
	// of it is in Summary.
	Comment *discussed.Comment `json:"comment,omitempty"`
	// Automation is the automation that made the change, in place of an actor.
	Automation *By `json:"automation,omitempty"`
	// Path is where it happened in the portal, and Link what is there.
	Path      string `json:"path,omitempty" example:"/portal/sites/acme-preview/releases/14"`
	Link      string `json:"link,omitempty" example:"release"`
	PortalURL string `json:"portal_url,omitempty"`
	// Project is the project the entry is of.
	Project     string `json:"project" example:"prj_7c1f"`
	ProjectName string `json:"project_name" example:"Acme website"`
	// BeforeLink marks work done before the item was linked to the project.
	BeforeLink bool `json:"before_link,omitempty"`
	// Runs is a run row's day.
	Runs *RunDay `json:"runs,omitempty"`
	// Planned marks work or a date that is ahead, At its next day (#3594).
	Planned bool `json:"planned,omitempty"`
}

// RunDay is one automation's runs of one day.
type RunDay struct {
	Automation string    `json:"automation"`
	Day        string    `json:"day" example:"2026-12-18"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Runs       int       `json:"runs"`
	Failed     int       `json:"failed"`
	Succeeded  int       `json:"succeeded"`
}

// Page is one page of entries, newest first.
type Page struct {
	Entries    []Entry `json:"entries"`
	NextCursor string  `json:"next_cursor,omitempty"`
	// RunsKeptDays is how long a run is kept; older days have no runs to show.
	RunsKeptDays int `json:"runs_kept_days"`
}

// Query is what a caller asks for.
type Query struct {
	Project string
	// From is inclusive and To is not; a zero time leaves that end open.
	From, To time.Time
	Kinds    []string
	Actions  []string
	// Actor is one person, by their address. Runs name nobody, so a page for one
	// person holds none.
	Actor              string
	IncludeSubProjects bool
	Limit              int
	Cursor             string
	// Zone is whose days run rows are cut at; nil is UTC.
	Zone *time.Location
	// FailedFirst puts a run row's failed runs before its others.
	FailedFirst bool
	// lines is a query of the Timeline page, whose versions may make one line.
	lines bool
}

// Reach is how far the history of one item is shown to a reader who opens it:
// as far as the kind's own history page goes for them.
type Reach struct {
	// Key names the item in its history tables.
	Key string `json:"key"`
	// Whole is someone who sees all of it.
	Whole bool `json:"whole"`
	// Environments is the environments of a site the reader opens.
	Environments []string `json:"envs"`
	// Versions reports whether the reader sees earlier versions, up to Newest
	// when it is not 0.
	Versions bool `json:"versions"`
	Newest   int  `json:"newest"`
}

// Histories answers how far the history of each of some items of one kind,
// all of which actor opens, is shown to them. An item it leaves out has no
// history they may read.
type Histories interface {
	Histories(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string]Reach, error)
}

// Service reads timelines.
type Service struct {
	Projects  *project.Service
	Histories Histories
	DB        *sql.DB
	// RunsKeptDays is the deployment's run retention.
	RunsKeptDays int
	// Names is what people are called, by address and at most namesAtOnce of
	// them, for a search that finds a person (#3322).
	Names func(ctx context.Context, emails []string) (map[string]string, error)
	// Why says for a person why a run failed, of what started it, its cause and
	// its error (#3322). An administrator reads every error.
	Why func(admin bool, trigger, cause, text string) string
	// Discussions is whether a person reads discussions, and only those shared
	// with people outside the organization, by the rule a discussion itself is
	// opened by (#3735). With none, the timeline has no comments.
	Discussions func(actor project.Actor) (reads, sharedOnly bool)
	// Logs reads what the entries of logbooks hold, as a person may read it.
	// With none, an entry is named and nothing is said of what it holds.
	Logs *worklog.Service
	// NextDay is the last day after today, a day in the caller's zone, that
	// something is planned for in a project (#3594). With none, nothing is said
	// of what is planned.
	NextDay func(ctx context.Context, actor project.Actor, projectID string, sub bool, today string) (string, error)
}

func refused(format string, args ...any) error {
	return &project.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// check reads a query's own errors before anything is read for it.
func (q *Query) check() error {
	if err := oneOf("kinds", q.Kinds, Kinds); err != nil {
		return err
	}
	if err := oneOf("actions", q.Actions, Actions); err != nil {
		return err
	}
	if !q.From.IsZero() && !q.To.IsZero() && !q.From.Before(q.To) {
		return refused("from is before to")
	}
	if q.Limit <= 0 {
		q.Limit = defaultLimit
	}
	q.Limit = min(q.Limit, MaxLimit)
	q.Actor = strings.ToLower(strings.TrimSpace(q.Actor))
	if q.Zone == nil {
		q.Zone = time.UTC
	}
	return nil
}

func oneOf(name string, got, allowed []string) error {
	for _, g := range got {
		if !slices.Contains(allowed, g) {
			return refused("%s holds %q; it is any of %s", name, g, strings.Join(allowed, ", "))
		}
	}
	return nil
}

// wants reports whether the query asks for a kind and, of it, any of actions.
func (q *Query) wants(kind string, actions ...string) bool {
	if len(q.Kinds) > 0 && !slices.Contains(q.Kinds, kind) {
		return false
	}
	return len(q.Actions) == 0 || slices.ContainsFunc(actions, func(a string) bool { return slices.Contains(q.Actions, a) })
}

// List is one page of entries, newest first. The order is the entry's time and
// then its id, both fixed once written, so an entry added while a caller pages
// moves none of the others.
func (s *Service) List(ctx context.Context, actor project.Actor, q Query) (*Page, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	after, err := readCursor(q.Cursor)
	if err != nil {
		return nil, err
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	rows, err := s.entries(ctx, v, &q, after)
	if err != nil {
		return nil, err
	}
	out := &Page{Entries: []Entry{}, RunsKeptDays: s.RunsKeptDays}
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		out.NextCursor = rows[q.Limit-1].cursor()
	}
	if err := s.complete(ctx, v, rows); err != nil {
		return nil, err
	}
	for i := range rows {
		out.Entries = append(out.Entries, v.entry(&rows[i]))
	}
	return out, nil
}

// complete reads what the rows of an answer say beside themselves: how comments
// begin, what entries hold, and the names of automations. It is read for the
// rows that are shown, as it is now, and kept nowhere.
func (s *Service) complete(ctx context.Context, v *view, rows []row) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.comments(gctx, v, rows) })
	g.Go(func() error { return s.facts(gctx, v, rows) })
	if err := g.Wait(); err != nil {
		return fmt.Errorf("read what the timeline names: %w", err)
	}
	return nil
}

// facts is complete without the comments, whose texts a search does not read.
func (s *Service) facts(ctx context.Context, v *view, rows []row) error {
	return both(ctx, func(ctx context.Context) error { return s.recorded(ctx, v, rows) },
		func(ctx context.Context) error { return s.automations(ctx, v, rows) })
}
