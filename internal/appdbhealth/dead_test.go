package appdbhealth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var noon = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

const megabyte = 1 << 20

// seen is a table as one reading found it: 200 MiB, half of it dead unless a
// test says otherwise.
func seen(change func(*TableStats)) TableStats {
	t := TableStats{Schema: "public", Name: "prices", SizeBytes: 200 * megabyte, LiveTuples: 400_000, DeadTuples: 400_000, Replaced: 400_000}
	change(&t)
	t.DeadRatio = deadRatio(t.LiveTuples, t.DeadTuples)
	return t
}

func readingOf(ts ...TableStats) *Report {
	return &Report{Tables: ts, Naptime: time.Minute}
}

// watched is a series of readings five minutes apart, the last of them judged
// against the ones before as the platform does it.
func watched(t *testing.T, readings ...*Report) DeadTable {
	t.Helper()
	earlier := []DeadReading{}
	for i, r := range readings {
		at := noon.Add(time.Duration(i) * 5 * time.Minute)
		r.FindDead()
		r.JudgeDead(at, earlier)
		earlier = append([]DeadReading{{At: at, Tables: r.Dead}}, earlier...)
	}
	last := readings[len(readings)-1]
	if len(last.Dead) == 0 {
		return DeadTable{}
	}
	return last.Dead[0]
}

func TestAutovacuumIsBehind(t *testing.T) {
	same := func(*TableStats) {}
	for name, tc := range map[string]struct {
		readings []*Report
		want     float64
		unjudged bool
	}{
		"one reading says nothing":              {[]*Report{readingOf(seen(same))}, 0, true},
		"the same dead rows five minutes later": {[]*Report{readingOf(seen(same)), readingOf(seen(same))}, 0.5, false},
		"replaced again after a vacuum, seen just after each replace": {[]*Report{
			readingOf(seen(same)), readingOf(seen(func(t *TableStats) { t.Replaced, t.Vacuums = 800_000, 1 })),
			readingOf(seen(func(t *TableStats) { t.Replaced, t.Vacuums = 1_200_000, 2 })),
		}, 0, false},
		"vacuumed, but a long transaction keeps the rows": {[]*Report{
			readingOf(seen(same)), readingOf(seen(func(t *TableStats) { t.Vacuums = 5 })),
		}, 0.5, false},
		"replaced under a long transaction, so both sets of rows are dead": {[]*Report{
			readingOf(seen(same)), readingOf(seen(func(t *TableStats) { t.DeadTuples, t.Replaced, t.Vacuums = 800_000, 800_000, 5 })),
		}, 0.5, false},
		"replaced a moment ago, vacuumed days ago": {[]*Report{
			readingOf(seen(func(t *TableStats) { t.DeadTuples, t.Replaced = 40_000, 40_000 })),
			readingOf(seen(func(t *TableStats) { t.DeadTuples, t.Replaced = 440_000, 440_000 })),
		}, 0, false},
		"nothing worth looking at in between": {[]*Report{
			readingOf(seen(same)), readingOf(), readingOf(seen(same)),
		}, 0, false},
		"the statistics began again": {[]*Report{
			readingOf(seen(func(t *TableStats) { t.Replaced = 9_000_000 })), readingOf(seen(same)),
		}, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := watched(t, tc.readings...)
			if name == "replaced a moment ago, vacuumed days ago" {
				assert.Less(t, got.BehindRatio, 0.1, "the share it held, not the share it has now")
				return
			}
			assert.InDelta(t, tc.want, got.BehindRatio, 1e-9)
			assert.Equal(t, tc.unjudged, got.Unjudged)
		})
	}
}

// Dead rows stay for five rounds of autovacuum before it is behind, and a
// database that is visited less often is given longer.
func TestAutovacuumIsGivenItsRounds(t *testing.T) {
	ago := func(d time.Duration) []DeadReading {
		r := readingOf(seen(func(*TableStats) {}))
		r.FindDead()
		return []DeadReading{{At: noon.Add(-d), Tables: r.Dead}}
	}
	judge := func(naptime, before time.Duration) DeadTable {
		r := readingOf(seen(func(*TableStats) {}))
		r.Naptime = naptime
		require.True(t, r.FindDead())
		r.JudgeDead(noon, ago(before))
		return r.Dead[0]
	}
	assert.True(t, judge(time.Minute, 4*time.Minute).Unjudged)
	assert.InDelta(t, 0.5, judge(time.Minute, 5*time.Minute).BehindRatio, 1e-9)
	assert.True(t, judge(10*time.Minute, 40*time.Minute).Unjudged)
	assert.InDelta(t, 0.5, judge(0, 5*time.Minute).BehindRatio, 1e-9, "a naptime that was not read is PostgreSQL's own")
}

func TestATableOfAFewMegabytesIsNotWorthLookingAt(t *testing.T) {
	r := readingOf(
		seen(func(t *TableStats) { t.Name, t.SizeBytes = "small", 2*megabyte }),
		seen(func(t *TableStats) { t.Name, t.LiveTuples, t.DeadTuples = "few", 400, 500 }),
	)
	assert.False(t, r.FindDead())
	assert.Equal(t, []DeadTable{}, r.Dead)
	for _, section := range []string{SectionTables, SectionServer} {
		r = readingOf(seen(func(*TableStats) {}))
		r.Errors = []SectionError{{Section: section}}
		assert.False(t, r.FindDead())
		assert.Nil(t, r.Dead, "nothing is known of tables that were not read")
	}
}

func TestBehindIsTheWorstTable(t *testing.T) {
	_, ok := Summary{DeadTables: []DeadTable{{Table: "a", Unjudged: true}}}.Behind()
	assert.False(t, ok)
	got, ok := Summary{DeadTables: []DeadTable{{Table: "a", BehindRatio: 0.3}, {Table: "b", BehindRatio: 0.6}, {Table: "c"}}}.Behind()
	assert.True(t, ok)
	assert.Equal(t, "b", got.Table)
}
