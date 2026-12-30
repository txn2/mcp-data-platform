package workfilter

import (
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// asked is a list's conditions and what they were given.
func asked(f Items) (cond string, given []any) {
	st := &worksql.Statement{Args: []any{pq.Array([]string{"prj_1"})}}
	f.Conditions(st, "2026-12-22")
	return st.And(), st.Args[1:]
}

// TestAListLeavesArchivedItemsOut: only a list that asks for archived items
// holds them, and a read by id holds an item wherever it is.
func TestAListLeavesArchivedItemsOut(t *testing.T) {
	cond, _ := asked(Items{Query: "survey"})
	assert.Contains(t, cond, "w.archived_at IS NULL")
	cond, _ = asked(Items{Archived: ArchivedOnly})
	assert.Contains(t, cond, "w.archived_at IS NOT NULL")
	cond, _ = asked(Items{Archived: ArchivedToo})
	assert.NotContains(t, cond, "archived_at")
	cond, _ = asked(Items{IDs: []string{"kp_a"}})
	assert.NotContains(t, cond, "archived_at")
}

func TestAnArchiveListIsNarrowedAndOrdered(t *testing.T) {
	list := Items{Archived: ArchivedOnly, Archive: Archive{
		Outcome: "done", ClosedFrom: "2026-11-01", ClosedTo: "2026-11-30", ArchivedFrom: "2026-12-01", ArchivedTo: "2026-12-31", Sort: SortClosed,
	}}
	cond, args := asked(list)
	assert.Contains(t, cond, "oc.text_value = $2")
	assert.Equal(t, []any{
		"ato_work_done", "2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z", "2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z",
	}, args, "both ends of a range are in it")
	assert.Equal(t, " ORDER BY CASE WHEN st.text_value = 'ato_work_closed' THEN st.set_at END DESC NULLS LAST, w.page_id", list.Order())
	list.Archive.Sort, list.Archive.Ascending = SortTitle, true
	assert.Equal(t, " ORDER BY LOWER(pg.title) ASC NULLS LAST, w.page_id", list.Order())
	list.Archived = ArchivedOut
	assert.Equal(t, worksql.ItemOrder, list.Order(), "the board keeps its own order")
	cond, _ = asked(Items{Archived: ArchivedOnly, Archive: Archive{Outcome: "backlog"}})
	assert.Contains(t, cond, "NOT w.archived_closed")
}

// TestEachFilterNarrows: each part of a filter is a condition with its value
// numbered, and none is there that was not asked for.
func TestEachFilterNarrows(t *testing.T) {
	for want, f := range map[string]Items{
		" AND w.project_id = ANY($2)":                                                                            {Projects: []string{"prj_1"}, IDs: nil},
		" AND w.epic_id = $2":                                                                                    {Epic: "kp_e"},
		" AND COALESCE(asg.text_value, '') = ''":                                                                 {Assignee: "none"},
		" AND " + worksql.AssignedTo + "$2" + worksql.EndHeld:                                                    {Assignee: " Dana@Example.com "},
		" AND " + worksql.WaitingFor + "$2" + worksql.EndHeld:                                                    {WaitsFor: "kp_b"},
		" AND " + worksql.StateOption + " = ANY($2)":                                                             {States: []string{"todo"}},
		" AND due.text_value <> '' AND due.text_value <= $2":                                                     {DueBy: "2026-12-31"},
		" AND (COALESCE(st.text_value, '') <> 'ato_work_closed' OR st.set_at >= $2)":                             {ClosedSince: time.Unix(1, 0)},
		" AND COALESCE(st.text_value, '') <> 'ato_work_closed' AND due.text_value <> '' AND due.text_value < $2": {Late: true},
	} {
		cond, _ := asked(f)
		assert.Equal(t, want+" AND w.archived_at IS NULL", cond)
	}
	assert.Equal(t, []string{"ato_work_todo"}, optionIDs(worksql.OptionWork, []string{"todo"}))

	st := &worksql.Statement{Args: []any{1, 2, 3}}
	(&Epics{Projects: []string{"prj_1"}, IDs: []string{"kp_e"}, Open: true}).Conditions(st)
	assert.Equal(t, " AND w.project_id = ANY($4) AND w.page_id = ANY($5) AND COALESCE(es.text_value, '') NOT IN ('ato_epic_closed', 'ato_epic_archived')", st.And())
}
