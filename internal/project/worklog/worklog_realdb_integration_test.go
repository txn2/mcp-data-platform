//go:build integration

package worklog_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

var ctx = context.Background()

// texts is what is logged in short: each logbook's label, count and totals.
func texts(list []logview.Logged) map[string]string {
	out := map[string]string{}
	for _, l := range list {
		parts := []string{}
		for _, a := range l.Totals {
			parts = append(parts, a.Label+" "+a.Text)
		}
		out[l.Label] = strings.Join(parts, ", ")
	}
	return out
}

func refusal(t *testing.T, err error) *worklog.RefusedError {
	t.Helper()
	var no *worklog.RefusedError
	require.ErrorAs(t, err, &no)
	return no
}

func ptr[T any](v T) *T { return &v }

// TestThreeUnlikeLogsRecordTheSameWayRealDB (#3712): a time log, an expense log
// and an inspection log with nothing to add up.
func TestThreeUnlikeLogsRecordTheSameWayRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	w.Define(logdef.Input{Label: "Expenses", EveryProject: true, Fields: []logdef.Field{logtest.Field("Amount", attribute.TypeMoney), logtest.Field("Billable", attribute.TypeYesNo)}})
	w.Define(logdef.Input{Label: "Inspections", EveryProject: true, Fields: []logdef.Field{logtest.Field("Result", attribute.TypeText), logtest.Field("Inspector", attribute.TypePerson), logtest.Field("Report", attribute.TypeConnection)}})
	epic := w.Epic(logtest.Website, "Launch")
	item := w.Item(logtest.Website, epic.Reference, "Build the page")
	in := w.Item(logtest.Shop, "", "Stock the shop")
	put := func(log, kind, id, values string) worklog.Entry {
		return w.Add(logtest.Mia, worklog.NewEntry{Log: log, Kind: kind, ID: id, Values: logtest.Values(values)})
	}
	e := put("time", "work_item", item.ID, `{"hours":"1h 30m","kind":"build"}`)
	put("time", "epic", epic.ID, `{"hours":"30m"}`)
	put("time", "project", logtest.Website, `{"hours":"1h"}`)
	put("time", "work_item", in.ID, `{"hours":"15m"}`)
	put("expenses", "work_item", item.ID, `{"amount":{"amount":"12.50","currency":"USD"},"billable":true}`)
	put("expenses", "work_item", item.ID, `{"amount":"10 EUR","billable":"no"}`)
	put("inspections", "work_item", item.ID, `{"result":"Passed","inspector":"noor@example.com","report":"warehouse"}`)

	assert.Equal(t, "2027-01-20", e.Day)
	assert.Equal(t, worklog.Person{Email: "mia@example.com", Name: "Mia Chen"}, e.Person)
	assert.Equal(t, []worklog.Value{
		{Field: "hours", Label: "Hours", Type: "duration", Value: "1h 30m", Text: "1h 30m", Number: 90}, {Field: "kind", Label: "Kind", Type: "choice", Value: "build", Text: "Build"},
	}, e.Values)
	assert.Equal(t, "/portal/projects/prj_website/work/"+item.Reference, e.On.URL)
	assert.True(t, e.CanChange)

	for _, c := range []struct{ kind, id, hours, spent string }{
		{"work_item", item.ID, "Hours 1h 30m", "Amount 10.00 EUR, Amount 12.50 USD"},
		{"epic", epic.ID, "Hours 2h", "Amount 10.00 EUR, Amount 12.50 USD"},
		{"project", logtest.Website, "Hours 3h 15m", "Amount 10.00 EUR, Amount 12.50 USD"},
		{"project", logtest.Shop, "Hours 15m", ""},
	} {
		on, err := w.Logs.Logged(ctx, logtest.Mia, c.kind, c.id)
		require.NoError(t, err)
		got := texts(on.Logs)
		assert.Equal(t, c.hours, got["Time"], c.id)
		assert.Equal(t, c.spent, got["Expenses"], c.id)
		assert.Empty(t, got["Inspections"], "nothing in it adds up")
		assert.Equal(t, []string{"time", "expenses", "inspections"}, on.Recordable)
		assert.Empty(t, on.ForOthers, "a Member records their own")
		assert.Equal(t, []string{"hours", "kind"}, on.Fields["time"], "not the field for Leads")
	}
	each, err := w.Logs.LoggedEach(ctx, logtest.Mia, attribute.KindWorkItem, []string{item.ID, in.ID, "kp_none"})
	require.NoError(t, err)
	assert.Equal(t, "Hours 1h 30m", texts(each[item.ID])["Time"])
	assert.Equal(t, map[string]string{"Time": "Hours 15m"}, texts(each[in.ID]))
	assert.Equal(t, []logview.Logged{}, each["kp_none"])
	each, err = w.Logs.LoggedEach(ctx, logtest.Mia, attribute.KindEpic, []string{epic.ID})
	require.NoError(t, err)
	assert.Equal(t, 2, each[epic.ID][0].Count)

	// A connection its reader does not see is not named, on an entry too.
	page := search(t, w, logtest.Dana, worklog.Filter{}, worklog.Part{})
	assert.Equal(t, 7, page.Total)
	for _, e := range page.Entries {
		if e.Log == "inspections" {
			assert.Equal(t, "A connection", e.Values[2].Text)
			assert.Nil(t, e.Values[2].Value)
		}
	}
	mine, err := w.Logs.MyEntries(ctx, logtest.Mia, "2027-01-01", "2027-01-31")
	require.NoError(t, err)
	require.Len(t, mine.Days, 1)
	assert.Len(t, mine.Days[0].Entries, 7)
	assert.Len(t, mine.Days[0].Totals, 3)
	for _, bad := range [][2]string{{"", ""}, {"2027-01-31", "2027-01-01"}, {"x", "2027-01-01"}, {"2027-01-01", "x"}, {"2026-01-01", "2027-01-01"}} {
		_, err := w.Logs.MyEntries(ctx, logtest.Mia, bad[0], bad[1])
		require.Error(t, err)
	}
}

