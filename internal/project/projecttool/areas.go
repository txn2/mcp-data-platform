package projecttool

import (
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project/projecttool/viaportal"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
)

// area is one part of a project with the commands for it. The description
// lists the areas, the schema takes from them which command an argument is of,
// and help answers from them, so the three say the same.
type area struct {
	name string
	// says is what an agent has to know to choose a command of it.
	says     string
	commands []command
}

// command is what one command does.
type command struct {
	name string
	does string
	// who is who may use it.
	who string
	// args is its arguments, the ones it needs with an exclamation mark.
	args string
	// example is a call of it, as JSON without the command.
	example string
}

// Who may use a command, as help says it. The rules themselves are the
// services' and the routes'.
const (
	whoAnyone = "Anyone signed in."
	whoTeam   = "Anyone on the project's team."
	whoMember = "Members and Leads of the project."
	whoLead   = "Leads of the project."
	whoOpens  = "Anyone who opens the project and may use comments in the portal."
	whoOwn    = "The person whose entry it is, and Leads of the project."
)

// Calls that name what they are about and nothing else.
const (
	aProject = `{"project": "prj_7c1f"}`
	aComment = `{"comment": "evt_01HK"}`
	anEntry  = `{"entry": "le_3f0c"}`
	aLogbook = `{"project": "prj_7c1f", "log": "time"}`
)

// The arguments of the commands that take what they are about and nothing else, and
// a work item as an example of it.
const (
	ofProject = "project!"
	ofLogbook = "project! log!"
	ofEntry   = "entry!"
	ofComment = "comment!"
	anItem    = `{"ref": "WEB-42"}`
)

