// Package span is the time a timeline is asked for: its days as a caller writes
// them, in a zone, and the columns its table is cut into.
package span

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
)

func refused(format string, args ...any) error {
	return &project.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Range reads from and to as a caller writes them: a time with its zone, or a
// date, which is the whole of that day in zone. "" leaves an end open.
func Range(from, to string, zone *time.Location) (start, end time.Time, err error) {
	if start, _, err = moment("from", from, zone); err != nil {
		return start, end, err
	}
	end, day, err := moment("to", to, zone)
	if day {
		end = end.AddDate(0, 0, 1)
	}
	return start, end, err
}

func moment(name, s string, zone *time.Location) (at time.Time, day bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false, nil
	}
	if at, err := time.Parse(time.RFC3339, s); err == nil {
		return at, false, nil
	}
	if at, err := time.ParseInLocation(time.DateOnly, s, zone); err == nil {
		return at, true, nil
	}
	return time.Time{}, false, refused("%s is a date (2026-12-19) or a time with its zone (2026-12-19T15:04:05Z)", name)
}

// Zone is the time zone a name gives, UTC for none.
func Zone(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	at, err := time.LoadLocation(name)
	// "Local" is the server's zone, which nobody asked by name.
	if err != nil || name == "Local" {
		return nil, refused("tz is a time zone's name, such as Europe/Berlin")
	}
	return at, nil
}

// EndOf is the end of the day now is in, where a time without an end stops.
func EndOf(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
}

// Days is the first and the last day of a time from from up to to, as dates.
func Days(from, to time.Time, zone *time.Location) (first, last string) {
	return from.In(zone).Format(time.DateOnly), to.Add(-time.Nanosecond).In(zone).Format(time.DateOnly)
}

// Limits of a table's columns.
const (
	usualColumns = 30
	maxColumns   = 200
	// finest is the longest time drawn in pieces shorter than a day: a week, one
	// day of which may have 25 hours.
	finest       = 7*24*time.Hour + time.Hour
	monthsOfYear = 12

	minutesOfHour = 60
)

// step is a length of time a table's columns have: minutes, days or months.
type step struct {
	name                  string
	minutes, days, months int
}

var steps = []step{
	{"15m", 15, 0, 0},
	{"1h", 60, 0, 0},
	{"3h", 180, 0, 0},
	{"6h", 360, 0, 0},
	{"1d", 0, 1, 0},
	{"3d", 0, 3, 0},
	{"7d", 0, 7, 0},
	{"14d", 0, 14, 0},
	{"1mo", 0, 0, 1},
	{"3mo", 0, 0, 3},
	{"4mo", 0, 0, 4},
	{"6mo", 0, 0, 6},
	{"1y", 0, 0, monthsOfYear},
}

// at is the start of the n-th column of a table from from: days begin at
// midnight, months on the 1st and years in January, where the reader is, and
// pieces of several hours at the same hours of every day, the one the clocks
// change on too.
func (s step) at(from time.Time, n int) time.Time {
	switch {
	case n == 0:
		return from
	case s.minutes > minutesOfHour:
		return time.Date(from.Year(), from.Month(), from.Day(), from.Hour(), from.Minute()+n*s.minutes, 0, 0, from.Location())
	case s.minutes > 0:
		return from.Add(time.Duration(n*s.minutes) * time.Minute)
	case s.days > 0:
		return time.Date(from.Year(), from.Month(), from.Day()+n*s.days, 0, 0, 0, 0, from.Location())
	case s.months == monthsOfYear:
		return time.Date(from.Year()+n, time.January, 1, 0, 0, 0, 0, from.Location())
	}
	return time.Date(from.Year(), from.Month()+time.Month(n*s.months), 1, 0, 0, 0, 0, from.Location())
}

// Cuts is where the columns of from to to start, and its end: the shortest step
// that needs no more than columns of them, 0 for the usual number.
func Cuts(from, to time.Time, columns int) (name string, out []time.Time) {
	room := min(cmp.Or(max(columns, 0), usualColumns), maxColumns)
	for _, s := range steps {
		if s.minutes > 0 && to.Sub(from) > finest {
			continue
		}
		name, out = s.name, out[:0]
		for n := 0; len(out) <= room && s.at(from, n).Before(to); n++ {
			out = append(out, s.at(from, n))
		}
		if len(out) <= room {
			break
		}
	}
	return name, append(out, to)
}
