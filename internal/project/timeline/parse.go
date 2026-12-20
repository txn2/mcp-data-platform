package timeline

import (
	"strings"
	"time"
)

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