// areas is every area, in the order the description lists them.
var areas = []area{
	{
		name: "projects", says: "A project has a team (people by email and personas, each a lead, member or viewer) that is also on every sub-project below it, up to three levels deep; " +
			"a sub-project's own entry for someone wins. Viewers read; members link, write pages and do the work; leads change the team, name, status, parent and attribute groups. " +
			"get answers the project with brief, the page about it, its linked work by kind, resources_folder (pass its scope and scope_id to manage_resource, an export or a site's media mount to file the project's work there), " +
			"uses (what the linked automations and applications use and the project does not link) and secrets (what the work relies on, never a value). " +
			"timeline is what happened and when, newest first. dates are the days and ranges the work is planned around, such as a launch or an audit, with those of the projects above; get answers the coming ones.",
		commands: []command{
			{CmdList, "Lists the projects you are on.", whoAnyone, "query status parent attributes", `{"query": "website"}`},
			{CmdGet, "Reads a project with its page, team, linked work and what the work uses.", whoTeam, ofProject, aProject},
			{CmdCreate, "Makes a project; you are its first Lead.", whoAnyone, "name! description parent attributes", `{"name": "Acme website", "description": "The new site and its booking form"}`},
			{
				CmdUpdate, "Changes a project's name, description, status, parent or attributes, only what is sent.", "Leads; Members for the attributes every reader sees.",
				"project! name description status parent attributes add_group remove_group clear_values", `{"project": "prj_7c1f", "status": "archived"}`,
			},
			{CmdDelete, "Deletes a project that has no sub-projects.", whoLead, ofProject, aProject},
			{CmdSetMember, "Puts a person or a persona on the team, or changes their role.", whoLead, "project! email persona role", `{"project": "prj_7c1f", "email": "omar@example.com", "role": "member"}`},
			{CmdRemoveMember, "Takes a person or a persona off the team.", whoLead, "project! email persona", `{"project": "prj_7c1f", "email": "omar@example.com"}`},
			{CmdRelate, "Relates two projects, with how.", whoMember, "project! other! label label_other", `{"project": "prj_7c1f", "other": "prj_91ab", "label": "same client"}`},
			{CmdUnrelate, "Ends a relation.", whoMember, "project! other!", `{"project": "prj_7c1f", "other": "prj_91ab"}`},
			{
				CmdTimeline, "Lists what happened in a project: its own changes, comments, and the releases, versions and runs of the linked work you may open.", whoTeam,
				"project! from to kinds actions actor include_sub_projects limit cursor", `{"project": "prj_7c1f", "from": "2026-12-01"}`,
			},
			{viaportal.CmdDates, "Lists a project's dates, with those of the projects above it that you open.", whoTeam, ofProject, aProject},
			{
				viaportal.CmdDateSet, "Adds a date, or with date changes one, only what is sent. A date you deleted in the last ten minutes is put back.", whoMember,
				"project! date name first last note link base_version", `{"project": "prj_7c1f", "name": "Opening day", "first": "2027-02-01"}`,
			},
			{viaportal.CmdDateRemove, "Deletes a date.", whoMember, "project! date!", `{"project": "prj_7c1f", "date": "dat_5b20"}`},
		},
	},
	{
		name: "linked work", says: "Sites, applications, automations, assets, collections, resource folders, knowledge pages, prompts, connections, webhook sources and catalog tables a project links. " +
			"Linking opens an item to nobody: each reader sees only what its own rules let them open.",
		commands: []command{
			{CmdItems, "Lists the linked items.", whoTeam, "project! kind query include_sub_projects", `{"project": "prj_7c1f", "kind": "site"}`},
			{CmdLink, "Links an item, or many.", "Members and Leads; an administrator for a webhook source.", "project! kind item scope scope_id items", `{"project": "prj_7c1f", "kind": "site", "item": "acme-site"}`},
			{
				CmdUnlink, "Takes the link of an item off, or of many. The items stay.", "Members and Leads; a Lead for a knowledge page, an administrator for a webhook source.",
				"project! kind item scope scope_id items", `{"project": "prj_7c1f", "kind": "site", "item": "acme-site"}`,
			},
			{CmdProjectsOf, "Lists the projects that link an item.", whoAnyone, "kind! item!", `{"kind": "site", "item": "acme-site"}`},
		},
	},
	{
		name: kAttributes, says: "Values an administrator defined in groups, such as a client's billing code; set with attributes={\"client-project\": {\"billing-code\": \"ACME-2041\"}} and " +
			"filtered with attributes={\"client-project.billing-code\": \"ACME-2041\"}. Never put a credential in one: it is refused.",
		commands: []command{
			{CmdAttributes, "Lists the attribute groups and their attributes.", whoAnyone, "kind", `{"kind": "work_item"}`},
			{
				viaportal.CmdGroupOn, "Puts an attribute group on every work item or every epic of a project, and of the projects below it that did not choose.", whoLead, "project! group! kind!",
				`{"project": "prj_7c1f", "group": "planning", "kind": "work_item"}`,
			},
			{viaportal.CmdGroupOff, "Takes it off. The values are kept, and shown again when it is turned on.", whoLead, "project! group! kind!", `{"project": "prj_7c1f", "group": "planning", "kind": "work_item"}`},
		},
	},
	{
		name: "pages", says: "A project's knowledge pages. The first one says what the project is about.",
		commands: []command{
			{CmdKnowledge, "Lists the pages.", whoTeam, ofProject, aProject},
			{CmdReadPage, "Reads one page with its version.", whoTeam, "project! page", `{"project": "prj_7c1f", "page": "kp_51b2"}`},
			{CmdAddPage, "Adds a page.", whoMember, "project! title! body page", `{"project": "prj_7c1f", "title": "Launch plan", "body": "# Launch"}`},
			{
				CmdUpdatePage, "Changes a page's text, with body or with edits.", whoMember, "project! page body edits base_version",
				`{"project": "prj_7c1f", "page": "kp_51b2", "base_version": 4, "edits": [{"find": "in May", "replace": "in June"}]}`,
			},
			{viaportal.CmdPageMove, "Puts a page, with the pages under it, under another page or at the top.", whoMember, "project! page! parent! before", `{"project": "prj_7c1f", "page": "kp_51b2", "parent": ""}`},
			{viaportal.CmdPageRemove, "Deletes a page. The pages under it move one level up unless with_below is set.", whoMember, "project! page! with_below", `{"project": "prj_7c1f", "page": "kp_51b2"}`},
			{viaportal.CmdPageVersions, "Lists who saved each version and when, or reads one version.", whoTeam, "project! page! version offset", `{"project": "prj_7c1f", "page": "kp_51b2", "version": 3}`},
		},
	},
	{
		name: "work", says: "A project's epics hold its work items. Each is referenced by the project's key and a number, as WEB-42; two projects may share a key, and a reference both have is answered with both. " +
			"Every project has the ongoing epic \"Ongoing work\", with no due date and never closed. A work item is backlog, todo, blocked (with a reason) or closed (done or dropped), and late past its due date. start is the day work on an epic or an item is planned to begin, and start and due sent together are one change. " +
			"An archived item is only read until it is restored. work_get also says how many comments an item has, how many are open and what the latest say; " +
			"my_work is the work assigned to you and the comments that name you and wait for your answer.",
		commands: []command{
			{CmdEpics, "Lists a project's epics with how their work stands.", whoTeam, "project! open attributes", `{"project": "prj_7c1f", "open": true}`},
			{CmdEpicCreate, "Adds an epic.", whoMember, "project! title! text owner start due ongoing attributes", `{"project": "prj_7c1f", "title": "Survey launch", "start": "2027-01-04", "due": "2027-02-01"}`},
			{CmdEpicUpdate, "Changes an epic, only what is sent.", whoMember, "ref! project title text owner start due epic_status sub_project attributes base_version", `{"ref": "WEB-3", "epic_status": "closed"}`},
			{
				CmdWorkList, "Lists work items of one project, or without project of every project you are on, a page at a time with total.", whoTeam,
				"project projects include_sub_projects epic states assignee assignees late due_when query attributes archived limit offset", `{"assignee": "me", "states": ["todo", "blocked"]}`,
			},
			{
				CmdWorkCounts, "Counts the work items each person or each project has, by state. It takes the filters of work_list.", whoTeam,
				"by closed_days project projects include_sub_projects epic states assignee assignees late due_when query attributes", `{"by": "project"}`,
			},
			{CmdWorkGet, "Reads an epic or a work item with its text, its history and its latest comments.", whoTeam, "ref! project", anItem},
			{
				CmdWorkCreate, "Adds one work item, or many with work_items.", whoMember, "project! title epic text state assignee start due blocked_reason blocked_by outcome attributes work_items",
				`{"project": "prj_7c1f", "title": "Booking form", "assignee": "omar@example.com", "state": "todo"}`,
			},
			{
				CmdWorkUpdate, "Changes one work item, or many with work_items, only what is sent.", whoMember,
				"ref project title epic text state assignee start due blocked_reason blocked_by outcome rank before after attributes base_version work_items", `{"ref": "WEB-42", "state": "closed", "outcome": "done"}`,
			},
			{
				CmdArchive, "Takes closed and backlog items off the board: one, many with work_items, or with closed_before every item of a project closed before a day.", whoLead,
				"ref project work_items closed_before", `{"project": "prj_7c1f", "closed_before": "2026-12-01"}`,
			},
			{CmdRestore, "Puts archived items back at the end of their column.", whoLead, "ref project work_items", anItem},
			{CmdStanding, "Says how a project or an epic is going: what is late, blocked, due after its epic, and closed lately.", whoTeam, "project epic ref", aProject},
			{CmdMyWork, "Reads the work assigned to you across your projects, and the comments that name you and that you have not answered.", whoAnyone, "", `{}`},
			{CmdSetKey, "Changes the key a project's references start with.", whoLead, "project! key!", `{"project": "prj_7c1f", "key": "WEB"}`},
		},
	},
	{
		name: "comments", says: "What people say about an epic, a work item or a page: a comment, its replies, and whether it is resolved. Name the item with ref, as WEB-42, or a page with project and page. " +
			"An address written as @omar@example.com tells that person, once.",
		commands: []command{
			{viaportal.CmdComments, "Lists the comments on an item with their replies, the one written in last first, with total and how many are open.", whoOpens, "ref project page open limit offset", `{"ref": "WEB-42", "open": true}`},
			{viaportal.CmdCommentAdd, "Writes a comment, or a reply with reply_to. News about the work goes here, and not in its text: what was done, what was found or decided, an answer to a question. " +
				"Name who waits for it with @ and their address; who follows the item is told too.", whoOpens, "ref project page reply_to body! attachments", `{"ref": "WEB-42", "body": "@omar@example.com the form needs a phone number"}`},
			{viaportal.CmdCommentUpdate, "Changes the text of your own comment or reply.", "Who wrote it.", "comment! body! attachments base_version", `{"comment": "evt_01HK", "body": "The form needs a phone number."}`},
			{viaportal.CmdCommentRemove, "Deletes a comment or a reply. It cannot be put back by an agent.", "Who wrote it, and Leads of the project.", ofComment, aComment},
			{viaportal.CmdCommentResolve, "Marks a comment with its replies as resolved.", whoOpens, ofComment, aComment},
			{viaportal.CmdCommentReopen, "Opens a resolved comment again.", whoOpens, ofComment, aComment},
			{viaportal.CmdFollow, "Follows an item, so new comments on it are told to you.", whoOpens, "ref project page", anItem},
			{viaportal.CmdUnfollow, "Stops following it; only a comment that names you is told to you.", whoOpens, "ref project page", anItem},
		},
	},
	{
		name: "logbooks", says: "What people record on a project, an epic or a work item, such as time or expenses, in the logbooks an administrator defined; there may be none. " +
			"logs answers their fields, and with ref or project what is recorded there and the budget it is compared with. An entry equal to one there is is not recorded twice unless again is set, " +
			"and one with a key only once however often it is sent.",
		commands: []command{
			{logtool.CmdLogs, "Lists the logbooks with their fields and, with ref or project, the totals there, the budget and what you may record.", whoTeam, "ref project", anItem},
			{logtool.CmdList, "Lists entries with their totals, the newest day first.", whoTeam, "log ref project person from to limit offset", `{"ref": "WEB-42", "log": "time"}`},
			{
				logtool.CmdAdd, "Records one entry, or several with entries, and answers the new totals.", "Members and Leads; for somebody else a Lead, or a logbook that lets Members.",
				"log values ref project person day note key again entries", `{"log": "time", "ref": "WEB-42", "values": {"time": "1h 30m"}, "note": "Booking form"}`,
			},
			{logtool.CmdUpdate, "Changes an entry, only what is sent. ref moves it to that epic or work item, or with the project's id to the project itself; project alone moves only an entry of another project.", whoOwn, "entry! values person day note ref project base_version", `{"entry": "le_3f0c", "values": {"time": "2h"}}`},
			{logtool.CmdRemove, "Deletes an entry. log_restore puts it back for ten minutes.", whoOwn, ofEntry, anEntry},
			{viaportal.CmdLogRestore, "Puts back an entry you deleted in the last ten minutes.", "Who deleted it.", ofEntry, anEntry},
			{viaportal.CmdLogHistory, "Reads each change of an entry: who made it, when, and what it held before and after.", whoTeam, ofEntry, anEntry},
			{viaportal.CmdLogOn, "Turns a logbook on for a project, and for the projects below it that did not choose.", whoLead, ofLogbook, aLogbook},
			{viaportal.CmdLogOff, "Turns it off: it takes no more entries there, and the ones it has stay and count.", whoLead, ofLogbook, aLogbook},
			{
				logtool.CmdClose, "Closes the days of a logbook on a project and everything below it, up to and with day: nobody adds, changes or deletes an entry of a closed day. Without expected it closes nothing and answers how many entries it covers.", whoLead,
				"project! log! day! expected", `{"project": "prj_7c1f", "log": "time", "day": "2026-11-30", "expected": 42}`,
			},
			{logtool.CmdOpen, "Opens the closed days of a logbook on a project again.", whoLead, ofLogbook, aLogbook},
		},
	},
	{
		name: "reports", says: "What the entries of a logbook add up to, or how many work items there are, by rows and columns. A saved report is its choices, never figures: " +
			"each reader gets those of the projects they open.",
		commands: []command{
			{
				logtool.CmdReport, "Adds up a field, or counts entries or work items, by rows and columns; with row or column it lists what a figure counts, and with saved it reads a saved report.", whoTeam,
				"log saved show rows columns report_states dates project from to currency row column limit offset", `{"log": "work_items", "rows": "person", "columns": "state"}`,
			},
			{logtool.CmdSaved, "Lists the reports you saved and the ones shared with you.", whoTeam, "", `{}`},
			{
				logtool.CmdSave, "Saves the choices of a report under a name, or with saved changes, renames or shares one of yours.", "The person who saved it. Sharing with a project takes Member or Lead on it.",
				"name saved log show rows columns report_states dates project currency shared shared_with", `{"name": "Open work by person", "log": "work_items", "rows": "person"}`,
			},
			{logtool.CmdDrop, "Deletes a saved report.", "The person who saved it, and administrators for one that is shared.", "saved!", `{"saved": "Open work by person"}`},
		},
	},
}

