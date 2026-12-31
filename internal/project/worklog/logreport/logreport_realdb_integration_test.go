//go:build integration

package logreport_test

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

var ctx = context.Background()

// planted is entries of three people over two months, on the three projects.
func planted(t *testing.T) (*logtest.World, *logreport.Service) {
	t.Helper()
	w := logtest.New(t)
	w.Group("Client", attribute.Attribute{Label: "Region", Type: attribute.TypeChoice, Options: []attribute.Option{{Label: "North"}, {Label: "South"}}},
		attribute.Attribute{Label: "Company", Type: attribute.TypeText}, attribute.Attribute{Label: "Margin", Type: attribute.TypeText, Visibility: attribute.Managers},
		attribute.Attribute{Label: "Kind", Type: attribute.TypeText})
	w.Time()
	epic := w.Epic(logtest.Website, "Launch")
	page, text := w.Item(logtest.Website, epic.Reference, "Build the page"), w.Item(logtest.Website, "", "Write the text")
	w.Set("project", logtest.Website, `{"client":{"region":"north","company":"Acme"}}`)
	w.Set("epic", epic.ID, `{"client":{"region":"south"}}`)
	w.Set("work_item", page.ID, `{"client":{"company":"Acme East"}}`)
	put := func(who project.Actor, id, day, values, note string) {
		w.Add(who, worklog.NewEntry{Log: "time", ID: id, Day: day, Note: note, Values: logtest.Values(values)})
	}
	put(logtest.Mia, page.ID, "2026-12-30", `{"hours":"2h","kind":"build"}`, `=HYPERLINK("http://example.com")`)
	put(logtest.Mia, page.ID, "2027-01-04", `{"hours":"1h 30m","kind":"travel"}`, "")
	put(logtest.Dana, text.ID, "2027-01-05", `{"hours":"45m","rate":"80 USD"}`, `He said "yes", twice`)
	put(logtest.Dana, epic.ID, "2027-01-05", `{"hours":"15m","rate":"60 EUR"}`, "")
	put(logtest.Noor, logtest.Shop, "2027-01-06", `{"hours":"4h","kind":"build"}`, "")
	put(logtest.Olu, logtest.Harbor, "2027-01-07", `{"hours":"8h"}`, "Elsewhere")
	return w, &logreport.Service{Entries: w.Logs}
}

// drawn is a report in short.
func drawn(r *logreport.Report) map[string]string {
	out := map[string]string{}
	for _, l := range r.Lines {
		cells := []string{}
		for _, c := range r.Found {
			if at, there := l.Cells.Cells[c.Key]; there {
				cells = append(cells, c.Label+" "+at.Text)
			}
		}
		out[l.Label] = strings.TrimSpace(l.Total.Text + " " + strings.Join(cells, ", "))
	}
	return out
}

func labelsOf(list []logreport.Choice) []string {
	out := []string{}
	for _, c := range list {
		out = append(out, c.Label)
	}
	return out
}

func read(t *testing.T, s *logreport.Service, who project.Actor, a logreport.Asked) *logreport.Report {
	t.Helper()
	a.Log = "time"
	out, err := s.Read(ctx, who, a)
	require.NoError(t, err)
	return out
}

