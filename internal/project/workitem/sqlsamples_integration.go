//go:build integration

package workitem

import (
	"time"

	"github.com/lib/pq"
)

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	allItems := ItemFilter{
		Projects: []string{"prj_1"}, Epic: "kp_e", States: []string{StateTodo}, Assignee: "dana@example.com",
		Late: true, DueBy: "2026-12-31", Query: "WEB-42", ClosedSince: since, IDs: []string{"kp_a"},
	}
	archived := ItemFilter{Archived: ArchivedOnly, Archive: ArchiveFilter{
		Outcome: OutcomeDone, ClosedFrom: "2026-11-01", ClosedTo: "2026-11-30", ArchivedFrom: "2026-12-01", ArchivedTo: "2026-12-31", Sort: SortClosed,
	}}
	fromBacklog := ItemFilter{Archived: ArchivedOnly, Archive: ArchiveFilter{Outcome: StateBacklog, Sort: SortReference, Ascending: true}}
	unassigned := ItemFilter{Assignee: "none", Query: "refunds"}
	items := func(f ItemFilter, body string) string {
		st := &stmt{args: []any{pq.Array([]string{"prj_1"})}}
		f.conditions(st, "2026-12-22")
		return itemsSQL(body, st, f.order(), " LIMIT "+st.arg(10)+" OFFSET "+st.arg(0))
	}
	epics := func(f EpicFilter, body string) string {
		st := &stmt{args: []any{pq.Array([]string{"prj_1"}), "2026-12-22", since}}
		f.conditions(st)
		return epicsSQL(body, st, " LIMIT "+st.arg(10))
	}
	count := func(f ItemFilter) string {
		st := &stmt{args: []any{pq.Array([]string{"prj_1"})}}
		f.conditions(st, "2026-12-22")
		return countSQL(st)
	}
	byRef := &stmt{args: []any{pq.Array([]string{"prj_1"})}}
	byRef.where("pr.work_key = ", "WEB", "")
	byRef.where("w.number = ", 42, "")
	byRef.where("w.project_id = ", "prj_1", "")
	return map[string]string{
		"itemsSQL/every-filter": items(allItems, "pg.body"),
		"itemsSQL/unassigned":   items(unassigned, "''"),
		"itemsSQL/archived":     items(archived, "''"),
		"itemsSQL/from-backlog": items(fromBacklog, "''"),
		"itemsSQL/none":         items(ItemFilter{}, "''"),
		"epicsSQL/every-filter": epics(EpicFilter{Projects: []string{"prj_1"}, IDs: []string{"kp_e"}, Open: true, Query: "WEB-1"}, "pg.body"),
		"epicsSQL/none":         epics(EpicFilter{}, "''"),
		"countSQL/every-filter": count(allItems),
		"countSQL/archived":     count(archived),
		"countSQL/none":         count(ItemFilter{}),
		"openCountSQL":          openCountSQL(),
		"matchingSQL":           matchingSQL(byRef),
		"atRiskSQL":             atRiskSQL(),
		"besideSQL/before":      besideSQL("MAX", "<"),
		"besideSQL/after":       besideSQL("MIN", ">"),
		"epicStatusSQL":         epicStatusSQL(),
		"epicOpenSQL":           epicOpenSQL(),
	}
}
