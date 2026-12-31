//go:build integration

package worklog_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// kept is everything a change of an entry or a logbook writes.
func kept(t *testing.T, w *logtest.World) func() string {
	return func() string {
		var out string
		require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT jsonb_build_object(
			'entries', (SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM project_log_entries e),
			'values', (SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM item_attribute_values v WHERE item_kind = 'log_entry'),
			'versions', (SELECT jsonb_agg(to_jsonb(h) ORDER BY entry_id, version) FROM project_log_entry_versions h),
			'events', (SELECT COUNT(*) FROM project_events), 'logs', (SELECT jsonb_agg(to_jsonb(l) ORDER BY group_id) FROM project_logs l),
			'fields', (SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM attributes a), 'switches', (SELECT COUNT(*) FROM project_attribute_groups),
			'changes', (SELECT COUNT(*) FROM config_changelog), 'steps', (SELECT COUNT(*) FROM undo_steps))::text`).Scan(&out))
		return out
	}
}

// TestAChangeThatStopsLeavesNothingBehindRealDB: whichever statement of a change
// fails, the entries, their values and history, the logbooks and the project's
// history are as they were.
func TestAChangeThatStopsLeavesNothingBehindRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Planning", attribute.Attribute{Label: "Hours budget", Type: attribute.TypeDuration})
	l := w.Time()
	connect(t, w, l, "hours", "planning.hours-budget")
	some := w.Define(logdef.Input{Label: "Travel", Fields: []logdef.Field{logtest.Field("Distance", attribute.TypeNumber)}})
	it, other := w.Item(logtest.Website, "", "Write the text"), w.Item(logtest.Website, "", "Build the page")
	w.Caller = logtest.Mia
	state := kept(t, w)

	var made *worklog.Added
	w.Stops.EachStatement(t, state, func() (err error) {
		made, err = w.Logs.Add(ctx, logtest.Mia, []worklog.NewEntry{
			{Log: "time", ID: it.ID, Values: logtest.Values(`{"hours":"1h","kind":"build"}`), Key: "row-1"},
			{Log: "time", ID: it.ID, Values: logtest.Values(`{"hours":"2h"}`)},
		}, false)
		return err
	})
	list, err := w.Logs.Search(ctx, reads(t, w, logtest.Mia), worklog.Filter{}, worklog.Part{})
	require.NoError(t, err)
	require.Equal(t, 2, list.Total)
	id := list.Entries[0].ID
	if made != nil && len(made.Entries) > 0 {
		id = made.Entries[0].ID
	}
	version := list.Entries[0].Version
	w.Stops.EachStatement(t, state, func() error {
		_, err := w.Logs.Update(ctx, logtest.Mia, id, worklog.Patch{ID: &other.ID, Values: map[string]json.RawMessage{"hours": json.RawMessage(`"3h"`)}, Version: version})
		return err
	})
	var gone *worklog.Removed
	w.Stops.EachStatement(t, state, func() (err error) {
		gone, err = w.Logs.Remove(ctx, logtest.Mia, id)
		return err
	})
	w.Stops.EachStatement(t, state, func() error { return undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email) })
	w.Stops.EachStatement(t, state, func() error {
		_, err := w.Logs.Turn(ctx, logtest.Dana, logtest.Website, some.Key, true)
		return err
	})
	w.Stops.EachStatement(t, state, func() error {
		_, err := w.Defs.Save(ctx, attribute.Who(logtest.Admin), some.Key, logdef.Input{
			Label: "Trips", On: some.On, Fields: []logdef.Field{{Attribute: some.Fields[0]}, logtest.Field("Vehicle", attribute.TypeText)},
		}, true)
		return err
	})
	w.Stops.EachStatement(t, state, func() error { return w.Defs.Delete(ctx, attribute.Who(logtest.Admin), some.Key) })
}

func reads(t *testing.T, w *logtest.World, who project.Actor) *worklog.Reader {
	t.Helper()
	r, err := w.Logs.Read(ctx, who)
	require.NoError(t, err)
	return r
}

// TestAReadThatStopsSaysSoRealDB: a figure or a list that could not be read is
// an error, never a smaller one.
func TestAReadThatStopsSaysSoRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Planning", attribute.Attribute{Label: "Hours budget", Type: attribute.TypeDuration})
	connect(t, w, w.Time(), "hours", "planning.hours-budget")
	epic := w.Epic(logtest.Website, "Launch")
	it := w.Item(logtest.Website, epic.Reference, "Write the text")
	w.Set("epic", epic.ID, `{"planning":{"hours-budget":"4h"}}`)
	made := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: it.ID, Values: logtest.Values(`{"hours":"1h"}`)})
	_, err := w.Logs.Update(ctx, logtest.Mia, made.ID, worklog.Patch{Values: logtest.Values(`{"hours":"2h"}`), Version: 1})
	require.NoError(t, err)
	for name, read := range map[string]func() error{
		"logs": func() error { _, err := w.Logs.List(ctx, logtest.Mia); return err },
		"logs of a project": func() error {
			_, err := w.Logs.InProject(ctx, logtest.Mia, logtest.Website)
			return err
		},
		"an item":    func() error { _, err := w.Logs.Logged(ctx, logtest.Mia, "work_item", it.ID); return err },
		"an epic":    func() error { _, err := w.Logs.Logged(ctx, logtest.Mia, "epic", epic.ID); return err },
		"a project":  func() error { _, err := w.Logs.Logged(ctx, logtest.Mia, "project", logtest.Website); return err },
		"many items": func() error { _, err := w.Logs.LoggedEach(ctx, logtest.Mia, "work_item", []string{it.ID}); return err },
		"entries": func() error {
			_, err := w.Logs.Find(ctx, logtest.Mia, worklog.Wanted{Kind: "epic", ID: epic.ID, Under: true, Log: "time"}, worklog.Part{})
			return err
		},
		"history": func() error { _, err := w.Logs.History(ctx, logtest.Mia, made.ID); return err },
		"my own":  func() error { _, err := w.Logs.MyEntries(ctx, logtest.Mia, "2027-01-01", "2027-01-31"); return err },
		"settings": func() error {
			_, _, err := w.Defs.Settings(ctx, attribute.Who(logtest.Admin))
			return err
		},
	} {
		w.Stops.EachRead(t, name, read)
	}
}

// TestAnEntryOfALogThatIsGoneIsNotPutBackRealDB: the logbook an entry was in can be
// deleted once the entry is, and then the entry does not come back without it.
func TestAnEntryOfALogThatIsGoneIsNotPutBackRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	w.Caller = logtest.Mia
	made := w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: logtest.Website, Values: logtest.Values(`{"hours":"1h"}`)})
	gone, err := w.Logs.Remove(ctx, logtest.Mia, made.ID)
	require.NoError(t, err)
	require.NoError(t, w.Defs.Delete(ctx, attribute.Who(logtest.Admin), l.Key))
	require.ErrorIs(t, undotest.Take(w.Steps, gone.Undo.ID, logtest.Mia.Email), undo.ErrChanged)
}
