//go:build integration

package worklog_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/closeddays"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// hour is an entry of one hour on a project, epic or work item.
func hour(kind, id, day string) worklog.NewEntry {
	return worklog.NewEntry{Log: "time", Kind: kind, ID: id, Day: day, Values: logtest.Values(`{"hours": "1h"}`)}
}

// shut closes Time on a project up to a day, with the number of entries it
// covers.
func shut(t *testing.T, w *logtest.World, in, day string) {
	t.Helper()
	held, err := w.Logs.Closing(ctx, logtest.Admin, in, "time", day)
	require.NoError(t, err)
	_, err = w.Logs.Close(ctx, logtest.Dana, in, "time", worklog.Close{UpTo: day, Expected: &held.Entries})
	require.NoError(t, err)
}

func upTo(t *testing.T, w *logtest.World, in string) string {
	t.Helper()
	list, err := w.Logs.InProject(ctx, logtest.Admin, in)
	require.NoError(t, err)
	if list[0].Closed == nil {
		return ""
	}
	return list[0].Closed.UpTo
}

const sayShut = "Time is closed up to January 15, 2027 by dana@example.com. " +
	"An entry of a closed day cannot be added, changed, deleted or restored until a Lead opens the days again"

// TestNobodyTouchesAnEntryOfAClosedDayRealDB (#3737): the last closed day is
// closed too, for the Lead and an administrator as for a Member, on the project,
// its epics, its work items and its sub-projects.
func TestNobodyTouchesAnEntryOfAClosedDayRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	epic := w.Epic(logtest.Website, "Launch")
	it := w.Item(logtest.Website, epic.ID, "Load the hours")
	below := w.Item(logtest.Shop, "", "Order the tills")
	was := w.Add(logtest.Mia, hour("work_item", it.ID, "2027-01-15"))
	keyed := hour("work_item", it.ID, "2027-01-14")
	keyed.Key = "sheet-1"
	first := w.Add(logtest.Mia, keyed)
	open := w.Add(logtest.Mia, hour("work_item", it.ID, "2027-01-16"))
	shut(t, w, logtest.Website, "2027-01-15")

	for _, who := range []project.Actor{logtest.Mia, logtest.Dana, logtest.Admin} {
		for kind, id := range map[string]string{"project": logtest.Website, "epic": epic.ID, "work_item": it.ID} {
			_, err := w.Logs.Add(ctx, who, []worklog.NewEntry{hour(kind, id, "2027-01-16"), hour(kind, id, "2027-01-15")}, true)
			no := refusal(t, err)
			assert.Equal(t, sayShut, no.Msg)
			assert.Equal(t, 1, no.Entry, "the refusal says which of the entries sent it is about")
		}
		_, err := w.Logs.Add(ctx, who, []worklog.NewEntry{hour("work_item", below.ID, "2027-01-02")}, true)
		assert.Equal(t, sayShut, refusal(t, err).Msg)
		for name, in := range map[string]worklog.Patch{
			"a note": {Note: ptr("later")}, "to an open day": {Day: ptr("2027-01-18")}, "a value": {Values: logtest.Values(`{"hours": "2h"}`)},
			"to another item": {ID: ptr(below.ID)},
		} {
			_, err := w.Logs.Update(ctx, who, was.ID, in)
			assert.Equal(t, sayShut, refusal(t, err).Msg, name)
		}
		_, err = w.Logs.Update(ctx, who, open.ID, worklog.Patch{Day: ptr("2027-01-15")})
		assert.Equal(t, sayShut, refusal(t, err).Msg, "an entry of an open day is not moved into a closed one")
		_, err = w.Logs.Remove(ctx, who, was.ID)
		assert.Equal(t, sayShut, refusal(t, err).Msg)
	}
	n := 0
	require.NoError(t, w.DB.QueryRow(`SELECT COUNT(*) FROM project_log_entries`).Scan(&n))
	assert.Equal(t, 3, n, "none of the refused requests recorded any of its entries")

	page, err := w.Logs.Find(ctx, logtest.Mia, worklog.Wanted{Kind: "work_item", ID: it.ID}, worklog.Part{})
	require.NoError(t, err)
	assert.Equal(t, []bool{false, true, true}, []bool{page.Entries[0].Closed, page.Entries[1].Closed, page.Entries[2].Closed})
	assert.Equal(t, []bool{true, false, false}, []bool{page.Entries[0].CanChange, page.Entries[1].CanChange, page.Entries[2].CanChange})

	// The same import again is answered as it was, and records nothing.
	again, err := w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{keyed, hour("work_item", it.ID, "2027-01-15")}, false)
	require.NoError(t, err)
	assert.Empty(t, again.Entries)
	require.Len(t, again.Existing, 2)
	assert.ElementsMatch(t, []string{first.ID, was.ID}, []string{again.Existing[0].ID, again.Existing[1].ID})

	// The days after it are open, and all of them once a Lead says so.
	w.Add(logtest.Mia, hour("work_item", it.ID, "2027-01-17"))
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)
	_, err = w.Logs.Remove(ctx, logtest.Mia, was.ID)
	require.NoError(t, err)
}

