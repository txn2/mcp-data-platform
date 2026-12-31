//go:build integration

package timeline

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	v := &view{Reading: &project.Reading{}, items: []item{}, discusses: true}
	outside := &view{Reading: &project.Reading{}, items: []item{}, discusses: true, sharedOnly: true}
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	all := Query{From: day, To: day.AddDate(0, 0, 1), Zone: time.UTC, Limit: defaultLimit}
	lines := all
	lines.lines = true
	one := all
	one.Actions, one.Actor = []string{change.Saved}, "dana@example.com"
	page := &scope{
		Ask:  Ask{From: day, To: day.AddDate(0, 0, 1), Zone: time.UTC, Kinds: []string{KindWork}, What: []string{"work:close"}, People: []string{Automations}, Wrong: true, Limit: defaultLimit},
		view: v, base: lines, scripts: []string{},
	}
	hours := []time.Time{day, day.Add(time.Hour)}
	out := map[string]string{}
	for name, sql := range map[string]func() (string, []any){
		"entriesSQL":       func() (string, []any) { return all.entriesSQL(v, place{}) },
		"entriesSQL/after": func() (string, []any) { return all.entriesSQL(v, place{At: day.UnixMicro(), Key: "p1"}) },
		"entriesSQL/one":   func() (string, []any) { return one.entriesSQL(v, place{}) },
		"entriesSQL/out":   func() (string, []any) { return all.entriesSQL(outside, place{}) },
		"firstSQL":         func() (string, []any) { return all.firstSQL(v) },
		"lanesSQL":         func() (string, []any) { return all.lanesSQL(v) },
		"daysSQL":          func() (string, []any) { return all.daysSQL(v) },
		"failuresSQL":      func() (string, []any) { return all.failuresSQL(v) },
		"choicesSQL":       func() (string, []any) { return all.choicesSQL(v) },
		"linesSQL":         func() (string, []any) { return page.linesSQL(place{At: day.UnixMicro(), Key: "p1"}) },
		"sumSQL":           page.sumSQL,
		"runLinesSQL":      func() (string, []any) { return page.runLinesSQL(place{}) },
		"sumRunsSQL":       page.sumRunsSQL,
		"offeredSQL":       page.offeredSQL,
		"cellsSQL":         func() (string, []any) { return page.cellsSQL(hours) },
		"runCellsSQL":      func() (string, []any) { return page.runCellsSQL(hours) },
	} {
		out[name], _ = sql()
	}
	return out
}
