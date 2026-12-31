//go:build integration

package loghttp_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/loghttp"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/savedreport"
)

// site is the routes over a deployment, for whoever as names.
type site struct {
	t   *testing.T
	w   *logtest.World
	mux *http.ServeMux
	// saved is the reports kept under a name.
	saved *savedreport.Service
}

func serve(t *testing.T) *site {
	t.Helper()
	w := logtest.New(t)
	s := &site{t: t, w: w, mux: http.NewServeMux()}
	pass := func(next http.Handler) http.Handler { return next }
	s.saved = &savedreport.Service{Entries: w.Logs}
	s.saved.RegisterUndo(w.Steps, func(context.Context) (project.Actor, bool) { return w.Caller, w.Caller.Email != "" })
	(&loghttp.API{
		Entries: w.Logs, Reports: &logreport.Service{Entries: w.Logs, Items: &worklist.Service{DB: w.DB, Work: w.Work}}, Saved: s.saved, Author: func(*http.Request) string { return logtest.Admin.Email },
		Actor: func(*http.Request) (project.Actor, bool) { return w.Caller, w.Caller.Email != "" },
	}).Register(s.mux, pass, pass)
	return s
}

// ask makes a request as who and answers its body.
func (s *site) ask(who project.Actor, want int, method, path, body string) string {
	s.t.Helper()
	s.w.Caller = who
	r := httptest.NewRequestWithContext(s.t.Context(), method, "/api/v1"+path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, r)
	require.Equal(s.t, want, rec.Code, "%s %s: %s", method, path, rec.Body.String())
	return rec.Body.String()
}

func read[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal([]byte(body), &v), body)
	return v
}

type problem struct {
	Detail     string   `json:"detail"`
	Entry      *int     `json:"entry"`
	Field      string   `json:"field"`
	Currencies []string `json:"currencies"`
	ChangedBy  string   `json:"changed_by"`
	Type       string   `json:"type"`
	Missing    string   `json:"missing"`
}

type entry struct {
	ID        string `json:"id"`
	Version   int    `json:"version"`
	CanChange bool   `json:"can_change"`
}

const timeLog = `{"log":{"label":"Time","on":["project","epic","work_item"],"every_project":true,"others":"leads","fields":[
	{"label":"Hours","type":"duration","required":true},{"label":"Cost","type":"money","visibility":"managers"}]}}`

