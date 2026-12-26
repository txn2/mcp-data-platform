// Package timewords writes a moment the way a page or an email says it to a
// person who did not choose a time zone: in the deployment's own zone, with
// the zone's place beside it ("4:52 PM, Chicago time").
package timewords

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	clock    = "3:04 PM"
	monthDay = "January 2"
	fullDay  = "January 2, 2006"
)

// Load reads a deployment's time zone; none is UTC.
func Load(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	// "Local" would be whatever the machine is set to, another on each replica.
	if strings.EqualFold(name, "local") {
		return nil, errors.New("a time zone is a name such as America/Chicago")
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("a time zone is a name such as America/Chicago: %w", err)
	}
	return zone, nil
}

func orUTC(zone *time.Location) *time.Location {
	if zone == nil {
		return time.UTC
	}
	return zone
}

// Place names a zone: "Chicago time" for America/Chicago, "UTC" for UTC.
func Place(zone *time.Location) string {
	name := orUTC(zone).String()
	i := strings.LastIndex(name, "/")
	if i < 0 || strings.HasPrefix(name, "Etc/") {
		return name
	}
	return strings.ReplaceAll(name[i+1:], "_", " ") + " time"
}

// Clock is the time of day: "4:52 PM".
func Clock(t time.Time, zone *time.Location) string { return t.In(orUTC(zone)).Format(clock) }

// ClockAt is the time of day with its place: "4:52 PM, Chicago time".
func ClockAt(t time.Time, zone *time.Location) string {
	if p := Place(zone); strings.HasSuffix(p, " time") {
		return Clock(t, zone) + ", " + p
	}
	return Clock(t, zone) + " " + Place(zone)
}

// Day is the date, with its year when that is not now's: "December 19".
func Day(t, now time.Time, zone *time.Location) string {
	t, now = t.In(orUTC(zone)), now.In(orUTC(zone))
	if t.Year() == now.Year() {
		return t.Format(monthDay)
	}
	return t.Format(fullDay)
}

// DayWord is "today", "tomorrow" or "on December 19".
func DayWord(t, now time.Time, zone *time.Location) string {
	t, now = t.In(orUTC(zone)), now.In(orUTC(zone))
	switch t.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "today"
	case now.AddDate(0, 0, 1).Format(time.DateOnly):
		return "tomorrow"
	}
	return "on " + Day(t, now, zone)
}

// Stamp is a moment to copy into a message to a help desk: "December 22,
// 4:10 PM CST".
func Stamp(t time.Time, zone *time.Location) string {
	return t.In(orUTC(zone)).Format(monthDay + ", " + clock + " MST")
}