// TestADeletedEntryOfAClosedDayComesBackOnceItIsOpenRealDB (#3737).
func TestADeletedEntryOfAClosedDayComesBackOnceItIsOpenRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	was := w.Add(logtest.Mia, hour("project", logtest.Website, "2027-01-15"))
	gone, err := w.Logs.Remove(ctx, logtest.Mia, was.ID)
	require.NoError(t, err)
	shut(t, w, logtest.Website, "2027-01-15")
	w.Caller = logtest.Mia
	mux := http.NewServeMux()
	w.Steps.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return logtest.Mia.Email }})
	answer := httptest.NewRecorder()
	mux.ServeHTTP(answer, httptest.NewRequest(http.MethodPost, strings.Replace(undo.Path, "{id}", gone.Undo.ID, 1), http.NoBody))
	assert.Equal(t, http.StatusConflict, answer.Code)
	assert.Contains(t, answer.Body.String(), sayShut, "the undo says why, in the words of the refusal")
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)
	require.NoError(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email), "the undo waits for the day to be open")
}

// TestALeadClosesAndOpensRealDB (#3737): who may, what it says before, what is
// kept of it, and the days that can be closed.
func TestALeadClosesAndOpensRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	paid := hour("project", logtest.Website, "2027-01-10")
	paid.Values = logtest.Values(`{"hours": "2h 15m", "rate": {"amount": 80, "currency": "USD"}}`)
	w.Add(logtest.Dana, paid)
	w.Add(logtest.Dana, hour("project", logtest.Shop, "2027-01-15"))
	w.Add(logtest.Dana, hour("project", logtest.Website, "2027-01-16"))

	for _, who := range []project.Actor{logtest.Mia, logtest.Vic} {
		_, err := w.Logs.Closing(ctx, who, logtest.Website, "time", "2027-01-15")
		require.ErrorIs(t, err, worklog.ErrNotAllowed)
		_, err = w.Logs.Close(ctx, who, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(2)})
		require.ErrorIs(t, err, worklog.ErrNotAllowed)
		_, err = w.Logs.Open(ctx, who, logtest.Website, "time")
		require.ErrorIs(t, err, worklog.ErrNotAllowed)
	}
	_, err := w.Logs.Close(ctx, logtest.Olu, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(2)})
	require.ErrorIs(t, err, worklog.ErrNotFound)

	held, err := w.Logs.Closing(ctx, logtest.Dana, logtest.Website, "time", "2027-01-15")
	require.NoError(t, err)
	assert.Equal(t, 2, held.Entries)
	assert.Equal(t, []string{"3h 15m", "80.00 USD"}, []string{held.Totals[0].Text, held.Totals[1].Text})
	assert.False(t, held.More)

	for name, in := range map[string]worklog.Close{
		"no day": {Expected: ptr(2)}, "not a day": {UpTo: "January", Expected: ptr(2)}, "a day to come": {UpTo: "2027-01-22", Expected: ptr(3)}, "no number": {UpTo: "2027-01-15"},
	} {
		_, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", in)
		assert.NotEmpty(t, refusal(t, err).Msg, name)
	}
	_, err = w.Logs.Close(ctx, logtest.Dana, logtest.Website, "times", worklog.Close{UpTo: "2027-01-15", Expected: ptr(2)})
	assert.Equal(t, "there is no logbook by that name", refusal(t, err).Msg)
	_, err = w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(1)})
	var recounted *worklog.RecountedError
	require.ErrorAs(t, err, &recounted)
	assert.Equal(t, 2, recounted.Entries)
	assert.Empty(t, upTo(t, w, logtest.Website))

	w.Records = nil
	list, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(2)})
	require.NoError(t, err)
	assert.Equal(t, "2027-01-15", list[0].Closed.UpTo)
	assert.Equal(t, "dana@example.com", list[0].Closed.By.Email)
	_, err = w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(2)})
	require.NoError(t, err, "the same close again changes nothing")
	assert.Equal(t, []map[string]any{{"did": "close_log", "project": logtest.Website, "log": "time", "up_to": "2027-01-15"}}, w.Records)

	on, err := w.Logs.Logged(ctx, logtest.Vic, "project", logtest.Shop)
	require.NoError(t, err)
	assert.Equal(t, "2027-01-15", on.Closed["time"].UpTo, "everybody who opens the project sees it, on a sub-project too")

	// What the project above closed, its own Lead opens there.
	for _, day := range []string{"2027-01-15", "2027-01-10"} {
		_, err = w.Logs.Close(ctx, logtest.Dana, logtest.Shop, "time", worklog.Close{UpTo: day, Expected: ptr(1)})
		assert.Equal(t, "Time is closed up to January 15, 2027 by dana@example.com already, with a project above this one", refusal(t, err).Msg)
	}
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Shop, "time")
	assert.Equal(t, "Time is closed up to January 15, 2027 by dana@example.com, with a project above this one: a Lead of that project opens it", refusal(t, err).Msg)

	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err, "there is nothing left to open")
	assert.Empty(t, upTo(t, w, logtest.Shop))
	type kept struct{ action, by, subject, from, to string }
	events := []kept{}
	rows, err := w.DB.Query(`SELECT action, actor, subject_kind || '/' || subject_id, from_value, to_value FROM project_events
		WHERE project_id = $1 AND action IN ($2, $3) ORDER BY id`, logtest.Website, projectevent.LogClosed, projectevent.LogOpened)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var k kept
		require.NoError(t, rows.Scan(&k.action, &k.by, &k.subject, &k.from, &k.to))
		events = append(events, k)
	}
	require.NoError(t, rows.Err())
	of := "attribute_group/" + l.ID
	assert.Equal(t, []kept{{"log_closed", "dana@example.com", of, "", "2027-01-15"}, {"log_opened", "dana@example.com", of, "2027-01-15", ""}}, events)
}