func search(t *testing.T, w *logtest.World, who project.Actor, f worklog.Filter, part worklog.Part) *worklog.Page {
	t.Helper()
	r, err := w.Logs.Read(ctx, who)
	require.NoError(t, err)
	page, err := w.Logs.Search(ctx, r, f, part)
	require.NoError(t, err)
	return page
}

// TestSomeoneOutsideIsToldNothingRealDB (#3712): the answers of a project a
// person does not open are those of one that does not exist.
func TestSomeoneOutsideIsToldNothingRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	inShop := w.Item(logtest.Shop, "", "Stock the shop")
	e := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Key: "sheet-1", Values: logtest.Values(`{"hours":"1h"}`)})
	w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: inShop.ID, Values: logtest.Values(`{"hours":"8h"}`)})

	for _, c := range [][2]string{{"work_item", item.ID}, {"project", logtest.Website}, {"work_item", "kp_none"}, {"epic", item.ID}} {
		_, err := w.Logs.Logged(ctx, logtest.Olu, c[0], c[1])
		require.ErrorIs(t, err, worklog.ErrNotFound)
	}
	page := search(t, w, logtest.Olu, worklog.Filter{}, worklog.Part{})
	assert.Equal(t, 0, page.Total)
	assert.Empty(t, page.Entries)
	_, err := w.Logs.Update(ctx, logtest.Olu, e.ID, worklog.Patch{Day: ptr("2027-01-01")})
	require.ErrorIs(t, err, worklog.ErrNotFound)
	_, err = w.Logs.Remove(ctx, logtest.Olu, e.ID)
	require.ErrorIs(t, err, worklog.ErrNotFound)
	_, err = w.Logs.History(ctx, logtest.Olu, e.ID)
	require.ErrorIs(t, err, worklog.ErrNotFound)
	hours := logtest.Values(`{"hours":"1h"}`)
	_, err = w.Logs.Add(ctx, logtest.Olu, []worklog.NewEntry{{Log: "time", ID: item.ID, Values: hours}}, false)
	there := refusal(t, err)
	_, err = w.Logs.Add(ctx, logtest.Olu, []worklog.NewEntry{{Log: "time", ID: "kp_none", Values: hours}}, false)
	assert.Equal(t, there, refusal(t, err))
	_, err = w.Logs.Add(ctx, logtest.Olu, []worklog.NewEntry{{Log: "time", ID: logtest.Harbor, Key: "sheet-1", Values: hours}}, false)
	assert.NotContains(t, refusal(t, err).Msg, "Website")
	each, err := w.Logs.LoggedEach(ctx, logtest.Olu, attribute.KindWorkItem, []string{item.ID})
	require.NoError(t, err)
	assert.Empty(t, each[item.ID])

	// A project above says nothing of one below that its reader does not open.
	w.Hidden[logtest.Vic.Email] = []string{logtest.Shop}
	for who, want := range map[string]string{logtest.Vic.Email: "Hours 1h", logtest.Noor.Email: "Hours 9h"} {
		on, err := w.Logs.Logged(ctx, project.Actor{Email: who}, "project", logtest.Website)
		require.NoError(t, err)
		assert.Equal(t, want, texts(on.Logs)["Time"])
	}
}

