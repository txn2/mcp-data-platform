package script

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A range that follows the run holds the days of the fire in the schedule's
// own time zone (#3407).
func TestBindScheduleParams_ARangeFollowsTheRun(t *testing.T) {
	defs := []Param{{Name: "days", Type: ParamTypeDateRange, Required: true}}
	bind := func(from, to string, fire time.Time, loc *time.Location) (map[string]any, error) {
		return BindScheduleParams(defs, map[string]any{"days": map[string]any{"from": from, "to": to}}, fire, loc)
	}
	march := time.Date(2028, 3, 1, 2, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		from, to string
		loc      *time.Location
		want     map[string]any
	}{
		"the 7 days before":  {"${fire_date-7}", "${fire_date-1}", time.UTC, map[string]any{"from": "2028-02-23", "to": "2028-02-29"}},
		"the month before":   {lastMonthFirst, lastMonthLast, time.UTC, map[string]any{"from": "2028-02-01", "to": "2028-02-29"}},
		"in another zone":    {lastMonthFirst, "${fire_date-1}", losAngeles(t), map[string]any{"from": "2028-01-01", "to": "2028-02-28"}},
		"always the same":    {"2026-01-01", "2026-01-31", time.UTC, map[string]any{"from": "2026-01-01", "to": "2026-01-31"}},
		"up to the same day": {"2026-01-01", FireDateToken, time.UTC, map[string]any{"from": "2026-01-01", "to": "2028-03-01"}},
	} {
		got, err := bind(c.from, c.to, march, c.loc)
		require.NoError(t, err, name)
		assert.Equal(t, c.want, got["days"], name)
	}
	for _, wrong := range []string{"${fire_date-0}", "${fire_date-1000}", "${tomorrow}"} {
		_, err := bind(wrong, FireDateToken, march, time.UTC)
		assert.ErrorIs(t, err, ErrUnknownToken, wrong)
	}
	_, err := bind(FireDateToken, "${fire_date-1}", march, time.UTC)
	assert.Error(t, err, "a range ends after it begins")
}

func TestPatternHelp(t *testing.T) {
	p := Param{Name: "order", Type: ParamTypeString, Pattern: `ORD-\d{5}`, PatternHelp: "An order number is ORD- and 5 digits"}
	require.NoError(t, ValidateParams([]Param{p}))
	_, err := BindParams([]Param{p}, map[string]any{"order": "17"})
	assert.ErrorContains(t, err, "An order number is ORD- and 5 digits")
	assert.NotContains(t, err.Error(), `\d{5}`)

	alone := Param{Name: "order", Type: ParamTypeString, PatternHelp: "x"}
	assert.ErrorContains(t, ValidateParams([]Param{alone}), "there is none")
	p.PatternHelp = string(make([]rune, maxPatternHelp+1))
	assert.ErrorContains(t, ValidateParams([]Param{p}), "at most 200 characters")
}