// Commands is every command, in the order the schema lists them; help first.
var Commands = func() []string {
	out := []string{CmdHelp}
	for _, a := range areas {
		for _, c := range a.commands {
			out = append(out, c.name)
		}
	}
	return out
}()

// needed is an argument of a command and whether the command needs it.
type needed struct {
	name     string
	required bool
}

// takes is the arguments of a command.
func (c command) takes() []needed {
	list := strings.Fields(c.args)
	out := make([]needed, len(list))
	for i, a := range list {
		name, required := strings.CutSuffix(a, "!")
		out[i] = needed{name: name, required: required}
	}
	return out
}

// takenBy is the commands that take an argument.
func takenBy(argument string) []string {
	var out []string
	for _, a := range areas {
		for _, c := range a.commands {
			if slices.ContainsFunc(c.takes(), func(n needed) bool { return n.name == argument }) {
				out = append(out, c.name)
			}
		}
	}
	return out
}

// description is the tool's: what a project is, and the areas with their
// commands.
var description = func() string {
	said := make([]string, 0, len(areas))
	for _, a := range areas {
		names := make([]string, len(a.commands))
		for i, c := range a.commands {
			names[i] = c.name
		}
		said = append(said, strings.ToUpper(a.name[:1])+a.name[1:]+" ("+strings.Join(names, ", ")+"): "+a.says)
	}
	return "Projects: a team's place for a piece of work and everything made for it. Every operation on a project is a command of this tool. " +
		"Start with list, then get. command=help with about, a command or an area, answers that one alone: its arguments, who may use it and an example. " +
		"A project you are on no team of is answered as missing. Answers carry portal_url, the address a person opens the project, page or item at.\n\n" +
		strings.Join(said, "\n\n") +
		"\n\nThe knowledge page mcp:knowledge_page:platform-projects-and-attributes shows how to write and find values."
}()
