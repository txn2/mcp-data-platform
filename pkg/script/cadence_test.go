package script

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSameCadence is #3223: two expressions are one cadence when they fire in
// the same minutes, however each is written, and each verdict holds against
// the fires the scheduler makes.
func TestSameCadence(t *testing.T) {
	same := [][]string{
		{
			"@daily", "@midnight", "0 0 * * *", "0 0 */1 * *", "0 0 * * 0-6", "0 0 1-31 * *", "0 0 * 1-12 *", "0 0 * * sun,mon,tue,wed,thu,fri,sat", "00 00 ? * ?",
			// Neither day field is a star, so they add to each other.
			"0 0 1 * 0-6", "0 0 1-31 * 1-5", "0 0 */1 */1 */1",
		},
		{"@hourly", "0 * * * *", "0 */1 * * *", "0 0-23 * * *"},
		{"@weekly", "0 0 * * 0", "0 0 * * SUN", "0 0 */1 * 0"},
		{"@monthly", "0 0 1 * *", "0 0 1 */1 *"},
		{"@yearly", "@annually", "0 0 1 1 *", "0 0 1 jan *"},
		{"*/15 * * * *", "0,15,30,45 * * * *", "0-45/15 0-23 * * *"},
		{"* * * * *", "*/1 */1 */1 */1 */1", "0-59 * * * *", "@every 1m", "@every 60s"},
		{"@every 1h", "@every 60m", "@every 3600s"},
		{"@every 90m", "@every 1h30m"},
		{"0 0 30 4 *", "0 0 30 2,4 *"},
		{"0 7 * * 1-5", "0 7 * * mon-fri", "0 7 * * 1,2,3,4,5"},
		{"0 7 13 * 5"},
		{"0 7 13 * *"},
		{"0 7 * * 5"},
		{"0 1 * * *"},
		{"0 0 29 2 *"},
		{"0 0 */2 * *", "0 0 1-31/2 * *"},
		{"@every 24h"},
		{"@every 1m30s"},
	}
	parse := func(spec string) Cron {
		c, err := ParseCron(spec, "Europe/Berlin")
		require.NoError(t, err, spec)
		return c
	}
	// Six years hold a leap day and every weekday of the thirteenth.
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	fires := func(c Cron) []time.Time {
		first, _, _ := c.FireSpan(from, from.AddDate(0, 1, 0), 2000)
		for at, n := c.Next(from), 0; !at.IsZero() && n < 400; at, n = c.Next(at), n+1 {
			first = append(first, at)
		}
		return first
	}
	for i, group := range same {
		for _, a := range group {
			for j, others := range same {
				for _, b := range others {
					assert.Equal(t, i == j, parse(a).SameCadence(parse(b)), "%s, %s", a, b)
				}
			}
			if a[0] == '@' && a[1] == 'e' {
				continue
			}
			assert.Equal(t, fires(parse(group[0])), fires(parse(a)), "%s and %s do not fire together", group[0], a)
		}
	}
}

// TestSameCadence_ReadsTheZoneAnExpressionNames: an expression may name its own
// zone, which is the one it is read in.
func TestSameCadence_ReadsTheZoneAnExpressionNames(t *testing.T) {
	parse := func(spec, zone string) Cron {
		c, err := ParseCron(spec, zone)
		require.NoError(t, err)
		return c
	}
	assert.True(t, parse("CRON_TZ=UTC 0 0 * * *", "UTC").SameCadence(parse("@daily", "")))
	assert.True(t, parse("TZ=Europe/Berlin 0 0 * * *", "UTC").SameCadence(parse("CRON_TZ=Europe/Berlin @daily", "UTC")))
	assert.False(t, parse("TZ=Europe/Berlin 0 0 * * *", "UTC").SameCadence(parse("0 0 * * *", "UTC")))
	assert.True(t, parse("TZ=Europe/Berlin * * * * *", "UTC").SameCadence(parse("@every 1m", "UTC")), "every minute is every minute in any zone")
	assert.False(t, Cron{}.SameCadence(parse("@daily", "")))
}
