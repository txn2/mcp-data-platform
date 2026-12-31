package logtool

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
)

// Nobody is who else opens a report that is its owner's alone.
const Nobody = "nobody"

// What the choices of a report can be: which work items it counts, the dates it
// is over, and who else opens a saved one.
var (
	States     = []string{worklist.StatesOpen, worklist.StatesClosed, worklist.StatesAny}
	Dates      = []string{savedreport.DatesWeek, savedreport.DatesMonth, savedreport.DatesLast, savedreport.DatesAll}
	SharedWays = []string{Nobody, savedreport.SharedProject, savedreport.SharedEveryone}
)

// Saved is a saved report with the address a person opens it at.
type Saved struct {
	savedreport.Report
	URL string `json:"url"`
}

// Opened is report's answer for a saved one.
type Opened struct {
	Saved Saved `json:"saved"`
	*logreport.Report
}

func (t *Tool) at(r savedreport.Report) Saved {
	return Saved{Report: r, URL: strings.TrimRight(t.PortalBase, "/") + r.Look.Path(r.ID)}
}

// choices is what a call itself says of what a report shows.
func choices(in Args, with Shared) savedreport.Look {
	return savedreport.Look{
		Log: in.Log, Show: in.Show, Rows: in.Rows, Columns: in.Columns, Dates: in.Dates, Project: with.Project, Currency: in.Currency, States: in.ReportStates,
	}
}

// chosen is the choices of a report with a call's own in their place.
func chosen(of savedreport.Look, in Args, with Shared) savedreport.Look {
	return of.Merge(choices(in, with))
}

func (t *Tool) saved(ctx context.Context, actor project.Actor) (any, error) {
	list, err := t.Saved.List(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := make([]Saved, 0, len(list))
	for _, r := range list {
		out = append(out, t.at(r))
	}
	return map[string]any{"reports": out}, nil
}

// save creates a report, or changes the one that is named.
func (t *Tool) save(ctx context.Context, actor project.Actor, in Args, with Shared) (any, error) {
	to := savedreport.Input{Name: with.Name, Shared: in.Shared, Project: in.SharedWith}
	if in.Shared != nil && *in.Shared == Nobody {
		to.Shared = new("")
	}
	if in.Saved == "" {
		look := chosen(savedreport.Look{}, in, with)
		if look.Dates == "" {
			look.Dates = datesOf(look.Log)
		}
		return t.written(&to, look, func() (*savedreport.Report, error) { return t.Saved.Create(ctx, actor, to) })
	}
	of, err := t.Saved.Find(ctx, actor, in.Saved)
	if err != nil {
		return nil, err
	}
	change := func() (*savedreport.Report, error) { return t.Saved.Change(ctx, actor, of.ID, to) }
	if choices(in, with) == (savedreport.Look{}) {
		// What it shows is not sent: it may have been changed in the portal since.
		return t.answered(change())
	}
	return t.written(&to, chosen(of.Look, in, with), change)
}

// datesOf is the dates a report starts with, as the portal's do: a log's of this
// month, and every work item.
func datesOf(log string) string {
	if log == logreport.WorkItems {
		return savedreport.DatesAll
	}
	return savedreport.DatesMonth
}

// written puts the choices in what is sent and answers the report as it is then.
func (t *Tool) written(to *savedreport.Input, look savedreport.Look, send func() (*savedreport.Report, error)) (any, error) {
	var err error
	if to.Look, err = json.Marshal(look); err != nil {
		return nil, fmt.Errorf("write what the report shows: %w", err)
	}
	return t.answered(send())
}

func (t *Tool) answered(r *savedreport.Report, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"report": t.at(*r)}, nil
}

func (t *Tool) drop(ctx context.Context, actor project.Actor, in Args) (any, error) {
	of, err := t.Saved.Find(ctx, actor, in.Saved)
	if err != nil {
		return nil, err
	}
	if _, err := t.Saved.Remove(ctx, actor, of.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "removed": cmp.Or(of.Name, of.ID)}, nil
}