// TestAReportByEachDimensionRealDB (#3714).
func TestAReportByEachDimensionRealDB(t *testing.T) {
	w, s := planted(t)
	first := read(t, s, logtest.Mia, logreport.Asked{})
	assert.Equal(t, []string{"hours", "person", "8h 30m"}, []string{first.Show, first.Rows.Key, first.All.Total.Text})
	assert.Equal(t, 510.0, first.All.Total.Value)
	assert.Nil(t, first.Columns)
	assert.Equal(t, []string{"noor@example.com", "Mia Chen", "dana@example.com"}, []string{first.Lines[0].Label, first.Lines[1].Label, first.Lines[2].Label}, "the most comes first")
	assert.Equal(t, []string{"Total hours", "Number of entries"}, labelsOf(first.Choices.Shows))
	assert.Equal(t, []string{"Person", "Project", "Epic", "Work item", "Month", "Kind", "Region", "Company", "Kind (Client)"}, labelsOf(first.Choices.Dimensions))

	for name, c := range map[string]struct {
		asked logreport.Asked
		want  map[string]string
	}{
		"person and month": {logreport.Asked{Rows: "person", Columns: "month"}, map[string]string{
			"noor@example.com": "4h January 2027 4h", "Mia Chen": "3h 30m December 2026 2h, January 2027 1h 30m", "dana@example.com": "1h January 2027 1h",
		}},
		"month and kind":   {logreport.Asked{Rows: "month", Columns: "field:kind"}, map[string]string{"December 2026": "2h Build 2h", "January 2027": "6h 30m Build 4h, Travel 1h 30m, None 1h"}},
		"project":          {logreport.Asked{Rows: "project"}, map[string]string{"Website": "4h 30m", "Shop": "4h"}},
		"epic":             {logreport.Asked{Rows: "epic"}, map[string]string{"Launch, Website": "3h 45m", "Ongoing work, Website": "45m", "None": "4h"}},
		"number by item":   {logreport.Asked{Show: "count", Rows: "work_item"}, map[string]string{"WEB-3 Build the page": "2", "WEB-4 Write the text": "1", "None": "2"}},
		"region":           {logreport.Asked{Rows: "attribute:client.region"}, map[string]string{"South": "3h 45m", "North": "45m", "None": "4h"}},
		"company":          {logreport.Asked{Rows: "attribute:client.company", Columns: "attribute:client.region"}, map[string]string{"Acme East": "3h 30m South 3h 30m", "Acme": "1h North 45m, South 15m", "None": "4h None 4h"}},
		"days":             {logreport.Asked{From: "2027-01-05", To: "2027-01-05"}, map[string]string{"dana@example.com": "1h"}},
		"one project":      {logreport.Asked{Project: logtest.Shop}, map[string]string{"noor@example.com": "4h"}},
		"with those below": {logreport.Asked{Project: logtest.Website, Rows: "project"}, map[string]string{"Website": "4h 30m", "Shop": "4h"}},
	} {
		got := read(t, s, logtest.Mia, c.asked)
		assert.Equal(t, c.want, drawn(got), name)
		n := 0
		for _, l := range got.Lines {
			n += l.Total.Count
			behind(t, s, logtest.Mia, c.asked, logreport.Behind{Row: &l.Key}, l.Total.Count)
			for key, cell := range l.Cells.Cells {
				behind(t, s, logtest.Mia, c.asked, logreport.Behind{Row: &l.Key, Column: &key}, cell.Count)
			}
		}
		for key, cell := range got.All.Cells {
			behind(t, s, logtest.Mia, c.asked, logreport.Behind{Column: &key}, cell.Count)
		}
		assert.Equal(t, got.Entries, n)
	}
	assert.Equal(t, "January 2027", read(t, s, logtest.Mia, logreport.Asked{Rows: "month"}).Lines[1].Label)

	// The group is no longer the project's: what it held says nothing.
	_, err := w.DB.ExecContext(ctx, `DELETE FROM project_attribute_groups WHERE item_kind IN ('epic', 'work_item')`)
	require.NoError(t, err)
	_, err = w.DB.ExecContext(ctx, `UPDATE attribute_groups SET every_epic = FALSE, every_work_item = FALSE WHERE key = 'client'`)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"North": "4h 30m", "None": "4h"}, drawn(read(t, s, logtest.Mia, logreport.Asked{Rows: "attribute:client.region"})))
}

func behind(t *testing.T, s *logreport.Service, who project.Actor, a logreport.Asked, b logreport.Behind, want int) {
	t.Helper()
	a.Log = "time"
	page, err := s.Behind(ctx, who, a, b, worklog.Part{})
	require.NoError(t, err)
	assert.Equal(t, want, page.Total)
	assert.Len(t, page.Entries, want)
}

