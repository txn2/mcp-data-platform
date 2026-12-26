package listquery

import (
	"slices"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
)

// The values of a filter by time that the portal's lists offer, beside days a
// person chooses, which are written "2026-12-01..2026-12-05", either end open.
// A bar of a chart leads to "2026-12-24T14:00:00Z..2026-12-24T15:00:00Z", the
// end not included.
const (
	LastHour  = "1h"
	LastDay   = "24h"
	LastWeek  = "7d"
	LastMonth = "30d"

	dayLayout = "2006-01-02"
	daysSplit = ".."
	// maxDays is the longest "<n>d", which a saved view can hold as it is, and
	// the most hours "<n>h" takes.
	maxDays = 3660
	// maxZone is the longest name of a time zone.
	maxZone = 64
)

var usualSpans = []string{LastHour, LastDay, LastWeek}

// Period is a time from, included, to, not included. Either may be zero.
type Period struct{ From, To time.Time }

// Holds is whether t is in the period.
func (p Period) Holds(t time.Time) bool {
	return !t.Before(p.From) && (p.To.IsZero() || t.Before(p.To))
}

// Within reads one value of a filter by time. Days are those of zone, the
// caller's: "7d" is today and the six days before it, as in the charts of
// internal/period, so that a figure and the list behind it count the same.
// Hours go back from now.
func Within(value string, zone *time.Location, now time.Time) (Period, error) {
	if zone == nil {
		zone = time.UTC
	}
	if n, ok := howMany(value, "h"); ok {
		return Period{From: now.Add(-time.Duration(n) * time.Hour)}, nil
	}
	if n, ok := howMany(value, "d"); ok {
		y, m, d := now.In(zone).Date()
		return Period{From: time.Date(y, m, d+1-n, 0, 0, 0, 0, zone)}, nil
	}
	first, last, ok := strings.Cut(value, daysSplit)
	if !ok || first+last == "" {
		return Period{}, refused("%q is not a time: use %s, %s, %s, %s or two days such as 2026-12-01..2026-12-05", value, LastHour, LastDay, LastWeek, LastMonth)
	}
	if Exact(value) {
		return moments(first, last)
	}
	return days(first, last, zone)
}

// days reads two days, in either order and with either left out. The last one
// is in the period.
func days(first, last string, zone *time.Location) (Period, error) {
	from, err := day(first, zone)
	if err != nil {
		return Period{}, err
	}
	to, err := day(last, zone)
	if err != nil {
		return Period{}, err
	}
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		from, to = to, from
	}
	if !to.IsZero() {
		to = to.AddDate(0, 0, 1)
	}
	return Period{From: from, To: to}, nil
}

// Exact is whether a value names hours and minutes, not days.
func Exact(value string) bool {
	return strings.Contains(value, daysSplit) && strings.Contains(value, "T")
}

// moments reads two exact times. Both are needed, and say their offset.
func moments(first, last string) (Period, error) {
	from, err := time.Parse(time.RFC3339, first)
	if err != nil {
		return Period{}, notExact(first)
	}
	to, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return Period{}, notExact(last)
	}
	if !from.Before(to) {
		return Period{}, refused("the time must end after it begins")
	}
	return Period{From: from, To: to}, nil
}

func notExact(text string) error {
	return refused("%q is not a time with an hour: write both as 2026-12-24T14:00:00Z", text)
}

// howMany is the number before a unit, "7" of "7d".
func howMany(value, unit string) (int, bool) {
	text, ok := strings.CutSuffix(value, unit)
	n, err := strconv.Atoi(text)
	return n, ok && err == nil && n > 0 && n <= maxDays && text == strconv.Itoa(n)
}

func day(text string, zone *time.Location) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	t, err := time.ParseInLocation(dayLayout, text, zone)
	if err != nil {
		return t, refused("%q is not a day: write it as 2026-12-01", text)
	}
	return t, nil
}

// at is a filter by time with the days of zone, and any other as it is.
func (f Filter) at(zone *time.Location) Filter {
	if f.Time == "" {
		return f
	}
	if len(f.Fixed) == 0 {
		f.Fixed = usualSpans
	}
	f.Match = func(values []string) (sq.Sqlizer, error) {
		var either sq.Or
		for _, v := range values {
			p, err := Within(v, zone, time.Now())
			if err != nil {
				return nil, err
			}
			in := sq.And{}
			if !p.From.IsZero() {
				in = append(in, sq.Expr(f.Time+" >= ?", p.From))
			}
			if !p.To.IsZero() {
				in = append(in, sq.Expr(f.Time+" < ?", p.To))
			}
			either = append(either, in)
		}
		return either, nil
	}
	return f
}

// spansOf is which of the usual and the chosen periods hold t, which is what a
// filter by time compares in memory. A value that is no time was refused when
// the request was read.
func (r Request) spansOf(name string, t time.Time) []string {
	out := []string{}
	for _, v := range distinct(append(slices.Clone(usualSpans), r.Filters[name]...)) {
		if p, err := Within(v, r.Zone, time.Now()); err == nil && !t.IsZero() && p.Holds(t) {
			out = append(out, v)
		}
	}
	return out
}

// zone reads the caller's time zone, which the days of a filter are in.
func zone(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	if len(name) > maxZone || strings.EqualFold(name, "local") {
		return nil, refused("tz is not a time zone")
	}
	z, err := time.LoadLocation(name)
	if err != nil {
		return nil, refused("tz is not a time zone: use a name such as Europe/Berlin")
	}
	return z, nil
}
