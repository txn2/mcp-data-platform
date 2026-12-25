package scripthandler

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// fieldEndsOn is the last day of a schedule, in an answer and a request.
const fieldEndsOn = "ends_on"

// errNoSchedules is a deployment that cannot store a schedule.
var errNoSchedules = fmt.Errorf("this deployment cannot store schedules: %w", ErrInvalid)

// setSchedule adds a schedule to the script, or replaces the one req names.
// One that would fire with another the script holds is refused, naming it: a
// repeated call would otherwise double the runs.
func (s *Service) setSchedule(ctx context.Context, req SetRequest) (map[string]any, error) {
	if s.Schedules == nil {
		return nil, errNoSchedules
	}
	sc := req.Script
	held, err := s.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: sc.ID})
	if err != nil {
		return nil, storeErr(err)
	}
	prev := heldSchedule(held, req.Handler)
	sched, err := script.BuildSchedule(sc, prev, script.ScheduleRequest{
		CronSpec: req.Cron, Timezone: req.Timezone, Params: req.Args, Actor: req.Email, EndsOn: req.EndsOn,
	}, s.Now())
	if err != nil {
		return nil, invalid(err)
	}
	if err := s.checkEnvironment(ctx, sc, req.Environment); err != nil {
		return nil, err
	}
	switch {
	case req.Environment != "":
		sched.Environment = req.Environment
	case prev != nil:
		sched.Environment = prev.Environment
	}
	if err := checkHeld(sc, held, prev, sched, s.Now()); err != nil {
		return nil, err
	}
	if err := s.Schedules.SetSchedule(ctx, sched); err != nil {
		return nil, storeOr(err)
	}
	out := s.withFire(ctx, scheduleFields(sc, sched), sc, sched)
	out["message"] = s.scheduleNote(ctx, sc, sched)
	return out, nil
}

// moveSchedule points the schedule id at env. One that would fire with another
// the script holds in env is refused, naming it, as a new one is: two of them
// would double the runs there (#3030).
func (s *Service) moveSchedule(ctx context.Context, sc *script.Script, id, env, by string) error {
	prev, err := s.Schedules.ScheduleByID(ctx, id)
	if err != nil {
		return storeOr(err)
	}
	held, err := s.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: sc.ID})
	if err != nil {
		return storeErr(err)
	}
	sched := *prev
	sched.Environment, sched.UpdatedBy = env, by
	if err := checkHeld(sc, held, prev, &sched, s.Now()); err != nil {
		return err
	}
	if err := s.Schedules.SetSchedule(ctx, &sched); err != nil {
		return storeOr(err)
	}
	return nil
}

// heldSchedule is the schedule in held with the id, nil for none.
func heldSchedule(held []script.Schedule, id string) *script.Schedule {
	if id == "" {
		return nil
	}
	for i := range held {
		if held[i].ID == id {
			return &held[i]
		}
	}
	return nil
}

// checkHeld refuses storing sched, in place of prev or, with none, as one more,
// on a script that holds the most schedules a script may, or one that sched
// would fire with. A change that leaves prev firing when it did is no new
// repeat, so a script holding one from before the rule may still edit it
// (#3223). One whose last day is over fires no more, so nothing repeats it.
func checkHeld(sc *script.Script, held []script.Schedule, prev, sched *script.Schedule, now time.Time) error {
	switch {
	case prev == nil && len(held) >= MaxPerKind:
		return fmt.Errorf("script %s already has %d schedule handlers, the most a script may hold: %w", sc.Name, len(held), ErrNotAllowed)
	case prev != nil && firesWith(prev, sched):
		return nil
	}
	for i := range held {
		if h := &held[i]; h.ID != sched.ID && !h.Ended(now) && firesWith(h, sched) {
			return invalid(fmt.Errorf("the script already runs on this schedule: handler %s, %s in %s, %s. A second one would run it twice each time",
				h.ID, h.CronSpec, h.Timezone, environmentName(h.Environment)))
		}
	}
	return nil
}

// firesWith is the one rule for a repeated schedule, which adding, editing,
// moving and importing read (#3223): two schedules of a script run it twice
// when they fire in the same minutes, however each cadence is written, read in
// the same timezone, with the same arguments, in the same environment. The
// same cadence in another environment is not a repeat: each environment runs
// its own schedule (#3030).
func firesWith(a, b *script.Schedule) bool {
	return a.Environment == b.Environment && a.Timezone == b.Timezone && sameCadence(a, b) && sameArgs(a.Params, b.Params)
}

