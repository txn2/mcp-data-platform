package logtool

import (
	"maps"

	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// The JSON Schema words the arguments are written in.
const (
	kType        = "type"
	kDescription = "description"
	kItems       = "items"
	kProperties  = "properties"
	tString      = "string"
	tObject      = "object"
)

// Which commands an argument is of.
const (
	ofAdd    = CmdAdd + ": "
	ofChange = CmdAdd + ", " + CmdUpdate + ": "
	ofReport = CmdReport + ": "
)

// Description is what the tool's description says of logs.
const Description = "Logs: what people record on a project, an epic or a work item, such as time or expenses, in the logs an administrator " +
	"defined; there may be none. logs lists them with their fields, and with ref or project what is recorded there, the budget it is " +
	"compared with (used, left or over) and what you may record. log_add records one entry or several (values by the field's key, day " +
	"today when omitted, person you when omitted), and answers the day used and the new totals. An entry equal to one there is " +
	"is not recorded twice unless again is set, and one with a key only once however often it is sent. log_update and log_remove change " +
	"your own entries, or any as a Lead. log_list lists entries with their totals. report adds up a field, or counts entries, by rows and columns; " +
	"with row or column it lists the entries a figure counts. "

// Properties are the commands' arguments in the schema.
func Properties() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{kType: tString, kDescription: desc} }
	one := map[string]any{
		"log":    str(CmdAdd + ", " + CmdList + ", " + CmdReport + ": the log, by its key as logs lists it."),
		"person": str(ofChange + "who the entry is of, by email; you when omitted. Somebody else takes a Lead, or a log that lets Members. log_list: only this person's, \"me\" for yours."),
		"day":    str(ofChange + "the day it was, YYYY-MM-DD; today when omitted from log_add."),
		"note":   str(ofChange + "a note, at most 1000 characters. Never a credential: it is refused."),
		"values": map[string]any{
			kType: []string{tObject, tString},
			kDescription: ofChange + "the entry's values by the field's key, or the object as a string of JSON: a length of time as \"1h 30m\", an amount as " +
				"{\"amount\": 185, \"currency\": \"USD\"} or \"185 USD\", a number, true or false, or an option's key. log_update keeps what is left out, and null clears a value.",
		},
	}
	inEntry := map[string]any{
		"ref":     str("The epic or work item, as WEB-42 or by its id."),
		"project": str("The project, by id, for an entry on the project itself."),
		"key":     str("This entry's name in the system it comes from."),
	}
	maps.Copy(inEntry, one)
	out := map[string]any{
		"entry": str(CmdUpdate + ", " + CmdRemove + ": the entry's id."),
		"entries": map[string]any{
			kType: []string{"array", tString}, "maxItems": worklog.MaxAtOnce, kItems: map[string]any{kType: tObject, kProperties: inEntry},
			kDescription: ofAdd + "several entries in one call, or the list as a string of JSON. What one leaves out is the call's own. One that is refused refuses all of them.",
		},
		"again":    map[string]any{kType: "boolean", kDescription: ofAdd + "record an entry that is equal to one there is."},
		"show":     str(ofReport + "a field that adds up, by its key, or count for the number of entries; the first such field when omitted. The answer's choices list them."),
		"rows":     str(ofReport + "what the rows are by: person (when omitted), project, epic, work_item, month, field:<key> of the log, or attribute:<group>.<key> of what the entries are on."),
		"columns":  str(ofReport + "what the columns are by, as rows takes it; none when omitted."),
		"currency": str(ofReport + "the currency, when the amounts are in several."),
		"row":      str(ofReport + "list the entries of this row, by its key; \"\" for the row of those that have none."),
		"column":   str(ofReport + "list the entries of this column, by its key, with row for one figure."),
	}
	maps.Copy(out, one)
	return out
}
