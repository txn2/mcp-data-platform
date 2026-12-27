package schedlist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
)

// history is the runs one schedule started in the time.
type history struct {
	counts map[string]int
	total  int
	// first and last are when the first and the last of them started.
	first, last time.Time
	// marks are the runs in the order they started: all of them, or the ones that
	// failed or were skipped, up to a bound, where the row is drawn as a bar.
	marks []Mark
}

// add counts n runs of one kind, from the first to the last.
func (h *history) add(what string, n int, first, last time.Time) {
	h.counts[what], h.total = n, h.total+n
	if h.first.IsZero() || first.Before(h.first) {
		h.first = first
	}
	if last.After(h.last) {
		h.last = last
	}
}

// plan is the runs of the time that are still to come: the first ones, how many
// there are, and when the last is.
type plan struct {
	fires []time.Time
	n     int
	last  time.Time
}

// room is how many runs of the schedule are sent one by one at the most.
func (s *Schedule) room() int {
	if s.frequent() {
		return drawnFrequent
	}
	return drawnSet
}

func (s *Schedule) planned(t *Timeline) (p plan) {
	if s.cron == nil {
		return p
	}
	from := t.From
	if t.Now.After(from) {
		from = t.Now
	}
	p.fires, p.n, p.last = s.cron.FireSpan(from, t.To, s.room())
	return p
}

// ranStmt is the runs that schedules started in a time, with what each is on the
// timeline. Its conditions are those of idx_script_runs_schedule_fire.
const ranStmt = `WITH ran AS (
	SELECT r.schedule_id, r.id, r.fire_time, CASE r.status WHEN 'succeeded' THEN 'done' WHEN 'approved' THEN 'done' WHEN 'failed' THEN 'failed'
	           WHEN 'skipped_overlap' THEN 'skipped' WHEN 'running' THEN 'running' WHEN 'pending' THEN 'running' ELSE 'other' END AS what
	  FROM script_runs r
	 WHERE r.schedule_id = ANY($1::uuid[]) AND r.continues_run_id IS NULL AND r.fire_time >= $2 AND r.fire_time < $3)`

const (
	// countStmt is how many runs of each kind a schedule started. It sorts
	// nothing: three months can hold a million runs (#3643).
	countStmt = ranStmt + ` SELECT schedule_id::text, what, COUNT(*), MIN(fire_time), MAX(fire_time) FROM ran GROUP BY schedule_id, what`
	// eachStmt is every run.
	eachStmt = ranStmt + ` SELECT schedule_id::text, id, fire_time, what FROM ran ORDER BY fire_time`
	// oddStmt is the first runs of each schedule that failed or were skipped.
	oddStmt = ranStmt + `, odd AS (SELECT ran.*, row_number() OVER (PARTITION BY schedule_id ORDER BY fire_time) AS nth FROM ran WHERE what IN ('failed', 'skipped'))
	SELECT schedule_id::text, id, fire_time, what FROM odd WHERE nth <= $4 ORDER BY fire_time`
)

// past reads what the schedules started in the time: first how much, and then
// the runs of those that are drawn one by one, and the odd ones of the others.
func (a *api) past(ctx context.Context, shown []Schedule, plans []plan, t *Timeline) (map[string]*history, error) {
	out := make(map[string]*history, len(shown))
	if t.From.After(t.Now) {
		return out, nil
	}
	ids := make([]string, len(shown))
	for i := range shown {
		ids[i] = shown[i].ID
	}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{What: "how many runs there were", SQL: countStmt, Args: []any{pq.Array(ids), t.From, t.To}}, func(rows *sql.Rows) error {
		var id, what string
		var n int
		var first, last time.Time
		if err := rows.Scan(&id, &what, &n, &first, &last); err != nil {
			return fmt.Errorf("a count: %w", err)
		}
		if out[id] == nil {
			out[id] = &history{counts: map[string]int{}}
		}
		out[id].add(what, n, first, last)
		return nil
	})
	if err != nil {
		return nil, err
	}
	each, odd := toRead(shown, plans, out)
	return out, a.marks(ctx, out, each, odd, t)
}

