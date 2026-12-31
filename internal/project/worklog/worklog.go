// Package worklog is what people record on projects, epics and work items in
// the logbooks administrators define (#3712): the entries, what they add up to, and
// how much of a budget they use (#3713).
//
// Every read starts from the projects its reader opens now, as every read of
// work does, and every statement keeps to that set: an entry, a figure and a
// refusal say nothing of any other project. A total is added up from the
// entries each time and never stored.
package worklog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Errors read by identity.
var (
	// ErrNotFound is an entry, a project, an epic or a work item that does not
	// exist or that the caller does not open: the two answer alike.
	ErrNotFound = errors.New("no such entry")
	// ErrNotAllowed is a change the caller may not make.
	ErrNotAllowed = errors.New("not allowed")
)

// RefusedError is a request the rules refuse. It never repeats a value or a
// note: it is kept in the audit log and traced.
type RefusedError struct {
	Msg string
	// Entry is which of the entries sent it is about, -1 for none of them, and
	// Field the field of the logbook.
	Entry int
	Field string
}

func (e *RefusedError) Error() string { return e.Msg }

// Refusal is what the undo of a deleted entry answers when the entry cannot be
// put back.
func (e *RefusedError) Refusal() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...), Entry: -1}
}

type notAllowedError struct{ why string }

func (e *notAllowedError) Error() string { return e.why }
func (*notAllowedError) Unwrap() error   { return ErrNotAllowed }

func notAllowed(why string) error { return &notAllowedError{why: why} }

// Projects is the projects a person opens and their role on each.
type Projects interface {
	List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
}

// Service reads and changes the entries of logbooks.
type Service struct {
	DB       *sql.DB
	Projects Projects
	Logs     *logdef.Service
	// Attributes is what administrators add to projects, epics and work items: a
	// budget is one of them.
	Attributes *attribute.Service
	// Fields checks and shows the values of entries: the service of the logbooks'
	// own attributes.
	Fields *attribute.Service
	// Secrets refuses a credential in a note.
	Secrets secretscan.Detector
	// Team reports whether the person with an address can open a project. An
	// entry for somebody else needs it; nil admits no one but the caller.
	Team func(ctx context.Context, projectID, email string) bool
	// Names is people's names by address.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
	// Record keeps a change in the audit log, by names alone; nil keeps none.
	Record func(ctx context.Context, actor project.Actor, action string, detail map[string]any)
	// Steps keeps a deleted entry for its return, nil for no undo.
	Steps *undo.Steps
	// Zone is where a day begins and ends when an entry names none; nil is UTC.
	Zone *time.Location
	Now  func() time.Time
}

// thisDay is the day it is now where the deployment is.
func (s *Service) thisDay() string { return s.Today().Format(time.DateOnly) }

// Today is now where the deployment is.
func (s *Service) Today() time.Time {
	now, zone := time.Now(), time.UTC
	if s.Now != nil {
		now = s.Now()
	}
	if s.Zone != nil {
		zone = s.Zone
	}
	return now.In(zone)
}

func (s *Service) record(ctx context.Context, actor project.Actor, action string, detail map[string]any) {
	if s.Record != nil {
		s.Record(ctx, actor, action, detail)
	}
}

// Reader is who asks, with the projects they open now and the logbooks there are.
type Reader struct {
	Actor project.Actor
	Logs  []logdef.Log
	ids   []string
	opens map[string]project.Summary
}

// Read is what actor reads now.
func (s *Service) Read(ctx context.Context, actor project.Actor) (*Reader, error) {
	logs, err := s.Logs.All(ctx)
	if err != nil {
		return nil, err
	}
	return s.readerOf(ctx, actor, logs)
}

func (s *Service) readerOf(ctx context.Context, actor project.Actor, logs []logdef.Log) (*Reader, error) {
	list, err := s.Projects.List(ctx, actor, project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, fmt.Errorf("read who opens which project: %w", err)
	}
	// An entry holds its person's address in lower case.
	actor.Email = strings.ToLower(actor.Email)
	r := &Reader{Actor: actor, Logs: logs, ids: make([]string, 0, len(list)), opens: make(map[string]project.Summary, len(list))}
	for _, p := range list {
		r.ids = append(r.ids, p.ID)
		r.opens[p.ID] = p
	}
	return r, nil
}

// Opens reports whether r opens a project, and Leads whether they lead it.
func (r *Reader) Opens(id string) bool { _, ok := r.opens[id]; return ok }

// Leads reports whether r reads and changes everything of a project's entries.
func (r *Reader) Leads(id string) bool {
	p, ok := r.opens[id]
	return ok && (r.Actor.Admin || p.Role == project.RoleLead)
}

// Writes reports whether r is a Member or a Lead of a project, who record in it.
func (r *Reader) Writes(id string) bool {
	p, ok := r.opens[id]
	return ok && (r.Actor.Admin || project.AtLeast(p.Role, project.RoleMember))
}

// Name is the name of a project r opens.
func (r *Reader) Name(id string) string { return r.opens[id].Name }

