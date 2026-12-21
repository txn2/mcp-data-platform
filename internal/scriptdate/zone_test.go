package scriptdate

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInZone is #3227: an instant as a clock in a named zone shows it, on both
// sides of a clock change, and the same for each form the instant is given in.
func TestInZone(t *testing.T) {
	answer := func(date, clock, offset, instant string) string {
		return `{"date": "` + date + `", "time": "` + clock + `", "offset": "` + offset + `", "instant": "` + instant + `"}` + "\n"
	}
	berlin := answer("2026-04-01", "00:30:00", "+02:00", "2026-04-01T00:30:00+02:00")
	for _, tc := range []struct{ value, zone, want string }{
		{"2026-03-31T22:30:00Z", "Europe/Berlin", berlin},
		{"2026-03-31 22:30:00", "Europe/Berlin", berlin},
		{"2026-03-31T22:30:00", "Europe/Berlin", berlin},
		{"2026-03-31 22:30:00+00", "Europe/Berlin", berlin},
		{"2026-03-31 18:30:00-04:00", "Europe/Berlin", berlin},
		{"2026-04-01T04:00:00+05:30", "Europe/Berlin", berlin},
		{"2026-03-31 22:30:00.125", "Europe/Berlin", answer("2026-04-01", "00:30:00", "+02:00", "2026-04-01T00:30:00.125+02:00")},
		// The clocks go forward at 01:00 UTC on 29 March 2026, and back at
		// 01:00 UTC on 25 October.
		{"2026-03-29T00:59:00Z", "Europe/Berlin", answer("2026-03-29", "01:59:00", "+01:00", "2026-03-29T01:59:00+01:00")},
		{"2026-03-29T01:01:00Z", "Europe/Berlin", answer("2026-03-29", "03:01:00", "+02:00", "2026-03-29T03:01:00+02:00")},
		{"2026-10-25T00:59:00Z", "Europe/Berlin", answer("2026-10-25", "02:59:00", "+02:00", "2026-10-25T02:59:00+02:00")},
		{"2026-10-25T01:01:00Z", "Europe/Berlin", answer("2026-10-25", "02:01:00", "+01:00", "2026-10-25T02:01:00+01:00")},
		{"2026-03-31T22:30:00Z", "Asia/Kolkata", answer("2026-04-01", "04:00:00", "+05:30", "2026-04-01T04:00:00+05:30")},
		{"2026-03-31T22:30:00Z", "UTC", answer("2026-03-31", "22:30:00", "+00:00", "2026-03-31T22:30:00Z")},
	} {
		t.Run(tc.value+" "+tc.zone, func(t *testing.T) {
			got, err := evalPrint(t, `date.in_zone("`+tc.value+`", "`+tc.zone+`")`)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// The date of an instant and its rendering take a zone, and stay in UTC with
// none; what a script gave a date before reads as it did.
func TestZoneOfADateAndAFormat(t *testing.T) {
	for expr, want := range map[string]string{
		`date.of("2026-03-31T22:30:00Z", zone="Europe/Berlin")`: "2026-04-01",
		`date.of("2026-03-31T22:30:00Z", "Europe/Berlin")`:      "2026-04-01",
		`date.of("2026-03-31 22:30:00", zone="Europe/Berlin")`:  "2026-04-01",
		`date.of("2026-03-31 22:30:00")`:                        "2026-03-31",
		`date.of("2026-04-01T00:30:00+02:00")`:                  "2026-03-31",
		`date.of("2026-03-31T22:30:00Z", zone=None)`:            "2026-03-31",
		`date.of(run.fire_time, zone="Pacific/Auckland")`:       "2026-08-14",

		`date.format("2026-03-31T22:30:05Z", "YYYY-MM-DD HH:MI:SS OFFSET", zone="Europe/Berlin")`: "2026-04-01 00:30:05 +02:00",
		`date.format("2026-03-31T22:30:05Z", "DD/MM/YYYY HH:MI")`:                                 "31/03/2026 22:30",
		`date.format("2026-04-01", "YYYY-MM-DD HH:MI SS OFFSET")`:                                 "2026-04-01 HH:MI SS OFFSET",
	} {
		got, err := evalPrint(t, expr)
		require.NoError(t, err, expr)
		assert.Equal(t, want+"\n", got, expr)
	}
}

func TestZone_Refusals(t *testing.T) {
	for expr, want := range map[string]string{
		`date.in_zone("2026-03-31T22:30:00Z", "Mars/Olympus")`:              `in date.in_zone: "Mars/Olympus" is not a time zone`,
		`date.of("2026-03-31T22:30:00Z", zone="Mars/Olympus")`:              `in date.of: "Mars/Olympus" is not a time zone`,
		`date.in_zone("2026-03-31T22:30:00Z", "Local")`:                     `"Local" is not a time zone`,
		`date.in_zone("2026-03-31T22:30:00Z", "../../etc/passwd")`:          `is not a time zone`,
		`date.of("2026-03-31T22:30:00Z", zone="")`:                          `"" is not a time zone`,
		`date.of("2026-03-31T22:30:00Z", zone=1)`:                           `for parameter zone: got int, want string`,
		`date.in_zone("31/03/2026", "Europe/Berlin")`:                       `in date.in_zone: "31/03/2026" is not an instant: give one with its offset (2026-03-31T22:30:00Z)`,
		`date.in_zone("2026-03-31", "Europe/Berlin")`:                       `"2026-03-31" is not an instant`,
		`date.of("2026-03-31", zone="Europe/Berlin")`:                       `"2026-03-31" is not an instant`,
		`date.of("31/03/2026")`:                                             `"31/03/2026" is neither an RFC 3339 timestamp nor`,
		`date.format("31/03/2026", "HH:MI", zone="Europe/Berlin")`:          `"31/03/2026" is not an instant`,
		`date.format("31/03/2026", "HH:MI")`:                                `"31/03/2026" is not a date in YYYY-MM-DD form, and not an instant`,
		`date.in_zone("2026-03-31T22:30:00Z")`:                              `in date.in_zone: `,
		`date.format("2026-03-31T22:30:00Z", "HH:MI", zone="Mars/Olympus")`: `in date.format: "Mars/Olympus" is not a time zone`,
	} {
		_, err := evalPrint(t, expr)
		require.ErrorContains(t, err, want, expr)
	}
}

// The host's own zone changes no answer: the module names every zone it reads.
func TestZone_TheHostsZoneIsNotRead(t *testing.T) {
	host, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	was := time.Local
	time.Local = host
	t.Cleanup(func() { time.Local = was })
	for expr, want := range map[string]string{
		`date.of("2026-03-31 22:30:00")`:                               "2026-03-31",
		`date.in_zone("2026-03-31 22:30:00", "UTC")["instant"]`:        "2026-03-31T22:30:00Z",
		`date.format("2026-03-31 22:30:00", "HH:MI OFFSET")`:           "22:30 +00:00",
		`date.in_zone("2026-03-31 22:30:00", "Europe/Berlin")["date"]`: "2026-04-01",
	} {
		got, err := evalPrint(t, expr)
		require.NoError(t, err, expr)
		assert.Equal(t, want+"\n", got, expr)
	}
}
