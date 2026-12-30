//go:build integration

package workitem

import (
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	allItems := ItemFilter{
		Projects: []string{"prj_1"}, Epic: "kp_e", States: []string{StateTodo}, Assignee: "dana@example.com",
		Late: true, DueBy: "2026-12-31", Query: "WEB-42", ClosedSince: since, IDs: []string{"kp_a"}, WaitsFor: "kp_b",
	}
	archived := ItemFilter{Archived: ArchivedOnly, Archive: ArchiveFilter{
		Outcome: OutcomeDone, ClosedFrom: "2026-11-01", ClosedTo: "2026-11-30", ArchivedFrom: "2026-12-01", ArchivedTo: "2026-12-31", Sort: SortClosed,
	}}
	fromBacklog := ItemFilter{Archived: ArchivedOnly, Archive: ArchiveFilter{Outcome: StateBacklog, Sort: SortReference, Ascending: true}}
	unassigned := ItemFilter{Assignee: "none", Query: "refunds"}
	items := func(f ItemFilter, body string) string {
		st := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"})}}
		f.Conditions(st, "2026-12-22")
		return worksql.ItemsSQL(body, st, f.Order(), " LIMIT "+st.Arg(10)+" OFFSET "+st.Arg(0))
	}
	epics := func(f EpicFilter, body string) string {
		st := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"}), "2026-12-22", since}}
		f.Conditions(st)
		return worksql.EpicsSQL(body, st, " LIMIT "+st.Arg(10))
	}
	count := func(f ItemFilter) string {
		st := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"})}}
		f.Conditions(st, "2026-12-22")
		return worksql.CountSQL(st)
	}
	byRef := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"})}}
	byRef.Where("pr.work_key = ", "WEB", "")
	byRef.Where("w.number = ", 42, "")
	byRef.Where("w.project_id = ", "prj_1", "")
	held := workattr.Sample()
	byAttribute := ItemFilter{Found: held}
	return map[string]string{
		"historySQL":            worksql.HistorySQL,
		"itemsSQL/by-attribute": items(byAttribute, "''"),
		"countSQL/by-attribute": count(byAttribute),
		"epicsSQL/by-attribute": epics(EpicFilter{Found: held[:1]}, "''"),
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
		"openCountSQL":          worksql.OpenCountSQL(),
		"matchingSQL":           worksql.MatchingSQL(byRef),
		"atRiskSQL":             worksql.AtRiskSQL(),
		"besideSQL/before":      worksql.BesideSQL("MAX", "<"),
		"besideSQL/after":       worksql.BesideSQL("MIN", ">"),
		"epicStatusSQL":         worksql.EpicStatusSQL(),
		"epicOpenSQL":           worksql.EpicOpenSQL(),
	}
}