// TestACloseSaysOnlyThatThereAreMoreRealDB (#3737): a sub-project the Lead does
// not open is closed as well, and nothing of it is told, not by a figure and
// not when a number changes.
func TestACloseSaysOnlyThatThereAreMoreRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	w.Add(logtest.Dana, hour("project", logtest.Website, "2027-01-10"))
	w.Hidden[logtest.Dana.Email] = []string{logtest.Shop}
	held, err := w.Logs.Closing(ctx, logtest.Dana, logtest.Website, "time", "2027-01-15")
	require.NoError(t, err)
	assert.False(t, held.More, "a sub-project without entries is not mentioned")
	w.Add(logtest.Admin, hour("project", logtest.Shop, "2027-01-11"))
	w.Add(logtest.Admin, hour("project", logtest.Shop, "2027-01-12"))
	held, err = w.Logs.Closing(ctx, logtest.Dana, logtest.Website, "time", "2027-01-15")
	require.NoError(t, err)
	raw, err := json.Marshal(held)
	require.NoError(t, err)
	assert.JSONEq(t, `{"entries": 1, "totals": [{"field": "hours", "label": "Hours", "type": "duration", "text": "1h", "value": 60}], "more": true}`, string(raw))
	_, err = w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: ptr(1)})
	require.NoError(t, err)
	_, err = w.Logs.Add(ctx, logtest.Admin, []worklog.NewEntry{hour("project", logtest.Shop, "2027-01-11")}, true)
	assert.Equal(t, sayShut, refusal(t, err).Msg)
}

// TestAnEntryAndACloseAtOnceRealDB (#3737): the entry is in what the close
// confirmed, or it is refused.
func TestAnEntryAndACloseAtOnceRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	w.Add(logtest.Mia, hour("project", logtest.Website, "2027-01-10"))
	hold := `SELECT pg_advisory_xact_lock(hashtextextended('log_closed:` + l.ID + `', 0))`
	add := func() error {
		_, err := w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{hour("project", logtest.Website, "2027-01-10")}, true)
		return err
	}
	seen := 1
	shutNow := func() error {
		_, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: &seen})
		return err
	}
	errs := testdb.AtOnce(t, w.DB, hold, add, shutNow)
	require.NoError(t, errs[0])
	var recounted *worklog.RecountedError
	require.ErrorAs(t, errs[1], &recounted)
	assert.Equal(t, 2, recounted.Entries)

	seen = 2
	errs = testdb.AtOnce(t, w.DB, hold, shutNow, add)
	require.NoError(t, errs[0])
	assert.Equal(t, sayShut, refusal(t, errs[1]).Msg)
	_, err := w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)

	// A change and a delete wait for it alike.
	late := w.Add(logtest.Mia, hour("project", logtest.Website, "2027-01-18"))
	first := w.Add(logtest.Mia, hour("project", logtest.Website, "2027-01-12"))
	seen = 3
	errs = testdb.AtOnce(t, w.DB, hold, shutNow, func() error {
		_, err := w.Logs.Update(ctx, logtest.Mia, late.ID, worklog.Patch{Day: ptr("2027-01-12")})
		return err
	})
	require.NoError(t, errs[0])
	assert.Equal(t, sayShut, refusal(t, errs[1]).Msg)
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)
	errs = testdb.AtOnce(t, w.DB, hold, shutNow, func() error { _, err := w.Logs.Remove(ctx, logtest.Mia, first.ID); return err })
	require.NoError(t, errs[0])
	assert.Equal(t, sayShut, refusal(t, errs[1]).Msg)
}