// #3712: an administrator defines a logbook, and everybody else records in it.
func TestALogIsDefinedAndRecordedInRealDB(t *testing.T) {
	s := serve(t)
	assert.JSONEq(t, `{"logs":[]}`, s.ask(logtest.Mia, 200, "GET", "/portal/logs", ""))
	s.ask(logtest.Admin, 201, "POST", "/admin/logs", timeLog)
	alike := s.ask(logtest.Admin, 409, "POST", "/admin/logs", timeLog)
	assert.Contains(t, alike, `"names":[`)
	s.ask(logtest.Admin, 201, "POST", "/admin/logs", strings.Replace(strings.Replace(timeLog, `}]}}`, `}]},"new":true}`, 1), "Time", "Times", 1))
	assert.Contains(t, s.ask(logtest.Admin, 200, "GET", "/admin/logs", ""), `"key":"times"`)
	s.ask(logtest.Admin, 200, "DELETE", "/admin/logs/times", "")
	s.ask(logtest.Admin, 404, "DELETE", "/admin/logs/times", "")
	s.ask(logtest.Admin, 404, "PUT", "/admin/logs/times", timeLog)
	s.ask(logtest.Admin, 400, "POST", "/admin/logs", `{"log":{"label":"Empty","on":["project"]}}`)
	s.ask(logtest.Admin, 400, "POST", "/admin/logs", `not JSON`)

	it := s.w.Item(logtest.Website, "", "Write the text")
	one := `{"log":"time","kind":"work_item","id":"` + it.ID + `","values":{"hours":"1h 30m"}}`
	made := read[struct{ Entries, Existing []entry }](t, s.ask(logtest.Mia, 201, "POST", "/portal/log-entries", `{"entries":[`+one+`]}`))
	require.Len(t, made.Entries, 1)
	assert.NotNil(t, made.Existing)
	again := read[struct{ Entries, Existing []entry }](t, s.ask(logtest.Mia, 200, "POST", "/portal/log-entries", `{"entries":[`+one+`]}`))
	assert.Empty(t, again.Entries)
	assert.Equal(t, made.Entries[0].ID, again.Existing[0].ID)
	assert.Contains(t, s.ask(logtest.Admin, 409, "DELETE", "/admin/logs/time", ""), "1 entry")

	no := read[problem](t, s.ask(logtest.Mia, 400, "POST", "/portal/log-entries", `{"entries":[`+one+`,`+strings.Replace(one, "1h 30m", "soon", 1)+`],"again":true}`))
	require.NotNil(t, no.Entry)
	assert.Equal(t, 1, *no.Entry)
	assert.Equal(t, "hours", no.Field)
	assert.NotContains(t, no.Detail, "soon")
	s.ask(logtest.Mia, 400, "POST", "/portal/log-entries", `[]`)
	forNoor := strings.Replace(one, `"values"`, `"person":"noor@example.com","values"`, 1)
	s.ask(logtest.Mia, 403, "POST", "/portal/log-entries", `{"entries":[`+forNoor+`]}`)
	s.ask(logtest.Dana, 201, "POST", "/portal/log-entries", `{"entries":[`+forNoor+`]}`)

	list := read[struct {
		Entries []entry
		Total   int
	}](t, s.ask(logtest.Mia, 200, "GET", "/portal/log-entries?kind=project&id="+logtest.Website+"&under=true&log=time&from=2027-01-01&limit=1", ""))
	assert.Equal(t, 2, list.Total)
	assert.Len(t, list.Entries, 1)
	mine := read[struct{ Total int }](t, s.ask(logtest.Mia, 200, "GET", "/portal/log-entries?person=me", ""))
	assert.Equal(t, 1, mine.Total)
	s.ask(logtest.Mia, 400, "GET", "/portal/log-entries?from=yesterday", "")
	s.ask(logtest.Mia, 404, "GET", "/portal/log-entries?kind=project&id="+logtest.Harbor, "")
	assert.Contains(t, s.ask(logtest.Mia, 200, "GET", "/portal/my-entries?from=2027-01-18&to=2027-01-24", ""), `"day":"2027-01-20"`)
	assert.Contains(t, s.ask(logtest.Mia, 200, "GET", "/portal/logged?kind=work_item&id="+it.ID, ""), `"recordable":["time"]`)
	s.ask(logtest.Olu, 404, "GET", "/portal/logged?kind=work_item&id="+it.ID, "")
}

// #3712: an entry is changed from the version it was read at, and deleted.
func TestAnEntryIsChangedAndDeletedRealDB(t *testing.T) {
	s := serve(t)
	s.w.Time()
	made := read[struct{ Entries []entry }](t, s.ask(logtest.Mia, 201, "POST", "/portal/log-entries",
		`{"entries":[{"log":"time","kind":"project","id":"`+logtest.Website+`","values":{"hours":"1h"}}]}`)).Entries[0]
	at := "/portal/log-entries/" + made.ID
	s.ask(logtest.Noor, 403, "PATCH", at, `{"values":{"hours":"2h"},"base_version":1}`)
	s.ask(logtest.Olu, 404, "PATCH", at, `{"values":{"hours":"2h"},"base_version":1}`)
	s.ask(logtest.Mia, 400, "PATCH", at, `{`)
	assert.Equal(t, 2, read[entry](t, s.ask(logtest.Mia, 200, "PATCH", at, `{"values":{"hours":"2h"},"base_version":1}`)).Version)
	late := read[problem](t, s.ask(logtest.Dana, 409, "PATCH", at, `{"values":{"hours":"3h"},"base_version":1}`))
	assert.Equal(t, logtest.Mia.Email, late.ChangedBy)
	assert.Equal(t, "urn:mcp-data-platform:problem:changed-since", late.Type)
	history := read[struct{ Changes []map[string]any }](t, s.ask(logtest.Vic, 200, "GET", at+"/history", ""))
	assert.Len(t, history.Changes, 1)
	s.ask(logtest.Noor, 403, "DELETE", at, "")
	assert.Contains(t, s.ask(logtest.Mia, 200, "DELETE", at, ""), `"undo"`)
	s.ask(logtest.Mia, 404, "DELETE", at, "")
	s.ask(logtest.Mia, 404, "GET", at+"/history", "")
}

