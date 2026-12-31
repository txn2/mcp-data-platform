//go:build integration

package projectwire

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const timeLog = `{"log":{"label":"Time","on":["project","epic","work_item"],"every_project":true,"others":"leads","fields":[
	{"label":"Hours","type":"duration"},{"label":"Rate","type":"money","visibility":"managers"}]}}`

// named is the row of a list with an id.
func named(rows any, id any) map[string]any {
	for _, r := range list(rows) {
		if row, _ := r.(map[string]any); row["id"] == id {
			return row
		}
	}
	return nil
}

// TestLogsAsTheServerMountsThemRealDB (#3712, #3713, #3714): a logbook defined in
// the settings is recorded in by a person and by an assistant, and the item,
// its epic, its project, the lists, the report and the tool say the same.
func TestLogsAsTheServerMountsThemRealDB(t *testing.T) {
	o := opened(t)
	assert.Empty(t, list(o.get(sam, "/logs")["logs"]), "a deployment without logs has nothing new")
	epic := o.ask(priya, 201, http.MethodPost, "/projects/"+o.web+"/epics", `{"title":"Launch"}`)
	item := o.work(sam, o.web, `{"title":"Order the tills","epic":"`+str(epic["reference"])+`"}`)
	require.NotNil(t, item["id"])
	assert.Empty(t, list(o.get(sam, "/projects/"+o.web+"/work/list")["logged"]))

	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Planning","kinds":["work_item","epic"],"on_every_work_item":true,"on_every_epic":true}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Hours budget","type":"duration"}`)
	o.ask(priya, 200, http.MethodPatch, "/projects/"+o.web+"/work/"+str(item["reference"]), `{"attributes":{"planning":{"hours-budget":"2h"}}}`)
	made := o.admin(201, http.MethodPost, "/logs", timeLog)
	fields := list(made["fields"])
	require.Len(t, fields, 2)
	hours := str(within(fields, 0, "id"))
	o.admin(200, http.MethodPut, "/logs/time", `{"log":{"label":"Time","on":["project","epic","work_item"],"every_project":true,"others":"leads",
		"fields":[{"id":"`+hours+`","key":"hours","label":"Hours","type":"duration"},{"key":"rate","label":"Rate","type":"money","visibility":"managers"}],
		"budget":{"field":"hours","attribute":"planning.hours-budget"}}}`)

	entry := `{"entries":[{"log":"time","kind":"work_item","id":"` + str(item["id"]) + `","values":{"hours":"1h 30m"}}]}`
	first := o.ask(sam, 201, http.MethodPost, "/log-entries", entry)
	assert.Equal(t, false, within(first, "entries", 0, "by_agent"))
	assert.Equal(t, "Sam Ortiz", within(first, "entries", 0, "person", "name"))
	o.ask(sam, 200, http.MethodPost, "/log-entries", entry)
	o.ask(olga, 400, http.MethodPost, "/log-entries", entry)
	said := o.answered(sam, map[string]any{"command": "log_add", "ref": item["reference"], "log": "time", "values": map[string]any{"hours": "1h"}, "note": "At the shop"})
	assert.Equal(t, true, within(said, "entries", 0, "by_agent"))
	assert.Equal(t, "2h 30m", within(said, "totals", 0, "logged", 0, "totals", 0, "text"))

	same := map[string]any{
		"the work list":    within(named(o.get(sam, "/projects/"+o.web+"/work/list")["items"], item["id"]), "logged", 0),
		"every work list":  within(named(o.get(sam, "/work/list")["items"], item["id"]), "logged", 0),
		"the item's card":  within(o.get(sam, "/logged?kind=work_item&id="+str(item["id"])), "logs", 0),
		"the tool's total": within(o.answered(sam, map[string]any{"command": "logs", "ref": item["reference"]}), "on", "logs", 0),
	}
	for where, logged := range same {
		assert.Equal(t, "2h 30m", within(logged, "totals", 0, "text"), where)
		assert.Equal(t, "30m", within(logged, "budget", "over", "text"), where)
	}
	epics := o.get(sam, "/projects/"+o.web+"/epics")
	assert.Equal(t, "2h 30m", within(named(epics["epics"], epic["id"]), "logged", 0, "totals", 0, "text"))
	assert.Equal(t, "2h 30m", within(o.get(sam, "/logged?kind=project&id="+o.web), "logs", 0, "totals", 0, "text"))
	assert.Equal(t, "2h 30m", within(o.get(sam, "/log-report?log=time&rows=work_item"), "all", "total", "text"))
	assert.Equal(t, "2h 30m", within(o.answered(sam, map[string]any{"command": "report", "log": "time", "project": o.web}), "all", "total", "text"))
	other := o.work(sam, o.other, `{"title":"Count the stock"}`)["id"]
	assert.Equal(t, []any{}, named(o.get(sam, "/work/list")["items"], other)["logged"], "a list where there is nothing")

	// The history of the item says what was recorded and what the budget was.
	o.ask(priya, 200, http.MethodPatch, "/projects/"+o.web+"/work/"+str(item["reference"]), `{"attributes":{"planning":{"hours-budget":"4h"}}}`)
	history := list(within(o.get(sam, "/projects/"+o.web+"/work/"+str(item["reference"])), "work_item", "history"))
	actions := map[string]map[string]any{}
	for _, h := range history {
		row, _ := h.(map[string]any)
		actions[str(row["action"])] = row
	}
	added := actions["log_entry_added"]
	assert.Equal(t, "Time", added["to"])
	assert.NotEmpty(t, added["entry"])
	budget := actions["attribute_changed"]
	assert.Equal(t, []any{"2h", "4h"}, []any{budget["before"], budget["after"]})

	// The audit log says which fields were filled in, through the portal and
	// through the tool, and holds neither a value nor a note.
	o.ask(sam, 200, http.MethodPatch, "/log-entries/"+str(within(first, "entries", 0, "id")), `{"values":{"hours":"90m"},"note":"At the shop too"}`)
	stored := map[string]string{}
	require.Eventually(t, func() bool {
		rows, err := o.p.DB().QueryContext(t.Context(), `SELECT source || ' ' || COALESCE(parameters->>'action', parameters->>'command'), parameters::text FROM audit_logs
			WHERE COALESCE(parameters->>'action', parameters->>'command') IN ('log_add', 'log_update')`)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var what, params string
			require.NoError(t, rows.Scan(&what, &params))
			stored[what] = params
		}
		return rows.Err() == nil && len(stored) == 3
	}, 10*time.Second, 50*time.Millisecond, "%v", stored)
	for what, params := range stored {
		assert.Contains(t, params, "hours", what)
		for _, never := range []string{"1h", "90m", "shop"} {
			assert.NotContains(t, params, never, what)
		}
	}

	// Deleted and put back.
	gone := o.ask(sam, 200, http.MethodDelete, "/log-entries/"+str(within(first, "entries", 0, "id")), "")
	assert.Equal(t, "1h", within(o.get(sam, "/logged?kind=work_item&id="+str(item["id"])), "logs", 0, "totals", 0, "text"))
	o.ask(sam, 200, http.MethodPost, "/undo/"+str(within(gone, "undo", "id")), "")
	assert.Equal(t, "2h 30m", within(o.get(sam, "/logged?kind=work_item&id="+str(item["id"])), "logs", 0, "totals", 0, "text"))
	lines := o.get(sam, "/projects/"+o.web+"/timeline/lines?what=work:log_add")
	assert.Equal(t, 3.0, lines["total"], "two recorded and one put back")

	// Somebody who opens none of it gets none of it.
	assert.Empty(t, list(o.get(olga, "/logs")["logs"]))
	o.ask(olga, 404, http.MethodGet, "/logged?kind=project&id="+o.web, "")
	o.ask(olga, 404, http.MethodGet, "/log-report?log=time", "")
	o.ask(olga, 404, http.MethodGet, "/log-entries/"+str(within(first, "entries", 0, "id"))+"/history", "")

	// An archived item takes no entry.
	o.ask(priya, 200, http.MethodPost, "/projects/"+o.web+"/work-archive", `{"refs":["`+str(item["reference"])+`"]}`)
	o.ask(sam, 400, http.MethodPost, "/log-entries", entry)
}

// TestCommentsAndValuesOnATimelineRealDB (#3735): as the server is put
// together, a comment and what an entry holds are on the timeline of the
// project and of the one above it, in the portal and in the tool.
func TestCommentsAndValuesOnATimelineRealDB(t *testing.T) {
	o := opened(t)
	o.admin(201, http.MethodPost, "/logs", timeLog)
	item := o.work(priya, o.sub, `{"title":"Order the tills"}`)
	o.ask(priya, 201, http.MethodPost, "/log-entries", `{"entries":[{"log":"time","kind":"work_item","id":"`+str(item["id"])+`","values":{"hours":"1h 30m","rate":{"amount":40,"currency":"USD"}}}]}`)
	for _, q := range []string{
		`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES ('th', 'comment', 'knowledge_page', $1, 'p', '` + priya + `')`,
		`INSERT INTO portal_thread_events (id, thread_id, event_type, author_id, author_email, body, format) SELECT 'said', 'th', 'comment', 'p', '` + priya + `', 'The supplier **answered**.', 'markdown' WHERE $1 <> ''`,
	} {
		_, err := o.p.DB().ExecContext(t.Context(), q, item["id"])
		require.NoError(t, err)
	}
	lines := func(who string) []any {
		return list(o.get(who, "/projects/"+o.web+"/timeline/lines?include_sub_projects=true")["lines"])
	}
	seen := lines(priya)
	comment, _ := seen[0].(map[string]any)
	assert.Equal(t, []any{"comment", "The supplier answered.", "Checkout"}, []any{comment["what"], comment["note"], comment["project_name"]})
	assert.Contains(t, str(within(comment, "said", 1, "path")), "#comment-said")
	recorded := func(lines []any) (said string) {
		for _, part := range list(within(lines, 1, "said")) {
			said += str(within(part, "text")) + str(within(part, "name"))
		}
		return said
	}
	hours := "recorded Time on " + str(item["reference"]) + " Order the tills: Hours 1h 30m"
	assert.Equal(t, hours+", Rate 40.00 USD", recorded(seen))
	assert.Equal(t, hours, recorded(lines(sam)), "a Member does not read a field for Leads only")

	entries := list(o.answered(sam, map[string]any{"command": "timeline", "project": o.web, "include_sub_projects": true})["entries"])
	assert.Equal(t, "The supplier answered.", within(entries, 0, "comment", "text"))
	assert.Equal(t, "Recorded Time on "+str(item["reference"])+" Order the tills: Hours 1h 30m", within(entries, 1, "summary"))
}
