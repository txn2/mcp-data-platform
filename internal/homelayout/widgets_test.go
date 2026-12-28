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
	assert.Len(t, list.Widgets, 16)
	assert.Len(t, specs, 16, "no kind is listed twice")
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

func TestKeepLeavesOutWhatThisReleaseDoesNotKnow(t *testing.T) {
	var w Widget
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"work","column":4,"width":2,"settings":{"n":8,"show":"someday","color":"red"}}`), &w))
	assert.True(t, w.keep())
	require.Len(t, w.Settings, 1)
	assert.Contains(t, w.Settings, "n")
	assert.False(t, (&Widget{Kind: "chat", Width: 2}).keep())
	assert.False(t, (&Widget{Kind: "work", Width: 9}).keep())
}
