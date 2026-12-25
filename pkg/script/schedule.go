package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Schedule bounds.
const (
	// MaxCronSpecLength bounds a cron expression. A standard five-field spec
	// and every descriptor form fit inside it many times over; the cap keeps a
	// pathological string out of the parser and the review surface.
	MaxCronSpecLength = 200

	// MinFireInterval is the closest together two fires of one schedule may
	// be. Standard cron cannot express anything finer than a minute, so this
	// only ever bites the @every descriptor — where "@every 5s" would turn a
	// governed automation into a load generator against the query engine it
	// reaches.
	MinFireInterval = time.Minute

	// DefaultTimezone is the zone a schedule is interpreted in when it names
	// none. UTC rather than the host's local zone: a schedule means the same
	// thing on every replica, and a deployment that moves regions does not
	// silently move its reports.
	DefaultTimezone = "UTC"
)

// FireDateToken is the day of the fire in the schedule's own timezone, the
// token a schedule's bound parameters carry. "${fire_date-7}" is a day before
// it, and lastMonthFirst and lastMonthLast are the ends of the month
// before the fire's: together the ranges the portal offers for a date_range
// that follows the run (#3407).
//
// Their whole job is to pin time-dependence into the run record: a script that
// computed today's date itself would produce a different answer every time it
// ran, and a run nobody can reproduce is not a governed run. Everything else a
// date needs is arithmetic the script does on these values through the date
// module, where it is visible in the source a reviewer read.
const (
	FireDateToken  = "${fire_date}" // #nosec G101 -- a parameter token, not a credential
	lastMonthFirst = "${last_month_first}"
	lastMonthLast  = "${last_month_last}"
)

// daysBefore matches a day before the fire's, at most 999 days before it.
var daysBefore = regexp.MustCompile(`\$\{fire_date-([1-9]\d{0,2})\}`)

// tokenPattern matches any ${...} token, so an unrecognized one is refused at
// authoring time rather than reaching a script as a literal.
var tokenPattern = regexp.MustCompile(`\$\{[^}]*\}`)

// Schedule errors.
var (
	// ErrScheduleNotFound reports a lookup for a schedule that does not exist.
	ErrScheduleNotFound = errors.New("no such schedule")

	// ErrUnknownToken marks a parameter binding that carries a token the
	// vocabulary does not define.
	ErrUnknownToken = errors.New("unknown schedule token")

	// ErrUnknownTimezone marks a zone the runtime could not load. It is a
	// separate sentinel from a bad cron expression because the two have
	// opposite causes: an expression that will not parse is a property of the
	// schedule, while a zone that will not load is a property of the BINARY —
	// the database is compiled in (time/tzdata) and a build that omits it fails
	// every named zone at once. A caller must not treat the second as a reason
	// to change the schedule.
	ErrUnknownTimezone = errors.New("unknown timezone")
)