// #3712: a Lead turns a logbook on for a project.
func TestALeadTurnsALogOnRealDB(t *testing.T) {
	s := serve(t)
	s.ask(logtest.Admin, 201, "POST", "/admin/logs", strings.Replace(timeLog, `"every_project":true,`, "", 1))
	at := "/portal/projects/" + logtest.Website + "/logs"
	assert.Contains(t, s.ask(logtest.Mia, 200, "GET", at, ""), `"is_on":false`)
	s.ask(logtest.Mia, 403, "PUT", at+"/time", `{"on":true}`)
	s.ask(logtest.Dana, 400, "PUT", at+"/time", `on`)
	assert.Contains(t, s.ask(logtest.Dana, 200, "PUT", at+"/time", `{"on":true}`), `"is_on":true`)
	s.ask(logtest.Olu, 404, "GET", at, "")
}

// #3714: a report, the entries behind a figure of it, and its file.
func TestAReportIsReadRealDB(t *testing.T) {
	s := serve(t)
	l := s.w.Time()
	s.w.Define(logDef("Expenses", attribute.TypeMoney))
	put := func(log, values, note string) {
		s.ask(logtest.Mia, 201, "POST", "/portal/log-entries", `{"entries":[{"log":"`+log+`","kind":"project","id":"`+logtest.Website+`","values":`+values+`,"note":"`+note+`"}],"again":true}`)
	}
	put(l.Key, `{"hours":"1h","kind":"build"}`, "=1+1")
	put(l.Key, `{"hours":"2h"}`, "")
	put("expenses", `{"amount":"10 USD"}`, "")
	put("expenses", `{"amount":"5 EUR"}`, "")
	const by = "?log=time&rows=person&columns=field:kind"
	assert.Contains(t, s.ask(logtest.Mia, 200, "GET", "/portal/log-report"+by, ""), `"3h"`)
	none := read[struct{ Total int }](t, s.ask(logtest.Mia, 200, "GET", "/portal/log-report/entries"+by+"&row=mia%40example.com&column=", ""))
	assert.Equal(t, 1, none.Total)
	all := read[struct{ Total int }](t, s.ask(logtest.Mia, 200, "GET", "/portal/log-report/entries"+by, ""))
	assert.Equal(t, 2, all.Total)
	which := read[problem](t, s.ask(logtest.Mia, 400, "GET", "/portal/log-report?log=expenses", ""))
	assert.Equal(t, []string{"EUR", "USD"}, which.Currencies)
	assert.Equal(t, "currency", which.Field)
	s.ask(logtest.Mia, 404, "GET", "/portal/log-report?log=time&rows=weather", "")
	s.ask(logtest.Mia, 404, "GET", "/portal/log-report?log=time&show=rate", "")
	s.ask(logtest.Mia, 400, "GET", "/portal/log-report?log=time&from=soon", "")
	s.ask(logtest.Mia, 404, "GET", "/portal/log-report.csv?log=nothing", "")
	lines, err := csv.NewReader(strings.NewReader(s.ask(logtest.Mia, 200, "GET", "/portal/log-report.csv?log=time", ""))).ReadAll()
	require.NoError(t, err)
	require.Len(t, lines, 3)
	assert.Contains(t, lines[1], "'=1+1")
}

func TestWithoutASessionNothingIsAnsweredRealDB(t *testing.T) {
	s := serve(t)
	s.w.Time()
	s.ask(project.Actor{}, 401, "GET", "/portal/logs", "")
	s.ask(project.Actor{}, 401, "GET", "/portal/log-report.csv?log=time", "")
}

// A failure of the database is answered without what it said.
func TestAFailureSaysNothingOfItselfRealDB(t *testing.T) {
	s := serve(t)
	require.NoError(t, s.w.Logs.DB.Close())
	said := s.ask(logtest.Mia, 500, "GET", "/portal/logs", "")
	assert.NotContains(t, said, "sql")
}
