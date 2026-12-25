// Package period is the time a dashboard shows and the time before it that
// every number is compared with (#3435): 1h, 6h, 24h, 7d, 30d, 90d, 180d, or
// days a person chose, in that person's time zone.
//
// A period is a run of steps. The newest one is not over yet, so the time
// before ends at the same point of its own newest step: half a day is compared
// with half a day.
package period

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Param is the query parameter that names the time, and Zone the one that
// names the caller's time zone.
const (
	Param = "at"
	Zone  = "tz"

	hour = "hour"
	day  = "day"
	// maxDays keeps a chart readable and the statement behind it bounded.
	maxDays = 400
)

// Period is a time in steps, and the time before it.
type Period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// BeforeFrom and BeforeTo are the time every number is compared with.
	BeforeFrom time.Time `json:"before_from"`
	BeforeTo   time.Time `json:"before_to"`
	// Step is 5m, 15m, hour or day.
	Step string `json:"step" example:"hour" enums:"5m,15m,hour,day"`
	// Starts are the beginnings of the steps.
	Starts []time.Time    `json:"-"`
	Place  *time.Location `json:"-"`
}

type rolling struct {
	step  time.Duration
	name  string
	count int
}

var hours = map[string]rolling{
	"1h":  {5 * time.Minute, "5m", 12},
	"6h":  {15 * time.Minute, "15m", 24},
	"24h": {time.Hour, hour, 24},
}

// Read reads the time a request asks for, usual when it names none. Offered
// are the names it may use beside days.
func Read(r *http.Request, usual string, now time.Time, offered ...string) (Period, error) {
	// The time zone is read the way every list reads it.
	asked, err := listquery.Read(zoneOnly(r), listquery.Fields{})
	if err != nil {
		return Period{}, err
	}
	name := r.URL.Query().Get(Param)
	if name == "" {
		name = usual
	}
	if !strings.Contains(name, "..") && !slices.Contains(offered, name) {
		return Period{}, &listquery.RefusedError{Msg: "“" + name + "” is not a time: use " + strings.Join(offered, ", ") + " or days such as 2026-12-01..2026-12-05"}
	}
	return Of(name, asked.Zone, now)
}

func zoneOnly(r *http.Request) *http.Request {
	out := r.Clone(r.Context())
	q := out.URL.Query()
	for name := range q {
		if name != Zone {
			q.Del(name)
		}
	}
	out.URL.RawQuery = q.Encode()
	return out
}

// Of is the period with a name, or of the days "2026-12-01..2026-12-05".
func Of(name string, zone *time.Location, now time.Time) (Period, error) {
	if zone == nil {
		zone = time.UTC
	}
	now = now.In(zone)
	if h, ok := hours[name]; ok {
		return ofSteps(now, h, zone), nil
	}
	if n, ok := strings.CutSuffix(name, "d"); ok {
		if days, err := strconv.Atoi(n); err == nil && days > 0 && days <= maxDays {
			today := midnight(now)
			return ofDays(today.AddDate(0, 0, 1-days), today, now), nil
		}
	}
	return ofChosen(name, zone, now)
}

func ofSteps(now time.Time, h rolling, zone *time.Location) Period {
	// The hours are those of the zone, which can be half an hour off.
	_, seconds := now.Zone()
	off := time.Duration(seconds) * time.Second
	first := now.Add(off).Truncate(h.step).Add(-off - time.Duration(h.count-1)*h.step)
	p := Period{From: first, To: now, Step: h.name, Place: zone}
	for i := range h.count {
		p.Starts = append(p.Starts, first.Add(time.Duration(i)*h.step))
	}
	whole := time.Duration(h.count) * h.step
	p.BeforeFrom, p.BeforeTo = first.Add(-whole), now.Add(-whole)
	return p
}

// ofChosen is the days of a request. An open end is today, and an open
// beginning is refused: a dashboard has no beginning of its own.
func ofChosen(name string, zone *time.Location, now time.Time) (Period, error) {
	if listquery.Exact(name) {
		return Period{}, &listquery.RefusedError{Msg: "A chart shows whole days, such as 2026-12-01..2026-12-05."}
	}
	asked, err := listquery.Within(name, zone, now)
	if err != nil {
		return Period{}, err
	}
	if asked.From.IsZero() {
		return Period{}, &listquery.RefusedError{Msg: "Choose the first day."}
	}
	last := midnight(now)
	if !asked.To.IsZero() && asked.To.Before(now) {
		last = asked.To.AddDate(0, 0, -1)
	}
	switch {
	case asked.From.After(now):
		return Period{}, &listquery.RefusedError{Msg: "The first day has not come yet."}
	case asked.From.AddDate(0, 0, maxDays).Before(last):
		return Period{}, &listquery.RefusedError{Msg: "Choose at most " + strconv.Itoa(maxDays) + " days."}
	}
	return ofDays(asked.From, last, now), nil
}

// ofDays is the days from first to last, both included; one day is in hours.
func ofDays(first, last, now time.Time) Period {
	end := last.AddDate(0, 0, 1)
	count := 0
	for d := first; d.Before(end); d = d.AddDate(0, 0, 1) {
		count++
	}
	p := Period{From: first, To: end, Step: day, Place: first.Location(), BeforeFrom: first.AddDate(0, 0, -count), BeforeTo: first}
	if end.After(now) {
		p.To, p.BeforeTo = now, now.AddDate(0, 0, -count)
	}
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if count == 1 {
		p.Step = hour
		next = func(t time.Time) time.Time { return t.Add(time.Hour) }
	}
	for t := first; t.Before(p.To); t = next(t) {
		p.Starts = append(p.Starts, t)
	}
	return p
}

// Week is the last seven days by the hour, the running hour included.
func Week(zone *time.Location, now time.Time) Period {
	const hoursOfWeek = 7 * 24
	return ofSteps(now.In(zone), rolling{time.Hour, hour, hoursOfWeek}, zone)
}

// Quarters is the last day by the quarter of an hour.
func Quarters(now time.Time) Period {
	const quartersOfDay = 24 * 4
	return ofSteps(now, rolling{15 * time.Minute, "15m", quartersOfDay}, now.Location())
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// Kept reports whether the time before is still held by a store that keeps
// days days; none is a store that keeps everything.
func (p Period) Kept(days int, now time.Time) bool {
	return days <= 0 || !p.BeforeFrom.Before(now.AddDate(0, 0, -days))
}
