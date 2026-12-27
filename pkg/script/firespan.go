package script

import (
	"math/bits"
	"time"

	"github.com/robfig/cron/v3"
)

// FiresBetween returns the fires in [from, to), at most limit of them, and how
// many fires the window holds in all. The count is not capped: a caller that
// draws the fires still states how many there were when it was not handed
// every one. A non-positive limit returns the count alone.
//
// It asks Next, the same function the materializer advances a schedule with,
// so a fire listed here is a fire the scheduler makes, across a DST transition
// and for the @every descriptor alike.
func (c Cron) FiresBetween(from, to time.Time, limit int) (fires []time.Time, count int) {
	fires, count, _ = c.FireSpan(from, to, limit)
	return fires, count
}

// FireSpan is FiresBetween that also returns the window's last fire, zero when
// it holds none. A caller handed fewer fires than the window holds still knows
// how far they reach (#1933): an every-minute schedule cut at its 500th fire
// runs to the end of the day, not to 8:19.
//
// Past the listed fires it counts a whole day at once: three months of an
// every-minute schedule are 131,000 fires, too many to ask Next for in a
// request (#3643).
func (c Cron) FireSpan(from, to time.Time, limit int) (fires []time.Time, count int, last time.Time) {
	fires = make([]time.Time, 0, min(max(limit, 0), fireSliceHint))
	if !c.end.IsZero() && c.end.Before(to) {
		to = c.end
	}
	days, whole := c.schedule.(*cron.SpecSchedule)
	// Next is strictly after its argument, so the walk starts one nanosecond
	// before the window to admit a fire on its first instant.
	for at := c.Next(from.Add(-time.Nanosecond)); !at.IsZero() && at.Before(to); at = c.Next(at) {
		if whole && count >= limit {
			if n, final := wholeDay(days, at, to); n > 0 {
				count += n
				last = final
				at = final
				continue
			}
		}
		if count < limit {
			fires = append(fires, at)
		}
		count++
		last = at
	}
	return fires, count, last
}

// wholeDay is how many fires the day has that at is the first fire of, and the
// last of them. It is 0 where they have to be walked: at is not the day's first
// fire, the window ends within the day, or the clocks change on it.
func wholeDay(s *cron.SpecSchedule, at, end time.Time) (n int, last time.Time) {
	hours, minutes, seconds := s.Hour&hoursOfDay, s.Minute&sixty, s.Second&sixty
	if at.Hour() != bits.TrailingZeros64(hours) || at.Minute() != bits.TrailingZeros64(minutes) || at.Second() != bits.TrailingZeros64(seconds) {
		return 0, time.Time{}
	}
	midnight := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	next := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, at.Location())
	if next.After(end) || next.Sub(midnight) != wholeDayLength {
		return 0, time.Time{}
	}
	last = time.Date(at.Year(), at.Month(), at.Day(), bits.Len64(hours)-1, bits.Len64(minutes)-1, bits.Len64(seconds)-1, 0, at.Location())
	return bits.OnesCount64(hours) * bits.OnesCount64(minutes) * bits.OnesCount64(seconds), last
}

const (
	// fireSliceHint bounds the capacity FiresBetween reserves up front, so a
	// large limit over a sparse schedule does not allocate for fires that never
	// come.
	fireSliceHint = 512
	// hoursOfDay and sixty are the bits of a field of the expression that stand
	// for its values. Its highest bit says that the field was a star.
	hoursOfDay     = 1<<24 - 1
	sixty          = 1<<60 - 1
	wholeDayLength = 24 * time.Hour
)