// Projects is the ids of the projects r opens.
func (r *Reader) Projects() []string { return slices.Clone(r.ids) }

// Under is a project and every one below it that r opens.
func (r *Reader) Under(id string) []string {
	below := map[string][]string{}
	for _, p := range r.ids {
		below[r.opens[p].ParentID] = append(below[r.opens[p].ParentID], p)
	}
	out := []string{id}
	for i := 0; i < len(out); i++ {
		for _, p := range below[out[i]] {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// Log is the logbook with a key.
func (r *Reader) Log(key string) (*logdef.Log, error) {
	for i := range r.Logs {
		if r.Logs[i].Key == strings.TrimSpace(key) {
			return &r.Logs[i], nil
		}
	}
	return nil, refused("there is no logbook by that name")
}

func (r *Reader) logByID(id string) *logdef.Log {
	at := slices.IndexFunc(r.Logs, func(l logdef.Log) bool { return l.ID == id })
	if at < 0 {
		return nil
	}
	return &r.Logs[at]
}

// List is the logbooks an actor sees: the ones on in a project they open, or with an
// entry there. A field that no longer takes values is left out, and so is one
// for Leads only when the actor leads nowhere the logbook is on.
func (s *Service) List(ctx context.Context, actor project.Actor) ([]logdef.Log, error) {
	logs, err := s.Logs.All(ctx)
	if err != nil || len(logs) == 0 {
		return []logdef.Log{}, err
	}
	r, err := s.readerOf(ctx, actor, logs)
	if err != nil {
		return nil, err
	}
	on, err := s.Logs.Where(ctx, logs, r.ids)
	if err != nil {
		return nil, err
	}
	used, err := s.used(ctx, r)
	if err != nil {
		return nil, err
	}
	out := make([]logdef.Log, 0, len(logs))
	for _, l := range logs {
		if len(on[l.ID]) == 0 && !used[l.ID] {
			continue
		}
		in := r.opened(on[l.ID])
		out = append(out, r.seen(l, in))
	}
	return out, nil
}

// opened is the projects of in that r opens, in their order.
func (r *Reader) opened(in map[string]bool) []string {
	out := []string{}
	for _, id := range r.ids {
		if in[id] {
			out = append(out, id)
		}
	}
	return out
}

// seen is a logbook without what r reads nowhere, in being where it is on.
func (r *Reader) seen(l logdef.Log, in []string) logdef.Log {
	leads := slices.ContainsFunc(in, r.Leads)
	l.Fields = slices.DeleteFunc(slices.Clone(l.Fields), func(a attribute.Attribute) bool {
		return a.Retired || (logdef.ForLeads(&a) && !leads)
	})
	if !l.EveryProject {
		l.Projects = in
	}
	if b, f := l.Budget, l.Field(budgetField(l)); b != nil && (f == nil || b.Of.Retired || (logdef.ForLeads(b.Of) && !leads)) {
		l.Budget = nil
	}
	return l
}

func budgetField(l logdef.Log) string {
	if l.Budget == nil {
		return ""
	}
	return l.Budget.Field
}

// used is which logbooks have an entry that r reads.
func (s *Service) used(ctx context.Context, r *Reader) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.each(ctx, "the logbooks in use", usedSQL, func(scan scanner) error {
		var id string
		err := scan(&id)
		out[id] = true
		return err
	}, pq.Array(r.ids))
	return out, err
}

// usedSQL stops at the first entry of each logbook: as EXISTS the planner turns it
// into a read of every entry there is.
const usedSQL = `
	SELECT l.group_id FROM project_logs l
	 WHERE NOT l.every_project
	   AND (SELECT 1` + from + ` AND e.log_id = l.group_id LIMIT 1) IS NOT NULL`

// from is the entries of the projects in $1, as e. w is the epic or the work
// item an entry is on, which says whose project it is: nothing for an entry on a
// project itself, nor for one on work that is in the trash, which no project's
// id then matches.
const from = tables + inOpened

const (
	tables = `
	  FROM project_log_entries e
	  LEFT JOIN project_work w ON e.item_kind <> 'project' AND w.page_id = e.item_id`
	inOpened = `
	 WHERE ` + ProjectOf + ` = ANY($1)`
)

// ProjectOf is the project an entry counts in, over the rows of Kept.
const ProjectOf = `COALESCE(w.project_id, e.item_id)`

// scanner reads the current row into dest.
type scanner = func(dest ...any) error

// querier is a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func (s *Service) each(ctx context.Context, what, q string, read func(scanner) error, args ...any) error {
	return Reading{s.DB, what}.Each(ctx, q, read, args...)
}

// Reading is where a statement is read, and what it reads for the error of one
// that fails.
type Reading struct {
	DB   querier
	What string
}

// Each reads the rows of a statement one at a time.
func (r Reading) Each(ctx context.Context, q string, read func(scanner) error, args ...any) error {
	rows, err := r.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("read %s: %w", r.What, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := read(rows.Scan); err != nil {
			return fmt.Errorf("read %s: %w", r.What, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read %s: %w", r.What, err)
	}
	return nil
}