// toRead is the schedules whose every run is read, and those of which only the
// runs that failed or were skipped are.
func toRead(shown []Schedule, plans []plan, past map[string]*history) (each, odd []string) {
	for i := range shown {
		h := past[shown[i].ID]
		switch {
		case h == nil:
		case h.total+plans[i].n <= shown[i].room():
			each = append(each, shown[i].ID)
		case h.counts[markFailed]+h.counts[markSkipped] > 0:
			odd = append(odd, shown[i].ID)
		}
	}
	return each, odd
}

// marks reads the runs of the schedules named: every one, and the odd ones.
func (a *api) marks(ctx context.Context, out map[string]*history, each, odd []string, t *Timeline) error {
	read := func(ctx context.Context, what, stmt string, ids []string, more ...any) error {
		if len(ids) == 0 {
			return nil
		}
		return eachrow.Do(ctx, a.DB, eachrow.Query{What: what, SQL: stmt, Args: append([]any{pq.Array(ids), t.From, t.To}, more...)}, func(rows *sql.Rows) error {
			var id string
			var m Mark
			if err := rows.Scan(&id, &m.RunID, &m.At, &m.What); err != nil {
				return fmt.Errorf("a run: %w", err)
			}
			m.At = m.At.UTC()
			// Every schedule is in one of the two lists, so no two readers share one.
			if h := out[id]; h != nil {
				h.marks = append(h.marks, m)
			}
			return nil
		})
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return read(ctx, "the runs", eachStmt, each) })
	g.Go(func() error { return read(ctx, "the runs that failed", oddStmt, odd, oddMarks) })
	if err := g.Wait(); err != nil {
		return fmt.Errorf("what the schedules started: %w", err)
	}
	return nil
}

// lay puts one schedule's runs and planned runs on the timeline.
func lay(s *Schedule, past *history, p plan, t *Timeline, sp span) Row {
	row := Row{Schedule: *s, Counts: map[string]int{}, Marks: []Mark{}, from: t.From}
	if past == nil {
		past = &history{}
	}
	maps.Copy(row.Counts, past.counts)
	coming := markPlanned
	if s.State == StatePaused || s.State == StateOff {
		coming = markPaused
	}
	if p.n > 0 {
		row.Counts[coming] = p.n
	}
	total := past.total + p.n
	row.Band = total > sp.marks
	switch {
	case !row.Band:
		row.Marks = append(row.Marks, past.marks...)
		for _, at := range p.fires {
			row.Marks = append(row.Marks, Mark{At: at.UTC(), What: coming})
		}
	case total <= s.room():
		row.lines(past.marks, p.fires, coming)
	default:
		row.bars(past, p, coming)
	}
	return row
}

// bars draws more runs than there is room for as the time they are in. The ones
// that did not work stay marks.
func (r *Row) bars(past *history, p plan, coming string) {
	r.Marks = append(r.Marks, past.marks...)
	if past.total > 0 {
		r.Bars = append(r.Bars, Bar{What: markDone, From: past.first.UTC(), To: past.last.UTC()})
	}
	if p.n > 0 {
		r.Bars = append(r.Bars, Bar{What: coming, From: p.fires[0].UTC(), To: p.last.UTC()})
	}
}

// lines puts many runs into the row as minutes. The ones that did not work stay
// marks, with their ids.
func (r *Row) lines(marks []Mark, fires []time.Time, coming string) {
	r.Lines = map[string][]int{}
	minute := func(at time.Time) int { return int(at.Sub(r.from) / time.Minute) }
	for _, m := range marks {
		if m.What == markFailed || m.What == markSkipped {
			r.Marks = append(r.Marks, m)
			continue
		}
		r.Lines[m.What] = append(r.Lines[m.What], minute(m.At))
	}
	for _, at := range fires {
		r.Lines[coming] = append(r.Lines[coming], minute(at))
	}
}

// starts is how many runs at set times start in each step.
func starts(t *Timeline, sp span) []int {
	out := make([]int, max(int(t.To.Sub(t.From)/sp.step), 1))
	for i := range t.Rows {
		if t.Rows[i].Schedule.frequent() {
			continue
		}
		for _, after := range t.Rows[i].started() {
			out[min(max(int(after/sp.step), 0), len(out)-1)]++
		}
	}
	return out
}

