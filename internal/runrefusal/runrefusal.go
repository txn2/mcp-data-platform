// Package runrefusal is the one list of the tool calls a managed-script run
// may never make (#2961). The tools refuse from it when a run calls them, the
// save of a script refuses a call it can read in the source, and a script's
// test refuses a successful answer declared for one, so a command refused in
// a run is refused at save with no second list to edit.
package runrefusal

import (
	"fmt"
	"slices"
	"strings"
)

// The tools a run may not call freely.
const (
	ManageScript      = "manage_script"
	RunScript         = "run_script"
	ManageSite        = "manage_site"
	ManageApplication = "manage_application"
	ManageApproval    = "manage_approval"
	ManageChat        = "manage_chat"
)

// StartAnother is how one script starts another, said wherever a run is
// refused starting one.
const StartAnother = "To start another script from this one, write a row to an outbox table in an application database, " +
	"have a webhook source read that table, and give the second script a webhook handler on that source."

// The reads every tool here has.
const (
	cmdGet  = "get"
	cmdList = "list"
)

const (
	why = " cannot be called from inside a script run: "

	noRun = "a run waiting on a run it started holds a worker slot while it waits, and runs waiting on each other can hold every slot there is. " +
		"Do the work in this script, or give the second script its own schedule. " + StartAnother
	noCall = "it sends the request as a signed-in person, and a run is not one. Call a function the endpoint's script and this one both load, " +
		"or send the request through a connection to the endpoint's address."
	noAuthoring = "a run may read the script surface but never change what exists or what will execute. A script that could write a script " +
		"could schedule unbounded work, and a script that could edit itself would capture the roles it is running with as a new version's authority. " +
		"Make the change from your own session. " + StartAnother
	noSiteMove = "an automation never releases. Data a page shows belongs in a resource folder the site mounts (manage_site update with media): " +
		"the page loads the file and the script calls manage_resource replace_content, which shows at once. " +
		"Pages and code are promoted from a person's session."
	noAppRelease = "an automation never releases. A script changes data: rows in the application's tables, or a file in a resource folder a site " +
		"mounts (manage_resource replace_content), which shows at once. Release from your own session."
	noApproval = "a run never asks for or decides an approval. Do it from your own session."
	noChat     = "a chat is read and written by the people in it, each with their own assistant, and a run is nobody's. " +
		"To tell somebody what a run did, call platform.notify."
	onlyThese = "a run may use only these commands of "
)

// rule is what a run may do with one tool. Exactly one of allowed and refused
// is set, or neither for a tool a run may not call at all.
type rule struct {
	// allowed is the commands a run may issue; every other is refused, one
	// added to the tool later included.
	allowed []string
	// moves is the refused commands that reason is about: they change what
	// people are served. The refusal of any other names allowed (#3744).
	moves []string
	// refused is the commands a run may not issue, each with the reason.
	refused map[string]string
	// values refuses a command only for some values of a second argument.
	values map[string]valueRule
	// reason is why, where refused does not say.
	reason string
}

// valueRule refuses a command whose argument arg is one of values.
type valueRule struct {
	arg    string
	values []string
	reason string
}

// A constant table.
var rules = map[string]rule{
	RunScript: {reason: noRun},
	// A draft runs as the person who drafts, and keeps what it was answered: with a
	// chat in it, what was said there would be kept outside the chat (#3603).
	ManageChat: {reason: noChat},
	// A run may read the script surface, because reading changes nothing. It
	// may not author, edit, delete, schedule or cancel (#1419): a run that can
	// create a script and set a cadence can start unbounded work across runs,
	// and one that could patch a script would write a version capturing the
	// roles it runs with under its owner's address.
	ManageScript: {
		refused: map[string]string{
			"create": noAuthoring, "update": noAuthoring, "patch": noAuthoring, "delete": noAuthoring,
			"handler_set": noAuthoring, "handler_enable": noAuthoring, "handler_disable": noAuthoring,
			"handler_delete": noAuthoring, "handler_environment": noAuthoring,
			"cancel_run": noAuthoring, "mark_looked_at": noAuthoring, "run_draft": noRun, "handler_call": noCall,
		},
		// Reset from a run, state would step around save_state's
		// compare-and-set.
		values: map[string]valueRule{"state": {arg: "state_action", values: []string{"set", "clear"}, reason: noAuthoring}},
	},
	// Reading, publish and patch, which write dev: a build publishes to an
	// environment that needs no approval, and export, which files a release's
	// zip in the library of the script's author (#3744). Anything that changes
	// what a public address serves is a person's.
	ManageSite: {
		allowed: []string{
			cmdGet, cmdList, "releases", "deployments", "domains", "imports", "build_report", "symbolicate", "branch_check", "check_paths", "compare", "publish",
			"outline", "locate", "get_content", "stats", "diff", "patch", "export",
		},
		moves: []string{
			"promote", "rollback", "release_branch", "crawl", "update", "delete",
			"set_environment", "remove_environment", "add_domain", "set_domain", "remove_domain",
		},
		reason: noSiteMove,
	},
	ManageApplication: {
		allowed: []string{cmdGet, cmdList, "releases", "identity_providers", "sessions"},
		moves: []string{
			"create", "update", "delete", "add_part", "remove_part", "set_part", "release", "rollback", "import", "prepare",
			"promote", "add_environment", "remove_environment", "set_environment",
		},
		reason: noAppRelease,
	},
	ManageApproval: {allowed: []string{cmdList, cmdGet}, moves: []string{"submit", "decide"}, reason: noApproval},
}

// Reason is why a run may not call tool with args, "" when it may. A command
// that is not text, as one a script computes is not when its source is read,
// is refused only by the call itself.
func Reason(tool string, args map[string]any) string {
	r, ok := rules[tool]
	if !ok {
		return ""
	}
	if r.allowed == nil && r.refused == nil {
		return tool + why + r.reason
	}
	command, ok := args["command"].(string)
	if !ok {
		return ""
	}
	if r.allowed != nil {
		return r.unlisted(tool, command)
	}
	if reason, refused := r.refused[command]; refused {
		return tool + " " + command + why + reason
	}
	v, ok := r.values[command]
	if value, _ := args[v.arg].(string); ok && slices.Contains(v.values, value) {
		return fmt.Sprintf("%s %s %s%s%s", tool, command, value, why, v.reason)
	}
	return ""
}

// unlisted is Reason for a tool a run may use only the allowed commands of.
func (r rule) unlisted(tool, command string) string {
	switch {
	case slices.Contains(r.allowed, command):
		return ""
	case slices.Contains(r.moves, command):
		return tool + " " + command + why + r.reason
	}
	return tool + " " + command + why + onlyThese + tool + ": " + strings.Join(r.allowed, ", ") + "."
}

// Command is Reason for a call known by its tool and command.
func Command(tool, command string) string {
	return Reason(tool, map[string]any{"command": command})
}

// Named is the call a Reason refuses, as "manage_script handler_disable".
func Named(reason string) string {
	call, _, _ := strings.Cut(reason, why)
	return call
}

// Arguments are the arguments of a call that decide whether it is refused.
func Arguments() []string {
	out := []string{"command"}
	for _, r := range rules {
		for _, v := range r.values {
			if !slices.Contains(out, v.arg) {
				out = append(out, v.arg)
			}
		}
	}
	return out
}