// TestWhoRecordsForWhomRealDB (#3712).
func TestWhoRecordsForWhomRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	send := func(who project.Actor, n worklog.NewEntry) error {
		n.Log, n.ID = "time", item.ID
		if n.Values == nil {
			n.Values = logtest.Values(`{"hours":"1h"}`)
		}
		_, err := w.Logs.Add(ctx, who, []worklog.NewEntry{n}, false)
		return err
	}
	require.ErrorIs(t, send(logtest.Mia, worklog.NewEntry{Person: "noor@example.com"}), worklog.ErrNotAllowed)
	require.NoError(t, send(logtest.Mia, worklog.NewEntry{Person: " MIA@example.com "}))
	require.ErrorIs(t, send(logtest.Vic, worklog.NewEntry{}), worklog.ErrNotAllowed)
	require.NoError(t, send(logtest.Dana, worklog.NewEntry{Person: "noor@example.com"}))
	assert.Contains(t, refusal(t, send(logtest.Dana, worklog.NewEntry{Person: "olu@example.com"})).Msg, "can open the project")
	require.NoError(t, send(logtest.Admin, worklog.NewEntry{Person: "vic@example.com"}))

	fields := []logdef.Field{}
	for _, f := range l.Fields {
		fields = append(fields, logdef.Field{Attribute: f})
	}
	_, err := w.Defs.Save(ctx, attribute.Who(logtest.Admin), "time", logdef.Input{Label: "Time", On: []string{"work_item"}, EveryProject: true, Others: logdef.Members, Fields: fields}, false)
	require.NoError(t, err)
	require.NoError(t, send(logtest.Mia, worklog.NewEntry{Person: "noor@example.com", Day: "2027-01-19"}))
	_, err = w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{{Log: "time", ID: logtest.Website, Values: logtest.Values(`{"hours":"1h"}`)}}, false)
	assert.Equal(t, "Time is recorded on work items", refusal(t, err).Msg)

	for want, n := range map[string]worklog.NewEntry{
		"written YYYY-MM-DD": {Day: "19 January"}, "today or one before it": {Day: "2027-01-22"}, "or one before it": {Day: "1900-01-01"},
		"at most 1000 characters": {Note: strings.Repeat("x", 1001)}, "at most 200 characters": {Key: strings.Repeat("x", 201)}, "not a place for a credential": {Note: "AKIA" + "ABCDEFGHIJKLMNOP"},
		"Hours is required": {Values: logtest.Values(`{"kind":"build"}`)}, "is a length of time": {Values: logtest.Values(`{"hours":"soon"}`)},
		"no field by that name": {Values: logtest.Values(`{"hours":"1h","rate":"5 USD"}`)},
	} {
		assert.Contains(t, refusal(t, send(logtest.Mia, n)).Msg, want)
	}
	assert.Equal(t, refusal(t, send(logtest.Mia, worklog.NewEntry{Values: logtest.Values(`{"rate":"5 USD"}`)})).Msg,
		refusal(t, send(logtest.Mia, worklog.NewEntry{Values: logtest.Values(`{"nothing":"5 USD"}`)})).Msg, "a field for Leads is one that does not exist")
	require.NoError(t, send(logtest.Mia, worklog.NewEntry{Day: "2027-01-21"}), "it may be tomorrow already where she is")
	_, err = w.Logs.Add(ctx, logtest.Mia, nil, false)
	require.Error(t, err)
	assert.Contains(t, refusal(t, send(logtest.Mia, worklog.NewEntry{Kind: "epic"})).Msg, "no project, epic or work item")
	_, err = w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{{Log: "none", ID: item.ID}}, false)
	assert.Equal(t, "there is no logbook by that name", refusal(t, err).Msg)
}