// TestAnEntryIsDeletedAsItWasReadRealDB (#3737): an entry that somebody puts on
// another day, which is then closed, while it is being deleted stays: the day that
// was found open is not its day any more.
func TestAnEntryIsDeletedAsItWasReadRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	e := w.Add(logtest.Mia, hour("project", logtest.Website, "2027-01-18"))
	err := testdb.Meanwhile(t, w.DB, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE project_log_entries SET day = '2027-01-12', version = version + 1 WHERE id = $1`, e.ID); err != nil {
			return err
		}
		return closeddays.Set(ctx, tx, logtest.Website, l.ID, closeddays.Close{UpTo: "2027-01-15", By: logtest.Dana.Email})
	}, func() error { _, err := w.Logs.Remove(ctx, logtest.Mia, e.ID); return err })
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, []string{"1", "2"}, []string{stale.Asked, stale.Current})
	_, err = w.Logs.Remove(ctx, logtest.Mia, e.ID)
	assert.Equal(t, sayShut, refusal(t, err).Msg, "it is there, on a closed day")
}

// TestClosedDaysStayClosedInAProjectThatMovesRealDB (#3737): a sub-project takes
// the closed days of where it was along, keeps the later ones of its own or of
// its new place, and its own Lead opens them.
func TestClosedDaysStayClosedInAProjectThatMovesRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	it := w.Item(logtest.Shop, "", "Order the tills")
	was := w.Add(logtest.Dana, hour("work_item", it.ID, "2027-01-11"))
	shut(t, w, logtest.Website, "2027-01-15")
	move := func(parent string) error {
		_, err := w.Projects.Update(ctx, logtest.Admin, logtest.Shop, project.Patch{Parent: &parent})
		return err
	}
	require.NoError(t, move(logtest.Harbor))
	assert.Equal(t, "2027-01-15", upTo(t, w, logtest.Shop))
	_, err := w.Logs.Update(ctx, logtest.Dana, was.ID, worklog.Patch{Note: ptr("later")})
	assert.Equal(t, sayShut, refusal(t, err).Msg)
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Shop, "time")
	require.NoError(t, err, "what it took along is its own")

	require.NoError(t, move(logtest.Website))
	assert.Equal(t, "2027-01-15", upTo(t, w, logtest.Shop))
	require.NoError(t, move(""))
	assert.Equal(t, "2027-01-15", upTo(t, w, logtest.Shop), "a project that leaves for none keeps them too")

	// Its new place closes later days: those count, and its own stay behind them.
	require.NoError(t, move(logtest.Website))
	shut(t, w, logtest.Website, "2027-01-18")
	require.NoError(t, move(""))
	assert.Equal(t, "2027-01-18", upTo(t, w, logtest.Shop))

	// A close of the project above and the move, at once.
	hold := `SELECT pg_advisory_xact_lock(hashtextextended('project_tree', 0))`
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Shop, "time")
	require.NoError(t, err)
	_, err = w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
	require.NoError(t, err)
	require.NoError(t, move(logtest.Website))
	errs := testdb.AtOnce(t, w.DB, hold, func() error {
		_, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, l.Key, worklog.Close{UpTo: "2027-01-15", Expected: ptr(1)})
		return err
	}, func() error { return move("") })
	require.Equal(t, [2]error{}, errs)
	assert.Equal(t, "2027-01-15", upTo(t, w, logtest.Shop), "the entry the close confirmed is closed where it went")
}

// TestAnEntryWaitsOnlyForACloseOfItsOwnLogRealDB: closing one logbook closes no
// other, and a logbook that is deleted takes what was closed along.
func TestAnEntryWaitsOnlyForACloseOfItsOwnLogRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	w.Define(logdef.Input{Label: "Visits", EveryProject: true, Fields: []logdef.Field{logtest.Field("Guests", attribute.TypeNumber)}})
	shut(t, w, logtest.Website, "2027-01-15")
	w.Add(logtest.Mia, worklog.NewEntry{Log: "visits", ID: logtest.Website, Day: "2027-01-15", Values: logtest.Values(`{"guests": 4}`)})
	require.NoError(t, w.Defs.Delete(ctx, attribute.Who(logtest.Admin), "time"))
	n := 0
	require.NoError(t, w.DB.QueryRow(`SELECT COUNT(*) FROM project_log_closed`).Scan(&n))
	assert.Zero(t, n)
}
