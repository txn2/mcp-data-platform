package unsubhttp

import (
	"maps"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// What a button of the page asks for.
const (
	actOne  = "one"  // stop the link's category
	actAll  = "all"  // stop every category
	actDay  = "day"  // one email a day
	actBack = "back" // turn on again what was stopped
	actUndo = "undo" // take the last one back
)

// scope is the categories a press is about: the link's own, or every one.
func scope(category string) []string {
	if category == "" {
		return notification.EmailCategories
	}
	return []string{category}
}

// changes are the buttons that change something, over the categories the
// press is about. link is the link's own category.
var changes = map[string]func(c *notifyprefs.Choice, over []string, link string){
	actOne:  stop,
	actAll:  stop,
	actDay:  daily,
	actBack: bringBack,
	actUndo: undo,
}

// stop turns email off, remembering what it was. A category that is off
// already is remembered as off, so that bringing everything back leaves it
// off, unless this very page turned it off a moment ago: that is the link's
// own.
func stop(c *notifyprefs.Choice, over []string, link string) {
	if !slices.ContainsFunc(over, func(k string) bool { return c.Modes[k] != notification.ModeOff }) {
		return // pressed twice
	}
	for _, k := range over {
		if c.Modes[k] != notification.ModeOff || k != link {
			c.Before[k] = c.Modes[k]
		}
		c.Modes[k] = notification.ModeOff
	}
}

// daily puts what still comes into one email a day. What is off stays off.
func daily(c *notifyprefs.Choice, over []string, _ string) {
	if !slices.ContainsFunc(over, func(k string) bool { return c.Modes[k] == notification.ModeImmediate }) {
		return
	}
	for _, k := range over {
		c.Before[k] = c.Modes[k]
		if c.Modes[k] != notification.ModeOff {
			c.Modes[k] = notification.ModeDaily
		}
	}
}

// bringBack turns on again what was stopped, as it was before. Nothing
// remembered means emails at once, which is what someone who never chose has.
func bringBack(c *notifyprefs.Choice, over []string, _ string) {
	on := maps.Clone(c.Modes)
	for _, k := range over {
		if m := c.Before[k]; notification.ValidMode(m) {
			on[k] = m
		}
	}
	if !slices.ContainsFunc(over, func(k string) bool { return on[k] != notification.ModeOff }) {
		for _, k := range over {
			on[k] = notification.ModeImmediate
		}
	}
	c.Modes = on
}

// undo brings back exactly what was before.
func undo(c *notifyprefs.Choice, over []string, _ string) {
	for _, k := range over {
		if m := c.Before[k]; notification.ValidMode(m) {
			c.Modes[k] = m
		}
	}
}

// state is what the choices over are now.
func state(c notifyprefs.Choice, over []string) string {
	immediate, day := false, false
	for _, k := range over {
		immediate = immediate || c.Modes[k] == notification.ModeImmediate
		day = day || c.Modes[k] == notification.ModeDaily
	}
	switch {
	case immediate:
		return notification.ModeImmediate
	case day:
		return notification.ModeDaily
	}
	return notification.ModeOff
}
