package projecttool

import (
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// The JSON Schema words the input schema is written in.
const (
	kType        = "type"
	kDescription = "description"
	kEnum        = "enum"
	kMinimum     = "minimum"
	kMaximum     = "maximum"
	kMaxItems    = "maxItems"
	kItems       = CmdItems
	kKind        = "kind"
	kRef         = "ref"
	kAttributes  = "attributes"
	kProperties  = "properties"
	tString      = "string"
	tInteger     = "integer"
	tBoolean     = "boolean"
	tArray       = "array"
	tObject      = "object"
)

// argument is one argument of the tool. Which commands it is of stands in
// areas alone: the schema and help take it from there.
type argument struct {
	name string
	// form is its type and what it is limited to.
	form map[string]any
	// says is its description in the schema.
	says string
	// more is told by help alone, for what a caller seldom needs.
	more string
}

func words() map[string]any { return map[string]any{kType: tString} }

func oneOf(of ...string) map[string]any { return map[string]any{kType: tString, kEnum: of} }

func number() map[string]any { return map[string]any{kType: tInteger, kMinimum: 0} }

func flag() map[string]any { return map[string]any{kType: tBoolean} }

// several is a list, or the list as a string of JSON.
func several(of map[string]any) map[string]any {
	return map[string]any{kType: []string{tArray, tString}, kItems: of}
}

// orText is an object, or the object as a string of JSON.
func orText() map[string]any { return map[string]any{kType: []string{tObject, tString}} }

// arguments is every argument but command, by the area that has it first.
var arguments = slices.Concat(ofHelp, ofProjects, ofWork, ofComments, ofLogbooks)

var ofHelp = []argument{
	{name: "about", form: words(), says: "the command or the area to read about; every area when omitted."},
}

var ofProjects = []argument{
	{
		name: "project", form: words(),
		says: "The project's id. With ref it is only needed to choose between two projects that share a key.",
		more: "work_list and work_counts read every project you are on without it. For the logbook and report commands it is the project itself, with everything in it and below it where they add up.",
	},
	{name: "name", form: words(), says: "the name of the project, of the saved report, or of the date, at most 120 characters."},
	{name: kDescription, form: words(), says: "what the project is for."},
	{
		name: "status", form: oneOf(project.StatusActive, project.StatusArchived, project.StatusAny),
		says: "active or archived; list takes any for both and lists the active ones when omitted.",
	},
	{
		name: "parent", form: words(),
		says: "the parent project's id, \"\" for the top level. page_move: the page it goes under, \"\" for the top.",
		more: "list: only the sub-projects of this one.",
	},
	{
		name: kAttributes, form: orText(),
		says: "attribute values as {\"<group>\": {\"<attribute>\": <value>}}. To filter: {\"<group>.<attribute>\": <value>}, where a value is one to equal, a list of them, or {\"op\": \"after\", \"value\": ...}.",
		more: "command=attributes lists the groups. A list sets several values, {\"value\": ..., \"label\": \"Mobile\"} a labeled one, and null clears one. " +
			"The filter's op is is, contains, before, after, between (with from and to), set or not_set; it finds values of the item itself or of its project.",
	},
	{name: "add_group", form: words(), says: "the attribute group to add, by its key."},
	{name: "remove_group", form: words(), says: "the attribute group to take off, by its key. Its values are kept."},
	{name: "clear_values", form: flag(), says: "with remove_group, delete the group's values too."},
	{name: "email", form: words(), says: "the person, by email (or persona)."},
	{name: "persona", form: words(), says: "the persona (or email)."},
	{name: "role", form: oneOf(project.RoleLead, project.RoleMember, project.RoleViewer), says: "the role; member when omitted."},
	{name: "other", form: words(), says: "the other project's id."},
	{name: "label", form: words(), says: "how the projects are related, e.g. \"same client\"."},
	{name: "label_other", form: words(), says: "what the other project reads when it is not the same words: label \"needs\", label_other \"is needed by\"."},
	{name: "from", form: words(), says: "the first day, YYYY-MM-DD; timeline also takes a time (2026-12-01T09:00:00Z)."},
	{name: "to", form: words(), says: "the last day, or for timeline the time entries are before: a time ahead adds what is planned, as entries with planned true."},
	{name: "date", form: words(), says: "the date, by its id."},
	{name: "first", form: words(), says: "the day, YYYY-MM-DD, or the first of several."},
	{name: "last", form: words(), says: "the last day of a range; \"\" makes it one day."},
	{name: "link", form: words(), says: "what the date is about: an epic or a work item, as WEB-42, or a page of the project by its id; \"\" for nothing."},
	{name: "kinds", form: several(oneOf(timeline.Kinds...)), says: "only entries of these kinds."},
	{name: "actions", form: several(oneOf(timeline.Actions...)), says: "only these actions."},
	{name: "actor", form: words(), says: "only what this person, by email, or an agent for them did."},
	{name: "limit", form: map[string]any{kType: tInteger, kMinimum: 1}, says: "How many to answer.", more: "50 when omitted, and 20 comments; at most 200, and 50 comments."},
	{name: "offset", form: number(), says: "How many to pass over, for the next page."},
	{name: "cursor", form: words(), says: "next_cursor of the page before."},
	{name: "include_sub_projects", form: flag(), says: "also those of every sub-project below, each labeled with its project."},
	{name: "query", form: words(), says: "only those with these words in them.", more: "list: in a project's name or description. items: in an item's name or facts. work_list, work_counts: in the reference, title, text, discussion, project or epic."},
	{
		name: kKind, form: oneOf(append([]string{attribute.KindProject, workitem.KindItem, workitem.KindEpic}, project.Kinds...)...),
		says: "the item's kind. group_on, group_off: work_item or epic. attributes: only the groups this kind carries.",
	},
	{name: kItem, form: words(), says: "the item: a site, application, connection or webhook source by name, a resource folder with its library first (global/<path>), anything else by id.", more: "In full, " + itemForms},
	{
		name: kItems, form: map[string]any{
			kType: tArray, kMaxItems: project.MaxBulkItems, kItems: map[string]any{
				kType: tObject, "required": []string{kKind, kItem},
				kProperties: map[string]any{kKind: oneOf(project.Kinds...), kItem: words(), "scope": oneOf(folderScopes...), "scope_id": words()},
			},
		},
		says: "many items in one call, in place of kind and item. The answer lists applied and skipped, each skipped one with its reason.",
	},
	{name: "scope", form: oneOf(folderScopes...), says: "for a resource_folder given by its plain path: the library it is in."},
	{name: "scope_id", form: words(), says: "the persona's name (scope=persona) or the user's id (scope=user) of that library."},
	{name: "group", form: words(), says: "the attribute group, by its key."},
	{name: "page", form: words(), says: "the page's id; the page about the project when omitted. add_page: the page it goes under."},
	{name: "title", form: words(), says: "the title."},
	{name: "body", form: words(), says: "the markdown: of a page, whole and in place of edits, or of a comment, at most 20,000 characters."},
	{name: textpatch.FieldEdits, form: editsForm(), says: "anchored changes to the page's current markdown, in place of body, as manage_asset patch takes them. Every edit resolves or nothing is written."},
	{
		name: "base_version", form: map[string]any{kType: tInteger, kMinimum: 1},
		says: "the version you read. A change made since is refused, naming who made it, and nothing is written.",
		more: "read_page, work_get, comments, dates and log_list answer it.",
	},
	{name: "with_below", form: flag(), says: "delete the pages under it too."},
	{name: "version", form: number(), says: "the version to read, with its text; the list of them when omitted."},
}

var ofWork = []argument{
	{name: kRef, form: words(), says: "The epic or work item, as WEB-42 or by its id."},
	{name: "epic", form: words(), says: "the epic the item goes in, or the one to list, as WEB-3.", more: "work_create puts it in Ongoing work when omitted; work_update moves it to another epic of its project."},
	{
		name: "text", form: words(), says: "the markdown text, which says what the work is. Changing it tells nobody: news about the work is a comment (comment_add). A picture stands in it with ![name](mcp:resource:<id>).",
		more: "File the picture first with manage_resource in the project's Resources (get answers its scope and scope_id). A person who may not open the file reads the name.",
	},
	{name: "state", form: oneOf(workitem.States...), says: "blocked needs blocked_reason or blocked_by, closed needs outcome; backlog when created without one."},
	{name: "blocked_reason", form: words(), says: "what it waits on, one line."},
	{name: "blocked_by", form: words(), says: "the work item of the same project it waits on, as WEB-41."},
	{name: "outcome", form: oneOf(workitem.OutcomeDone, workitem.OutcomeDropped), says: "how a closed item ended."},
	{name: "assignee", form: words(), says: "the person assigned, by email, who must be able to open the project; \"\" unassigns. A list takes \"me\" and \"none\"."},
	{name: "owner", form: words(), says: "the epic's owner, by email; you when omitted on create."},
	{name: "start", form: words(), says: "the day work begins, YYYY-MM-DD, not after due; \"\" clears it."},
	{name: "due", form: words(), says: "the due date, YYYY-MM-DD; \"\" clears it."},
	{
		name: "epic_status", form: oneOf(workitem.EpicOpen, workitem.EpicClosed, workitem.EpicActive, workitem.EpicArchived),
		says: "open or closed for a dated epic, which closes with no open work in it; active or archived for an ongoing one.",
	},
	{name: "sub_project", form: words(), says: "the id of the sub-project the epic led to; \"\" clears it."},
	{name: "ongoing", form: flag(), says: "an ongoing epic: active, with no due date, never closed."},
	{name: "rank", form: map[string]any{kType: "number"}, says: "the item's place in its board column, lowest first."},
	{name: "before", form: words(), says: "place it just before this item of its column, as WEB-40, or before this page."},
	{name: "after", form: words(), says: "place it just after this item of its column."},
	{
		name: "work_items", form: map[string]any{kType: []string{tArray, tString}, kMaxItems: maxWorkBatch, kItems: map[string]any{kType: tObject, kProperties: entryForm()}},
		says: "several work items in one call, each with the arguments its own call takes (ref for any but a create). The answer lists each result or its reason.",
	},
	{name: "closed_before", form: words(), says: "archive every work item of the project closed before this day, YYYY-MM-DD."},
	{name: "open", form: flag(), says: "leave out closed and archived epics, or resolved comments."},
	{name: "key", form: words(), says: "the project's key, 1 to 10 capital letters and digits. log_add: the entry's own name in the system it comes from; a logbook keeps one entry with a key."},
	{name: "archived", form: flag(), says: "the archived work items in place of the ones on the board."},
	{name: "states", form: several(oneOf(workitem.States...)), says: "only items in these states."},
	{name: "assignees", form: several(words()), says: "only these people's items, by email, \"me\" for yours, \"none\" for unassigned."},
	{name: "projects", form: several(words()), says: "only these projects, by id, in place of project."},
	{name: "late", form: flag(), says: "only open items past their due date."},
	{name: "due_when", form: oneOf("late", "today", "7d", "30d", "none", "undated"), says: "only open items past due, due today or in the next 7 or 30 days, with no due date, or (undated) open with no start date either."},
	{name: "by", form: oneOf("person", "project"), says: "a row for each person (when omitted), with one for unassigned work, or for each project."},
	{name: "closed_days", form: map[string]any{kType: tInteger, kMinimum: 1, kMaximum: longest}, says: "how many days back closed items are counted; 14 when omitted."},
}

var ofComments = []argument{
	{name: "comment", form: words(), says: "the comment or reply, by its id."},
	{name: "reply_to", form: words(), says: "write a reply to this comment, by its id, in place of a new one."},
	{
		name: "attachments", form: several(words()), says: "files to attach, by their mcp:resource:<id> references.",
		more: "File them first with manage_resource in the project's Resources (get answers its scope and scope_id). A picture stands in the text with ![name](mcp:resource:<id>) and needs no attachment of its own.",
	},
}

var ofLogbooks = []argument{
	{name: "log", form: words(), says: "the logbook, by its key as logs lists it; for a report also work_items, the work items themselves."},
	{name: "entry", form: words(), says: "the entry's id."},
	{name: "person", form: words(), says: "who the entry is of, by email; you when omitted. log_list: only this person's, \"me\" for yours."},
	{name: "day", form: words(), says: "the day it was, YYYY-MM-DD; today when omitted from log_add. log_close: the last day to close."},
	{name: "expected", form: map[string]any{kType: tInteger, kMinimum: 0}, says: "how many entries the close covers, as log_close answers without it. With another number by now it is refused."},
	{name: "note", form: words(), says: "a note, at most 1000 characters, and 500 on a date. Never a credential: it is refused."},
	{
		name: "values", form: orText(), says: "the entry's values by the field's key: a length of time as \"1h 30m\", an amount as \"185 USD\", a number, true or false, or an option's key.",
		more: "An amount is also {\"amount\": 185, \"currency\": \"USD\"}. log_update keeps what is left out, and null clears a value.",
	},
	{
		name: "entries", form: map[string]any{kType: []string{tArray, tString}, kMaxItems: logtool.MaxAtOnce, kItems: map[string]any{kType: tObject, kProperties: map[string]any{
			kRef: words(), "project": words(), "log": words(), "person": words(), "day": words(), "note": words(), "values": orText(), "key": words(),
		}}},
		says: "several entries in one call. What one leaves out is the call's own. One that is refused refuses all of them.",
	},
	{name: "again", form: flag(), says: "record an entry that is equal to one there is."},
	{name: "show", form: words(), says: "a field that adds up, by its key, or count; the first such field when omitted. The answer's choices list them."},
	{
		name: "rows", form: words(), says: "what the rows are by: person (when omitted), project, epic, work_item, month, field:<key> of the logbook, or attribute:<group>.<key> of what the entries are on.",
		more: "Of work items: person, project, epic, state, created_week, created_month, closed_week, closed_month, attribute:<group>.<key>, or project:<group>.<key> of their project.",
	},
	{name: "columns", form: words(), says: "what the columns are by, as rows takes it; none when omitted."},
	{name: "currency", form: words(), says: "the currency, when the amounts are in several."},
	{name: "row", form: words(), says: "list what this row counts, by its key; \"\" for the row of those that have none."},
	{name: "column", form: words(), says: "list what this column counts, by its key, with row for one figure."},
	{
		name: "report_states", form: oneOf(logtool.States...), says: "which work items are counted; open when omitted.",
		more: "The dates are those they were closed on for closed, and created on otherwise.",
	},
	{
		name: "dates", form: oneOf(logtool.Dates...), says: "this week, this month, the last month or all, counted from the day the report is read.",
		more: "from and to are days of one call and are not saved.",
	},
	{
		name: "saved", form: words(), says: "the saved report, by its name or id.",
		more: "What the call names takes the place of what it holds, and none takes a choice away. report_save without it keeps a new one.",
	},
	{name: "shared", form: oneOf(logtool.SharedWays...), says: "who else opens it; nobody when omitted from a new one."},
	{name: "shared_with", form: words(), says: "the project's id, for shared=project."},
}

// editsForm is the textpatch grammar manage_asset patch takes, without its
// own description.
func editsForm() map[string]any {
	e := map[string]any{}
	if base, ok := textpatch.PropertiesMap()[textpatch.FieldEdits].(map[string]any); ok {
		maps.Copy(e, base)
	}
	return e
}

// entryForm is one of work_items: the arguments a call of its own takes, which
// are described there.
func entryForm() map[string]any {
	return map[string]any{
		kRef: words(), "title": words(), "epic": words(), "text": words(), "state": oneOf(workitem.States...), "assignee": words(), "start": words(), "due": words(),
		"blocked_reason": words(), "blocked_by": words(), "outcome": oneOf(workitem.OutcomeDone, workitem.OutcomeDropped),
		"rank": map[string]any{kType: "number"}, "before": words(), "after": words(), kAttributes: orText(), "base_version": map[string]any{kType: tInteger},
	}
}

// commandsNamedAtMost is how many commands an argument's description names. An
// argument of more of them says what it is alone.
const commandsNamedAtMost = 8

// described is an argument's description in the schema, with the commands it
// is of.
func (a argument) described() string {
	of := takenBy(a.name)
	if a.name == argAbout {
		of = []string{CmdHelp}
	}
	if len(of) > commandsNamedAtMost {
		return strings.ToUpper(a.says[:1]) + a.says[1:]
	}
	return strings.Join(of, ", ") + ": " + a.says
}

func schema() map[string]any {
	props := map[string]any{
		"command": map[string]any{kType: tString, kEnum: Commands, kDescription: "The operation."},
	}
	for _, a := range arguments {
		p := maps.Clone(a.form)
		p[kDescription] = a.described()
		props[a.name] = p
	}
	return map[string]any{kType: tObject, "required": []string{"command"}, kProperties: props}
}
