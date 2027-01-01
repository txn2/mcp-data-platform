// Package worksql is how a statement reads what an epic or a work item holds:
// its state, its day and the person on it are values of built-in attributes.
// Statement builds one, with every value a numbered placeholder.
package worksql

import (
	"strconv"
	"strings"
)

// Statement is a statement being built: the values it numbers, the first the
// ones its fixed text has, and its conditions.
type Statement struct {
	Args []any
	cond []string
}

// Arg adds a value and is its placeholder.
func (s *Statement) Arg(v any) string {
	s.Args = append(s.Args, v)
	return "$" + strconv.Itoa(len(s.Args))
}

// Keep adds a condition, whose values are placeholders already.
func (s *Statement) Keep(cond string) { s.cond = append(s.cond, cond) }

// Where adds a condition built around one new value.
func (s *Statement) Where(before string, v any, after string) { s.Keep(before + s.Arg(v) + after) }

// And is the conditions joined, each after AND.
func (s *Statement) And() string {
	if len(s.cond) == 0 {
		return ""
	}
	return " AND " + strings.Join(s.cond, " AND ")
}

// The built-in attributes of a work item, and the state that ends it.
const (
	State         = "atr_work_state"
	Assignee      = "atr_work_assignee"
	Start         = "atr_work_start"
	Due           = "atr_work_due"
	BlockedReason = "atr_work_blocked_reason"
	BlockedBy     = "atr_work_blocked_by"
	Outcome       = "atr_work_outcome"
	Closed        = "ato_work_closed"
	Done          = "ato_work_done"
	Dropped       = "ato_work_dropped"
)

// The built-in groups (migration 000335), and what their options' ids start
// with, before the option's key.
const (
	GroupItem  = "agr_project_work_item"
	GroupEpic  = "agr_project_epic"
	OptionWork = "ato_work_"
	OptionEpic = "ato_epic_"
	// Doing is the state v1.196 and before had between To Do and Blocked.
	// Migration 000341 left none; a replica still on that version may write one
	// during an upgrade, and it reads as To Do.
	Doing = "ato_work_doing"
)

// The built-in attributes of an epic, and the statuses that end it.
const (
	EpicStatus   = "atr_epic_status"
	EpicOwner    = "atr_epic_owner"
	EpicStart    = "atr_epic_start"
	EpicDue      = "atr_epic_due"
	EpicClosed   = "ato_epic_closed"
	EpicArchived = "ato_epic_archived"
)

// Value joins one built-in attribute's value at position 0 as alias. It is
// read by the item's key once per row, whatever the planner knows of the table:
// as a plain join it compared every item with every value until the table was
// next analyzed, which took seconds on 2,000 items just archived (#3575). The
// attribute is an expression so only the item's index serves the read: the one
// on an attribute's text reads every item's value of it.
func Value(alias, of, attr string) string { return ValueOf(alias, of, "'"+attr+"'") }

// ValueOf is Value of an attribute that differs from row to row, as SQL.
func ValueOf(alias, of, attr string) string {
	return " LEFT JOIN LATERAL (SELECT v.text_value, v.set_at FROM item_attribute_values v WHERE v.item_kind = 'knowledge_page' AND v.item_id = " + of +
		" AND v.attribute_id || '' = " + attr + " AND v.position = 0 LIMIT 1) " + alias + " ON TRUE"
}

// Held is a built-in attribute to join and the alias its value has.
type Held struct{ Alias, Attr string }

// Values joins several built-in attributes as Value joins one, each with
// text_value and set_at. The item's values are read once for all of them: with
// a read for each, a list of 20,000 items took more than twice as long (#3709).
// An attribute has one value at position 0, so its greatest is that one.
func Values(of string, held ...Held) string {
	read, named := make([]string, 0, len(held)), strings.Builder{}
	for _, h := range held {
		only := " FILTER (WHERE v.attribute_id = '" + h.Attr + "') AS " + h.Alias
		read = append(read, "max(v.text_value)"+only, "max(v.set_at)"+only+"_at")
		_, _ = named.WriteString(" CROSS JOIN LATERAL (SELECT held." + h.Alias + " AS text_value, held." + h.Alias + "_at AS set_at) " + h.Alias)
	}
	return " CROSS JOIN LATERAL (SELECT " + strings.Join(read, ", ") +
		" FROM item_attribute_values v WHERE v.item_kind = 'knowledge_page' AND v.item_id = " + of + " AND v.position = 0) held" + named.String()
}

// StateKey is the key of the state joined as st: backlog for an item that holds
// none, and todo for a Doing an older version wrote.
const StateKey = `(CASE COALESCE(st.text_value, '') WHEN '' THEN 'backlog' WHEN 'ato_work_doing' THEN 'todo' ELSE replace(st.text_value, 'ato_work_', '') END)`