// TestTheSameEntryIsSavedOnceRealDB (#3712): sent twice, sent in one request,
// and imported by its key, on two connections at once too.
func TestTheSameEntryIsSavedOnceRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	n := worklog.NewEntry{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"1h 30m","kind":"build"}`)}
	add := func(again bool, list ...worklog.NewEntry) *worklog.Added {
		got, err := w.Logs.Add(ctx, logtest.Mia, list, again)
		require.NoError(t, err)
		return got
	}
	first := add(false, n)
	require.Len(t, first.Entries, 1)
	second := add(false, n)
	assert.Empty(t, second.Entries)
	require.Len(t, second.Existing, 1)
	assert.Equal(t, first.Entries[0].ID, second.Existing[0].ID)
	assert.Len(t, add(true, n).Entries, 1, "asked for again")
	other := n
	other.Values = logtest.Values(`{"hours":"1h 30m"}`)
	assert.Len(t, add(false, other, other).Entries, 1)
	assert.Equal(t, 3, search(t, w, logtest.Mia, worklog.Filter{}, worklog.Part{}).Total)

	bad := n
	bad.Values = logtest.Values(`{"hours":"no"}`)
	_, err := w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{{Log: "time", ID: logtest.Website, Values: n.Values}, bad}, false)
	no := refusal(t, err)
	assert.Equal(t, []any{1, "hours"}, []any{no.Entry, no.Field})
	assert.Equal(t, 3, search(t, w, logtest.Mia, worklog.Filter{}, worklog.Part{}).Total, "one that is refused refuses all of them")

	// Several imports of the same rows at once, each row twice as it is in the
	// file: a key is one entry however many send it.
	sheet := []worklog.NewEntry{}
	for _, key := range []string{"row-3", "row-1", "row-2"} {
		sheet = append(sheet, worklog.NewEntry{Log: "time", ID: logtest.Website, Key: key, Values: n.Values})
	}
	back := []worklog.NewEntry{sheet[2], sheet[1], sheet[0]}
	var all sync.WaitGroup
	made := make([]int, 8)
	for i := range made {
		all.Go(func() {
			list := sheet
			if i%2 == 0 {
				list = back
			}
			got, err := w.Logs.Add(ctx, logtest.Mia, list, false)
			if assert.NoError(t, err) {
				made[i] = len(got.Entries)
				assert.Equal(t, 3, len(got.Entries)+len(got.Existing))
			}
		})
	}
	all.Wait()
	total := 0
	for _, n := range made {
		total += n
	}
	assert.Equal(t, 3, total)
	assert.Equal(t, 6, search(t, w, logtest.Mia, worklog.Filter{}, worklog.Part{}).Total)
	// The same without a key.
	for i := range made {
		all.Go(func() {
			got, err := w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{{Log: "time", ID: item.ID, Day: "2027-01-02", Values: n.Values}}, false)
			if assert.NoError(t, err) {
				made[i] = len(got.Entries)
			}
		})
	}
	all.Wait()
	assert.Equal(t, 7, search(t, w, logtest.Mia, worklog.Filter{}, worklog.Part{}).Total)
}

// TestTwoConnectionsWriteOneKeyRealDB (#3712): the database keeps the second out
// whatever the replica checked before.
func TestTwoConnectionsWriteOneKeyRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	put := `INSERT INTO project_log_entries (id, log_id, item_kind, item_id, person, day, import_key) VALUES ($1, $2, 'project', $3, 'mia@example.com', '2027-01-01', 'k')`
	one, err := w.DB.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = one.ExecContext(ctx, put, "ent_a", l.ID, logtest.Website)
	require.NoError(t, err)
	second := make(chan error, 1)
	go func() {
		_, err := w.DB.ExecContext(ctx, put, "ent_b", l.ID, logtest.Website)
		second <- err
	}()
	require.NoError(t, one.Commit())
	var no *pq.Error
	require.ErrorAs(t, <-second, &no)
	assert.Equal(t, pq.ErrorCode("23505"), no.Code)
}

// TestAChangeKeepsWhatWasThereRealDB (#3712).
func TestAChangeKeepsWhatWasThereRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	item, other := w.Item(logtest.Website, "", "Build the page"), w.Item(logtest.Shop, "", "Stock the shop")
	e := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Note: "Morning", Values: logtest.Values(`{"hours":"1h","kind":"build"}`)})
	_, err := w.Logs.Update(ctx, logtest.Noor, e.ID, worklog.Patch{Note: ptr("mine")})
	require.ErrorIs(t, err, worklog.ErrNotAllowed)
	_, err = w.Logs.Remove(ctx, logtest.Noor, e.ID)
	require.ErrorIs(t, err, worklog.ErrNotAllowed)

	same, err := w.Logs.Update(ctx, logtest.Mia, e.ID, worklog.Patch{Version: 1, Values: logtest.Values(`{"hours":"60m"}`), Day: ptr("2027-01-20"), Person: ptr("")})
	require.NoError(t, err)
	assert.Equal(t, 1, same.Version, "it holds that already")
	agent := producedby.With(ctx, producedby.Producer{})
	got, err := w.Logs.Update(agent, logtest.Mia, e.ID, worklog.Patch{Version: 1, Values: logtest.Values(`{"hours":"2h","kind":null}`), Note: ptr("Afternoon")})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Version)
	assert.Len(t, got.Values, 1)
	_, err = w.Logs.Update(ctx, logtest.Mia, e.ID, worklog.Patch{Version: 1, Note: ptr("late")})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, []string{"mia@example.com", "1", "2"}, []string{stale.By, stale.Asked, stale.Current})
	_, err = w.Logs.Update(ctx, logtest.Mia, e.ID, worklog.Patch{Version: 7})
	require.ErrorAs(t, err, &stale)

	// A Lead gives it to somebody else, on another item, and sets what only they
	// see.
	got, err = w.Logs.Update(ctx, logtest.Dana, e.ID, worklog.Patch{Person: ptr("noor@example.com"), Day: ptr("2027-01-19"), Kind: ptr("work_item"), ID: ptr(other.ID), Values: logtest.Values(`{"rate":"80 USD"}`)})
	require.NoError(t, err)
	assert.Equal(t, logtest.Shop, got.On.Project.ID)
	for who, want := range map[string][]worklog.Said{
		"dana@example.com": {{Label: "Rate", Text: "80.00 USD"}, {Label: "Day", Text: "2027-01-19"}, {Label: "Person", Text: "noor@example.com"}, {Label: "Recorded on", Text: other.Reference + " Stock the shop"}},
		"vic@example.com":  {{Label: "Day", Text: "2027-01-19"}, {Label: "Person", Text: "noor@example.com"}, {Label: "Recorded on", Text: other.Reference + " Stock the shop"}},
	} {
		list, err := w.Logs.History(ctx, project.Actor{Email: who}, e.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, []worklog.Said{{Label: "Hours", Text: "1h"}, {Label: "Kind", Text: "Build"}, {Label: "Note", Text: "Morning"}}, list[0].Was)
		assert.Equal(t, []worklog.Said{{Label: "Hours", Text: "2h"}, {Label: "Note", Text: "Afternoon"}}, list[0].Now)
		assert.Equal(t, worklog.Person{Email: "mia@example.com", Name: "Mia Chen"}, list[0].By)
		assert.Equal(t, want, list[1].Now)
	}
	// Where the entry was is not said to somebody who cannot open it.
	w.Hidden[logtest.Vic.Email] = []string{logtest.Website}
	list, err := w.Logs.History(ctx, logtest.Vic, e.ID)
	require.NoError(t, err)
	assert.NotContains(t, list[1].Was, worklog.Said{Label: "Recorded on", Text: item.Reference + " Build the page"})
	assert.Len(t, list[1].Was, 2)

	for _, bad := range []worklog.Patch{
		{ID: ptr("kp_none")}, {Day: ptr("x")}, {Note: ptr(strings.Repeat("x", 1001))}, {Values: logtest.Values(`{"hours":""}`)}, {Values: logtest.Values(`{"none":"1"}`)}, {Person: ptr("olu@example.com")},
	} {
		_, err := w.Logs.Update(ctx, logtest.Dana, e.ID, bad)
		require.Error(t, err)
	}
	_, err = w.Logs.Update(ctx, logtest.Noor, e.ID, worklog.Patch{Person: ptr("mia@example.com")})
	require.ErrorIs(t, err, worklog.ErrNotAllowed)

	// The project keeps what happened by reference, and neither value nor note.
	var n int
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_events e WHERE subject_kind = 'log_entry' AND (e::text ILIKE '%afternoon%' OR e::text LIKE '%80%USD%' OR e::text LIKE '%2h%')`).Scan(&n))
	assert.Zero(t, n)
	kept, err := json.Marshal(w.Records)
	require.NoError(t, err)
	assert.NotContains(t, string(kept), "Afternoon")
	assert.NotContains(t, string(kept), "80.00")
}

