package sitetraffic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

// The figures of the Traffic page (#3395): the counts of a time in steps of
// the reader's own hours and days, the same for the time before, the steps in
// which nothing was measured, and where requests began to fail.

// KeptDays is how far back the figures go.
const KeptDays = 90

const (
	day       = 24 * time.Hour
	shortStep = 5 * time.Minute
	dayForm   = "2006-01-02"

	// lastDay is the name of the last 24 hours.
	lastDay   = "24h"
	weekDays  = 7
	monthDays = 30
)

// Period is a time to read, in the reader's time zone.
type Period struct {
	Name string
	// From and To bound it, To not included. BeforeFrom and BeforeTo bound the
	// time it is compared with, as long and ending as far into its last step.
	From, To, BeforeFrom, BeforeTo time.Time
	Step                           time.Duration
	Grain                          string
	zone                           *time.Location
}

// PeriodError refuses a time, in a sentence for the person.
type PeriodError struct{ Msg string }

func (e *PeriodError) Error() string { return e.Msg }

// PeriodOf is the time a reader asks for: 1h, 24h, 7d, 30d, or with name "" the
// days from first to last.
func PeriodOf(name, first, last string, zone *time.Location, now time.Time) (Period, error) {
	now = now.In(zone)
	hour := now.Truncate(time.Hour).Add(time.Hour)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	switch name {
	case "1h":
		end := now.Truncate(shortStep).Add(shortStep)
		return Period{Name: name, From: end.Add(-time.Hour), To: end, BeforeFrom: end.Add(-2 * time.Hour), BeforeTo: end.Add(-time.Hour), Step: shortStep, Grain: GrainMinute, zone: zone}, nil
	case lastDay:
		return Period{Name: name, From: hour.Add(-day), To: hour, BeforeFrom: hour.Add(-2 * day), BeforeTo: hour.Add(-day), Step: time.Hour, Grain: GrainHour, zone: zone}, nil
	case "7d":
		return days(name, today.AddDate(0, 0, 1-weekDays), hour, weekDays, zone), nil
	case "30d":
		return days(name, today.AddDate(0, 0, 1-monthDays), hour, monthDays, zone), nil
	case "":
		return ownDays(first, last, zone, today, hour)
	}
	return Period{}, &PeriodError{Msg: "The time is 1h, 24h, 7d, 30d, or a first and a last day."}
}

func days(name string, from, to time.Time, n int, zone *time.Location) Period {
	return Period{Name: name, From: from, To: to, BeforeFrom: from.AddDate(0, 0, -n), BeforeTo: to.AddDate(0, 0, -n), Step: day, Grain: GrainHour, zone: zone}
}

func ownDays(first, last string, zone *time.Location, today, hour time.Time) (Period, error) {
	from, err := time.ParseInLocation(dayForm, first, zone)
	to, errTo := time.ParseInLocation(dayForm, last, zone)
	oldest := today.AddDate(0, 0, -KeptDays)
	switch {
	case err != nil || errTo != nil:
		return Period{}, &PeriodError{Msg: "Choose a first and a last day."}
	case to.Before(from):
		return Period{}, &PeriodError{Msg: "The last day is before the first. Swap them, or choose a later one."}
	case from.Before(oldest):
		return Period{}, &PeriodError{Msg: fmt.Sprintf("The numbers go back %d days, to %s. Choose a later first day.", KeptDays, oldest.Format("January 2"))}
	case from.After(today):
		return Period{}, &PeriodError{Msg: "The first day has not begun yet. Choose an earlier one."}
	}
	end := to.AddDate(0, 0, 1)
	if end.After(hour) {
		end = hour
	}
	n := 0
	for d := from; d.Before(end); d = d.AddDate(0, 0, 1) {
		n++
	}
	p := days("", from, end, n, zone)
	if n <= 2 {
		// The stored hours begin on the hour of UTC, also where a day does not.
		p.Step, p.From, p.BeforeFrom = time.Hour, p.From.Truncate(time.Hour), p.BeforeFrom.Truncate(time.Hour)
	}
	return p, nil
}

