package schedlist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// What a mark of the timeline is.
const (
	markDone    = "done"
	markFailed  = "failed"
	markSkipped = "skipped"
	markOther   = "other"
	markRunning = "running"
	markPlanned = "planned"
	markPaused  = "paused"
)

// span is how much time the timeline shows, and how many marks one schedule
// has at the most before its row is drawn as a band.
type span struct {
	days, marks int
	step        time.Duration
}

var spans = map[string]span{
	"day": {1, 24, time.Hour}, "week": {7, 56, 6 * time.Hour}, "quarter": {91, 45, 7 * 24 * time.Hour},
}

const (
	// crowded is how many automations in one minute are said to be many.
	crowded = 3
	// oddMarks is the most failed or skipped runs a band still shows.
	oddMarks = 100
	// counted bounds the runs of one schedule the busiest minute looks at.
	counted = 2000
	// firstYear and lastYear bound the day a timeline begins at.
	firstYear, lastYear = 2000, 2100
	wholeDay            = 24 * time.Hour
	secondsPerMinute    = 60
	// busyDays is the longest time the busiest minute is looked for in: over
	// three months no minute says much.
	busyDays = 7
)

// Timeline is what ran and will run in a time.
type Timeline struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Now  time.Time `json:"now"`
	// Rows are the schedules that match, the one that starts first first; one
	// without a run in this time has no marks.
	Rows []Row `json:"rows"`
	// Starts is how many runs start in each step: an hour of a day, six hours
	// of a week, a week of three months. Bands are left out.
	Starts []int `json:"starts"`
	// Busy is the minute at which the most automations start, over all
	// schedules and not only those that match; absent below three.
	Busy *Busy `json:"busy,omitempty"`
	// Clocks are the days in this time on which the clocks change.
	Clocks []ClockChange `json:"clocks"`
	listquery.Counts
	ProjectGone bool `json:"project_gone,omitempty"`
}

// Row is one schedule on the timeline.
type Row struct {
	Schedule Schedule `json:"schedule"`
	// Counts is how many runs there are of each kind.
	Counts map[string]int `json:"counts"`
	// Band is that there are too many to show each: Marks then holds only the
	// ones that failed or were skipped.
	Band  bool   `json:"band,omitempty"`
	Marks []Mark `json:"marks"`
}

// Mark is one run.
type Mark struct {
	At    time.Time `json:"at"`
	What  string    `json:"what" example:"done" enums:"done,failed,skipped,other,running,planned,paused"`
	RunID string    `json:"run_id,omitempty" example:"dpx_7c1e90"`
}

// Busy is a minute at which many automations start.
type Busy struct {
	At time.Time `json:"at"`
	// Schedules are the ones that start then, and Automations how many
	// automations they belong to.
	Schedules   []string `json:"schedules"`
	Automations int      `json:"automations" example:"5"`
}

// ClockChange is a day on which the clocks go forward or back.
type ClockChange struct {
	Day     string `json:"day" example:"2027-03-14"`
	Forward bool   `json:"forward"`
}

// timeline lays the schedules out on a day, a week or three months.
//
// @Summary      Lay out what ran and will run
// @Description  The runs of every schedule in a day, a week (Monday to Sunday) or 13 weeks: those that started with their result, and the planned ones. Takes the search words and filters of GET /portal/schedules/list. Busy is the minute at which the most automations start, from three on. Everyone signed in sees every schedule.
// @Tags         Scripts
// @Produce      json
// @Param        by    query  string  false  "day (default), week or quarter"  Enums(day, week, quarter)
// @Param        from  query  string  false  "A day in it, such as 2026-12-24; today without it"
// @Param        tz    query  string  false  "Time zone of the days"
// @Param        q     query  string  false  "Search words"
// @Success      200  {object}  Timeline
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/schedules/timeline [get]
func (a *api) timeline(w http.ResponseWriter, r *http.Request) {
	a.answer(w, r, func(ctx context.Context, all []Schedule, projects *linkfilter.Projects) (any, error) {
		l := columns(projects, a.Caller(r))
		req, err := listquery.Read(r, l.Fields())
		if err != nil {
			return nil, err
		}
		out, sp, err := a.window(r)
		if err != nil {
			return nil, err
		}
		out.ProjectGone = projects.Keep(&req)
		req.Page, req.PerPage = 1, max(len(all), 1)
		var shown []Schedule
		shown, out.Counts = l.Of(all, req)
		past, err := a.past(ctx, shown, out, sp)
		if err != nil {
			return nil, err
		}
		for i := range shown {
			out.Rows = append(out.Rows, lay(&shown[i], past[shown[i].ID], out, sp))
		}
		slices.SortStableFunc(out.Rows, func(x, y Row) int { return cmp.Compare(first(x), first(y)) })
		out.Starts = starts(out, sp)
		if sp.days > busyDays {
			return out, nil
		}
		out.Busy, err = a.busiest(ctx, all, out)
		return out, err
	})
}