// TestADeletedEntryComesBackRealDB (#3712).
func TestADeletedEntryComesBackRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	total := func() string {
		on, err := w.Logs.Logged(ctx, logtest.Dana, "work_item", item.ID)
		require.NoError(t, err)
		return texts(on.Logs)["Time"]
	}
	e := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Key: "sheet-1", Note: "Morning", Values: logtest.Values(`{"hours":"1h"}`)})
	_, err := w.Logs.Update(ctx, logtest.Dana, e.ID, worklog.Patch{Values: logtest.Values(`{"hours":"2h","rate":"80 USD"}`)})
	require.NoError(t, err)
	before, err := w.Logs.History(ctx, logtest.Dana, e.ID)
	require.NoError(t, err)

	gone, err := w.Logs.Remove(ctx, logtest.Mia, e.ID)
	require.NoError(t, err)
	assert.Empty(t, total())
	_, err = w.Logs.Remove(ctx, logtest.Mia, e.ID)
	require.ErrorIs(t, err, worklog.ErrNotFound)
	var left int
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM item_attribute_values WHERE item_kind = 'log_entry'`).Scan(&left))
	assert.Zero(t, left)
	require.ErrorIs(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email), undo.ErrNotAllowed)
	w.Caller = logtest.Mia
	require.NoError(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email))
	assert.Equal(t, "Hours 2h, Rate 80.00 USD", total())
	after, err := w.Logs.History(ctx, logtest.Dana, e.ID)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	// Its key was used again, or its item went: it stays deleted.
	gone, err = w.Logs.Remove(ctx, logtest.Mia, e.ID)
	require.NoError(t, err)
	w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Key: "sheet-1", Values: logtest.Values(`{"hours":"1h"}`)})
	require.ErrorIs(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email), undo.ErrChanged)
	e = w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"5h"}`)})
	gone, err = w.Logs.Remove(ctx, logtest.Mia, e.ID)
	require.NoError(t, err)
	_, err = w.DB.ExecContext(ctx, `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = $1`, item.ID)
	require.NoError(t, err)
	require.ErrorIs(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email), undo.ErrChanged)
}

