package script

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCron_LastDayOfTheMonth(t *testing.T) {
	c, err := ParseCron("0 7 L * *", "America/New_York")
	require.NoError(t, err)
	from := time.Date(2027, 1, 31, 8, 0, 0, 0, c.Location())
	fires, _ := c.FiresBetween(from, from.AddDate(0, 3, 0), 10)
	days := make([]string, 0, len(fires))
	for _, f := range fires {
		days = append(days, f.Format("2006-01-02 15:04"))
	}
	assert.Equal(t, []string{"2027-02-28 07:00", "2027-03-31 07:00", "2027-04-30 07:00"}, days)

	leap, err := ParseCron("30 22 l 2 *", "")
	require.NoError(t, err)
	assert.Equal(t, "2028-02-29", leap.Next(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)).Format(DateLayout))

	_, err = ParseCron("0 7 L * 1", "")
	require.ErrorContains(t, err, "no day of the week")
	_, err = ParseCron("99 7 L * *", "")
	require.Error(t, err)

	same, err := ParseCron("0 7 L */1 *", "America/New_York")
	require.NoError(t, err)
	assert.True(t, c.SameCadence(same))
	fixed, err := ParseCron("0 7 28-31 * *", "America/New_York")
	require.NoError(t, err)
	assert.False(t, c.SameCadence(fixed) || fixed.SameCadence(c), "the 28th to the 31st are four days")
}

func TestSchedule_FiresUpToItsLastDay(t *testing.T) {
	sc := &Script{ID: "s1", Name: "daily"}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	last := "2026-12-31"
	req := ScheduleRequest{CronSpec: "0 23 * * *", Timezone: "America/Los_Angeles", EndsOn: &last}
	sched, err := BuildSchedule(sc, nil, req, now)
	require.NoError(t, err)
	assert.Equal(t, last, sched.EndsOn)

	c, err := sched.Cron()
	require.NoError(t, err)
	fires, count := c.FiresBetween(now, now.AddDate(0, 1, 0), 10)
	assert.Equal(t, 3, count, "the last day itself counts, in the schedule's zone")
	assert.Equal(t, "2026-12-31 23:00", fires[2].Format("2006-01-02 15:04"))

	sched.NextRunAt = fires[2]
	fire := sched.NextFire(c, fires[2].Add(time.Minute))
	assert.True(t, fire.Due)
	assert.True(t, fire.Next.IsZero(), "nothing comes after the last fire")
	assert.False(t, sched.Ended(fires[2]))
	assert.True(t, sched.Ended(fires[2].Add(2*time.Hour)))

	sched.NextRunAt = fires[2].AddDate(0, 0, 1)
	assert.Equal(t, ScheduleFire{}, sched.NextFire(c, now.AddDate(0, 1, 0)), "a stored fire after the last day starts nothing")

	kept, err := BuildSchedule(sc, sched, ScheduleRequest{CronSpec: "0 9 * * *", Timezone: "UTC"}, now)
	require.NoError(t, err)
	assert.Equal(t, last, kept.EndsOn, "an edit that does not name it keeps it")
	none := ""
	kept, err = BuildSchedule(sc, sched, ScheduleRequest{CronSpec: "0 9 * * *", EndsOn: &none}, now)
	require.NoError(t, err)
	assert.Empty(t, kept.EndsOn)

	for _, bad := range []string{"2026-12-01", "31.12.2026", "2026-02-30"} {
		req.EndsOn = &bad
		_, err = BuildSchedule(sc, nil, req, now)
		assert.Error(t, err, bad)
	}
}
