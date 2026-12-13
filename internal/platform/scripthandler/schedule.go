package scripthandler

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// errNoSchedules is a deployment that cannot store a schedule.
var errNoSchedules = fmt.Errorf("this deployment cannot store schedules: %w", ErrInvalid)

// setSchedule adds a schedule to the script, or replaces the one req names.
// A schedule a script already holds with the same cadence and arguments is
// refused, naming it: a repeated call would otherwise double the runs.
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
		CronSpec: req.Cron, Timezone: req.Timezone, Params: req.Args, Actor: req.Email,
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
	if prev == nil {
		if err := checkNewSchedule(sc, held, sched); err != nil {
			return nil, err
		}
	}
	if err := s.Schedules.SetSchedule(ctx, sched); err != nil {
		return nil, storeOr(err)
	}
	out := s.withFire(ctx, scheduleFields(sc, sched), sc, sched)
	out["message"] = s.scheduleNote(ctx, sc, sched)
	return out, nil
}

// moveSchedule points the schedule id at env. A schedule the script already
// holds in env on the same cadence with the same arguments is refused, naming
// it, as a new one is: two of them would double the runs there (#3030).
func (s *Service) moveSchedule(ctx context.Context, sc *script.Script, id, env, by string) error {
	sched, err := s.Schedules.ScheduleByID(ctx, id)
	if err != nil {
		return storeOr(err)
	}
	held, err := s.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptID: sc.ID})
	if err != nil {
		return storeErr(err)
	}
	sched.Environment, sched.UpdatedBy = env, by
	others := slices.DeleteFunc(slices.Clone(held), func(h script.Schedule) bool { return h.ID == id })
	if dup := sameSchedule(others, sched); dup != nil {
		return fmt.Errorf("script %s already has schedule handler %s on %s (%s) with these args in %s: %w",
			sc.Name, dup.ID, dup.CronSpec, dup.Timezone, environmentName(dup.Environment), ErrInvalid)
	}
	if err := s.Schedules.SetSchedule(ctx, sched); err != nil {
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

// checkNewSchedule refuses adding sched to a script that holds the most
// schedules a script may, or one on its cadence with its arguments.
func checkNewSchedule(sc *script.Script, held []script.Schedule, sched *script.Schedule) error {
	if len(held) >= MaxPerKind {
		return fmt.Errorf("script %s already has %d schedule handlers, the most a script may hold: %w", sc.Name, len(held), ErrNotAllowed)
	}
	if dup := sameSchedule(held, sched); dup != nil {
		return fmt.Errorf("script %s already has schedule handler %s on %s (%s) with these args in %s: %w",
			sc.Name, dup.ID, dup.CronSpec, dup.Timezone, environmentName(dup.Environment), ErrInvalid)
	}
	return nil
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

// SameSchedule reports whether the schedule handler id fires in the
// environment, on the cadence and with the arguments given, as an import
// matches a bundle's schedule to one the script already holds. A schedule in
// another environment is another schedule (#3030).
func (s *Service) SameSchedule(ctx context.Context, id string, m ScheduleMatch) (bool, error) {
	if s.Schedules == nil {
		return false, errNoSchedules
	}
	sched, err := s.Schedules.ScheduleByID(ctx, id)
	if err != nil {
		return false, storeOr(err)
	}
	if m.Timezone == "" {
		m.Timezone = script.DefaultTimezone
	}
	return sched.Environment == m.Environment && sched.CronSpec == m.Cron &&
		sched.Timezone == m.Timezone && sameArgs(sched.Params, m.Args), nil
}

// sameSchedule is the schedule in held with sched's environment, cadence and
// arguments. The same cadence in another environment is not a repeat: each
// environment runs its own schedule (#3030).
func sameSchedule(held []script.Schedule, sched *script.Schedule) *script.Schedule {
	for i := range held {
		h := &held[i]
		if h.Environment == sched.Environment && h.CronSpec == sched.CronSpec &&
			h.Timezone == sched.Timezone && sameArgs(h.Params, sched.Params) {
			return h
		}
	}
	return nil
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
	if !sched.Enabled {
		return "The schedule is saved and disabled; enable it with command=handler_enable."
	}
	if note := s.environmentNote(ctx, sc, sched.Environment); note != "" {
		return "The schedule is saved. " + note
	}
	return "The platform will run the latest saved version on this cadence, with these parameters, as the script's own principal presenting your captured roles."
}
