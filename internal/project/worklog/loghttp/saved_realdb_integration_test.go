//go:build integration

package loghttp_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

const reports = "/portal/reports"

type savedList struct{ Reports []savedreport.Report }

// report asks for the figures of a saved one, as the page does.
func (s *site) report(who project.Actor, want int, l savedreport.Look) string {
	q := url.Values{"log": {l.Log}, "tz": {"UTC"}}
	for name, v := range map[string]string{"show": l.Show, "rows": l.Rows, "columns": l.Columns, "project": l.Project, "states": l.States} {
		if v != "" {
			q.Set(name, v)
		}
	}
	return s.ask(who, want, "GET", "/portal/log-report?"+q.Encode(), "")
}

// #3739: a report is saved, shared, renamed, deleted and put back, and each
// reader has the figures of what they open.
func TestAReportIsSavedRealDB(t *testing.T) {
	s := serve(t)
	s.w.Item(logtest.Website, "", "Write the text")
	s.w.Item(logtest.Website, "", "Draw the page")
	s.w.Item(logtest.Harbor, "", "Elsewhere")
	assert.JSONEq(t, `{"reports":[]}`, s.ask(logtest.Olu, 200, "GET", reports, ""))
	body := `{"name":"Open work","look":{"log":"work_items","rows":"project","dates":"all"},"shared":"everyone"}`
	made := read[savedreport.Report](t, s.ask(logtest.Olu, 201, "POST", reports, body))
	at := reports + "/" + made.ID

	for who, want := range map[*project.Actor]string{&logtest.Olu: "Harbor", &logtest.Mia: "Website"} {
		list := read[savedList](t, s.ask(*who, 200, "GET", reports, ""))
		require.Len(t, list.Reports, 1)
		assert.Equal(t, who == &logtest.Olu, list.Reports[0].CanChange)
		said := s.report(*who, 200, list.Reports[0].Look)
		got := read[logreport.Report](t, said)
		require.Len(t, got.Lines, 1, who.Email)
		assert.Equal(t, want, got.Lines[0].Label)
		for _, other := range []string{"Harbor", "Website", "Shop"} {
			assert.Equal(t, other == want, strings.Contains(said, other), "%s is told nothing of %s", who.Email, other)
		}
	}

	// Nothing to count is none, and no error.
	closed := made.Look
	closed.States = "closed"
	none := read[logreport.Report](t, s.report(logtest.Mia, 200, closed))
	assert.Equal(t, []any{0, 0, "0"}, []any{none.Entries, len(none.Lines), none.All.Total.Text})

	assert.Contains(t, s.ask(logtest.Olu, 409, "POST", reports, body), "You already have a report by that name")
	assert.Contains(t, s.ask(logtest.Olu, 400, "POST", reports, `{"name":"B","look":{"log":"time","dates":"all","figure":42}}`), "look is an object")
	assert.Contains(t, s.ask(logtest.Olu, 400, "POST", reports, `[`), "not the JSON")
	assert.Contains(t, s.ask(logtest.Olu, 400, "PATCH", at, `[`), "not the JSON")
	assert.Contains(t, s.ask(logtest.Olu, 400, "PATCH", at, `{"shared":"project","project":"`+logtest.Website+`"}`), "no project by that id")
	assert.Contains(t, s.ask(logtest.Mia, 403, "PATCH", at, `{"name":"Mine"}`), "only who saved a report changes it")
	s.ask(logtest.Mia, 403, "DELETE", at, "")
	assert.Contains(t, s.ask(logtest.Mia, 404, "PATCH", reports+"/rep_none", `{"name":"Mine"}`), "no such report")
	assert.Contains(t, s.ask(project.Actor{Email: "guest@example.org", External: true}, 403, "POST", reports, body), "guests cannot save reports")
	s.ask(project.Actor{}, 401, "GET", reports, "")

	assert.Equal(t, "All open work", read[savedreport.Report](t, s.ask(logtest.Olu, 200, "PATCH", at, `{"name":"All open work"}`)).Name)
	gone := read[savedreport.Removed](t, s.ask(logtest.Olu, 200, "DELETE", at, ""))
	require.NotNil(t, gone.Undo)
	s.ask(logtest.Olu, 404, "DELETE", at, "")
	require.NoError(t, undotest.Take(s.w.Steps, gone.Undo.ID, logtest.Olu.Email))
	assert.Equal(t, made.ID, read[savedList](t, s.ask(logtest.Mia, 200, "GET", reports, "")).Reports[0].ID)
}