// next is the step after at: a day of the reader's, however many hours it has.
func (p Period) next(at time.Time) time.Time {
	if p.Step == day {
		return at.AddDate(0, 0, 1)
	}
	return at.Add(p.Step)
}

// Step is one step of the charts.
type Step struct {
	At time.Time `json:"at"`
	Totals
	// Unmeasured is a step in which nothing was recorded, not a quiet one.
	Unmeasured bool `json:"unmeasured,omitempty"`
}

// Failing is where and since when many requests fail.
type Failing struct {
	Environment string    `json:"environment" example:"prod"`
	Since       time.Time `json:"since"`
	// Release is the one that was online then, 0 when that is not known.
	Release int `json:"release,omitempty" example:"16"`
	// Failed is how many failed there since then.
	Failed int64 `json:"failed" example:"300"`
}

// Why nothing is compared with the time before.
const (
	NotKept     = "not_kept"
	NotMeasured = "not_measured"
	TooNew      = "too_new"
)

// Figures are what the Traffic page shows.
type Figures struct {
	Range       string    `json:"range,omitempty" example:"24h"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	StepSeconds int64     `json:"step_seconds" example:"3600"`
	// Recording is false where an administrator turned the recording off.
	Recording   bool   `json:"recording"`
	Environment string `json:"environment,omitempty"`
	Total       Totals `json:"total"`
	// Before is the same for the time before. NotCompared is why it is absent.
	Before      *Totals `json:"before,omitempty"`
	NotCompared string  `json:"not_compared,omitempty" enums:"not_kept,not_measured,too_new"`
	Steps       []Step  `json:"steps"`
	// Unmeasured is how many steps nothing was recorded in.
	Unmeasured int `json:"unmeasured" example:"0"`
	// Environments are the figures of each one the reader opens, whichever is
	// chosen.
	Environments map[string]Totals `json:"environments"`
	Failing      *Failing          `json:"failing,omitempty"`
	KeptDays     int               `json:"kept_days" example:"90"`
}

// FiguresQuery is what to read.
type FiguresQuery struct {
	Subject string
	// Environments are the ones the reader opens, and Environment the one
	// chosen of them, "" for all.
	Environments []string
	Environment  string
	Period       Period
	// Created is when the site was: there is nothing before it to compare.
	Created   time.Time
	Recording bool
}

type stepRow struct {
	at     time.Time
	env    string
	counts Counts
}

// Figures reads them.
func (s *Store) Figures(ctx context.Context, q FiguresQuery) (*Figures, error) {
	p := q.Period
	out := &Figures{
		Range: p.Name, From: p.From, To: p.To, StepSeconds: int64(p.Step / time.Second), Recording: q.Recording,
		Environment: q.Environment, Environments: map[string]Totals{}, Steps: []Step{}, KeptDays: KeptDays,
	}
	var rows []stepRow
	var before Counts
	var measured *hours
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		rows, err = s.steps(gctx, q)
		return err
	})
	g.Go(func() (err error) {
		before, err = s.between(gctx, q)
		return err
	})
	g.Go(func() (err error) {
		measured, err = s.measured(gctx, p.BeforeFrom, p.To)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading traffic: %w", err)
	}
	byStep, byEnv := map[int64]*Counts{}, map[string]*Counts{}
	var total Counts
	for _, r := range rows {
		add(byEnv, r.env, r.counts)
		if q.Environment == "" || q.Environment == r.env {
			add(byStep, r.at.Unix(), r.counts)
			total.Add(r.counts)
		}
	}
	for env, c := range byEnv {
		out.Environments[env] = TotalsOf(*c)
	}
	out.Total = TotalsOf(total)
	out.fill(p, byStep, measured)
	out.compare(q, before, measured)
	if !manyFail(total) {
		return out, nil
	}
	var err error
	out.Failing, err = s.failing(ctx, q, rows)
	return out, err
}

// fill adds every step of the period, and counts those nothing was measured in.
func (f *Figures) fill(p Period, byStep map[int64]*Counts, measured *hours) {
	for at := p.From; at.Before(p.To); at = p.next(at) {
		step := Step{At: at.UTC()}
		if c := byStep[at.Unix()]; c != nil {
			step.Totals = TotalsOf(*c)
		} else {
			step.Totals = TotalsOf(Counts{})
		}
		if step.Requests == 0 && measured.none(at, p.next(at)) {
			step.Unmeasured = true
			f.Unmeasured++
		}
		f.Steps = append(f.Steps, step)
	}
}

func add[K comparable](m map[K]*Counts, k K, c Counts) {
	if m[k] == nil {
		m[k] = &Counts{}
	}
	m[k].Add(c)
}

func (f *Figures) compare(q FiguresQuery, before Counts, measured *hours) {
	p := q.Period
	switch {
	case q.Created.After(p.BeforeFrom):
		f.NotCompared = TooNew
	case p.BeforeFrom.Before(time.Now().AddDate(0, 0, -KeptDays)):
		f.NotCompared = NotKept
	case f.Unmeasured > 0 || measured.missing(p.BeforeFrom, p.BeforeTo):
		f.NotCompared = NotMeasured
	default:
		t := TotalsOf(before)
		f.Before = &t
	}
}

const sumCounts = `COALESCE(SUM(c2xx), 0), COALESCE(SUM(c3xx), 0), COALESCE(SUM(c4xx), 0), COALESCE(SUM(c5xx), 0), COALESCE(SUM(cother), 0), COALESCE(SUM(l0), 0), COALESCE(SUM(l1), 0), COALESCE(SUM(l2), 0), COALESCE(SUM(l3), 0), COALESCE(SUM(l4), 0), COALESCE(SUM(l5), 0), COALESCE(SUM(l6), 0), COALESCE(SUM(l7), 0), COALESCE(SUM(l8), 0), COALESCE(SUM(l9), 0), COALESCE(SUM(l10), 0), COALESCE(SUM(l11), 0), COALESCE(SUM(cached), 0), COALESCE(SUM(refused), 0)`

const selectSteps = `SELECT CASE WHEN $6 = 'day' THEN date_trunc('day', bucket, $7) ELSE date_bin($6::interval, bucket, TIMESTAMPTZ 'epoch') END AS at, environment, ` + sumCounts + `
	  FROM site_traffic
	 WHERE kind = 'site' AND subject = $1 AND environment = ANY($2) AND grain = $3 AND bucket >= $4 AND bucket < $5
	 GROUP BY at, environment ORDER BY at, environment`

func (s *Store) steps(ctx context.Context, q FiguresQuery) ([]stepRow, error) {
	p, step := q.Period, "day"
	if p.Step != day {
		step = fmt.Sprintf("%d seconds", int64(p.Step/time.Second))
	}
	rows, err := s.DB.QueryContext(ctx, selectSteps, q.Subject, pq.Array(q.Environments), p.Grain, p.From, p.To, step, p.zone.String())
	if err != nil {
		return nil, fmt.Errorf(readTraffic, err)
	}
	defer func() { _ = rows.Close() }()
	var out []stepRow
	for rows.Next() {
		var r stepRow
		if r.counts, err = scanCounts(rows, &r.at, &r.env); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(readTraffic, err)
	}
	return out, nil
}

const selectBetween = `SELECT 'before', ` + sumCounts + `
	  FROM site_traffic
	 WHERE kind = 'site' AND subject = $1 AND environment = ANY($2) AND ($3 = '' OR environment = $3) AND grain = $4 AND bucket >= $5 AND bucket < $6`

func (s *Store) between(ctx context.Context, q FiguresQuery) (Counts, error) {
	p := q.Period
	by, _, err := s.grouped(ctx, selectBetween, q.Subject, pq.Array(q.Environments), q.Environment, p.Grain, p.BeforeFrom, p.BeforeTo)
	return by["before"], err
}

// hours are the hours some replica ran in, since the first one marked.
type hours struct {
	first time.Time
	ran   map[int64]bool
}

func (s *Store) measured(ctx context.Context, from, to time.Time) (*hours, error) {
	out := &hours{ran: map[int64]bool{}}
	var first sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT MIN(bucket) FROM site_traffic_replicas WHERE grain = 'hour' AND running`).Scan(&first)
	if err != nil {
		return nil, fmt.Errorf(readTraffic, err)
	}
	out.first = first.Time
	if !first.Valid {
		return out, nil
	}
	var ran pq.Int64Array
	err = s.DB.QueryRowContext(ctx, `
		SELECT ARRAY(SELECT DISTINCT extract(epoch FROM bucket)::bigint FROM site_traffic_replicas
		              WHERE grain = 'hour' AND running AND bucket >= $1 AND bucket < $2)`, from.Truncate(time.Hour), to).Scan(&ran)
	if err != nil {
		return nil, fmt.Errorf(readTraffic, err)
	}
	for _, at := range ran {
		out.ran[at] = true
	}
	return out, nil
}

