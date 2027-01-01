// Package personarun is the one list of what a tool call does when an
// administrator runs it with the rights of a persona (#3443): whether those
// rights are the only ones at work, or the call starts or changes something
// that works with somebody else's.
//
// Every tool the platform registers is in the list, and every command of a
// tool that has commands. test/structure fails on one that is not, and a call
// the list does not have is refused.
package personarun

import (
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/toolwrite"
)

// thisPlatform is the connection that calls the platform's own API, where a
// person can start and change what works with their own rights.
const thisPlatform = "platform-admin"

// Why a call cannot be run with the rights of a persona.
const (
	whyPlatform   = "The connection “" + thisPlatform + "” is this platform itself and always uses the permissions of the caller, so “Run as” cannot show what a persona would get. Choose your own access."
	whyAutomation = "Automations run with the permissions of the person who owns them, so “Run as” cannot show what a persona would get. Choose your own access."
	whyApp        = "The automations of an application run with the permissions of the people who own them, so an application cannot be changed with “Run as”. Choose your own access."
	whySite       = "The pages of a site can call automations, and its preview image is created with the permissions of its owner, so a site cannot be changed or captured with “Run as”. Choose your own access."
	whyApproval   = "An approval can start an automation, which runs with the permissions of the person who owns it, so approvals are not possible with “Run as”. Choose your own access."
	whyChat       = "A chat belongs to the people in it and is read and written by each of them alone, so chats are not possible with “Run as”. Choose your own access."
	whyUnknown    = "It is unknown which permissions this call would use, so it cannot be run with “Run as”. Choose your own access."
)

// rule is one tool. Without arg the whole tool is in starts or in neither;
// with it each command is in one of the three lists.
type rule struct {
	// arg is the argument that names the command.
	arg string
	// only are the commands that work with the rights of the persona alone.
	only []string
	// starts are those that may start an automation of somebody else: one on
	// the connection, or one that waits for a new version of a file.
	starts []string
	// never are those that are refused, and why the reason.
	never []string
	why   string
	// all is set for a tool without commands that may start one.
	all bool
}

// The arguments that name a command.
const (
	argAction  = "action"
	argCommand = "command"
)

// words are the commands named in lines, with a space between them.
func words(lines ...string) []string { return strings.Fields(strings.Join(lines, " ")) }

// tools is the list.
var tools = map[string]rule{
	"platform_info":    {},
	"list_connections": {},
	"search":           {},
	"fetch":            {},
	"memory_capture":   {},
	"apply_knowledge":  {},

	// A call on a connection passes the automations that watch it. An export
	// also saves a file.
	"trino_query":          {all: true},
	"trino_browse":         {all: true},
	"trino_describe_table": {all: true},
	"trino_execute":        {all: true},
	"trino_export":         {all: true},
	"s3_list":              {all: true},
	"api_discover":         {all: true},
	"api_invoke_endpoint":  {all: true},
	"api_export":           {all: true},
	"graphql_discover":     {all: true},
	"graphql_query":        {all: true},
	"graphql_export":       {all: true},
	"save_asset":           {all: true},

	"run_script": {why: whyAutomation},

	"s3_object":       {arg: argAction, starts: words("get metadata presign put copy delete")},
	"manage_table":    {arg: argAction, starts: words("list check register unregister")},
	"manage_schema":   {arg: argCommand, starts: words("status plan history describe add apply down")},
	"notify":          {arg: argAction, only: words("list send publish")},
	"memory_manage":   {arg: argCommand, only: append(words("list review_stale review_duplicates update forget consolidate"), "")},
	"manage_feedback": {arg: argAction, only: words("list get create reply resolve request_validation respond_validation edit update delete report")},
	"manage_prompt": {arg: argCommand, only: words(
		"list get use locate get_content outline stats diff",
		"create update delete patch attach_script detach_script",
	)},
	"manage_project": {arg: argCommand, only: words(
		"list get items knowledge read_page attributes projects_of timeline",
		"epics work_list work_counts work_get standing my_work",
		"create update delete set_member remove_member link unlink relate unrelate add_page update_page",
		"epic_create epic_update work_create work_update work_archive work_restore set_key",
		"logs log_add log_update log_remove log_restore log_history log_list log_on log_off log_close log_open report reports report_save report_remove",
		"help page_versions page_move page_remove group_on group_off",
		"comments comment_add comment_update comment_remove comment_resolve comment_reopen follow unfollow",
		"dates date_set date_remove",
	)},
	"manage_chat": {arg: argCommand, never: words("list read search send edit delete react mark_read about read_file"), why: whyChat},
	"manage_resource": {
		arg:  argAction,
		only: words("get list download_link delete outline locate get_content stats diff"),
		// What is sent to an upload link becomes a file.
		starts: words("create replace_content patch update copy move extract upload_link"),
	},
	"manage_asset": {
		arg: argAction,
		only: words(
			"list get list_versions search provenance locate get_content outline stats diff",
			"list_shares share revoke_share list_collections get_collection create_collection update_collection",
			"delete_collection set_sections",
			"list_recents list_favorites list_trash list_views run_view",
			"delete restore verify unverify publish_version unpublish",
		),
		// A capture and an export can be saved as a file.
		starts: words("update patch revert capture export"),
	},
	"manage_approval": {
		arg:   argCommand,
		only:  words("list get submit"),
		never: []string{"decide"}, why: whyApproval,
	},
	"manage_application": {
		arg:  argCommand,
		only: words("get list releases variables identity_providers sessions"),
		never: words(
			"create update delete add_part remove_part set_part release rollback export import",
			"promote add_environment remove_environment set_environment set_variable delete_variable prepare",
			"set_identity_provider remove_identity_provider end_sessions",
		),
		why: whyApp,
	},
	"manage_site": {
		arg: argCommand,
		only: words(
			"get list releases deployments domains imports build_report symbolicate",
			"branch_check check_paths compare typecheck outline locate get_content stats diff",
		),
		starts: []string{"export"},
		// A capture calls the endpoints of the page as the person, and signs
		// in to an application as the account they confirmed there.
		never: words(
			"create update delete set_environment publish patch promote rollback release_branch close_branch",
			"add_domain set_domain remove_domain crawl grant revoke remove_environment capture",
		),
		why: whySite,
	},
	"manage_script": {
		arg: argCommand,
		only: words(
			"help list get get_content locate outline stats diff versions validate test",
			"runs get_run recording handler_list handler_get",
		),
		// A draft can call every tool, those refused here among them.
		never: words(
			"run_draft create update delete patch cancel_run mark_looked_at form_preview state handler_test",
			"handler_set handler_enable handler_disable handler_delete handler_environment handler_call",
		),
		why: whyAutomation,
	},
}