// started is how long after the begin of the time each run of the row starts,
// without those that a paused schedule leaves out.
func (r *Row) started() []time.Duration {
	var out []time.Duration
	for _, m := range r.Marks {
		if m.What != markPaused {
			out = append(out, m.At.Sub(r.from))
		}
	}
	for what, line := range r.Lines {
		if what == markPaused {
			continue
		}
		for _, minute := range line {
			out = append(out, time.Duration(minute)*time.Minute)
		}
	}
	return out
}

// minutes is the schedules that start at each minute, by their automation.
type minutes map[time.Time]map[string][]string

func (m minutes) add(start time.Time, s *Schedule) {
	k := start.UTC().Truncate(time.Minute)
	if m[k] == nil {
		m[k] = map[string][]string{}
	}
	m[k][s.Automation.ID] = append(m[k][s.Automation.ID], s.ID)
}

// atSetTimes is the minutes at which schedules with a set time started or will.
func atSetTimes(shown []Schedule, plans []plan, past map[string]*history) minutes {
	at := minutes{}
	for i := range shown {
		s := &shown[i]
		if s.frequent() {
			continue
		}
		if h := past[s.ID]; h != nil {
			for _, m := range h.marks {
				at.add(m.At, s)
			}
		}
		if s.starting() {
			for _, f := range plans[i].fires {
				at.add(f, s)
			}
		}
	}
	return at
}

// busiest sets the timeline's minute at which the most automations with a set
// time started or will, none when no minute is crowded. One that runs every few
// minutes or hours starts at almost any full hour and cannot be moved out of the
// way, so it is only counted beside them.
func (a *api) busiest(ctx context.Context, shown []Schedule, plans []plan, past map[string]*history, t *Timeline) error {
	at := atSetTimes(shown, plans, past)
	b := most(at)
	if b == nil {
		return nil
	}
	others, err := a.others(ctx, shown, b.At, t)
	if err != nil {
		return err
	}
	for automation := range at[b.At] {
		delete(others, automation)
	}
	b.Others = len(others)
	t.Busy = b
	return nil
}

// others is the automations that run every few minutes or hours and started at
// the minute, or will.
func (a *api) others(ctx context.Context, shown []Schedule, at time.Time, t *Timeline) (map[string]bool, error) {
	var frequent []string
	of, out := map[string]string{}, map[string]bool{}
	for i := range shown {
		s := &shown[i]
		if !s.frequent() {
			continue
		}
		frequent = append(frequent, s.ID)
		of[s.ID] = s.Automation.ID
		if s.starting() && !at.Before(t.Now) && s.startsAt(at) {
			out[s.Automation.ID] = true
		}
	}
	err := eachrow.Do(ctx, a.DB, eachrow.Query{
		What: "what else started then", SQL: `SELECT r.schedule_id::text FROM script_runs r
			WHERE r.schedule_id = ANY($1::uuid[]) AND r.continues_run_id IS NULL AND r.fire_time >= $2 AND r.fire_time < $3`,
		Args: []any{pq.Array(frequent), at, at.Add(time.Minute)},
	}, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("a schedule: %w", err)
		}
		out[of[id]] = true
		return nil
	})
	return out, err
}

// starting reports whether the schedule starts its planned runs.
func (s *Schedule) starting() bool {
	return s.State == StateOn || s.State == StateRunning || s.State == StateOverdue
}

// most is the fullest minute, the earliest of several, nil when none is.
func most(at minutes) *Busy {
	var best time.Time
	for k, held := range at {
		if c := cmp.Compare(len(held), len(at[best])); c > 0 || (c == 0 && k.Before(best)) {
			best = k
		}
	}
	if len(at[best]) < crowded {
		return nil
	}
	b := &Busy{At: best, Automations: len(at[best]), Schedules: []string{}}
	for _, schedules := range at[best] {
		b.Schedules = append(b.Schedules, schedules...)
	}
	slices.Sort(b.Schedules)
	b.Schedules = slices.Compact(b.Schedules)
	return b
}