// judged are the full hours of a time that are over and were marked by any
// replica that ran.
func (h *hours) judged(from, to time.Time) (over, ran int) {
	if h.first.IsZero() {
		return 0, 0
	}
	now := time.Now().Truncate(time.Hour)
	for at := from.Truncate(time.Hour); at.Before(to) && at.Before(now); at = at.Add(time.Hour) {
		if at.Before(h.first) {
			continue
		}
		over++
		if h.ran[at.Unix()] {
			ran++
		}
	}
	return over, ran
}

// none reports whether nothing was measured in a time.
func (h *hours) none(from, to time.Time) bool {
	over, ran := h.judged(from, to)
	return over > 0 && ran == 0
}

func (h *hours) missing(from, to time.Time) bool {
	over, ran := h.judged(from, to)
	return ran < over
}

// Many requests fail when at least this many and this share of them do.
const (
	failingAtLeast = 10
	failingShare   = 0.02
)

// failed are the answers of class 5xx without those turned away.
func failed(c Counts) int64 { return max(c.Classes[slices.Index(classNames[:], "5xx")]-c.Refused, 0) }

func manyFail(total Counts) bool {
	n := failed(total)
	return n >= failingAtLeast && float64(n) >= failingShare*float64(total.Total())
}

// failing finds the environment most requests failed in, and the first step in
// which they failed half as often as in the worst one.
func (s *Store) failing(ctx context.Context, q FiguresQuery, rows []stepRow) (*Failing, error) {
	by := map[string]int64{}
	worst := ""
	for _, r := range rows {
		if q.Environment != "" && q.Environment != r.env {
			continue
		}
		if by[r.env] += failed(r.counts); by[r.env] > by[worst] {
			worst = r.env
		}
	}
	var peak float64
	share := func(c Counts) float64 { return float64(failed(c)) / float64(max(c.Total(), 1)) }
	rows = slices.DeleteFunc(slices.Clone(rows), func(r stepRow) bool { return r.env != worst })
	for _, r := range rows {
		peak = max(peak, share(r.counts))
	}
	i := slices.IndexFunc(rows, func(r stepRow) bool { return share(r.counts) >= peak/2 })
	out := &Failing{Environment: worst, Since: rows[i].at.UTC()}
	for _, r := range rows[i:] {
		out.Failed += failed(r.counts)
	}
	err := s.DB.QueryRowContext(ctx, `
		SELECT to_release FROM site_deployments
		 WHERE site_id = $1 AND environment = $2 AND to_release > 0 AND removed_at IS NULL AND created_at < $3 ORDER BY id DESC LIMIT 1`,
		q.Subject, worst, q.Period.next(out.Since)).Scan(&out.Release)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("reading the release online: %w", err)
	}
	return out, nil
}

// Beat marks an hour as one this replica ran in.
func (s *Store) Beat(ctx context.Context, hour time.Time, instance string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO site_traffic_replicas (grain, bucket, instance, running) VALUES ('hour', $1, $2, TRUE)
		ON CONFLICT (grain, bucket, instance) DO UPDATE SET running = TRUE`, hour, instance)
	if err != nil {
		return fmt.Errorf("marking an hour of traffic: %w", err)
	}
	return nil
}