// TestEachReaderHasTheirOwnFiguresRealDB (#3714): of the projects they open, and
// nothing that is for Leads only where they do not lead them all.
func TestEachReaderHasTheirOwnFiguresRealDB(t *testing.T) {
	w, s := planted(t)
	assert.Equal(t, map[string]string{"olu@example.com": "8h"}, drawn(read(t, s, logtest.Olu, logreport.Asked{})))
	assert.Equal(t, 6, read(t, s, logtest.Admin, logreport.Asked{}).Entries)
	refusal := func(who project.Actor, a logreport.Asked) *logreport.RefusedError {
		t.Helper()
		a.Log = "time"
		_, err := s.Read(ctx, who, a)
		var no *logreport.RefusedError
		require.ErrorAs(t, err, &no)
		_, err = s.Behind(ctx, who, a, logreport.Behind{}, worklog.Part{})
		require.ErrorAs(t, err, &no)
		_, err = s.File(ctx, who, a)
		require.ErrorAs(t, err, &no)
		return no
	}
	for _, a := range [][2]logreport.Asked{
		{{Show: "rate"}, {Show: "none"}},
		{{Rows: "attribute:client.margin"}, {Rows: "attribute:client.none"}},
		{{Columns: "attribute:client.margin"}, {Columns: "none"}},
		{{Project: logtest.Harbor}, {Project: "prj_none"}},
	} {
		no := refusal(logtest.Mia, a[0])
		assert.True(t, no.Missing)
		assert.Equal(t, refusal(logtest.Mia, a[1]), no)
	}
	_, err := s.Read(ctx, logtest.Mia, logreport.Asked{Log: "none"})
	require.Error(t, err)

	// Dana leads Website and Shop, and so reads the rates.
	several := refusal(logtest.Dana, logreport.Asked{Show: "rate"})
	assert.Equal(t, []string{"EUR", "USD"}, several.Currencies)
	usd := logreport.Asked{Show: "rate", Currency: "usd"}
	rate := read(t, s, logtest.Dana, usd)
	assert.Equal(t, []string{"USD", "80.00 USD"}, []string{rate.Currency, rate.All.Total.Text})
	assert.Equal(t, []string{"EUR", "USD"}, rate.Choices.Currencies)
	assert.Equal(t, 4, rate.Entries, "the entry in euros is not among them")
	behind(t, s, logtest.Dana, usd, logreport.Behind{}, 4)
	assert.Equal(t, "80.00 USD", read(t, s, logtest.Dana, logreport.Asked{Show: "rate", From: "2027-01-05", To: "2027-01-05", Currency: "USD"}).All.Total.Text)
	assert.Equal(t, "0.00 USD", read(t, s, logtest.Dana, logreport.Asked{Show: "rate", From: "2027-01-06", Currency: "USD"}).All.Total.Text)
	assert.Contains(t, refusal(logtest.Dana, logreport.Asked{Show: "rate", Currency: "dollars"}).Msg, "three letters")
	assert.Contains(t, labelsOf(rate.Choices.Dimensions), "Margin")

	// Once she also opens a project she does not lead, none of it is there over
	// all of them, and it is for the ones she leads.
	_, err = w.Projects.SetMember(ctx, logtest.Olu, logtest.Harbor, project.MemberInput{Email: logtest.Dana.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	assert.True(t, refusal(logtest.Dana, usd).Missing)
	usd.Project = logtest.Website
	assert.Equal(t, "80.00 USD", read(t, s, logtest.Dana, usd).All.Total.Text)

	_, err = s.Read(ctx, logtest.Dana, logreport.Asked{Log: "time", From: "x"})
	require.Error(t, err)
	_, err = s.Behind(ctx, logtest.Dana, logreport.Asked{Log: "time"}, logreport.Behind{Column: new("")}, worklog.Part{})
	require.Error(t, err)
}

// TestTheFileHoldsWhatIsCountedRealDB (#3714).
func TestTheFileHoldsWhatIsCountedRealDB(t *testing.T) {
	_, s := planted(t)
	file := func(who project.Actor, a logreport.Asked) [][]string {
		t.Helper()
		a.Log = "time"
		f, err := s.File(ctx, who, a)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		csvcell.Serve(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil), f.Name, f.Columns, func(line csvcell.Line) error { return f.Lines(ctx, line) })
		rows, err := csv.NewReader(rec.Body).ReadAll()
		require.NoError(t, err)
		return rows
	}
	mia := file(logtest.Mia, logreport.Asked{})
	assert.Equal(t, [][]string{
		{"Day", "Person", "Project", "Number", "Title", "Hours", "Hours (minutes)", "Kind", "Note"},
		{"2026-12-30", "Mia Chen", "Website", "WEB-3", "Build the page", "2h", "120", "Build", `'=HYPERLINK("http://example.com")`},
		{"2027-01-04", "Mia Chen", "Website", "WEB-3", "Build the page", "1h 30m", "90", "Travel", ""},
		{"2027-01-05", "dana@example.com", "Website", "WEB-4", "Write the text", "45m", "45", "", `He said "yes", twice`},
		{"2027-01-05", "dana@example.com", "Website", "WEB-2", "Launch", "15m", "15", "", ""},
		{"2027-01-06", "noor@example.com", "Shop", "", "Shop", "4h", "240", "Build", ""},
	}, mia)
	dana := file(logtest.Dana, logreport.Asked{Show: "rate", Currency: "EUR", From: "2027-01-05", To: "2027-01-05", Project: logtest.Website})
	assert.Equal(t, [][]string{
		{"Day", "Person", "Project", "Number", "Title", "Hours", "Hours (minutes)", "Kind", "Rate", "Rate (currency)", "Note"},
		{"2027-01-05", "dana@example.com", "Website", "WEB-2", "Launch", "15m", "15", "", "60.00", "EUR", ""},
	}, dana)
	assert.Len(t, file(logtest.Dana, logreport.Asked{Project: logtest.Website}), 6, "asked for nothing to show it holds both currencies")
}

// TestALogWithNothingToAddUpIsCountedRealDB (#3714).
func TestALogWithNothingToAddUpIsCountedRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Define(logdef.Input{Label: "Inspections", EveryProject: true, Fields: []logdef.Field{logtest.Field("Passed", attribute.TypeYesNo), logtest.Field("Report", attribute.TypeText)}})
	for _, v := range []string{`{"passed":true,"report":"a"}`, `{"passed":false,"report":"b"}`, `{"passed":true,"report":"c"}`} {
		w.Add(logtest.Mia, worklog.NewEntry{Log: "inspections", ID: logtest.Shop, Values: logtest.Values(v)})
	}
	s := &logreport.Service{Entries: w.Logs}
	got, err := s.Read(ctx, logtest.Vic, logreport.Asked{Log: "inspections", Rows: "field:passed"})
	require.NoError(t, err)
	assert.Equal(t, logreport.Count, got.Show)
	assert.Equal(t, map[string]string{"Yes": "2", "No": "1"}, drawn(got))
	assert.Equal(t, []string{"true", "false"}, []string{got.Lines[0].Key, got.Lines[1].Key})
	empty, err := s.Read(ctx, logtest.Olu, logreport.Asked{Log: "inspections", Columns: "month"})
	require.NoError(t, err)
	assert.Empty(t, empty.Lines)
	assert.Equal(t, "0", empty.All.Total.Text)
	assert.NotNil(t, empty.Found)
}