// Schedule is the cadence one script runs on: the cron expression, the zone it
// is read in, and the parameter values every fire binds.
//
// A schedule is not an authority. It names when the script's latest saved
// version runs and with which parameters, and nothing else; the roles a run
// presents and the connections it may reach are decided at run time by the
// persona filter, which a schedule cannot touch.
type Schedule struct {
	ID       string `json:"id"`
	ScriptID string `json:"script_id"`

	// CronSpec is a standard five-field cron expression or one of the
	// descriptors (@daily, @hourly, @every 30m).
	CronSpec string `json:"cron_spec" example:"0 7 * * 1-5"`
	// Timezone is the IANA zone the spec is read in.
	Timezone string `json:"timezone" example:"America/Los_Angeles"`

	// Params are the values every fire binds, with tokens unexpanded. They are
	// stored as written so the schedule reads as what it means ("report on the
	// day it fires") rather than as whatever date happened to be current when
	// somebody set it.
	Params map[string]any `json:"params,omitempty"`

	Enabled bool `json:"enabled"`

	// EndsOn is the last day the schedule fires, read in its timezone, empty
	// for one that has no end (#3410). A fire on the day itself still happens.
	EndsOn string `json:"ends_on,omitempty" example:"2026-12-31"`

	// NextRunAt is when the next fire is due, and zero when the expression has
	// no further fire at all. It is the materializer's efficiency index, not
	// its correctness guarantee: two replicas may read the same due schedule,
	// and what stops them producing two runs is the unique index on the run
	// they insert.
	//
	// While the schedule is disabled the field still holds the fire it was
	// paused on, because resuming picks up from there. What a READER is told is
	// DueAt, which is empty for a paused schedule; see MarshalJSON.
	NextRunAt time.Time `json:"next_run_at,omitzero"`
	// LastFireAt is the fire time of the most recent run this schedule
	// produced, empty until it has produced one.
	LastFireAt *time.Time `json:"last_fire_at,omitempty"`
	// MissedFires counts fires that came due while the platform was not
	// materializing them, cumulatively. Catching up on them is deliberately
	// not attempted (see NextFire), so the count is the visible record of the
	// gap.
	MissedFires int `json:"missed_fires"`

	CreatedBy string    `json:"created_by,omitempty" example:"jane@example.com"`
	UpdatedBy string    `json:"updated_by,omitempty" example:"jane@example.com"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Environment is the application environment the schedule's runs
	// execute in, empty for the last (#2696).
	Environment string `json:"environment,omitempty" example:"dev"`
}

// DueAt reports when this schedule's next fire is due, and the zero time when
// no fire is due at all.
//
// A disabled schedule has no next fire. Its stored NextRunAt is the fire it was
// paused on, kept so that resuming picks up where the pause began, and stating
// it to a reader announces a fire that will not happen: the materializer's own
// predicate requires the schedule to be enabled. Every surface that tells
// somebody when a schedule fires next asks this rather than reading the field.
func (s Schedule) DueAt() time.Time {
	if !s.Enabled {
		return time.Time{}
	}
	return s.NextRunAt
}

// MarshalJSON renders the schedule as a reader may act on it, which differs
// from the stored row in exactly one field: next_run_at is DueAt.
//
// It lives here rather than in each of the surfaces that serve a Schedule
// because the rule is a property of the schedule, not of any one payload — the
// admin API, the portal API, and the manage_script response all serve this
// struct, and a rule applied in three places is a rule that drifts in one.
func (s Schedule) MarshalJSON() ([]byte, error) {
	type schedulePayload Schedule
	out := schedulePayload(s)
	out.NextRunAt = s.DueAt()
	//nolint:wrapcheck // a MarshalJSON returns the encoder's own error; wrapping it
	// would change what json.Marshal reports about the value it could not encode.
	return json.Marshal(out)
}

// Cron is a parsed cron expression bound to its timezone.
//
// Parsing is all this domain takes from the cron library: the schedule's
// timing is computed from the row on demand, and no goroutine anywhere waits
// on a cron ticker. What fires a run is the run queue's own due predicate, so
// there is one scheduler in the platform and it is the queue.
type Cron struct {
	schedule cron.Schedule
	loc      *time.Location
	// end is the instant from which nothing fires, zero for never.
	end time.Time
}

// Next returns the first fire strictly after t, zero when there is none.
func (c Cron) Next(t time.Time) time.Time {
	at := c.schedule.Next(t.In(c.loc))
	if c.past(at) {
		return time.Time{}
	}
	return at
}

// past reports whether at is after the last day.
func (c Cron) past(at time.Time) bool {
	return !c.end.IsZero() && !at.Before(c.end)
}

// Location returns the zone the expression is read in.
func (c Cron) Location() *time.Location { return c.loc }

// FiresBetween returns the fires in [from, to), at most limit of them, and how
// many fires the window holds in all. The count is not capped: a caller that
// draws the fires still states how many there were when it was not handed
// every one. A non-positive limit returns the count alone.
//
// It walks Next, the same function the materializer advances a schedule with,
// so a fire listed here is a fire the scheduler makes, across a DST transition
// and for the @every descriptor alike.
func (c Cron) FiresBetween(from, to time.Time, limit int) (fires []time.Time, count int) {
	fires, count, _ = c.FireSpan(from, to, limit)
	return fires, count
}

// FireSpan is FiresBetween that also returns the window's last fire, zero when
// it holds none. A caller handed fewer fires than the window holds still knows
// how far they reach (#1933): an every-minute schedule cut at its 500th fire
// runs to the end of the day, not to 8:19.
func (c Cron) FireSpan(from, to time.Time, limit int) (fires []time.Time, count int, last time.Time) {
	fires = make([]time.Time, 0, min(max(limit, 0), fireSliceHint))
	// Next is strictly after its argument, so the walk starts one nanosecond
	// before the window to admit a fire on its first instant.
	for at := c.Next(from.Add(-time.Nanosecond)); !at.IsZero() && at.Before(to); at = c.Next(at) {
		if count < limit {
			fires = append(fires, at)
		}
		count++
		last = at
	}
	return fires, count, last
}

// fireSliceHint bounds the capacity FiresBetween reserves up front, so a large
// limit over a sparse schedule does not allocate for fires that never come.
const fireSliceHint = 512

// ParseCron parses a cron expression in a timezone. An empty timezone is UTC.
func ParseCron(spec, timezone string) (Cron, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return Cron{}, errors.New("a schedule needs a cron expression, for example \"0 7 * * 1-5\" for 07:00 on weekdays")
	}
	if len(spec) > MaxCronSpecLength {
		return Cron{}, fmt.Errorf("the cron expression is %d characters, over the %d-character limit", len(spec), MaxCronSpecLength)
	}
	loc, err := loadTimezone(timezone)
	if err != nil {
		return Cron{}, err
	}
	parsed, err := parseSpec(spec)
	if err != nil {
		return Cron{}, fmt.Errorf("the cadence %q is not a cron expression: %w", spec, err)
	}
	c := Cron{schedule: parsed, loc: loc}
	if err := c.checkCadence(); err != nil {
		return Cron{}, err
	}
	return c, nil
}

// checkCadence refuses an expression that fires faster than MinFireInterval,
// and one that never fires at all.
//
// A spec like "0 0 30 2 *" (February 30th) parses and then returns a zero time
// forever. Accepting it would store a schedule that silently does nothing,
// which is worse than refusing it: the author believes they scheduled
// something.
func (c Cron) checkCadence() error {
	base := time.Now().In(c.loc)
	first := c.schedule.Next(base)
	if first.IsZero() {
		return errors.New("this cron expression never fires; check the day and month fields")
	}
	second := c.schedule.Next(first)
	if !second.IsZero() && second.Sub(first) < MinFireInterval {
		return fmt.Errorf("this schedule would fire every %s; a script may fire at most once a minute", second.Sub(first))
	}
	return nil
}

// loadTimezone resolves an IANA timezone name, defaulting to UTC.
//
// The zone database is compiled into the binary (cmd/mcp-data-platform imports
// time/tzdata), because the release image is built FROM scratch and carries no
// /usr/share/zoneinfo: without it every named zone would resolve on a
// developer's machine and fail on the deployed one.
func loadTimezone(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("the zone %q is not a known timezone (%w); use an IANA name such as America/Los_Angeles or UTC",
			name, ErrUnknownTimezone)
	}
	return loc, nil
}

// Validate checks that a schedule is well-formed against the parameter
// contract of the version it will execute.
//
// The parameter check is done here, when the schedule is set, rather than at
// the fire — a schedule whose bindings do not satisfy the contract would
// otherwise fail silently every night, with nobody watching.
func (s *Schedule) Validate(params []Param) error {
	if s.ScriptID == "" {
		return errors.New("a schedule needs a script")
	}
	cronSpec, err := s.Cron()
	if err != nil {
		return err
	}
	// Bind against a representative fire so a token that expands to a value
	// the contract refuses (a ${fire_date} bound to an int parameter) is
	// caught now rather than at the first fire.
	_, err = BindScheduleParams(params, s.Params, time.Now().In(cronSpec.Location()), cronSpec.Location())
	return err
}

// ScheduleRequest is a surface's request to set a script's schedule.
type ScheduleRequest struct {
	CronSpec string
	Timezone string
	// Params are the bindings, with tokens as written.
	Params map[string]any
	// Enabled is a pointer so a request that does not mention it leaves an
	// existing schedule's state alone; a new schedule with nothing said is on,
	// because setting a schedule is asking for it to run.
	Enabled *bool
	// EndsOn is the last day it fires, empty for no end; nil leaves an existing
	// schedule's.
	EndsOn *string
	// Actor is who is making the change, recorded on the row.
	Actor string
}

// BuildSchedule turns a request into the schedule to store, validated against
// the live record's parameter contract — which is what its fires will bind
// against, because a run executes the latest saved version — and with its
// first fire computed.
//
// prev, when non-nil, is the schedule being replaced: its identity and its
// creator survive an edit of the cadence, because the runs that point at it
// point at the same automation.
func BuildSchedule(sc *Script, prev *Schedule, req ScheduleRequest, now time.Time) (*Schedule, error) {
	if sc.Library {
		return nil, errLibraryNotRun
	}
	contract := sc.Params
	sched := &Schedule{
		ScriptID:  sc.ID,
		CronSpec:  strings.TrimSpace(req.CronSpec),
		Timezone:  strings.TrimSpace(req.Timezone),
		Params:    req.Params,
		Enabled:   true,
		CreatedBy: req.Actor,
		UpdatedBy: req.Actor,
	}
	if sched.Timezone == "" {
		sched.Timezone = DefaultTimezone
	}
	if prev != nil {
		sched.ID, sched.CreatedBy, sched.Enabled, sched.EndsOn = prev.ID, prev.CreatedBy, prev.Enabled, prev.EndsOn
	}
	if req.EndsOn != nil {
		sched.EndsOn = strings.TrimSpace(*req.EndsOn)
	}
	if req.Enabled != nil {
		sched.Enabled = *req.Enabled
	}
	if err := sched.Validate(contract); err != nil {
		return nil, err
	}
	cronSpec, err := sched.Cron()
	if err != nil {
		return nil, err
	}
	// The first fire is computed from now, not carried over from the schedule
	// being replaced: changing a cadence means the old cadence's next fire is
	// no longer a fire this schedule has.
	sched.NextRunAt = cronSpec.Next(now)
	if sched.NextRunAt.IsZero() && (prev == nil || req.EndsOn != nil) {
		return nil, fmt.Errorf("the schedule would never start a run: it ends on %s, before its first one", sched.EndsOn)
	}
	return sched, nil
}

// ScheduleFire is what one materialization pass concluded about a schedule:
// which fire to materialize, how many were stepped over to reach it, and where
// the schedule moves to.
type ScheduleFire struct {
	// At is the fire to materialize, meaningful only when Due is true.
	At time.Time
	// Missed counts the fires stepped over without materializing.
	Missed int
	// Next is the due time to store, zero when the expression has no further
	// fire.
	Next time.Time
	// Due reports whether At should be materialized at all.
	Due bool
}

// NextFire returns the fire a due schedule should materialize now, the number
// of fires that were missed before it, and the next due time to store.
//
// The misfire policy is fire-once-latest. After a gap — a stopped worker, a
// restored database — the schedule materializes ONE run, for the most recent
// fire that has come due, and counts the rest as missed. Catching up would
// mean a burst of identical reports against the warehouse the moment the
// platform came back, each computing a date nobody is waiting on any more,
// which is a worse failure than a visible gap. A backfill somebody actually
// wants is a run_script call with the parameters they want.
//
// Due is false when nothing is due yet, and when the schedule is further
// behind than one pass will walk.
func (s *Schedule) NextFire(c Cron, now time.Time) ScheduleFire {
	if s.NextRunAt.IsZero() || s.NextRunAt.After(now) {
		return ScheduleFire{Next: s.NextRunAt}
	}
	// A release that knew no last day may have stored a fire after it.
	if c.past(s.NextRunAt) {
		return ScheduleFire{}
	}
	fire, missed := s.NextRunAt, 0
	for range maxCatchupWalk {
		candidate := c.Next(fire)
		if candidate.IsZero() || candidate.After(now) {
			return ScheduleFire{At: fire, Missed: missed, Next: candidate, Due: true}
		}
		missed++
		fire = candidate
	}
	// Further behind than one pass will walk. Nothing is materialized for a
	// fire this stale: the pass records how far it got and the next one
	// continues from there, so catching up converges without ever producing
	// the storm the policy exists to prevent.
	return ScheduleFire{Missed: missed, Next: fire}
}

// maxCatchupWalk bounds how many fires one materialization pass steps over. A
// minute-granularity schedule reaches it after roughly a year of downtime.
const maxCatchupWalk = 600000

// BindScheduleParams expands the schedule's tokens against a fire time and
// binds the result to the script's parameter contract.
//
// Expansion happens here, at materialization, and the expanded values are what
// the run row stores. That is what makes a scheduled run reproducible: the run
// records the date it was computing for, so re-running it later with the same
// parameters asks the same question, rather than asking about whatever day the
// re-run happens on.
func BindScheduleParams(defs []Param, raw map[string]any, fire time.Time, loc *time.Location) (map[string]any, error) {
	// A caller-bound parameter reads the caller, and a fire has none (#1846).
	for _, p := range defs {
		if p.Bind != "" {
			return nil, fmt.Errorf("parameter %q is bound to %s, and a schedule has no caller to read it from; run this script on request", p.Name, p.Bind)
		}
	}
	expanded := make(map[string]any, len(raw))
	for name, value := range raw {
		v, err := expandToken(value, fire, loc)
		if err != nil {
			return nil, fmt.Errorf("parameter %q: %w", name, err)
		}
		expanded[name] = v
	}
	return BindParams(defs, expanded)
}

// expandToken substitutes the token vocabulary inside one bound value: a
// string, or the ends of a date range. Every other value passes through
// untouched.
func expandToken(value any, fire time.Time, loc *time.Location) (any, error) {
	if ends, ok := value.(map[string]any); ok {
		out := make(map[string]any, len(ends))
		for key, end := range ends {
			text, isText := end.(string)
			if !isText {
				out[key] = end
				continue
			}
			v, err := expandToken(text, fire, loc)
			if err != nil {
				return nil, err
			}
			out[key] = v
		}
		return out, nil
	}
	s, ok := value.(string)
	if !ok {
		return value, nil
	}
	s = expandDays(s, fire.In(loc))
	if leftover := tokenPattern.FindString(s); leftover != "" {
		return nil, fmt.Errorf("the value contains %s, which is not a token this platform defines (%w); a schedule may use %s, ${fire_date-7} for a day before it, %s and %s",
			leftover, ErrUnknownToken, FireDateToken, lastMonthFirst, lastMonthLast)
	}
	return s, nil
}

// noon is the hour a day is reckoned at, far from every change of the clocks.
const noon = 12

// expandDays replaces the day tokens in s for a fire on day.
func expandDays(s string, day time.Time) string {
	if !strings.Contains(s, "${") {
		return s
	}
	first := time.Date(day.Year(), day.Month(), 1, noon, 0, 0, 0, time.UTC)
	s = strings.NewReplacer(
		FireDateToken, day.Format(DateLayout),
		lastMonthFirst, first.AddDate(0, -1, 0).Format(DateLayout),
		lastMonthLast, first.AddDate(0, 0, -1).Format(DateLayout),
	).Replace(s)
	return daysBefore.ReplaceAllStringFunc(s, func(token string) string {
		n, _ := strconv.Atoi(daysBefore.FindStringSubmatch(token)[1]) // the pattern matched digits
		return time.Date(day.Year(), day.Month(), day.Day()-n, noon, 0, 0, 0, time.UTC).Format(DateLayout)
	})
}

// Materialization is what one attempt to create a scheduled run produced.
type Materialization string

// Materialization outcomes.
const (
	// MaterializedRun means this caller inserted the run.
	MaterializedRun Materialization = "run"
	// MaterializedSkippedOverlap means the previous run of this schedule was
	// still open, so a skipped_overlap row was recorded instead. The skip is a
	// row rather than a log line because a report that quietly stopped
	// producing is exactly the failure a schedule is supposed to make visible.
	MaterializedSkippedOverlap Materialization = "skipped_overlap"
	// MaterializedDuplicate means another replica materialized this fire
	// first. It is the normal outcome of racing materializers, not a fault.
	MaterializedDuplicate Materialization = "duplicate"
)

// ScheduleFilter selects schedules for a listing.
type ScheduleFilter struct {
	// ScriptID scopes the listing to one script.
	ScriptID string
	// ScriptIDs scopes the listing to a set of scripts, which is how a caller
	// lists the schedules it may see without reading the rest and discarding
	// them. An EMPTY, non-nil slice means "no scripts" and matches nothing —
	// the distinction matters, because a caller who can see nothing must not
	// fall through to an unfiltered listing.
	ScriptIDs []string
	// Enabled, when set, scopes the listing to enabled or disabled schedules.
	Enabled *bool
	// Limit caps the rows returned; zero means the store default.
	Limit int
}

// ScheduleStore persists schedules and materializes the runs they produce.
//
// Materialization lives here rather than on RunStore because its correctness
// is a property of the schedule, not of the queue: what makes a fire happen
// once across every replica is the unique index this store's insert conflicts
// against.
type ScheduleStore interface {
	// SetSchedule creates a schedule when its ID is empty and replaces the
	// schedule with its ID otherwise, which must be one of its script's. A
	// script may hold several schedules (#2434); each fires on its own and
	// its runs carry its id.
	SetSchedule(ctx context.Context, s *Schedule) error

	// ScheduleByID returns one schedule, or ErrScheduleNotFound.
	ScheduleByID(ctx context.Context, id string) (*Schedule, error)

	// ListSchedules returns schedules matching the filter.
	ListSchedules(ctx context.Context, filter ScheduleFilter) ([]Schedule, error)

	// EnableSchedule turns one schedule on or off, recording who did it.
	EnableSchedule(ctx context.Context, id string, enabled bool, actor string) error

	// DueSchedules returns enabled schedules whose next fire has arrived.
	DueSchedules(ctx context.Context, now time.Time, limit int) ([]Schedule, error)

	// MaterializeRun inserts one scheduled run, reporting what happened: the
	// run was created, it was skipped because the previous one is still open,
	// or another replica got there first.
	MaterializeRun(ctx context.Context, r *Run) (Materialization, error)

	// AdvanceSchedule moves a schedule forward after a materialization pass.
	// It is conditional on the schedule still being where the caller found it,
	// so two replicas that walked the same fire do not double-count the misses
	// or move the schedule twice. It reports whether the row moved.
	AdvanceSchedule(ctx context.Context, adv ScheduleAdvance) (bool, error)
}

// ScheduleAdvance is one conditional step forward of a schedule.
type ScheduleAdvance struct {
	// ID names the schedule and From is where the caller found NextRunAt. The
	// update applies only if the row still carries From, which is what makes
	// the step idempotent across replicas.
	ID   string
	From time.Time
	// Next is the fire time to store — zero when the expression has no further
	// fire, which parks the schedule rather than leaving it perpetually due —
	// and Fired, when non-zero, is the fire this pass materialized.
	Next  time.Time
	Fired time.Time
	// Missed is added to the schedule's cumulative missed-fire count.
	Missed int
}
