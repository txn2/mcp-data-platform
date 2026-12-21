package scriptdate

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The rendered forms of a local time.
const (
	clockLayout  = "15:04:05"
	offsetLayout = "-07:00"
)

// instantLayouts are the forms an instant is read in: with its offset, as a
// database writes one or as RFC 3339 does, or with none, which is UTC (#3227).
// Each takes a fraction of a second.
var instantLayouts = []string{
	time.RFC3339,
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05Z07",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
}

// parseInstant reads an instant, one with no offset as UTC. It is never read
// in the host's zone.
func parseInstant(value string) (time.Time, bool) {
	for _, layout := range instantLayouts {
		if t, err := time.ParseInLocation(layout, value, time.UTC); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// notAnInstant refuses a value no form reads.
func notAnInstant(name, value string) error {
	return fmt.Errorf("in %s: %q is not an instant: give one with its offset (2026-03-31T22:30:00Z), or a database timestamp, which is read as UTC (2026-03-31 22:30:00)", name, value)
}

// zones holds the zones a script has named, by name: a script converts row by
// row, and reading a zone's rules costs far more than applying them. Only a
// zone that exists is kept, so the map is no larger than the zone database.
var zones sync.Map

// loadZone is the IANA zone a name gives, from the database compiled into the
// binary, which a schedule's zone is read from too. An empty name and Local,
// the host's own zone, name none.
func loadZone(name, zone string) (*time.Location, error) {
	if loc, ok := zones.Load(zone); ok {
		if held, isZone := loc.(*time.Location); isZone {
			return held, nil
		}
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || loc == time.Local {
		return nil, fmt.Errorf("in %s: %q is not a time zone: give an IANA name, such as Europe/Berlin or UTC", name, zone)
	}
	zones.Store(zone, loc)
	return loc, nil
}

// localInstant reads value as an instant in the zone a call was given, UTC for
// None, and whether it is one. With a zone, a value that is not an instant is
// refused: a date has no time of day, so no zone can say which date it is
// there.
func localInstant(name, value string, zone starlark.Value) (t time.Time, isInstant bool, err error) {
	loc := time.UTC
	if zone != starlark.None {
		given, ok := starlark.AsString(zone)
		if !ok {
			return time.Time{}, false, fmt.Errorf("in %s: for parameter zone: got %s, want string", name, zone.Type())
		}
		if loc, err = loadZone(name, given); err != nil {
			return time.Time{}, false, err
		}
	}
	t, isInstant = parseInstant(value)
	if !isInstant && zone != starlark.None {
		return time.Time{}, false, notAnInstant(name, value)
	}
	return t.In(loc), isInstant, nil
}

// dateInZone is an instant as a clock in the zone shows it: its date, its time
// of day and the offset from UTC in force at that instant, and the instant
// itself written with that offset.
func dateInZone(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value, zone string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, argValue, &value, argZone, &zone); err != nil {
		return nil, argErr(b, err)
	}
	t, ok := parseInstant(value)
	if !ok {
		return nil, notAnInstant(b.Name(), value)
	}
	loc, err := loadZone(b.Name(), zone)
	if err != nil {
		return nil, err
	}
	local := t.In(loc)
	fields := [][2]string{
		{"date", local.Format(script.DateLayout)},
		{"time", local.Format(clockLayout)},
		{"offset", local.Format(offsetLayout)},
		{"instant", local.Format(time.RFC3339Nano)},
	}
	out := starlark.NewDict(len(fields))
	for _, field := range fields {
		if err := out.SetKey(starlark.String(field[0]), starlark.String(field[1])); err != nil {
			return nil, argErr(b, err)
		}
	}
	return out, nil
}

// formatInstant renders an instant's own tokens with the date's: HH, MI and SS
// for the time of day, OFFSET for the zone's offset. They apply to an instant
// alone, so a layout a script gives a date reads as it did.
func formatInstant(t time.Time, layout string) string {
	return strings.NewReplacer(
		"YYYY", t.Format("2006"),
		"MM", t.Format("01"),
		"DD", t.Format("02"),
		"HH", t.Format("15"),
		"MI", t.Format("04"),
		"SS", t.Format("05"),
		"OFFSET", t.Format(offsetLayout),
	).Replace(layout)
}
