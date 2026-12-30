// Package workattr is the attributes of epics and work items (#3711): what each
// holds as its reader sees it, a change to them checked before anything of the
// item is written, their entries in the project's history, and the filter every
// list of work takes.
//
// The values are kept under the kinds epic and work_item, which a group for
// knowledge pages does not reach. What the platform keeps of an epic or a work
// item (its state, its person, its day) is held by its page and is not here.
package workattr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// Service reads and plans the attributes of epics and work items. A nil one is
// a deployment with none.
type Service struct {
	Attributes *attribute.Service
	// Logged is what is recorded on each epic or work item in the logs an
	// administrator defines (#3712), by id; nil is a deployment without them.
	Logged func(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string][]logview.Logged, error)
}

// none reports whether the deployment has no attributes.
func (s *Service) none() bool { return s == nil || s.Attributes == nil }

// errNone refuses attributes on a deployment that has none.
var errNone = &attribute.RefusedError{Msg: "this deployment has no attributes"}

// Plan checks new values of an epic or a work item actor changes, and writes
// nothing.
func (s *Service) Plan(ctx context.Context, actor project.Actor, kind, id string, values json.RawMessage) (*attribute.Planned, error) {
	in := attribute.Edit{Attributes: values}
	if s.none() {
		return nothingOr(in)
	}
	return s.Attributes.Plan(ctx, attribute.Who(actor), kind, id, in)
}

// PlanNew is Plan for one that is about to be made.
func (s *Service) PlanNew(ctx context.Context, actor project.Actor, of attribute.NewWork, values json.RawMessage) (*attribute.Planned, error) {
	in := attribute.Edit{Attributes: values}
	if s.none() {
		return nothingOr(in)
	}
	return s.Attributes.PlanWork(ctx, attribute.Who(actor), of, in)
}

func nothingOr(in attribute.Edit) (*attribute.Planned, error) {
	if in.Nothing() {
		return &attribute.Planned{}, nil
	}
	return nil, errNone
}

// Of is the groups each of the epics or work items carries, by id, as actor
// sees them.
func (s *Service) Of(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string][]attribute.GroupView, error) {
	if s.none() || len(ids) == 0 {
		return map[string][]attribute.GroupView{}, nil
	}
	return s.Attributes.Views(ctx, attribute.Who(actor), kind, ids)
}

// Shown is, by id, the values of attributes marked to show in lists.
func (s *Service) Shown(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string][]linkfilter.RowAttribute, error) {
	groups, err := s.Of(ctx, actor, kind, ids)
	out := make(map[string][]linkfilter.RowAttribute, len(groups))
	for id, g := range groups {
		out[id] = linkfilter.RowAttributes(g)
	}
	return out, err
}

// Recorded is what is recorded on each of a list's epics or work items, by id:
// nothing at all on a deployment without logs.
func (s *Service) Recorded(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string][]logview.Logged, error) {
	if s == nil || s.Logged == nil || len(ids) == 0 {
		return map[string][]logview.Logged{}, nil
	}
	return s.Logged(ctx, actor, kind, ids)
}

// Events is the history of a change to attributes of the epic or work item base
// is about: one entry for each, that names the attribute. projectevent keeps
// its value before and after only where a log is compared with it.
// From holds the item, so an attribute's entry is read by whoever reads the
// attribute, and the item's own history finds it.
func Events(base projectevent.Event, sets []attribute.Named) []projectevent.Event {
	out := make([]projectevent.Event, 0, len(sets))
	for _, a := range sets {
		out = append(out, projectevent.Event{
			Project: base.Project, Actor: base.Actor, Action: projectevent.AttributeSet,
			SubjectKind: projectevent.SubjectAttribute, SubjectID: a.ID, From: base.SubjectID, ManagersOnly: a.ManagersOnly,
			Before: a.Before, After: a.After,
		})
	}
	return out
}

