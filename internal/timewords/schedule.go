package timewords

import (
	"fmt"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	cronFields = 5
	dayField   = 2
	// starBit is what the cron library sets on a field written as a star, which
	// leaves the other day field to decide alone.
	starBit = 1 << 63

	minutesInHour = 60
	hoursInDay    = 24
	daysInWeek    = 7
	monthsInYear  = 12

	// mostTimes, mostHours, mostMinutes and mostDates are how many a sentence
	// names one by one.
	mostTimes   = 6
	mostHours   = 6
	mostMinutes = 4
	mostDates   = 8
	// fewestSpan is from how many days in a row a sentence says "Mondays to
	// Thursdays".
	fewestSpan = 4
)

// Schedule is a cron expression in words, "Weekdays at 8:00 AM, Chicago time",
// and "" for one that cannot be read. They are the words of the portal's own
// pages (ui/src/lib/scheduleWords.ts).
func Schedule(spec, timezone string) string {
	zone, err := Load(timezone)
	if err != nil {
		return ""
	}
	fields := strings.Fields(spec)
	last := len(fields) == cronFields && strings.EqualFold(fields[dayField], "L")
	if last { // the last day of the month, which the library does not know
		fields[dayField] = "1"
	}
	parsed, err := cron.ParseStandard(strings.Join(fields, " "))
	if err != nil {
		return ""
	}
	switch s := parsed.(type) {
	case cron.ConstantDelaySchedule:
		return every(s.Delay) + ", counted from when it was saved"
	case *cron.SpecSchedule:
		if s.Location != time.Local {
			zone = s.Location // the expression names its own
		}
		return timesOf(s, fields, last).sentence() + ", " + Place(zone)
	}
	return ""
}

func every(d time.Duration) string {
	unit, name := time.Second, "second"
	switch {
	case d%time.Hour == 0:
		unit, name = time.Hour, "hour"
	case d%time.Minute == 0:
		unit, name = time.Minute, "minute"
	}
	if d == unit {
		return "Every " + name
	}
	return fmt.Sprintf("Every %d %ss", d/unit, name)
}

// part is one field of an expression: the values it names, and the N of one
// written as "every N".
type part struct {
	values []int
	star   bool
	step   int
}

// times is when an expression runs.
type times struct {
	minute, hour, day, month, weekday part
	// last is the last day of the month, in place of day.
	last bool
}

func timesOf(s *cron.SpecSchedule, fields []string, last bool) times {
	t := times{
		minute: partOf(s.Minute), hour: partOf(s.Hour), day: partOf(s.Dom), month: partOf(s.Month), weekday: partOf(s.Dow), last: last,
	}
	if n := len(fields); n >= cronFields { // a zone may stand before them
		t.minute.step, t.hour.step = stepOf(fields[n-cronFields]), stepOf(fields[n-cronFields+1])
	}
	return t
}

func partOf(field uint64) part {
	p := part{star: field&starBit != 0}
	for rest := field &^ starBit; rest != 0; rest &= rest - 1 {
		p.values = append(p.values, bits.TrailingZeros64(rest))
	}
	return p
}

var stepped = regexp.MustCompile(`^[*?]/(\d+)$`)

func stepOf(field string) int {
	m := stepped.FindStringSubmatch(field)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return n
}

func (t times) sentence() string {
	lead, at := t.repeats()
	days, months := t.days()
	if lead == "" {
		return days + months + " " + t.clocks()
	}
	if at != "" {
		lead += " " + at
	}
	return lead + after(days, months)
}

// repeats is what comes again and again through the day, and when in it.
func (t times) repeats() (lead, at string) {
	switch {
	case len(t.minute.values) == minutesInHour:
		return "Every minute", t.during()
	case t.minute.step > 1 && minutesInHour%t.minute.step == 0:
		return fmt.Sprintf("Every %d minutes", t.minute.step), t.during()
	case len(t.hour.values) == hoursInDay:
		return "Every hour", past(t.minute.values)
	case t.hour.step > 1 && hoursInDay%t.hour.step == 0 && len(t.minute.values) == 1:
		return fmt.Sprintf("Every %d hours", t.hour.step), "from " + oClock(0, t.minute.values[0])
	}
	return "", ""
}

