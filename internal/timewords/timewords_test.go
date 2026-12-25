package timewords

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWords(t *testing.T) {
	t.Parallel()
	chicago, err := Load("America/Chicago")
	require.NoError(t, err)
	tokyo, err := Load("Asia/Tokyo")
	require.NoError(t, err)
	now := time.Date(2026, 12, 22, 14, 10, 0, 0, time.UTC).Add(8 * time.Hour)

	assert.Equal(t, "Chicago time", Place(chicago))
	assert.Equal(t, "4:10 PM", Clock(now, chicago))
	assert.Equal(t, "4:10 PM, Chicago time", ClockAt(now, chicago))
	assert.Equal(t, "10:10 PM UTC", ClockAt(now, nil))
	assert.Equal(t, "December 22, 4:10 PM CST", Stamp(now, chicago))
	assert.Equal(t, "December 19", Day(now.AddDate(0, 0, -3), now, chicago))
	assert.Equal(t, "December 19, 2025", Day(now.AddDate(-1, 0, -3), now, chicago))
	assert.Equal(t, "today", DayWord(now.Add(time.Hour), now, chicago))
	assert.Equal(t, "tomorrow", DayWord(now.Add(20*time.Hour), now, tokyo))
	assert.Equal(t, "on January 4, 2027", DayWord(now.AddDate(0, 0, 13), now, chicago))
}

// TestPlace names zones as a reader knows them.
func TestPlace(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"": "UTC", "America/New_York": "New York time", "America/Argentina/Buenos_Aires": "Buenos Aires time", "Etc/GMT+6": "Etc/GMT+6",
	} {
		zone, err := Load(name)
		require.NoError(t, err)
		assert.Equal(t, want, Place(zone), name)
	}
}

func TestLoadRefusesWhatIsNoZone(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"local", "Local", "Chicago"} {
		_, err := Load(name)
		assert.ErrorContains(t, err, "a time zone is a name such as America/Chicago", name)
	}
}

// TestSchedule has the sentences of ui/src/lib/schedule.test.ts: a schedule
// reads the same whoever writes it.
func TestSchedule(t *testing.T) {
	for spec, want := range map[string]string{
		"0 8 * * 1-5":                   "Weekdays at 8:00 AM, Chicago time",
		"0 9,17 * * *":                  "Every day at 9:00 AM and 5:00 PM, Chicago time",
		"*/15 * * * *":                  "Every 15 minutes, Chicago time",
		"*/30 9-17 * * 1-5":             "Every 30 minutes from 9:00 AM to 5:30 PM, on weekdays, Chicago time",
		"*/10 8,12 * * *":               "Every 10 minutes in the hours of 8:00 AM and 12:00 PM, Chicago time",
		"*/10 1,3,5,7,9,11,13,15 * * *": "Every 10 minutes in the hours of 1:00 AM, 3:00 AM, 5:00 AM, 7:00 AM, 9:00 AM, 11:00 AM and 2 more, Chicago time",
		"* * * * *":                     "Every minute, Chicago time",
		"0 * * * *":                     "Every hour on the hour, Chicago time",
		"0,30 * * * *":                  "Every hour at :00 and :30, Chicago time",
		"1,2,3,5,8 * * * *":             "Every hour at 5 different minutes, Chicago time",
		"5,35 * * * 1":                  "Every hour at :05 and :35, on Mondays, Chicago time",
		"0 */6 * * *":                   "Every 6 hours from 12:00 AM, Chicago time",
		"*/15 * 1 * *":                  "Every 15 minutes, on the 1st of each month, Chicago time",
		"*/15 * * 6 *":                  "Every 15 minutes, every day in June, Chicago time",
		"0 8 * * 1-4":                   "Mondays to Thursdays at 8:00 AM, Chicago time",
		"0 8 * * 0,6":                   "Saturdays and Sundays at 8:00 AM, Chicago time",
		"0 8 * * MON,wed,5":             "Mondays, Wednesdays and Fridays at 8:00 AM, Chicago time",
		"0 9 31 * *":                    "On the 31st of each month at 9:00 AM, Chicago time",
		"0 9 1-10 * *":                  "On the 1st, 2nd, 3rd, 4th, 5th, 6th, 7th, 8th and 2 more days of each month at 9:00 AM, Chicago time",
		"0 9 L 1,7 *":                   "On the last day of January and July at 9:00 AM, Chicago time",
		"0 9 l 2 *":                     "On the last day of February at 9:00 AM, Chicago time",
		"0 9 11,22 3 *":                 "On March 11 and 22 at 9:00 AM, Chicago time",
		"0 9 12,13 * MON":               "On the 12th and 13th of each month, and also on every Monday at 9:00 AM, Chicago time",
		"0 8 * 6 1-5":                   "Weekdays in June at 8:00 AM, Chicago time",
		"0 0-6 * * *":                   "Every day 7 times a day, first at 12:00 AM, last at 6:00 AM, Chicago time",
		"@daily":                        "Every day at 12:00 AM, Chicago time",
		"@every 90m":                    "Every 90 minutes, counted from when it was saved",
		"@every 2h":                     "Every 2 hours, counted from when it was saved",
		"@every 1h":                     "Every hour, counted from when it was saved",
		"@every 90s":                    "Every 90 seconds, counted from when it was saved",
		"TZ=UTC */15 * * * *":           "Every 15 minutes, UTC",
		"":                              "", "0 8 * *": "", "0 25 * * *": "", "@often": "",
	} {
		assert.Equal(t, want, Schedule(spec, "America/Chicago"), spec)
	}
	assert.Equal(t, "Every day at 7:05 AM, UTC", Schedule("5 7 * * *", ""))
	assert.Empty(t, Schedule("0 8 * * *", "Mars/Base"))
}
