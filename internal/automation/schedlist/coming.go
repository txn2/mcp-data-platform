package schedlist

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Coming asks for the planned runs of a person's own automations in a time.
type Coming struct {
	Owner    string
	From, To time.Time
	// Project keeps the automations of one project; "" is all of them.
	Project string
}

// Run is one planned run.
type Run struct {
	At         time.Time
	Automation string
	Name       string
}

// daysAhead is how many days of runs say whether an automation runs once a day
// or less: more than any month has, so that each of its days is in it.
const daysAhead = 40

// Planned is the runs that Coming asks for and that are still to come, in their
// order, as the timeline plans them. Automations that run more than once on a
// day, by one schedule or by several, are left out: they would fill every day.
func (d Deps) Planned(ctx context.Context, in Coming) ([]Run, error) {
	all, err := d.own(ctx, in.Owner)
	if err != nil {
		return nil, err
	}
	t := &Timeline{From: in.From, To: in.To, Now: d.Now()}
	often := oftenRun(all, t.Now)
	out := []Run{}
	for i := range all {
		s := &all[i]
		if !s.starting() || often[s.Automation.ID] || !s.Automation.in(in.Project) {
			continue
		}
		for _, at := range s.planned(t).fires {
			out = append(out, Run{At: at.UTC(), Automation: s.Automation.ID, Name: s.Automation.title()})
		}
	}
	slices.SortStableFunc(out, func(a, b Run) int { return a.At.Compare(b.At) })
	return out, nil
}

// own is the schedules of the automations somebody owns, as they are now.
func (d Deps) own(ctx context.Context, owner string) ([]Schedule, error) {
	ids := []string{}
	err := eachrow.Do(ctx, d.DB, eachrow.Query{
		What: "the automations of a person", SQL: `SELECT s.id::text FROM scripts s WHERE lower(s.owner_email) = lower($1) AND $1 <> ''
			AND EXISTS (SELECT 1 FROM script_schedules c WHERE c.script_id = s.id AND c.enabled)`,
		Args: []any{owner},
	}, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("an automation: %w", err)
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	now := d.Now()
	all, err := (&api{d}).schedules(ctx, pq.Array(ids), &Caller{Email: owner}, now)
	if err != nil {
		return nil, fmt.Errorf("reading the schedules: %w", err)
	}
	problems, err := d.Problems(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("reading what cannot run: %w", err)
	}
	reasons := map[string]string{}
	for _, p := range problems {
		reasons[p.Handler] = p.Reason
	}
	for i := range all {
		all[i].judge(reasons[all[i].ID], now)
	}
	return all, link(ctx, all)
}

// in reports whether the automation is in a project; every one is in "".
func (a *Automation) in(id string) bool {
	return id == "" || slices.ContainsFunc(a.Projects, func(p project.Ref) bool { return p.ID == id })
}

// oftenRun is the automations with two runs on a day, each run on the day it has
// in the zone of its schedule. A schedule that starts nothing now does not count.
func oftenRun(all []Schedule, now time.Time) map[string]bool {
	often := map[string]bool{}
	held := map[[2]string]bool{}
	for i := range all {
		s := &all[i]
		if !s.starting() || often[s.Automation.ID] {
			continue
		}
		often[s.Automation.ID] = s.frequent() || s.fillsADay(held, now)
	}
	return often
}

// fillsADay adds the days the schedule runs on to held, by automation, and
// reports whether one of them was in it.
func (s *Schedule) fillsADay(held map[[2]string]bool, now time.Time) bool {
	fires, _ := s.cron.FiresBetween(now, now.AddDate(0, 0, daysAhead), daysAhead+1)
	for _, at := range fires {
		day := [2]string{s.Automation.ID, at.In(s.cron.Location()).Format(time.DateOnly)}
		if held[day] {
			return true
		}
		held[day] = true
	}
	return false
}