// during is the part of the day in which it runs again and again.
func (t times) during() string {
	hours := t.hour.values
	if len(hours) == hoursInDay {
		return ""
	}
	if inARow(hours) {
		return "from " + oClock(hours[0], 0) + " to " + oClock(hours[len(hours)-1], t.minute.values[len(t.minute.values)-1])
	}
	return "in the hours of " + named(hours, mostHours, func(h int) string { return oClock(h, 0) }, "more")
}

// past is the minutes of every hour.
func past(minutes []int) string {
	if len(minutes) == 1 && minutes[0] == 0 {
		return "on the hour"
	}
	if len(minutes) > mostMinutes {
		return fmt.Sprintf("at %d different minutes", len(minutes))
	}
	return "at " + named(minutes, mostMinutes, func(m int) string { return fmt.Sprintf(":%02d", m) }, "")
}

func (t times) clocks() string {
	hours, minutes := t.hour.values, t.minute.values
	if n := len(hours) * len(minutes); n > mostTimes {
		return fmt.Sprintf("%d times a day, first at %s, last at %s", n, oClock(hours[0], minutes[0]), oClock(hours[len(hours)-1], minutes[len(minutes)-1]))
	}
	all := make([]string, 0, mostTimes)
	for _, h := range hours {
		for _, m := range minutes {
			all = append(all, oClock(h, m))
		}
	}
	return "at " + and(all)
}

// days are the days it runs on, and the months when the days do not name them.
func (t times) days() (days, months string) {
	if len(t.month.values) < monthsInYear {
		months = named(t.month.values, monthsInYear, func(m int) string { return time.Month(m).String() }, "")
	}
	if t.day.star {
		if months != "" {
			months = " in " + months
		}
		return weekdays(t.weekday.values), months
	}
	if t.weekday.star && len(t.month.values) == 1 && !t.last {
		return fmt.Sprintf("On %s %s", months, named(t.day.values, len(t.day.values), strconv.Itoa, "")), ""
	}
	return t.dates(months), ""
}

func (t times) dates(months string) string {
	dates := "the last day"
	if !t.last {
		dates = "the " + named(t.day.values, mostDates, ordinal, "more days")
	}
	if months == "" {
		months = "each month"
	}
	dates = "On " + dates + " of " + months
	if t.weekday.star {
		return dates
	}
	// Two day fields without a star add to each other.
	return dates + ", and also on every " + named(t.weekday.values, daysInWeek, func(d int) string { return time.Weekday(d).String() }, "")
}

const (
	everyDay = "Every day"
	weekday  = "Weekdays"
)

func weekdays(days []int) string {
	plural := func(d int) string { return time.Weekday(d).String() + "s" }
	switch {
	case len(days) == daysInWeek:
		return everyDay
	case slices.Equal(days, []int{1, 2, 3, 4, 5}):
		return weekday
	case len(days) >= fewestSpan && inARow(days):
		return plural(days[0]) + " to " + plural(days[len(days)-1])
	}
	if slices.Equal(days, []int{0, 6}) {
		days = []int{int(time.Saturday), int(time.Sunday)} // the weekend, as it comes
	}
	return named(days, daysInWeek, plural, "")
}

// after is the days behind what repeats: "Every 15 minutes, on weekdays".
func after(days, months string) string {
	switch {
	case days == everyDay && months == "":
		return ""
	case days == everyDay:
		return ", every day" + months
	case days == weekday:
		return ", on weekdays" + months
	case strings.HasPrefix(days, "On "):
		return ", on " + strings.TrimPrefix(days, "On ") + months
	}
	return ", on " + days + months
}

func oClock(hour, minute int) string {
	return time.Date(1, 1, 1, hour, minute, 0, 0, time.UTC).Format(clock)
}

func inARow(values []int) bool {
	return values[len(values)-1]-values[0] == len(values)-1
}

// endings are what follows a number in digits by the last of them, "th" for
// those not here and for 10 to 19.
var endings = map[int]string{1: "st", 2: "nd", 3: "rd"}

const decimal = 10

func ordinal(n int) string {
	end, own := endings[n%decimal]
	if !own || n/decimal == 1 {
		end = "th"
	}
	return strconv.Itoa(n) + end
}

// named lists values in words, the first few and how many more there are.
func named(values []int, most int, name func(int) string, more string) string {
	out := make([]string, 0, len(values))
	for _, v := range values[:min(most, len(values))] {
		out = append(out, name(v))
	}
	if n := len(values) - most; n > 0 {
		out = append(out, fmt.Sprintf("%d %s", n, more))
	}
	return and(out)
}

func and(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
