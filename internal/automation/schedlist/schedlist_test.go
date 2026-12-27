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

func dayLine() *Timeline {
	return &Timeline{From: noon.Truncate(24 * time.Hour), To: noon.Truncate(24*time.Hour).AddDate(0, 0, 1), Now: noon}
}

func TestRunsPerDay(t *testing.T) {
	for spec, want := range map[string]int{"* * * * *": 1440, "*/10 * * * *": 144, "*/30 8-17 * * 1-5": 20, "0 * * * *": 24, "0 7 * * *": 0, "nonsense": 0} {
		assert.Equal(t, want, planned("x", spec).RunsPerDay, spec)
	}
	ended := Schedule{CronSpec: "*/10 * * * *", Timezone: "UTC", EndsOn: "2026-12-01", Enabled: true}
	ended.plan(true, noon)
	assert.Equal(t, StateEnded, ended.State)
	assert.Equal(t, oftenMinutes, ended.HowOften, "what ended still ran every few minutes")
	assert.Equal(t, 144, ended.RunsPerDay)
}

func TestLay(t *testing.T) {
	midnight := noon.Add(-12 * time.Hour)
	t.Run("few runs are marks with their ids", func(t *testing.T) {
		s := planned("y", "0 13 * * *")
		s.State = StatePaused
		row := lay(&s, &history{counts: map[string]int{markDone: 1}, total: 1, marks: []Mark{{At: midnight, What: markDone, RunID: "r1"}}}, s.planned(dayLine()), dayLine(), spans["day"])
		assert.False(t, row.Band)
		assert.Equal(t, []Mark{{At: midnight, What: markDone, RunID: "r1"}, {At: noon.Add(time.Hour), What: markPaused}}, row.Marks)
		assert.Nil(t, row.Lines)
		assert.Empty(t, row.Bars)
	})
	t.Run("many are lines, and the ones that failed stay marks", func(t *testing.T) {
		s := planned("x", "*/10 * * * *")
		past := &history{counts: map[string]int{markDone: 1, markFailed: 1}, total: 2, marks: []Mark{{At: midnight, What: markDone}, {At: midnight.Add(10 * time.Minute), What: markFailed, RunID: "r2"}}}
		row := lay(&s, past, s.planned(dayLine()), dayLine(), spans["day"])
		assert.True(t, row.Band)
		assert.Equal(t, map[string]int{markDone: 1, markFailed: 1, markPlanned: 72}, row.Counts)
		assert.Equal(t, []Mark{{At: midnight.Add(10 * time.Minute), What: markFailed, RunID: "r2"}}, row.Marks)
		assert.Equal(t, []int{0}, row.Lines[markDone])
		require.Len(t, row.Lines[markPlanned], 72)
		assert.Equal(t, []int{720, 730, 740}, row.Lines[markPlanned][:3])
		assert.Equal(t, midnight.Unix(), row.first())
	})
	t.Run("more than there is room for are bars from the first to the last", func(t *testing.T) {
		s := planned("x", "* * * * *")
		past := &history{counts: map[string]int{markDone: 600, markFailed: 1}, total: 601, first: midnight.Add(2 * time.Hour), last: noon.Add(-time.Minute), marks: []Mark{{At: midnight.Add(3 * time.Hour), What: markFailed}}}
		row := lay(&s, past, s.planned(dayLine()), dayLine(), spans["day"])
		assert.Equal(t, 720, row.Counts[markPlanned])
		assert.Nil(t, row.Lines)
		assert.Equal(t, []Mark{{At: midnight.Add(3 * time.Hour), What: markFailed}}, row.Marks)
		assert.Equal(t, []Bar{{markDone, midnight.Add(2 * time.Hour), noon.Add(-time.Minute)}, {markPlanned, noon, midnight.Add(24*time.Hour - time.Minute)}}, row.Bars)
	})
	t.Run("the bars over the drawing count set times alone, and nothing that is paused", func(t *testing.T) {
		line := dayLine()
		for _, spec := range []string{"0 13 * * *", "5 13 * * *", "*/10 * * * *", "0 * * * *"} {
			s := planned("s", spec)
			if spec == "5 13 * * *" {
				s.State = StatePaused
			}
			line.Rows = append(line.Rows, lay(&s, nil, s.planned(line), line, spans["day"]))
		}
		want := make([]int, 24)
		want[13] = 1
		assert.Equal(t, want, starts(line, spans["day"]))
	})
}

func TestMost(t *testing.T) {
	at := map[time.Time]map[string][]string{}
	for _, minute := range []time.Time{noon, noon.Add(time.Hour)} {
		at[minute] = map[string][]string{"a": {"1", "2"}, "b": {"3"}, "c": {"4"}, "d": {"5"}}
	}
	assert.Nil(t, most(at), "four automations are not many, whatever they have of schedules")
	assert.Nil(t, most(nil))
	for _, minute := range []time.Time{noon, noon.Add(time.Hour)} {
		at[minute]["e"] = []string{"6"}
	}
	assert.Equal(t, &Busy{At: noon, Automations: 5, Schedules: []string{"1", "2", "3", "4", "5", "6"}}, most(at), "the earliest of two")
}

func BenchmarkQuarter(b *testing.B) {
	line := &Timeline{From: noon, To: noon.AddDate(0, 0, 91), Now: noon}
	s := planned("x", "*/15 * * * *")
	for b.Loop() {
		s.planned(line)
	}
}
