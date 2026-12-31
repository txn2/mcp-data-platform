//go:build integration

package logtool_test

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// kept is what the commands of saved reports answer.
type kept struct {
	Report  logtool.Saved
	Reports []logtool.Saved
}

func answer[T any](a *agent, args string) T {
	a.t.Helper()
	var out T
	require.NoError(a.t, json.Unmarshal([]byte(a.call(false, args)), &out))
	return out
}

// as is the agent of somebody else.
func (a *agent) as(who project.Actor) *agent {
	a.who = who
	return a
}

// #3739: an assistant saves a report over work items, opens it by its name,
// changes and shares it, and deletes it.
func TestAnAssistantSavesReportsRealDB(t *testing.T) {
	a := work(t)
	a.w.Time()
	a.w.Item(logtest.Website, "", "Write the text")
	a.w.Item(logtest.Website, "", "Draw the page")
	a.w.Item(logtest.Harbor, "", "Elsewhere")
	first := answer[logreport.Report](a, `{"command":"report","log":"work_items","rows":"state"}`)
	assert.Equal(t, []any{"work_items", 2, "To Do"}, []any{first.Log, first.Entries, first.Lines[0].Label})

	made := answer[kept](a, `{"command":"report_save","name":"Open work","log":"work_items","rows":"state","columns":"person"}`).Report
	assert.Equal(t, savedreport.Look{Log: "work_items", Rows: "state", Columns: "person", Dates: "all"}, made.Look)
	assert.Equal(t, "https://platform.example.com/portal/work?columns=person&dates=all&log=work_items&rows=state&saved="+made.ID+"#reports", made.URL)
	for _, named := range []string{"open work", made.ID} {
		got := answer[logtool.Opened](a, `{"command":"report","saved":"`+named+`"}`)
		assert.Equal(t, []any{made.ID, 2, "state", "person"}, []any{got.Saved.ID, got.Entries, got.Rows.Key, got.Columns.Key})
	}
	// What the call names takes the place of what it holds, and is not kept.
	got := answer[logtool.Opened](a, `{"command":"report","saved":"Open work","rows":"project","columns":"none","report_states":"closed"}`)
	assert.Equal(t, []any{0, "project", true}, []any{got.Entries, got.Rows.Key, got.Columns == nil})
	got = answer[logtool.Opened](a, `{"command":"report","saved":"Open work","from":"1999-01-01","to":"1999-01-31"}`)
	assert.Zero(t, got.Entries)
	page := answer[struct{ Total int }](a, `{"command":"report","saved":"Open work","row":"todo"}`)
	assert.Equal(t, 2, page.Total)

	changed := answer[kept](a, `{"command":"report_save","saved":"Open work","name":"Work by project","rows":"project","columns":"none","shared":"everyone"}`).Report
	assert.Equal(t, []any{made.ID, "Work by project", savedreport.Look{Log: "work_items", Rows: "project", Dates: "all"}, "everyone"}, []any{changed.ID, changed.Name, changed.Look, changed.Shared})
	// Another log starts without the choices of the last one.
	changed = answer[kept](a, `{"command":"report_save","saved":"`+made.ID+`","log":"time","dates":"last"}`).Report
	assert.Equal(t, savedreport.Look{Log: "time", Dates: "last"}, changed.Look)
	assert.Equal(t, "Work by project", changed.Name)
	assert.Equal(t, savedreport.DatesMonth, answer[kept](a, `{"command":"report_save","name":"Hours","log":"time"}`).Report.Look.Dates)

	assert.Len(t, answer[kept](a.as(logtest.Olu), `{"command":"reports"}`).Reports, 1)
	assert.Equal(t, "nobody", logtool.Nobody)
	answer[kept](a.as(logtest.Mia), `{"command":"report_save","saved":"Work by project","shared":"nobody"}`)
	assert.Empty(t, answer[kept](a.as(logtest.Olu), `{"command":"reports"}`).Reports)
	a.as(logtest.Mia).call(false, `{"command":"report_remove","saved":"Hours"}`)
	assert.Len(t, answer[kept](a, `{"command":"reports"}`).Reports, 1)

	for args, want := range map[string]string{
		`{"command":"report","saved":"Hours"}`:                                      "no such report that you can open",
		`{"command":"report_remove","saved":"Hours"}`:                               "no such report that you can open",
		`{"command":"report_remove"}`:                                               "no such report that you can open",
		`{"command":"report_save","saved":"Hours","name":"B"}`:                      "no such report that you can open",
		`{"command":"report_save","log":"time"}`:                                    "needs name and look",
		`{"command":"report_save","name":"B"}`:                                      "log is a log's key",
		`{"command":"report_save","name":"B","log":"time","dates":"2027"}`:          "dates is week, month, last or all",
		`{"command":"report","log":"time","dates":"2027"}`:                          "dates is week, month, last or all",
		`{"command":"report_save","name":"WORK BY PROJECT","log":"time"}`:           "You already have a report by that name",
		`{"command":"report_save","name":"B","log":"time","shared":"friends"}`:      "shared is empty for nobody else, project or everyone",
		`{"command":"report","log":"work_items","rows":"attribute:planning.never"}`: "(rows)",
		`{"command":"report","log":"time","report_states":"open"}`:                  "states is of a report over work items",
	} {
		assert.Contains(t, a.call(true, args), want, args)
	}
}