// TestClosedTakesEntriesAndArchivedDoesNotRealDB (#3712).
func TestClosedTakesEntriesAndArchivedDoesNotRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	_, err := w.Work.UpdateItem(ctx, logtest.Dana, item.Reference, "", workitem.ItemChange{State: ptr("closed"), Outcome: ptr("done")})
	require.NoError(t, err)
	hours := logtest.Values(`{"hours":"1h"}`)
	e := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: item.ID, Values: hours})
	_, err = (&workarchive.Service{DB: w.DB, Work: w.Work}).Archive(ctx, logtest.Dana, []string{item.ID}, logtest.Website)
	require.NoError(t, err)
	_, err = w.Logs.Add(ctx, logtest.Dana, []worklog.NewEntry{{Log: "time", ID: item.ID, Values: hours}}, true)
	assert.Contains(t, refusal(t, err).Msg, item.Reference+" is archived")
	_, err = w.Logs.Update(ctx, logtest.Dana, e.ID, worklog.Patch{Note: ptr("x")})
	assert.Contains(t, refusal(t, err).Msg, "is archived")
	_, err = w.Logs.Remove(ctx, logtest.Dana, e.ID)
	require.Error(t, err)
	on, err := w.Logs.Logged(ctx, logtest.Dana, "work_item", item.ID)
	require.NoError(t, err)
	assert.True(t, on.Archived)
	assert.Empty(t, on.Recordable)
	assert.Equal(t, "Hours 1h", texts(on.Logs)["Time"], "what is recorded still counts")
}

