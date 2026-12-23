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
		Projects: []string{"prj_1"}, Epic: "kp_e", States: []string{StateDoing}, Assignee: "dana@example.com",
		Late: true, DueBy: "2026-12-31", Query: "WEB-42", ClosedSince: since, IDs: []string{"kp_a"},
	}
	unassigned := ItemFilter{Assignee: "none", Query: "refunds"}
	items := func(f ItemFilter, body string) string {
		st := &stmt{args: []any{pq.Array([]string{"prj_1"})}}
		f.conditions(st, "2026-12-22")
		return itemsSQL(body, st, " LIMIT "+st.arg(10))
	}
	epics := func(f EpicFilter, body string) string {
		st := &stmt{args: []any{pq.Array([]string{"prj_1"}), "2026-12-22", since}}
		f.conditions(st)
		return epicsSQL(body, st, " LIMIT "+st.arg(10))
	}
	byRef := &stmt{args: []any{pq.Array([]string{"prj_1"})}}
	byRef.where("pr.work_key = ", "WEB", "")
	byRef.where("w.number = ", 42, "")
	byRef.where("w.project_id = ", "prj_1", "")
	return map[string]string{
		"itemsSQL/every-filter": items(allItems, "pg.body"),
		"itemsSQL/unassigned":   items(unassigned, "''"),
		"itemsSQL/none":         items(ItemFilter{}, "''"),
		"epicsSQL/every-filter": epics(EpicFilter{Projects: []string{"prj_1"}, IDs: []string{"kp_e"}, Open: true, Query: "WEB-1"}, "pg.body"),
		"epicsSQL/none":         epics(EpicFilter{}, "''"),
		"matchingSQL":           matchingSQL(byRef),
		"atRiskSQL":             atRiskSQL(),
		"besideSQL/before":      besideSQL("MAX", "<"),
		"besideSQL/after":       besideSQL("MIN", ">"),
		"epicStatusSQL":         epicStatusSQL(),
		"epicOpenSQL":           epicOpenSQL(),
	}
}
