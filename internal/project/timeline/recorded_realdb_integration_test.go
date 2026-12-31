//go:build integration

package timeline

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

const rate = "7319" // what an hour is paid, for Leads only

// logged is a project and its sub-project with a sign-off, two hours of work and
// a mood recorded.
func logged(t *testing.T) (*logtest.World, *Service, map[string]string) {
	t.Helper()
	w := logtest.New(t)
	s := &Service{Projects: w.Projects, Histories: shared{}, DB: w.DB, Logs: w.Logs}
	w.Time()
	w.Define(logdef.Input{Label: "Sign-off", EveryProject: true, Fields: []logdef.Field{logtest.Field("Approved", attribute.TypeYesNo), logtest.Field("By whom", attribute.TypePerson), logtest.Field("Until", attribute.TypeDate)}})
	w.Define(logdef.Input{Label: "Mood", EveryProject: true, Fields: []logdef.Field{logtest.Field("Mood", attribute.TypeText)}})
	item, sub := w.Item(logtest.Website, "", "Booking form"), w.Item(logtest.Shop, "", "Order the tills")
	ids := map[string]string{"item": item.ID, "sub": sub.ID}
	add := func(name, log, kind, on, note, values string) {
		ids[name] = w.Add(logtest.Dana, worklog.NewEntry{Log: log, Kind: kind, ID: on, Note: note, Values: logtest.Values(values)}).ID
	}
	add("sign", "sign-off", attribute.KindWorkItem, item.ID, "Read it twice.", `{"approved": true, "by-whom": "mia@example.com", "until": "2027-02-01"}`)
	add("time", "time", attribute.KindWorkItem, sub.ID, "", `{"hours": "2h", "kind": "build", "rate": {"amount": `+rate+`, "currency": "USD"}}`)
	add("mood", "mood", attribute.KindProject, logtest.Website, "", `{"mood": "Good"}`)
	return w, s, ids
}

var onlyEntries = Ask{What: []string{"work:log_add", "work:log_change", "work:log_remove"}, IncludeSubProjects: true, Project: logtest.Website}

func entriesOf(t *testing.T, s *Service, who project.Actor, a Ask) []string {
	t.Helper()
	got, err := s.Lines(context.Background(), who, a)
	require.NoError(t, err)
	return sentences(got)
}

// TestAnEntrySaysWhatItHoldsRealDB (#3735, #3736): each value after the name of
// its field, a field without a value left out, and a field called what its
// logbook is called not named twice. The hours of the sub-project are there for
// whoever opens it, and what they are paid for its Leads alone.
func TestAnEntrySaysWhatItHoldsRealDB(t *testing.T) {
	_, s, _ := logged(t)
	assert.Equal(t, []string{
		"recorded Mood on the project: Good",
		"recorded Time on SHO-2 Order the tills: Hours 2h, Kind Build, Rate 7319.00 USD",
		"recorded Sign-off on WEB-2 Booking form: Approved Yes, By whom  mia@example.com, Until February 1 2027-02-01",
	}, entriesOf(t, s, logtest.Dana, onlyEntries))
	page, err := s.List(context.Background(), logtest.Dana, Query{Project: logtest.Website, Actions: []string{"log_entry_added"}})
	require.NoError(t, err)
	assert.Equal(t, "Recorded Sign-off on WEB-2 Booking form: Approved Yes, By whom mia@example.com, Until 2027-02-01", page.Entries[1].Summary)
	assert.Equal(t, "Read it twice.", page.Entries[1].Note)

	for _, who := range []project.Actor{logtest.Mia, logtest.Vic} {
		assert.Contains(t, entriesOf(t, s, who, onlyEntries), "recorded Time on SHO-2 Order the tills: Hours 2h, Kind Build", who.Email)
		read := onlyEntries
		read.Text = rate
		assert.Empty(t, entriesOf(t, s, who, read), "a search does not find what they may not read")
	}
	find := onlyEntries
	find.Text = rate
	assert.Len(t, entriesOf(t, s, logtest.Dana, find), 1)
	find.Text = "approved twice"
	assert.Len(t, entriesOf(t, s, logtest.Vic, find), 1, "a value and a word of the note")
}

// TestALeadOfTheSubProjectAloneRealDB: a role is that of the entry's own
// project, not of the one whose timeline is read.
func TestALeadOfTheSubProjectAloneRealDB(t *testing.T) {
	w, s, _ := logged(t)
	_, err := w.Projects.SetMember(context.Background(), logtest.Dana, logtest.Shop, project.MemberInput{Email: logtest.Mia.Email, Role: project.RoleLead}, nil)
	require.NoError(t, err)
	assert.Contains(t, entriesOf(t, s, logtest.Mia, onlyEntries), "recorded Time on SHO-2 Order the tills: Hours 2h, Kind Build, Rate 7319.00 USD")
	w.Hidden[logtest.Vic.Email] = []string{logtest.Shop}
	assert.Contains(t, entriesOf(t, s, logtest.Vic, onlyEntries), "recorded Time on SHO-2 Order the tills", "the logbook's own list decides what is read of an entry")
}

// TestALineSaysWhatAnEntryHoldsNowRealDB: a change says the values of now, a
// deleted entry says none, and one that was moved to another item says none on
// the lines of the item it left.
func TestALineSaysWhatAnEntryHoldsNowRealDB(t *testing.T) {
	w, s, ids := logged(t)
	ctx := context.Background()
	change := func(id string, in worklog.Patch) {
		_, err := w.Logs.Update(ctx, logtest.Dana, id, in)
		require.NoError(t, err)
	}
	change(ids["mood"], worklog.Patch{Values: logtest.Values(`{"mood": "Tired"}`)})
	assert.Equal(t, []string{"changed Mood on the project: Tired", "recorded Mood on the project: Tired"}, entriesOf(t, s, logtest.Dana, onlyEntries)[:2])

	other := w.Item(logtest.Website, "", "Opening hours")
	kind := attribute.KindWorkItem
	change(ids["sign"], worklog.Patch{Kind: &kind, ID: &other.ID})
	assert.Equal(t, []string{
		"recorded Sign-off on WEB-3 Opening hours: Approved Yes, By whom  mia@example.com, Until February 1 2027-02-01", "deleted an entry from Sign-off on WEB-2 Booking form",
	}, entriesOf(t, s, logtest.Dana, onlyEntries)[:2])
	assert.Contains(t, entriesOf(t, s, logtest.Dana, onlyEntries), "recorded Sign-off on WEB-2 Booking form")

	_, err := w.Logs.Remove(ctx, logtest.Dana, ids["time"])
	require.NoError(t, err)
	got := entriesOf(t, s, logtest.Dana, onlyEntries)
	assert.Contains(t, got, "deleted an entry from Time on SHO-2 Order the tills")
	assert.Contains(t, got, "recorded Time on SHO-2 Order the tills")
	gone := onlyEntries
	gone.Text = rate
	assert.Empty(t, entriesOf(t, s, logtest.Dana, gone))
}