func first(r Row) int64 {
	if len(r.Marks) == 0 {
		if r.Band {
			return 0
		}
		return math.MaxInt64
	}
	return r.Marks[0].At.Unix()
}

// window is the time a request asks for, in the caller's zone.
func (a *api) window(r *http.Request) (*Timeline, span, error) {
	q := r.URL.Query()
	by := cmp.Or(q.Get("by"), "day")
	sp, ok := spans[by]
	if !ok {
		return nil, sp, &listquery.RefusedError{Msg: "by is day, week or quarter"}
	}
	zone, err := time.LoadLocation(cmp.Or(q.Get("tz"), "UTC"))
	if err != nil {
		return nil, sp, &listquery.RefusedError{Msg: "tz is a time zone such as America/New_York"}
	}
	now := a.Now()
	day := now.In(zone)
	if from := q.Get("from"); from != "" {
		if day, err = time.ParseInLocation(time.DateOnly, from, zone); err != nil || day.Year() < firstYear || day.Year() > lastYear {
			return nil, sp, &listquery.RefusedError{Msg: "from is a day such as 2026-12-24"}
		}
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	if by != "day" {
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	}
	out := &Timeline{From: start, To: start.AddDate(0, 0, sp.days), Now: now.UTC(), Rows: []Row{}, Clocks: []ClockChange{}}
	for d := start; d.Before(out.To); d = d.AddDate(0, 0, 1) {
		if change := d.AddDate(0, 0, 1).Sub(d) - wholeDay; change != 0 {
			out.Clocks = append(out.Clocks, ClockChange{Day: d.Format(time.DateOnly), Forward: change < 0})
		}
	}
	return out, sp, nil
}

// history is the runs one schedule started in the time.
type history struct {
	counts map[string]int
	marks  []Mark
}

// pastStmt reads for each schedule how many runs of each kind it started, with
// the first ones, and every one that did not work up to a bound.
const pastStmt = `WITH ran AS (
	SELECT r.schedule_id, r.id, r.fire_time, CASE r.status WHEN 'succeeded' THEN 'done' WHEN 'approved' THEN 'done' WHEN 'failed' THEN 'failed'
	           WHEN 'skipped_overlap' THEN 'skipped' WHEN 'running' THEN 'running' WHEN 'pending' THEN 'running' ELSE 'other' END AS what
	  FROM script_runs r
	 WHERE r.schedule_id = ANY($1::uuid[]) AND r.continues_run_id IS NULL AND r.fire_time >= $2 AND r.fire_time < $3),
	numbered AS (SELECT ran.*, COUNT(*) OVER (PARTITION BY schedule_id, what) AS n,
	           row_number() OVER (PARTITION BY schedule_id, what ORDER BY fire_time) AS nth FROM ran)
	SELECT schedule_id::text, id, fire_time, what, n FROM numbered
	 WHERE nth <= CASE WHEN what IN ('failed', 'skipped') THEN $5::bigint ELSE $4::bigint END ORDER BY fire_time`

func (a *api) past(ctx context.Context, shown []Schedule, t *Timeline, sp span) (map[string]*history, error) {
	out := make(map[string]*history, len(shown))
	ids := make([]string, len(shown))
	for i := range shown {
		ids[i] = shown[i].ID
	}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the runs", SQL: pastStmt, Args: []any{pq.Array(ids), t.From, t.To, sp.marks + 1, oddMarks}}, func(rows *sql.Rows) error {
		var id string
		var m Mark
		var n int
		if err := rows.Scan(&id, &m.RunID, &m.At, &m.What, &n); err != nil {
			return fmt.Errorf("a run: %w", err)
		}
		h := out[id]
		if h == nil {
			h = &history{counts: map[string]int{}}
			out[id] = h
		}
		m.At = m.At.UTC()
		h.counts[m.What] = n
		h.marks = append(h.marks, m)
		return nil
	})
	return out, err
}

