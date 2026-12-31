//go:build integration

package logdef_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

var (
	ctx   = context.Background()
	admin = attribute.Who(logtest.Admin)
)

func labels(l *logdef.Log) []string {
	out := []string{}
	for _, f := range l.Fields {
		name := f.Label
		if f.Retired {
			name += " (retired)"
		}
		out = append(out, name)
	}
	return out
}

func input(l *logdef.Log) logdef.Input {
	in := logdef.Input{Label: l.Label, Description: l.Description, On: l.On, EveryProject: l.EveryProject, Others: l.Others, Budget: l.Budget}
	for _, f := range l.Fields {
		in.Fields = append(in.Fields, logdef.Field{Attribute: f})
	}
	return in
}

func changes(t *testing.T, w *logtest.World, key string) (n int) {
	t.Helper()
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM config_changelog WHERE key = $1`, key).Scan(&n))
	return n
}

// TestALogIsSavedWholeRealDB (#3712): with its fields in one change, which a
// refusal of any part undoes.
func TestALogIsSavedWholeRealDB(t *testing.T) {
	w := logtest.New(t)
	l := w.Time()
	assert.Equal(t, []string{"time", "leads"}, []string{l.Key, l.Others})
	assert.Equal(t, []string{"Hours", "Kind", "Rate"}, labels(l))
	assert.Equal(t, 2, changes(t, w, "attribute_group/log/time"), "one for the log and one for its fields")

	// A group by the same name is another thing, and neither sees the other.
	w.Group("Time", attribute.Attribute{Label: "Zone", Type: attribute.TypeText})
	groups, err := w.Attributes.Definitions(ctx, admin, "")
	require.NoError(t, err)
	for _, g := range groups {
		assert.False(t, g.Label == "Time" && len(g.Attributes) == 3)
	}
	var builtin bool
	require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT builtin FROM attribute_groups WHERE key = 'log/time'`).Scan(&builtin))
	assert.True(t, builtin, "the release before does not change it")

	w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: logtest.Website, Values: logtest.Values(`{"hours":"1h","kind":"build"}`)})
	in := input(l)
	in.Label, in.Description, in.On, in.Others = "Work time", "Hours worked", []string{"work_item", "project"}, logdef.Members
	in.Fields = []logdef.Field{logtest.Field("Place", attribute.TypeText), in.Fields[0]}
	saved, err := w.Defs.Save(ctx, admin, "time", in, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"Place", "Hours", "Kind (retired)"}, labels(saved), "Kind is held by an entry and Rate by none")
	assert.Equal(t, []string{"project", "work_item"}, saved.On)
	assert.Equal(t, "time", saved.Key, "the key stays")
	in = input(saved)
	in.Fields = in.Fields[:2]
	again, err := w.Defs.Save(ctx, admin, "time", in, false)
	require.NoError(t, err)
	assert.Equal(t, labels(saved), labels(again))

	in = input(saved)
	in.Label = "Changed"
	in.Fields[0].Help = strings.Repeat("x", 400)
	_, err = w.Defs.Save(ctx, admin, "time", in, false)
	require.Error(t, err)
	logs, connectable, err := w.Defs.Settings(ctx, admin)
	require.NoError(t, err)
	assert.Equal(t, "Work time", logs[0].Label, "nothing of a refused save is kept")
	assert.Equal(t, 1, *logs[0].Entries)
	assert.Equal(t, []int{0, 1, 1}, []int{*logs[0].Fields[0].Uses, *logs[0].Fields[1].Uses, *logs[0].Fields[2].Uses})
	assert.Equal(t, 1, *logs[0].Fields[2].Options[0].Uses)
	assert.Empty(t, connectable)

	// Options that became one, in the entries too.
	in = input(&logs[0])
	in.Fields[2].Retired = false
	in.Fields[2].Merge = []attribute.Merging{{From: "build", Into: "travel"}}
	saved, err = w.Defs.Save(ctx, admin, "time", in, false)
	require.NoError(t, err)
	assert.Len(t, saved.Fields[2].Options, 1)
	r, err := w.Logs.Read(ctx, logtest.Mia)
	require.NoError(t, err)
	page, err := w.Logs.Search(ctx, r, worklog.Filter{}, worklog.Part{})
	require.NoError(t, err)
	assert.Equal(t, "Travel", page.Entries[0].Values[1].Text)
	found, err := attrstore.New(w.DB).Found(ctx, "travel", []string{saved.Fields[2].Options[0].ID}, 10)
	require.NoError(t, err)
	assert.Empty(t, found, "no search finds what an entry holds")

	require.ErrorIs(t, basedOn(t, w, "time", input(saved)), errStale)
	require.ErrorIs(t, w.Defs.Delete(ctx, admin, "none"), logdef.ErrNotFound)
	var no *logdef.RefusedError
	require.ErrorAs(t, w.Defs.Delete(ctx, admin, "time"), &no)
	assert.True(t, no.Conflict)
	assert.Contains(t, no.Msg, "Work time has 1 entry.")
	_, err = w.Logs.Remove(ctx, logtest.Mia, page.Entries[0].ID)
	require.NoError(t, err)
	require.NoError(t, w.Defs.Delete(ctx, admin, "time"))
	left, err := w.Defs.All(ctx)
	require.NoError(t, err)
	assert.Empty(t, left)
	assert.Equal(t, "delete_log", w.Records[len(w.Records)-1]["did"])
}

// errStale marks a save that was based on an older version.
var errStale = &staleMark{}

type staleMark struct{}

func (*staleMark) Error() string { return "stale" }