// History is what a change made to an epic's or a work item's attributes alone
// writes with it: its entries in the history, and the item's next version, so
// a change made against what stood before is refused as any other is.
func History(who attribute.Who, c attribute.Changed) func(ctx context.Context, tx *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error {
		base := projectevent.Event{Actor: who.Email, SubjectID: c.ItemID}
		if err := tx.QueryRowContext(ctx, `SELECT project_id FROM project_work WHERE page_id = $1`, c.ItemID).Scan(&base.Project); err != nil {
			return gone("read the item's project", err)
		}
		if err := workversion.Bump(ctx, tx, c.ItemID, 0, workversion.Change{By: who.Email, Action: projectevent.AttributeSet}); err != nil {
			return gone("raise the item's version", err)
		}
		return projectevent.Write(ctx, tx, Events(base, c.Attributes)...)
	}
}

// gone is err, or that the item was deleted meanwhile.
func gone(what string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return attribute.ErrNotFound
	}
	return fmt.Errorf("could not %s: %w", what, err)
}

// Filter is the attributes a list is narrowed by, in either form a caller sends
// them: the attr parameters of a portal address, or a tool's object or string of
// JSON.
type Filter struct {
	Address []string
	JSON    json.RawMessage
}

// List is the list a filter narrows.
type List struct {
	// Kind is work_item, or epic for a list of epics.
	Kind string
	// Project is the one project it is of, "" for several, and Leads whether
	// its reader leads that one.
	Project string
	Leads   bool
}

// Held is a filter's answer: for each attribute the items that match it.
type Held []matched

// matched is the ids that match one attribute. A group that epics carry and
// work items do not narrows a list of work items by the epic each is in.
type matched struct {
	column string
	ids    []string
}

const (
	itself  = "w.page_id"
	itsEpic = "w.epic_id"
)

// Find is what f keeps of a list, as actor sees the values. An attribute they
// may not filter this list by is refused in the words used for one that does
// not exist, and so is one no epic or work item can hold.
func (s *Service) Find(ctx context.Context, actor project.Actor, of List, f Filter) (Held, error) {
	terms, err := s.terms(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	out := Held{}
	for _, t := range terms {
		kind, column := of.Kind, itself
		if !t.On(kind) {
			kind, column = attribute.KindEpic, itsEpic
		}
		if !t.On(kind) || (t.ManagersOnly() && of.Project != "" && !of.Leads) {
			return nil, t.Refused()
		}
		found, err := s.Attributes.Holding(ctx, attribute.Who(actor), t, kind)
		if err != nil {
			return nil, err
		}
		m := matched{column: column, ids: make([]string, 0, len(found))}
		for _, x := range found {
			m.ids = append(m.ids, x.ItemID)
		}
		slices.Sort(m.ids)
		m.ids = slices.Compact(m.ids)
		out = append(out, m)
	}
	return out, nil
}

func (s *Service) terms(ctx context.Context, actor project.Actor, f Filter) ([]attribute.Term, error) {
	asksJSON := !attribute.Edit{Attributes: f.JSON}.Nothing()
	switch {
	case len(f.Address) == 0 && !asksJSON:
		return nil, nil
	case s.none():
		return nil, errNone
	case asksJSON:
		return s.Attributes.Filter(ctx, attribute.Who(actor), f.JSON)
	}
	return s.Attributes.Address(ctx, attribute.Who(actor), f.Address)
}

// Keep narrows a statement about project_work w.
func (h Held) Keep(st *worksql.Statement) {
	for _, m := range h {
		st.Where(m.column+" = ANY(", pq.Array(m.ids), ")")
	}
}

// Where is the same as conditions with ? for each value, for a list built by
// listquery.
func (h Held) Where() (conditions string, args []any) {
	var b strings.Builder
	for _, m := range h {
		_, _ = b.WriteString(" AND " + m.column + " = ANY(?::text[])")
		args = append(args, pq.Array(m.ids))
	}
	return b.String(), args
}