// lay puts one schedule's runs and planned runs on the timeline.
func lay(s *Schedule, past *history, t *Timeline, sp span) Row {
	row := Row{Schedule: *s, Counts: map[string]int{}, Marks: []Mark{}}
	if past != nil {
		row.Counts, row.Marks = past.counts, past.marks
	}
	fires, n := s.planned(t, sp.marks+1)
	if n > 0 {
		what := markPlanned
		if s.State == StatePaused || s.State == StateOff {
			what = markPaused
		}
		row.Counts[what] = n
		for _, at := range fires {
			row.Marks = append(row.Marks, Mark{At: at.UTC(), What: what})
		}
	}
	total := 0
	for _, n := range row.Counts {
		total += n
	}
	if row.Band = total > sp.marks; row.Band {
		row.Marks = slices.DeleteFunc(row.Marks, func(m Mark) bool { return m.What != markFailed && m.What != markSkipped })
	}
	return row
}

// planned is the runs of the time that are still to come, the first up to limit
// and how many there are.
func (s *Schedule) planned(t *Timeline, limit int) (fires []time.Time, n int) {
	if s.cron == nil {
		return nil, 0
	}
	from := t.From
	if t.Now.After(from) {
		from = t.Now
	}
	return s.cron.FiresBetween(from, t.To, limit)
}

func starts(t *Timeline, sp span) []int {
	out := make([]int, max(int(t.To.Sub(t.From)/sp.step), 1))
	for _, row := range t.Rows {
		if row.Band {
			continue
		}
		for _, m := range row.Marks {
			if m.What != markPaused {
				out[min(max(int(m.At.Sub(t.From)/sp.step), 0), len(out)-1)]++
			}
		}
	}
	return out
}

// busiest finds the minute at which the most automations started or will.
func (a *api) busiest(ctx context.Context, all []Schedule, t *Timeline) (*Busy, error) {
	at := map[int64]map[string][]string{}
	add := func(minute time.Time, automation, schedule string) {
		k := minute.Unix() / secondsPerMinute
		if at[k] == nil {
			at[k] = map[string][]string{}
		}
		at[k][automation] = append(at[k][automation], schedule)
	}
	for i := range all {
		if s := &all[i]; s.State == StateOn || s.State == StateRunning || s.State == StateOverdue {
			fires, _ := s.planned(t, counted)
			for _, f := range fires {
				add(f, s.Automation.ID, s.ID)
			}
		}
	}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "the busiest minute", SQL: `SELECT date_trunc('minute', r.fire_time), r.script_id::text, r.schedule_id::text FROM script_runs r
		 WHERE r.schedule_id IS NOT NULL AND r.continues_run_id IS NULL AND r.fire_time >= $1 AND r.fire_time < $2
		   AND r.created_at >= $1::timestamptz - INTERVAL '1 day' AND date_trunc('minute', r.fire_time) IN (
		       SELECT date_trunc('minute', x.fire_time) FROM script_runs x
		        WHERE x.schedule_id IS NOT NULL AND x.fire_time >= $1 AND x.fire_time < $2 AND x.created_at >= $1::timestamptz - INTERVAL '1 day'
		        GROUP BY 1 HAVING COUNT(DISTINCT x.script_id) >= $3 ORDER BY COUNT(DISTINCT x.script_id) DESC, 1 LIMIT 1)`, Args: []any{t.From, t.To, crowded}}, func(rows *sql.Rows) error {
		var minute time.Time
		var automation, schedule string
		if err := rows.Scan(&minute, &automation, &schedule); err != nil {
			return fmt.Errorf("a busy minute: %w", err)
		}
		add(minute, automation, schedule)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return most(at), nil
}

