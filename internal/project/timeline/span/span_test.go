package span

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCuts (#3322): a table has the shortest pieces that fit, days begin at
// midnight where the reader is, months on the 1st, and the last ends the time.
func TestCuts(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, berlin) }
	for _, tc := range []struct {
		from, to    time.Time
		room        int
		step        string
		n           int
		first, next time.Time
	}{
		{day(2026, 12, 1), day(2026, 12, 31), 30, "1d", 30, day(2026, 12, 1), day(2026, 12, 2)},
		{day(2026, 12, 1), day(2026, 12, 31), 10, "3d", 10, day(2026, 12, 1), day(2026, 12, 4)},
		// A week on a phone, which has room for four columns.
		{day(2026, 12, 3), day(2026, 12, 10), 4, "3d", 3, day(2026, 12, 3), day(2026, 12, 6)},
		{day(2026, 10, 20), day(2026, 10, 31), 30, "1d", 11, day(2026, 10, 20), day(2026, 10, 21)},
		{day(2026, 10, 22), day(2026, 10, 29), 35, "6h", 28, day(2026, 10, 22), day(2026, 10, 22).Add(6 * time.Hour)},
		{day(2026, 10, 25), day(2026, 11, 1), 35, "6h", 28, day(2026, 10, 25), day(2026, 10, 25).Add(7 * time.Hour)},
		{day(2026, 3, 29), day(2026, 4, 5), 35, "6h", 28, day(2026, 3, 29), day(2026, 3, 29).Add(5 * time.Hour)},
		{day(2026, 10, 22), day(2026, 10, 30), 60, "1d", 8, day(2026, 10, 22), day(2026, 10, 23)},
		{day(2026, 12, 24), day(2026, 12, 25), 30, "1h", 24, day(2026, 12, 24), day(2026, 12, 24).Add(time.Hour)},
		{day(2025, 1, 15), day(2026, 12, 25), 24, "1mo", 24, day(2025, 1, 15), day(2025, 2, 1)},
		{day(1990, 5, 2), day(2026, 12, 25), 5, "1y", 6, day(1990, 5, 2), day(1991, 1, 1)},
	} {
		step, got := Cuts(tc.from, tc.to, tc.room)
		assert.Equal(t, tc.step, step)
		if tc.step != "1y" {
			assert.Len(t, got, tc.n+1, tc.step)
		}
		assert.Equal(t, []time.Time{tc.first, tc.next}, got[:2])
		assert.Equal(t, tc.to, got[len(got)-1])
	}
}

func TestRangeAndZone(t *testing.T) {
	berlin, err := Zone("Europe/Berlin")
	require.NoError(t, err)
	from, to, err := Range("2026-12-01", "2026-12-19", berlin)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-30T23:00:00Z", from.UTC().Format(time.RFC3339))
	assert.Equal(t, "2026-12-19T23:00:00Z", to.UTC().Format(time.RFC3339), "the last day is in the range")
	from, to, err = Range("", "2026-12-19T10:00:00Z", berlin)
	require.NoError(t, err)
	assert.True(t, from.IsZero())
	assert.Equal(t, "2026-12-19T10:00:00Z", to.Format(time.RFC3339))
	for _, bad := range [][2]string{{"yesterday", ""}, {"", "12/19/2026"}} {
		_, _, err = Range(bad[0], bad[1], berlin)
		require.ErrorContains(t, err, "is a date (2026-12-19)")
	}
	for _, bad := range []string{"Local", "Mars/Olympus"} {
		_, err = Zone(bad)
		require.ErrorContains(t, err, "time zone's name")
	}
	_, last := Days(from, to, berlin)
	assert.Equal(t, "2026-12-19", last)
	utc, err := Zone("")
	require.NoError(t, err)
	assert.Equal(t, time.UTC, utc)
}