// #3739: which choice names something that is not there is said, and one the
// reader may not read answers in every letter as one that never was.
func TestAReportSaysWhatIsMissingRealDB(t *testing.T) {
	s := serve(t)
	s.w.Time()
	s.w.Group("Planning", attribute.Attribute{Label: "Department", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "Web"}}},
		attribute.Attribute{Label: "Risk", Type: attribute.TypeChoice, Visibility: attribute.Managers, Options: []attribute.Option{{Label: "High"}}},
		attribute.Attribute{Label: "Fee", Type: attribute.TypeMoney, Visibility: attribute.Managers})
	it := s.w.Item(logtest.Website, "", "Write the text")
	s.w.Set("work_item", it.ID, `{"planning":{"department":"web","risk":"high","fee":"10 USD"}}`)
	s.w.Set("project", logtest.Website, `{"planning":{"department":"web","risk":"high"}}`)

	for name, c := range map[string]struct{ of, none savedreport.Look }{
		"show":    {savedreport.Look{Log: "work_items", Show: "planning.fee"}, savedreport.Look{Log: "work_items", Show: "planning.never"}},
		"rows":    {savedreport.Look{Log: "work_items", Rows: "attribute:planning.risk"}, savedreport.Look{Log: "work_items", Rows: "attribute:planning.never"}},
		"columns": {savedreport.Look{Log: "work_items", Columns: "project:planning.risk"}, savedreport.Look{Log: "work_items", Columns: "project:planning.never"}},
		"project": {savedreport.Look{Log: "work_items", Project: logtest.Harbor}, savedreport.Look{Log: "work_items", Project: "prj_never"}},
	} {
		s.report(logtest.Admin, 200, c.of)
		refused := s.report(logtest.Mia, 404, c.of)
		assert.Equal(t, name, read[problem](t, refused).Missing)
		assert.Equal(t, s.report(logtest.Mia, 404, c.none), refused, "in the words for one that does not exist: %s", name)
	}
	rate, never := s.report(logtest.Mia, 404, savedreport.Look{Log: "time", Show: "rate"}), s.report(logtest.Mia, 404, savedreport.Look{Log: "time", Show: "never"})
	assert.Equal(t, never, rate)
	assert.Equal(t, "show", read[problem](t, rate).Missing)
	assert.Equal(t, "log", read[problem](t, s.report(logtest.Mia, 404, savedreport.Look{Log: "never"})).Missing)

	// A report over an attribute that was deleted, which is with its group and
	// while no item has a value, is still there, says what is missing, and is
	// changed to one that is.
	s.w.Group("Season", attribute.Attribute{Label: "Theme", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "Sea"}}})
	made := read[savedreport.Report](t, s.ask(logtest.Mia, 201, "POST", reports, `{"name":"By theme","look":{"log":"work_items","rows":"attribute:season.theme","dates":"all"}}`))
	require.Len(t, read[logreport.Report](t, s.report(logtest.Mia, 200, made.Look)).Lines, 1)
	require.NoError(t, s.w.Attributes.DeleteGroup(t.Context(), attribute.Who(logtest.Admin), "season"))
	still := read[savedList](t, s.ask(logtest.Mia, 200, "GET", reports, "")).Reports
	require.Len(t, still, 1)
	assert.Equal(t, "rows", read[problem](t, s.report(logtest.Mia, 404, still[0].Look)).Missing)
	changed := read[savedreport.Report](t, s.ask(logtest.Mia, 200, "PATCH", reports+"/"+made.ID, `{"look":{"log":"work_items","rows":"state","dates":"all"}}`))
	assert.Len(t, read[logreport.Report](t, s.report(logtest.Mia, 200, changed.Look)).Lines, 1)
}

// #3739: work_items is no log's key, whatever a log is called, so a report over
// it is always one over work items.
func TestNoLogIsCalledAsTheWorkItemsRealDB(t *testing.T) {
	s := serve(t)
	for _, label := range []string{"Work items", "work_items", "_work_items_"} {
		assert.NotContains(t, s.w.Define(logDef(label, attribute.TypeNumber)).Key, "_", label)
	}
	got := read[logreport.Report](t, s.report(logtest.Mia, 200, savedreport.Look{Log: "work_items"}))
	assert.Equal(t, "Number of items", got.Choices.Shows[len(got.Choices.Shows)-1].Label)
}
