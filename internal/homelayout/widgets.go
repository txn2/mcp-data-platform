// Package homelayout keeps how a person arranged the Home of the portal
// (#3650): which widgets, in what order, column and width, and which settings
// differ from the default. A person who changed nothing has nothing stored and
// gets the default of the installed release.
//
// Who is on each side: the arrangement is the caller's own, named by the
// session and never by the request, so no route reads or changes another
// person's. It holds kinds, numbers and ids, never a name, and grants nothing:
// each widget reads by the route of its own section, which decides what the
// person may see there.
//
// widgets.json is the one list of widgets. The server checks a save by it, and
// the portal draws the widgets, their settings and Add widget from it.
package homelayout

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

//go:embed widgets.json
var listJSON []byte

// The types a setting has.
const (
	typePick    = "pick"
	typeKinds   = "kinds"
	typeCount   = "count"
	typeOn      = "on"
	typeProject = "project"
	typeReport  = "report"
)

// columns is how many columns Home has where it is wide.
const columns = 6

// widths are the widths a widget can have: a third, half, two thirds and full.
var widths = []int{2, 3, 4, columns}

// oneID is an id as the setting for a project holds it, empty for any, and the
// one for a saved report (#3739), empty until one is chosen. Whether it is there
// for the person is for the widget to find out as it reads.
var oneID = regexp.MustCompile(`^[A-Za-z0-9_-]{0,64}$`)

type choice struct {
	Value json.RawMessage `json:"value"`
}

type setting struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"`
	Choices []choice `json:"choices"`
	// Retired are kinds an earlier release offered: they are passed over in a
	// save from a page that is still open.
	Retired []string        `json:"retired"`
	Default json.RawMessage `json:"default"`
}

type widgetSpec struct {
	Kind     string    `json:"kind"`
	Settings []setting `json:"settings"`
}

// Widget is one widget of a person's Home.
type Widget struct {
	// Kind is one of the widgets the portal has.
	Kind string `json:"kind" example:"projects"`
	// Column is where it begins, from 0, where Home has six columns.
	Column int `json:"column" example:"4"`
	// Width is 2 for a third, 3 for half, 4 for two thirds and 6 for all of it.
	Width int `json:"width" example:"2" enums:"2,3,4,6"`
	// Settings are those that differ from the default.
	Settings map[string]json.RawMessage `json:"settings,omitempty" swaggertype:"object"`
}

// specs is the settings of each kind, read once from the list.
var specs = mustSpecs(listJSON)

func mustSpecs(raw []byte) map[string]map[string]setting {
	var list struct {
		Widgets []widgetSpec `json:"widgets"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(fmt.Sprintf("homelayout: the list of widgets: %v", err)) // embedded, and read by every test of the package
	}
	out := make(map[string]map[string]setting, len(list.Widgets))
	for _, w := range list.Widgets {
		settings := make(map[string]setting, len(w.Settings))
		for _, s := range w.Settings {
			settings[s.Key] = s
		}
		out[w.Kind] = settings
	}
	return out
}

// check says what is wrong with a widget, and takes the settings that equal
// their default out of it: they follow the default of a later release too.
func (w *Widget) check() error {
	settings, known := specs[w.Kind]
	if !known {
		return fmt.Errorf("there is no widget of the kind %q", w.Kind)
	}
	if !w.fits() {
		return fmt.Errorf("the widget %s does not fit: width is 2, 3, 4 or 6, and column and width are at most 6 together", w.Kind)
	}
	for key, value := range w.Settings {
		s, known := settings[key]
		if !known {
			return fmt.Errorf("the widget %s has no setting %q", w.Kind, key)
		}
		if len(s.Retired) > 0 {
			value = s.only(value, func(kind string) bool { return !slices.Contains(s.Retired, kind) })
			w.Settings[key] = value
		}
		if !s.takes(value) {
			return fmt.Errorf("the setting %s of the widget %s does not take this value", key, w.Kind)
		}
		if s.isDefault(value) {
			delete(w.Settings, key)
		}
	}
	return nil
}

func (w *Widget) fits() bool {
	return slices.Contains(widths, w.Width) && w.Column >= 0 && w.Column+w.Width <= columns
}

// keep leaves of a stored widget what this release knows, and reports whether
// it knows the widget at all: a newer release may have stored it.
func (w *Widget) keep() bool {
	settings, known := specs[w.Kind]
	if !known || !w.fits() {
		return false
	}
	for key, value := range w.Settings {
		s, known := settings[key]
		if known && s.Type == typeKinds {
			value = s.only(value, s.offersKind)
			w.Settings[key] = value
		}
		if !known || !s.takes(value) || s.isDefault(value) {
			delete(w.Settings, key)
		}
	}
	return true
}

// only is a list of kinds without those keep refuses, and the default when that
// leaves none: a widget that listed only insights lists everything (#3600). A
// value that is no list of kinds is left for takes to refuse.
func (s setting) only(value json.RawMessage, keep func(string) bool) json.RawMessage {
	var some []string
	if json.Unmarshal(value, &some) != nil || len(some) == 0 {
		return value
	}
	some = slices.DeleteFunc(some, func(kind string) bool { return !keep(kind) })
	if len(some) == 0 {
		return s.Default
	}
	raw, err := json.Marshal(some)
	if err != nil {
		return value
	}
	return raw
}

// takes reports whether the setting can have the value.
func (s setting) takes(value json.RawMessage) bool {
	switch s.Type {
	case typePick, typeCount:
		return s.offers(value)
	case typeKinds:
		return s.takesKinds(value)
	case typeOn:
		var on *bool
		return json.Unmarshal(value, &on) == nil && on != nil
	case typeProject, typeReport:
		var id *string
		return json.Unmarshal(value, &id) == nil && id != nil && oneID.MatchString(*id)
	}
	return false
}

// takesKinds reports whether value is some of the choices, at least one and
// none twice.
func (s setting) takesKinds(value json.RawMessage) bool {
	var some []string
	if json.Unmarshal(value, &some) != nil || len(some) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, one := range some {
		if seen[one] || !s.offersKind(one) {
			return false
		}
		seen[one] = true
	}
	return true
}

func (s setting) offersKind(kind string) bool {
	raw, err := json.Marshal(kind)
	return err == nil && s.offers(raw)
}

func (s setting) offers(value json.RawMessage) bool {
	return slices.ContainsFunc(s.Choices, func(c choice) bool { return same(c.Value, value) })
}

func (s setting) isDefault(value json.RawMessage) bool {
	if s.Type != typeKinds {
		return same(s.Default, value)
	}
	var a, b []string
	if json.Unmarshal(s.Default, &a) != nil || json.Unmarshal(value, &b) != nil {
		return false
	}
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// same compares two plain values: a text, a number or a yes and no.
func same(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	switch y.(type) {
	case string, float64, bool:
		return x == y
	}
	return false
}