// most is the fullest minute, the earliest of several, nil when none is.
func most(at map[int64]map[string][]string) *Busy {
	var best int64
	for k, held := range at {
		if n := len(at[best]); len(held) > n || (len(held) == n && k < best) {
			best = k
		}
	}
	if len(at[best]) < crowded {
		return nil
	}
	b := &Busy{At: time.Unix(best*secondsPerMinute, 0).UTC(), Automations: len(at[best]), Schedules: []string{}}
	for _, schedules := range at[best] {
		b.Schedules = append(b.Schedules, schedules...)
	}
	slices.Sort(b.Schedules)
	b.Schedules = slices.Compact(b.Schedules)
	return b
}

// Preview is what an expression means.
type Preview struct {
	// Runs are the next five times it starts a run, fewer when it ends before.
	Runs []time.Time `json:"runs"`
	// Refusal says why it cannot be used; the save says the same.
	Refusal string `json:"refusal,omitempty" example:"the schedule would never start a run"`
	// Also are other automations that start at the minute of the first run, by
	// name and at most three, and AlsoTotal how many there are.
	Also      []string `json:"also"`
	AlsoTotal int      `json:"also_total" example:"4"`
}

// previewed is how many runs a preview shows.
const previewed = 5

// preview says what an expression means before it is saved.
//
// @Summary      Preview a schedule
// @Description  The next five runs of an expression, why it cannot be used, and which other automations start at the same minute. Saves nothing.
// @Tags         Scripts
// @Produce      json
// @Param        cron      query  string  true   "The expression"
// @Param        timezone  query  string  false  "Its time zone (UTC)"
// @Param        ends_on   query  string  false  "Its last day"
// @Param        except    query  string  false  "Id of the automation it is for, which is not counted among the others"
// @Success      200  {object}  Preview
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/schedules/preview [get]
func (a *api) preview(w http.ResponseWriter, r *http.Request) {
	a.answer(w, r, func(_ context.Context, all []Schedule, _ *linkfilter.Projects) (any, error) {
		q := r.URL.Query()
		return previewOf(all, proposed{q.Get("cron"), q.Get("timezone"), q.Get("ends_on"), q.Get("except")}, a.Now()), nil
	})
}

// proposed is a schedule that is not saved, and the automation it is for.
type proposed struct{ spec, zone, ends, except string }

func previewOf(all []Schedule, p proposed, now time.Time) Preview {
	out := Preview{Runs: []time.Time{}, Also: []string{}}
	built, err := script.BuildSchedule(&script.Script{ID: "preview"}, nil, script.ScheduleRequest{CronSpec: p.spec, Timezone: p.zone, EndsOn: &p.ends}, now)
	if err != nil {
		out.Refusal = err.Error()
		return out
	}
	cron, err := built.Cron()
	if err != nil {
		out.Refusal = err.Error()
		return out
	}
	for at := cron.Next(now); !at.IsZero() && len(out.Runs) < previewed; at = cron.Next(at) {
		out.Runs = append(out.Runs, at.UTC())
	}
	if len(out.Runs) == 0 || strings.HasPrefix(strings.TrimSpace(p.spec), "@every") {
		return out
	}
	out.beside(all, p.except)
	return out
}

// beside adds the other automations that start at the minute of the first run.
func (p *Preview) beside(all []Schedule, except string) {
	minute := p.Runs[0].Truncate(time.Minute)
	seen := map[string]bool{except: true}
	for i := range all {
		s := &all[i]
		if seen[s.Automation.ID] || !s.startsAt(minute) {
			continue
		}
		seen[s.Automation.ID] = true
		p.AlsoTotal++
		if len(p.Also) < crowded {
			p.Also = append(p.Also, s.Automation.title())
		}
	}
}

// startsAt reports whether the schedule starts a run in the minute.
func (s *Schedule) startsAt(minute time.Time) bool {
	if s.cron == nil || !s.Enabled || s.State == StateOff || s.State == StateEnded {
		return false
	}
	at := s.cron.Next(minute.Add(-time.Second))
	return !at.Before(minute) && at.Before(minute.Add(time.Minute))
}