// TestAReportOverManyEntriesIsQuickRealDB (#3714): over 100,000 of them, in under
// two seconds, by what takes the most work.
func TestAReportOverManyEntriesIsQuickRealDB(t *testing.T) {
	w, s := planted(t)
	for _, q := range []string{
		`INSERT INTO project_log_entries (id, log_id, item_kind, item_id, person, day)
		 SELECT 'many_' || n, (SELECT group_id FROM project_logs), CASE WHEN n % 3 = 0 THEN 'project' ELSE 'work_item' END,
		        CASE WHEN n % 3 = 0 THEN 'prj_shop' ELSE (SELECT page_id FROM project_work WHERE number = 3 + n % 2 LIMIT 1) END,
		        'person' || n % 40 || '@example.com', DATE '2025-01-01' + n % 700 FROM generate_series(1, 100000) n`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, number_value)
		 SELECT 'v_' || n, 'log_entry', 'many_' || n, (SELECT id FROM attributes WHERE key = 'hours'), n % 480 FROM generate_series(1, 100000) n`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
		 SELECT 'k_' || n, 'log_entry', 'many_' || n, a.id, (SELECT min(o.id) FROM attribute_options o WHERE o.attribute_id = a.id) FROM generate_series(1, 100000) n, attributes a WHERE a.key = 'kind' AND a.type = 'choice'`,
	} {
		_, err := w.DB.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	for _, a := range []logreport.Asked{{}, {Rows: "person", Columns: "month"}, {Rows: "attribute:client.region", Columns: "field:kind"}, {Rows: "work_item", Columns: "epic", Project: logtest.Website}} {
		began := time.Now()
		got := read(t, s, logtest.Mia, a)
		took := time.Since(began)
		t.Logf("%s by %s of %d entries: %s", a.Rows, a.Columns, got.Entries, took)
		assert.Equal(t, 100005, got.Entries)
		assert.Less(t, took, 2*time.Second)
	}
	began := time.Now()
	on, err := w.Logs.Logged(ctx, logtest.Mia, "project", logtest.Website)
	require.NoError(t, err)
	t.Logf("the project's figure: %s", time.Since(began))
	assert.Equal(t, 100005, on.Logs[0].Count)
}