// TestALogIsTurnedOnForAProjectRealDB (#3712): the projects below follow, and
// what was recorded stays when it is turned off.
func TestALogIsTurnedOnForAProjectRealDB(t *testing.T) {
	w := logtest.New(t)
	none, err := w.Logs.List(ctx, logtest.Mia)
	require.NoError(t, err)
	assert.Equal(t, []logdef.Log{}, none, "a deployment without logs")
	on, err := w.Logs.Logged(ctx, logtest.Mia, "project", logtest.Website)
	require.NoError(t, err)
	assert.Empty(t, on.Logs)
	assert.Empty(t, on.Recordable)

	w.Define(logdef.Input{Label: "Mileage", Fields: []logdef.Field{logtest.Field("Distance", attribute.TypeNumber), logtest.ForLeads(logtest.Field("Rate", attribute.TypeMoney))}})
	list, err := w.Logs.List(ctx, logtest.Mia)
	require.NoError(t, err)
	assert.Empty(t, list, "it is on nowhere")
	miles := logtest.Values(`{"distance":"7.5"}`)
	_, err = w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{{Log: "mileage", ID: logtest.Shop, Values: miles}}, false)
	assert.Equal(t, "Mileage is not turned on for this project", refusal(t, err).Msg)

	_, err = w.Logs.Turn(ctx, logtest.Mia, logtest.Website, "mileage", true)
	require.ErrorIs(t, err, worklog.ErrNotAllowed)
	_, err = w.Logs.Turn(ctx, logtest.Olu, logtest.Website, "mileage", true)
	require.ErrorIs(t, err, worklog.ErrNotFound)
	_, err = w.Logs.Turn(ctx, logtest.Dana, logtest.Website, "none", true)
	require.Error(t, err)
	got, err := w.Logs.Turn(ctx, logtest.Dana, logtest.Website, "mileage", true)
	require.NoError(t, err)
	assert.True(t, got[0].IsOn)
	w.Add(logtest.Mia, worklog.NewEntry{Log: "mileage", ID: logtest.Shop, Values: miles})
	w.Add(logtest.Mia, worklog.NewEntry{Log: "mileage", ID: logtest.Shop, Values: miles})
	list, err = w.Logs.List(ctx, logtest.Mia)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.ElementsMatch(t, []string{logtest.Website, logtest.Shop}, list[0].Projects)
	assert.Len(t, list[0].Fields, 1)
	list, err = w.Logs.List(ctx, logtest.Dana)
	require.NoError(t, err)
	assert.Len(t, list[0].Fields, 2)
	list, err = w.Logs.List(ctx, logtest.Olu)
	require.NoError(t, err)
	assert.Empty(t, list)

	_, err = w.Logs.Turn(ctx, logtest.Dana, logtest.Website, "mileage", false)
	require.NoError(t, err)
	on, err = w.Logs.Logged(ctx, logtest.Mia, "project", logtest.Website)
	require.NoError(t, err)
	assert.Equal(t, "Distance 15", texts(on.Logs)["Mileage"])
	assert.Empty(t, on.Recordable)
	list, err = w.Logs.List(ctx, logtest.Mia)
	require.NoError(t, err)
	assert.Len(t, list, 1, "it has entries to report on")
	shown, err := w.Logs.InProject(ctx, logtest.Vic, logtest.Shop)
	require.NoError(t, err)
	assert.Equal(t, []worklog.ProjectLog{{Log: "mileage", Label: "Mileage", On: logtest.Everything}}, shown)
	_, err = w.Logs.InProject(ctx, logtest.Olu, logtest.Shop)
	require.ErrorIs(t, err, worklog.ErrNotFound)
}

