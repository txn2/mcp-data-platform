package script

import (
	"time"

	"github.com/robfig/cron/v3"
)

// The bits of a parsed cron field: one for each value it names.
const (
	// cronStar is the bit the cron library sets on a field written as a star,
	// or stepped by one from it. It names no value; it decides how the two day
	// fields combine.
	cronStar = 1 << 63

	allMinutes  = 1<<60 - 1
	allHours    = 1<<24 - 1
	allWeekdays = 1<<7 - 1
	// Days of the month and months count from 1.
	allDates  = 1<<32 - 2
	allMonths = 1<<13 - 2
)

// daysInMonth is the most days each month has, February's 29 included: a
// cadence that names the 30th of February names no day.
var daysInMonth = [12]int{31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// SameCadence reports whether two expressions read in the same timezone fire
// in the same minutes, however each is written (#3223): @daily, 0 0 * * * and
// 0 0 */1 * * are one cadence. An @every interval counts from when it started,
// so it is the cadence of another interval of its length, and of a cron
// expression only when both fire in every minute.
func (c Cron) SameCadence(other Cron) bool {
	if c.everyMinute() && other.everyMinute() {
		return true
	}
	x, last := c.schedule.(lastDay)
	y, otherLast := other.schedule.(lastDay)
	if last || otherLast {
		return last && otherLast && Cron{schedule: x.SpecSchedule, loc: c.loc}.SameCadence(Cron{schedule: y.SpecSchedule, loc: other.loc})
	}
	a, spec := c.schedule.(*cron.SpecSchedule)
	b, otherSpec := other.schedule.(*cron.SpecSchedule)
	if spec && otherSpec {
		return a.Minute&^cronStar == b.Minute&^cronStar && a.Hour&^cronStar == b.Hour&^cronStar &&
			firingDays(a) == firingDays(b) && c.zone(a) == other.zone(b)
	}
	return !spec && !otherSpec && c.schedule == other.schedule
}

// everyMinute reports whether the cadence fires in each minute there is.
func (c Cron) everyMinute() bool {
	switch s := c.schedule.(type) {
	case cron.ConstantDelaySchedule:
		return s.Delay == time.Minute
	case *cron.SpecSchedule:
		return s.Minute&^cronStar == allMinutes && s.Hour&^cronStar == allHours && firingDays(s) == everyDay
	}
	return false
}

// zone is the name of the zone the expression is read in: the one it names
// itself (TZ=...), or the schedule's.
func (c Cron) zone(s *cron.SpecSchedule) string {
	if s.Location != time.Local {
		return s.Location.String()
	}
	return c.loc.String()
}

// weekdays is a set of weekdays, a bit each.
type weekdays uint8

// yearDays is, for each day of each month, the weekdays a cadence fires on it.
type yearDays [12][31]weekdays

// everyDay is a cadence that fires every day.
var everyDay = firingDays(&cron.SpecSchedule{Dom: allDates, Month: allMonths, Dow: allWeekdays})

// firingDays is the days a cron expression fires on. Every date falls on every
// weekday in some year, so two expressions fire on the same days exactly when
// these are equal. The day of the month and the day of the week narrow each
// other when either is a star, and add to each other when neither is, which is
// cron's rule.
func firingDays(s *cron.SpecSchedule) yearDays {
	var out yearDays
	either := (s.Dom|s.Dow)&cronStar == 0
	inWeek := weekdays(s.Dow & allWeekdays)
	for month, days := range daysInMonth {
		if s.Month&(1<<(month+1)) == 0 {
			continue
		}
		for day := range days {
			named := s.Dom&(1<<(day+1)) != 0
			switch {
			case named && either:
				out[month][day] = allWeekdays
			case named || either:
				out[month][day] = inWeek
			}
		}
	}
	return out
}