// #3739: a report's owner changes what it shows in the portal while an assistant
// renames or shares it. Neither command says what it shows, so neither puts back
// what it was.
func TestANewNameKeepsWhatAReportShowsRealDB(t *testing.T) {
	a := work(t)
	a.w.Time()
	id := answer[kept](a, `{"command":"report_save","name":"Hours","log":"time","dates":"last"}`).Report.ID
	for change, dates := range map[string]string{`"name":"Hours of the month"`: "month", `"shared":"everyone"`: "week"} {
		require.NoError(t, testdb.Meanwhile(t, a.w.DB, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE project_reports SET look = jsonb_set(look, '{dates}', to_jsonb($2::text)) WHERE id = $1`, id, dates)
			return err
		}, func() error {
			a.call(false, `{"command":"report_save","saved":"`+id+`",`+change+`}`)
			return nil
		}))
		assert.Equal(t, dates, answer[logtool.Opened](a, `{"command":"report","saved":"`+id+`"}`).Saved.Look.Dates, change)
	}
}

// #3739, #3742: a Viewer, a Member and a Lead are refused by an assistant what
// the portal refuses them, in the same words.
func TestAnAssistantSharesByTheRulesOfThePortalRealDB(t *testing.T) {
	a := work(t)
	a.w.Time()
	website := `"shared":"project","shared_with":"` + logtest.Website + `"`
	save := `{"command":"report_save","name":"Hours","log":"time",` + website + `}`
	assert.Contains(t, a.as(logtest.Vic).call(true, save), "sharing a report with a project needs Member or Lead on it")
	assert.Contains(t, a.as(logtest.Olu).call(true, save), "no project by that id that you are on the team of")
	members := answer[kept](a.as(logtest.Mia), save).Report
	leads := answer[kept](a.as(logtest.Dana), save).Report
	assert.Equal(t, []string{"Mia Chen", "Website"}, []string{members.Owner.Name, members.SharedWith.Name})

	assert.Equal(t, leads.ID, answer[logtool.Opened](a.as(logtest.Dana), `{"command":"report","saved":"Hours"}`).Saved.ID, "her own comes first")
	several := a.as(logtest.Vic).call(true, `{"command":"report","saved":"Hours"}`)
	assert.Contains(t, several, members.ID+" by Mia Chen")
	assert.Contains(t, several, leads.ID+" by dana@example.com")
	assert.Equal(t, members.ID, answer[logtool.Opened](a, `{"command":"report","saved":"`+members.ID+`"}`).Saved.ID)

	for _, who := range []project.Actor{logtest.Vic, logtest.Noor, logtest.Dana} {
		assert.Contains(t, a.as(who).call(true, `{"command":"report_save","saved":"`+members.ID+`","name":"Mine"}`), "only who saved a report changes it; save a copy of your own", who.Email)
		assert.Contains(t, a.call(true, `{"command":"report_remove","saved":"`+members.ID+`"}`), "only who saved a report deletes it", who.Email)
	}
	assert.Contains(t, a.as(logtest.Olu).call(true, `{"command":"report_remove","saved":"`+members.ID+`"}`), "no such report that you can open")
	a.as(logtest.Admin).call(false, `{"command":"report_remove","saved":"`+members.ID+`"}`)
}
