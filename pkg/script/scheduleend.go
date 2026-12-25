package script

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// lastDayField is the day-of-month field of a cadence that fires on the last
// day of the month, whichever it is: 0 7 L * * (#3410).
const lastDayField = "L"

// cronFields is how many fields an expression has, and dayField and
// weekdayField where its days stand.
const (
	cronFields   = 5
	dayField     = 2
	weekdayField = 4
)

// lastDay fires on the last day of each month its fields name.
type lastDay struct{ *cron.SpecSchedule }

// Next is the first fire after t, zero when there is none.
func (l lastDay) Next(t time.Time) time.Time {
	at := l.SpecSchedule.Next(t)
	for !at.IsZero() && at.AddDate(0, 0, 1).Day() != 1 {
		at = l.SpecSchedule.Next(at)
	}
	return at
}

// parseSpec parses an expression, lastDayField included, which the cron library
// does not know.
func parseSpec(spec string) (cron.Schedule, error) {
	fields := strings.Fields(spec)
	if len(fields) != cronFields || !strings.EqualFold(fields[dayField], lastDayField) {
		parsed, err := cron.ParseStandard(spec)
		if err != nil {
			return nil, fmt.Errorf("reading the expression: %w", err)
		}
		return parsed, nil
	}
	if fields[weekdayField] != "*" {
		return nil, errors.New("the last day of the month takes no day of the week; write * in the fifth field")
	}
	fields[dayField] = "28-31"
	parsed, err := cron.ParseStandard(strings.Join(fields, " "))
	if err != nil {
		return nil, fmt.Errorf("reading the fields: %w", err)
	}
	days, ok := parsed.(*cron.SpecSchedule)
	if !ok {
		return nil, errors.New("the fields are not five values")
	}
	return lastDay{days}, nil
}

// Cron is the schedule's cadence as it fires: its expression read in its
// timezone, up to its last day.
func (s *Schedule) Cron() (Cron, error) {
	c, err := ParseCron(s.CronSpec, s.Timezone)
	if err != nil || s.EndsOn == "" {
		return c, err
	}
	day, err := time.ParseInLocation(DateLayout, s.EndsOn, c.loc)
	if err != nil {
		return Cron{}, fmt.Errorf("the last day %q is not a day; write it as 2026-12-31", s.EndsOn)
	}
	c.end = day.AddDate(0, 0, 1)
	return c, nil
}

// Ended reports whether the schedule's last day is over at now, so that it
// starts nothing any more.
func (s *Schedule) Ended(now time.Time) bool {
	c, err := s.Cron()
	return err == nil && c.past(now)
}
