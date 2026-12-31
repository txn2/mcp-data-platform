package homelayout

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The list the portal draws from is one the server can check a save by: every
// setting has a type it knows and a default it takes, and both default Homes
// can be saved.
func TestTheListOfWidgets(t *testing.T) {
	var list struct {
		Widgets []struct {
			widgetSpec
			Width int `json:"width"`
		} `json:"widgets"`
		Defaults map[string][]Widget `json:"defaults"`
	}
	require.NoError(t, json.Unmarshal(listJSON, &list))
	assert.Len(t, list.Widgets, 17)
	assert.Len(t, specs, 17, "no kind is listed twice")
	for _, w := range list.Widgets {
		assert.Contains(t, widths, w.Width, w.Kind)
		for _, s := range w.Settings {
			assert.Truef(t, s.takes(s.Default), "%s.%s takes its default", w.Kind, s.Key)
		}
	}
	require.Len(t, list.Defaults, 2)
	for who, widgets := range list.Defaults {
		in := Arrangement{Widgets: widgets}
		assert.NoError(t, in.check(), who)
	}
}

func TestCheckRefusesWhatThePortalDoesNotHave(t *testing.T) {
	for name, raw := range map[string]string{
		"a kind":                 `{"kind":"weather","column":0,"width":2}`,
		"a setting":              `{"kind":"work","column":0,"width":2,"settings":{"color":"red"}}`,
		"a choice":               `{"kind":"work","column":0,"width":2,"settings":{"show":"yesterday"}}`,
		"a number of items":      `{"kind":"work","column":0,"width":2,"settings":{"n":4}}`,
		"a number as a text":     `{"kind":"work","column":0,"width":2,"settings":{"n":"8"}}`,
		"a yes as a text":        `{"kind":"work","column":0,"width":2,"settings":{"hide":"yes"}}`,
		"an empty yes and no":    `{"kind":"work","column":0,"width":2,"settings":{"hide":null}}`,
		"no kinds at all":        `{"kind":"recent","column":0,"width":2,"settings":{"kinds":[]}}`,
		"a kind twice":           `{"kind":"recent","column":0,"width":2,"settings":{"kinds":["asset","asset"]}}`,
		"an unknown kind of one": `{"kind":"recent","column":0,"width":2,"settings":{"kinds":["asset","car"]}}`,
		"a project by its name":  `{"kind":"work","column":0,"width":2,"settings":{"project":"Harbor Street"}}`,
		"a report by its name":   `{"kind":"report","column":0,"width":3,"settings":{"report":"Open work by department"}}`,
		"a report as a number":   `{"kind":"report","column":0,"width":3,"settings":{"report":7}}`,
		"no report as a null":    `{"kind":"report","column":0,"width":3,"settings":{"report":null}}`,
		"rows of a report":       `{"kind":"report","column":0,"width":3,"settings":{"n":7}}`,
		"an object":              `{"kind":"work","column":0,"width":2,"settings":{"show":{"a":1}}}`,
		"a width of its own":     `{"kind":"work","column":0,"width":5}`,
		"past the last column":   `{"kind":"work","column":5,"width":2}`,
		"before the first":       `{"kind":"work","column":-1,"width":2}`,
	} {
		var w Widget
		require.NoError(t, json.Unmarshal([]byte(raw), &w), name)
		assert.Error(t, w.check(), name)
	}
}

func TestASettingThatEqualsItsDefaultIsNotKept(t *testing.T) {
	var w Widget
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"calendar","column":4,"width":2,"settings":{"view":"month","kinds":["epic","work"],"start":"sun","project":""}}`), &w))
	require.NoError(t, w.check())
	require.Len(t, w.Settings, 1)
	assert.JSONEq(t, `"sun"`, string(w.Settings["start"]))
}

// A widget keeps which saved report it shows by its id (#3739).
func TestAWidgetOfASavedReport(t *testing.T) {
	var w Widget
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"report","column":0,"width":3,"settings":{"report":"rep_5QYV0K3MZ1","as":"bars"}}`), &w))
	require.NoError(t, w.check())
	require.Len(t, w.Settings, 1)
	assert.JSONEq(t, `"rep_5QYV0K3MZ1"`, string(w.Settings["report"]))
	assert.True(t, w.keep())
	assert.Len(t, w.Settings, 1)
}

// Insights left Waiting for you (#3600). A widget the last release saved with
// them keeps its other kinds, one that had nothing else lists every kind, and a
// page of the last release that is still open can save.
func TestARetiredKindIsPassedOver(t *testing.T) {
	for saved, want := range map[string]string{
		`["insight","mention"]`: `["mention"]`,
		`["insight"]`:           "",
		`["approval","access_request","feedback","mention","validation","insight"]`: "",
	} {
		for name, read := range map[string]func(w *Widget) bool{"stored": (*Widget).keep, "saved": func(w *Widget) bool { return w.check() == nil }} {
			w := Widget{Kind: "waiting", Width: 4, Settings: map[string]json.RawMessage{"kinds": json.RawMessage(saved)}}
			require.True(t, read(&w), name+saved)
			if want == "" {
				assert.Empty(t, w.Settings, name+saved)
				continue
			}
			assert.JSONEq(t, want, string(w.Settings["kinds"]), name)
		}
	}
	w := Widget{Kind: "waiting", Width: 4, Settings: map[string]json.RawMessage{"kinds": json.RawMessage(`["car","mention"]`)}}
	assert.Error(t, w.check(), "a kind no release had is refused")
	assert.True(t, w.keep())
	assert.JSONEq(t, `["mention"]`, string(w.Settings["kinds"]), "and one a newer release stored is passed over")
	w.Settings["kinds"] = json.RawMessage(`"mention"`)
	assert.True(t, w.keep())
	assert.Empty(t, w.Settings)
}

func TestKeepLeavesOutWhatThisReleaseDoesNotKnow(t *testing.T) {
	var w Widget
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"work","column":4,"width":2,"settings":{"n":8,"show":"someday","color":"red"}}`), &w))
	assert.True(t, w.keep())
	require.Len(t, w.Settings, 1)
	assert.Contains(t, w.Settings, "n")
	assert.False(t, (&Widget{Kind: "chat", Width: 2}).keep())
	assert.False(t, (&Widget{Kind: "work", Width: 9}).keep())
}
