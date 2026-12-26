package schedlist

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var noon = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func planned(id, spec string) Schedule {
	s := Schedule{ID: id, CronSpec: spec, Timezone: "UTC", Enabled: true, Automation: Automation{ID: "a-" + id, Name: id}}
	s.plan(true, noon)
	return s
}

func TestHowOften(t *testing.T) {
	for spec, want := range map[string]string{
		"* * * * *": oftenMinutes, "*/15 * * * *": oftenMinutes, "0 * * * *": oftenHours, "0 7 * * 1-5": oftenDays, "0 7 * * 1": oftenWeeks,
		"0 9 1 * *": oftenMonths, "0 9 L * *": oftenMonths, "nonsense": oftenUnknown,
	} {
		assert.Equal(t, want, planned("x", spec).HowOften, spec)
	}
}

func TestPreview(t *testing.T) {
	paused := planned("paused", "0 7 * * *")
	paused.Enabled = false
	all := []Schedule{planned("one", "0 7 * * *"), planned("two", "0 7 * * *"), planned("three", "*/5 * * * *"), planned("four", "0 7 25 12 *"), planned("five", "0 8 * * *"), paused}

	got := previewOf(all, proposed{"0 7 * * *", "UTC", "2026-12-27", "a-two"}, noon)
	assert.Empty(t, got.Refusal)
	require.Len(t, got.Runs, 3, "it ends before the fourth")
	assert.Equal(t, time.Date(2026, 12, 25, 7, 0, 0, 0, time.UTC), got.Runs[0])
	assert.Equal(t, []string{"one", "three", "four"}, got.Also)
	assert.Equal(t, 3, got.AlsoTotal)

	assert.Len(t, previewOf(nil, proposed{"0 7 * * *", "", "", ""}, noon).Runs, 5)
	for _, spec := range []string{"", "nonsense", "* * * * * * *"} {
		assert.NotEmpty(t, previewOf(nil, proposed{spec, "UTC", "", ""}, noon).Refusal, spec)
	}
	assert.NotEmpty(t, previewOf(nil, proposed{"0 7 * * *", "Europe/Atlantis", "", ""}, noon).Refusal)
	assert.NotEmpty(t, previewOf(nil, proposed{"0 7 * * *", "UTC", "2026-12-20", ""}, noon).Refusal, "its end date has passed")
}

func TestLayABand(t *testing.T) {
	line := &Timeline{From: noon.Truncate(24 * time.Hour), To: noon.Truncate(24*time.Hour).AddDate(0, 0, 1), Now: noon}
	s := planned("x", "*/5 * * * *")
	past := &history{counts: map[string]int{markDone: 140, markFailed: 1}, marks: []Mark{{What: markDone}, {What: markFailed}}}
	row := lay(&s, past, line, spans["day"])
	assert.True(t, row.Band)
	assert.Equal(t, map[string]int{markDone: 140, markFailed: 1, markPlanned: 144}, row.Counts)
	assert.Equal(t, []Mark{{What: markFailed}}, row.Marks)

	s = planned("y", "0 13 * * *")
	s.State = StatePaused
	row = lay(&s, nil, line, spans["day"])
	assert.False(t, row.Band)
	assert.Equal(t, []Mark{{At: noon.Add(time.Hour), What: markPaused}}, row.Marks)
	line.Rows = []Row{row, {Marks: []Mark{{At: noon.Add(time.Hour), What: markPlanned}}}}
	assert.Equal(t, 1, starts(line, spans["day"])[13], "a paused one starts nothing")
}

func BenchmarkQuarter(b *testing.B) {
	line := &Timeline{From: noon, To: noon.AddDate(0, 0, 91), Now: noon}
	s := planned("x", "*/15 * * * *")
	for b.Loop() {
		s.planned(line, 45)
	}
}