func basedOn(t *testing.T, w *logtest.World, key string, in logdef.Input) error {
	t.Helper()
	_, err := w.Defs.Save(basedon.With(configlog.WithAuthor(ctx, admin.Email), "1"), admin, key, in, false)
	var stale *basedon.StaleError
	if assert.ErrorAs(t, err, &stale) {
		return errStale
	}
	return err
}

// TestNamesThatLookAlikeAreAskedAboutOnceRealDB (#3712).
func TestNamesThatLookAlikeAreAskedAboutOnceRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	in := logdef.Input{Label: "Times", On: logtest.Everything, Fields: []logdef.Field{logtest.Field("Hours", attribute.TypeDuration), logtest.Field("Distance", attribute.TypeNumber), logtest.Field("Distances", attribute.TypeNumber)}}
	_, err := w.Defs.Save(ctx, admin, "", in, false)
	var alike *attribute.AlikeError
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, []attribute.Alike{{Group: "Time"}, {Group: "Times", Attribute: "Distance", Type: "number"}}, alike.Names, "a field of another log is nothing to ask about")
	saved, err := w.Defs.Save(ctx, admin, "", in, true)
	require.NoError(t, err)
	assert.Equal(t, "times", saved.Key)
}

// TestWhatALogRefusesRealDB (#3712, #3713).
func TestWhatALogRefusesRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Planning", attribute.Attribute{Label: "Estimate", Type: attribute.TypeDuration}, attribute.Attribute{Label: "Points", Type: attribute.TypeWhole}, attribute.Attribute{Label: "Theme", Type: attribute.TypeText})
	w.Time()
	hours, several, long := logtest.Field("Hours", attribute.TypeDuration), logtest.Field("Tags", attribute.TypeText), logtest.Field("Hours", attribute.TypeText)
	several.Multiple, long.Key = true, "none"
	retired := hours
	retired.Retired = true
	many := []logdef.Field{}
	for i := range 41 {
		many = append(many, logtest.Field("Field "+strings.Repeat("x", i+1), attribute.TypeText))
	}
	for want, in := range map[string]logdef.Input{
		"a logbook's name is 1 to 80": {}, "a letter or a digit": {Label: "--"}, "at most 500": {Label: "X", Description: strings.Repeat("x", 501)},
		"recorded on": {Label: "X", On: []string{"site"}}, "leads or members": {Label: "X", On: logtest.Everything, Others: "all"},
		"at least one field": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{retired}}, "a field's name": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{{}}},
		"type is one of": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{logtest.Field("A", "none")}}, "holds one value": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{several}},
		"two fields": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours, hours}}, "at most 40 fields": {Label: "X", On: logtest.Everything, Fields: many},
		"has no field by the name Hours": {Label: "X", On: logtest.Everything, Fields: []logdef.Field{long}},
		"one that adds up":               {Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours}, Budget: &logdef.Budget{Field: "none", Attribute: "planning.estimate"}},
		"different types":                {Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours}, Budget: &logdef.Budget{Field: "Hours", Attribute: "planning.points"}},
		"percentages from 1 to 100":      {Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours}, Budget: &logdef.Budget{Field: "Hours", Attribute: "planning.estimate", Tell: []int{80, 101}}},
		"the budget is an attribute":     {Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours}, Budget: &logdef.Budget{Field: "hours", Attribute: "planning.theme"}},
	} {
		_, err := w.Defs.Save(ctx, admin, "", in, true)
		var no *logdef.RefusedError
		require.ErrorAs(t, err, &no, want)
		assert.Contains(t, no.Msg, want)
	}
	_, err := w.Defs.Save(ctx, attribute.Who(logtest.Dana), "", logdef.Input{Label: "X"}, true)
	require.ErrorIs(t, err, attribute.ErrNotAllowed)
	require.ErrorIs(t, w.Defs.Delete(ctx, attribute.Who(logtest.Dana), "time"), attribute.ErrNotAllowed)
	_, _, err = w.Defs.Settings(ctx, attribute.Who(logtest.Dana))
	require.ErrorIs(t, err, attribute.ErrNotAllowed)
	_, err = w.Defs.Save(ctx, admin, "none", logdef.Input{Label: "X", On: logtest.Everything, Fields: []logdef.Field{hours}}, true)
	require.ErrorIs(t, err, logdef.ErrNotFound)

	saved, err := w.Defs.Save(ctx, admin, "", logdef.Input{Label: "Points used", On: logtest.Everything, Fields: []logdef.Field{logtest.Field("Points", attribute.TypeNumber)}, Budget: &logdef.Budget{Field: "Points", Attribute: "planning.points"}}, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"points", "planning.points", "Points"}, []string{saved.Budget.Field, saved.Budget.Attribute, saved.Budget.Label}, "a new field is named as it is called")
	assert.Equal(t, "planning.points", w.Records[len(w.Records)-1]["budget"])
	_, connectable, err := w.Defs.Settings(ctx, admin)
	require.NoError(t, err)
	assert.Equal(t, []logdef.Connectable{{Attribute: "planning.estimate", Label: "Estimate", Group: "Planning", Type: "duration"}, {Attribute: "planning.points", Label: "Points", Group: "Planning", Type: "whole_number"}}, connectable)
	in := input(saved)
	in.Budget = nil
	in.EveryProject = true
	before := changes(t, w, "attribute_group/log/points-used")
	saved, err = w.Defs.Save(ctx, admin, "points-used", in, false)
	require.NoError(t, err)
	assert.Nil(t, saved.Budget)
	assert.Equal(t, before+2, changes(t, w, "attribute_group/log/points-used"))
	require.Error(t, w.Defs.Turn(ctx, "x", logtest.Website, saved, true))
}
