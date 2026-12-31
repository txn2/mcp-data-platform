package logreport

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// How much of a report's days is closed.
const (
	ClosedWhole = "whole"
	ClosedPart  = "part"
	ClosedNone  = "none"
)

// Closed is how much of the days a report shows is closed (#3737): the figures
// of a closed day stay as they are.
type Closed struct {
	Period string `json:"period" example:"part" enums:"whole,part,none"`
	// UpTo is the last day that is closed in every project of the report, ""
	// when there is none.
	UpTo string `json:"up_to,omitempty" example:"2027-01-31"`
}

// closed is how much of the report's days is closed, over the projects its
// reader opens where the logbook is on or has an entry of those days.
func (p *plan) closed(ctx context.Context) (Closed, error) {
	of := p.r.Projects()
	if p.filter.On != nil {
		of = p.r.Under(p.filter.On.ID)
	}
	on, err := p.s.Entries.Logs.Where(ctx, []logdef.Log{*p.log}, of)
	if err != nil {
		return Closed{}, err
	}
	k := p.r.Keep(p.filter)
	if err := p.s.each(ctx, projectsSQL(k), func(scan scanner) error {
		var id string
		err := scan(&id)
		if on[p.log.ID] == nil {
			on[p.log.ID] = map[string]bool{}
		}
		on[p.log.ID][id] = true
		return err
	}, k.Args...); err != nil {
		return Closed{}, err
	}
	of = slices.DeleteFunc(of, func(id string) bool { return !on[p.log.ID][id] })
	upTo, err := p.s.Entries.ClosedUpTo(ctx, p.log, of)
	return closedDays(p.filter.From, p.filter.To, of, upTo), err
}

// projectsSQL is the projects the entries are in.
func projectsSQL(k worklog.Kept) string { return `SELECT DISTINCT ` + worklog.ProjectOf + k.Rows() }

// closedDays is how much of the days from one to another is closed, upTo being
// the last closed day of each project that has one. Without a last day the
// report goes on, and is never closed as a whole.
func closedDays(from, to string, projects []string, upTo map[string]string) Closed {
	some, least := false, ""
	for i, id := range projects {
		day := upTo[id]
		some = some || (day != "" && day >= from)
		if i == 0 || day < least {
			least = day
		}
	}
	switch {
	case !some:
		return Closed{Period: ClosedNone}
	case to != "" && least >= to:
		return Closed{Period: ClosedWhole, UpTo: least}
	case least < from:
		least = ""
	}
	return Closed{Period: ClosedPart, UpTo: least}
}