// Refused is why a call cannot be run with the rights of a persona, empty for
// one that can.
func Refused(tool string, args map[string]any) string {
	if connection, _ := args["connection"].(string); strings.EqualFold(strings.TrimSpace(connection), thisPlatform) {
		return whyPlatform
	}
	r, known := find(tool)
	switch {
	case !known:
		return whyUnknown
	case r.arg == "":
		return r.why
	}
	command, stated := args[r.arg].(string)
	switch {
	case args[r.arg] != nil && !stated:
		return whyUnknown
	case strings.EqualFold(command, toolwrite.HelpVerb), slices.Contains(r.only, command), slices.Contains(r.starts, command):
		return ""
	case r.why != "":
		return r.why
	}
	return whyUnknown
}

// StartsOthers reports whether a call may start an automation, which runs with
// the rights of its owner whoever makes the call.
func StartsOthers(tool string, args map[string]any) bool {
	r, known := find(tool)
	if !known || r.arg == "" {
		return r.all || !known
	}
	command, _ := args[r.arg].(string)
	return slices.Contains(r.starts, command) || slices.Contains(r.never, command)
}

// find is the rule of a tool. A tool of a connected server is on that server's
// connection.
func find(tool string) (rule, bool) {
	r, known := tools[tool]
	if !known && strings.Contains(tool, "__") {
		return rule{all: true}, true
	}
	return r, known
}

// Limits is what of a tool cannot be run with the rights of a persona.
type Limits struct {
	// Never is a tool that cannot be run this way at all.
	Never bool `json:"never" example:"false"`
	// Argument is the argument whose value decides, and Refused the values
	// that cannot be used. Both are empty for a tool every call of which can.
	Argument string   `json:"argument,omitempty" example:"command"`
	Refused  []string `json:"refused" example:"handler_set,run_draft"`
	// Why is the reason, as a sentence.
	Why string `json:"why,omitempty" example:"Automations run with the permissions of the person who owns them."`
}

// LimitsOf is what of a tool cannot be run with the rights of a persona.
func LimitsOf(tool string) Limits {
	r, known := find(tool)
	switch {
	case !known:
		return Limits{Never: true, Refused: []string{}, Why: whyUnknown}
	case len(r.never) > 0:
		return Limits{Argument: r.arg, Refused: slices.Sorted(slices.Values(r.never)), Why: r.why}
	}
	return Limits{Never: r.why != "", Refused: []string{}, Why: r.why}
}

// Missing says what of a tool is not in the list, one sentence each. enumOf
// answers the values a tool's schema admits for an argument.
func Missing(tool string, enumOf func(arg string) ([]string, bool)) []string {
	r, listed := tools[tool]
	if !listed {
		return []string{tool + " is not in the list"}
	}
	for _, arg := range []string{argCommand, argAction} {
		if _, has := enumOf(arg); has && r.arg != arg {
			return []string{tool + " has commands in " + arg + " and the list does not name them"}
		}
	}
	if r.arg == "" {
		return nil
	}
	commands, _ := enumOf(r.arg)
	var out []string
	for _, command := range commands {
		if !slices.Contains(slices.Concat(r.only, r.starts, r.never), command) {
			out = append(out, tool+" "+r.arg+"="+command+" is not in the list")
		}
	}
	return out
}