// TestEntriesGoWithWhatTheyAreOnRealDB (#3712).
func TestEntriesGoWithWhatTheyAreOnRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	epic := w.Epic(logtest.Website, "Launch")
	item := w.Item(logtest.Website, epic.Reference, "Build the page")
	kept := w.Add(logtest.Olu, worklog.NewEntry{Log: "time", ID: logtest.Harbor, Values: logtest.Values(`{"hours":"1h"}`)})
	for _, id := range []string{epic.ID, item.ID, logtest.Website} {
		w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: id, Values: logtest.Values(`{"hours":"1h"}`)})
	}
	_, err := w.DB.ExecContext(ctx, `UPDATE projects SET parent_id = NULL WHERE id = $1`, logtest.Shop)
	require.NoError(t, err)
	require.NoError(t, w.Projects.Delete(ctx, logtest.Dana, logtest.Website))
	var ids []string
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT array_agg(id) FROM project_log_entries`).Scan((*pq.StringArray)(&ids)))
	assert.Equal(t, []string{kept.ID}, ids)
	var values int
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM item_attribute_values WHERE item_kind = 'log_entry'`).Scan(&values))
	assert.Equal(t, 1, values)
}

// TestAMoveTellsNothingForLeadsRealDB (#3712): a Member who leads another
// project cannot take their entry there to read what only the Leads of this one
// read, nor what a field that is gone held. A Lead moves it.
func TestAMoveTellsNothingForLeadsRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	_, err := w.Projects.SetMember(ctx, logtest.Olu, logtest.Harbor, project.MemberInput{Email: logtest.Mia.Email, Role: project.RoleLead}, nil)
	require.NoError(t, err)
	made := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: logtest.Website, Values: logtest.Values(`{"hours":"1h"}`)})
	_, err = w.Logs.Update(ctx, logtest.Dana, made.ID, worklog.Patch{Values: logtest.Values(`{"rate":"85 USD"}`)})
	require.NoError(t, err)

	_, err = w.Logs.Update(ctx, logtest.Mia, made.ID, worklog.Patch{ID: ptr(logtest.Harbor)})
	require.ErrorIs(t, err, worklog.ErrNotAllowed)
	assert.NotContains(t, err.Error(), "ate ", "the refusal does not name the field")
	item := w.Item(logtest.Website, "", "Hang the signs")
	_, err = w.Logs.Update(ctx, logtest.Mia, made.ID, worklog.Patch{ID: ptr(item.ID)})
	require.NoError(t, err, "in the same project it moves")

	moved, err := w.Logs.Update(ctx, logtest.Admin, made.ID, worklog.Patch{ID: ptr(logtest.Harbor)})
	require.NoError(t, err)
	assert.Equal(t, logtest.Harbor, moved.On.Project.ID)

	// A logbook that never had anything for Leads only: the entry is its person's to move.
	w.Define(logdef.Input{Label: "Visits", EveryProject: true, Fields: []logdef.Field{logtest.Field("Shops", attribute.TypeWhole)}})
	free := w.Add(logtest.Mia, worklog.NewEntry{Log: "visits", ID: logtest.Website, Values: logtest.Values(`{"shops":2}`)})
	_, err = w.Logs.Update(ctx, logtest.Mia, free.ID, worklog.Patch{ID: ptr(logtest.Harbor)})
	require.NoError(t, err)

	// One whose history has such a value, though no field of the logbook is for Leads now.
	free = w.Add(logtest.Mia, worklog.NewEntry{Log: "visits", ID: logtest.Website, Values: logtest.Values(`{"shops":3}`)})
	_, err = w.DB.ExecContext(ctx, `INSERT INTO project_log_entry_versions (entry_id, version, held, changed_by, by_agent)
		VALUES ($1, 0, '{"day":"2027-01-20","person":"mia@example.com","on":"prj_website","values":[{"field":"gone","label":"Rate","text":"85 USD","leads":true}]}', 'dana@example.com', false)`, free.ID)
	require.NoError(t, err)
	_, err = w.Logs.Update(ctx, logtest.Mia, free.ID, worklog.Patch{ID: ptr(logtest.Harbor)})
	require.ErrorIs(t, err, worklog.ErrNotAllowed)
}