// sameCadence compares two schedules' expressions by when they fire. One the
// parser no longer takes is compared as written.
func sameCadence(a, b *script.Schedule) bool {
	if a.CronSpec == b.CronSpec {
		return true
	}
	x, errA := script.ParseCron(a.CronSpec, a.Timezone)
	y, errB := script.ParseCron(b.CronSpec, b.Timezone)
	return errA == nil && errB == nil && x.SameCadence(y)
}

// environmentName is how a refusal names a schedule's environment: its name,
// or the words for a schedule pinned to none.
func environmentName(env string) string {
	if env == "" {
		return "no environment"
	}
	return "environment " + env
}

// ScheduleMatch is a schedule as a bundle holds it: the environment it runs
// in, its cadence and its arguments.
type ScheduleMatch struct {
	Environment string
	Cron        string
	Timezone    string
	Args        map[string]any
}

// MatchingSchedule is the id of the schedule the script already holds that
// fires with the one given, empty for none, as an import finds the one a
// bundle's replaces. Of several, which a script may hold from before repeats
// were refused, it is the one written as the bundle's is.
func (s *Service) MatchingSchedule(ctx context.Context, scriptID string, m ScheduleMatch) (string, error) {
	if s.Schedules == nil {
		return "", nil
	}
	held, err := s.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: scriptID})
	if err != nil {
		return "", storeErr(err)
	}
	given := &script.Schedule{
		Environment: m.Environment, CronSpec: m.Cron, Timezone: cmp.Or(m.Timezone, script.DefaultTimezone), Params: m.Args,
	}
	id := ""
	for i := range held {
		h := &held[i]
		if firesWith(h, given) && (id == "" || h.CronSpec == given.CronSpec) {
			id = h.ID
		}
	}
	return id, nil
}

func sameArgs(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// scheduleFields is one schedule handler as the commands report it.
func scheduleFields(sc *script.Script, sched *script.Schedule) map[string]any {
	out := map[string]any{
		fieldHandler: sched.ID, fieldKind: KindSchedule, fieldName: sc.Name,
		"cron":       sched.CronSpec,
		"timezone":   sched.Timezone,
		settingArgs:  orEmptyArgs(sched.Params),
		fieldEnabled: sched.Enabled,
		// missed_fires is surfaced because it is the only place a gap shows.
		// The misfire policy collapses a run of missed fires into one run, so
		// the count is what tells an owner the automation was not running.
		"missed_fires": sched.MissedFires,
		fieldCreatedBy: sched.CreatedBy,
	}
	if sched.EndsOn != "" {
		out[fieldEndsOn] = sched.EndsOn
	}
	if sched.Environment != "" {
		out[fieldEnvironment] = sched.Environment
	}
	// DueAt rather than NextRunAt: a paused schedule's stored due time is the
	// fire it is parked on, and reporting it here would tell an author their
	// paused automation is about to run.
	if due := sched.DueAt(); !due.IsZero() {
		out["next_run_at"] = due.UTC()
	}
	if sched.LastFireAt != nil {
		out["last_fire_at"] = sched.LastFireAt.UTC()
	}
	return out
}

func orEmptyArgs(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// scheduleNote states plainly what the schedule will and will not do, so an
// author is never left waiting on a schedule attached to a script nothing may
// execute.
func (s *Service) scheduleNote(ctx context.Context, sc *script.Script, sched *script.Schedule) string {
	if refused := script.RefuseRun(sc); refused != nil {
		return "The schedule is saved, but nothing will execute this script: " + refused.Error() + "."
	}
	if sched.Ended(s.Now()) {
		return "The schedule is saved, but its last day is over, so it starts nothing any more. Give it a later last day, or none."
	}
	if !sched.Enabled {
		return "The schedule is saved and disabled; enable it with command=handler_enable."
	}
	if note := s.environmentNote(ctx, sc, sched.Environment); note != "" {
		return "The schedule is saved. " + note
	}
	return "The platform will run the latest saved version on this cadence, with these parameters, as the script's own principal presenting your captured roles."
}
