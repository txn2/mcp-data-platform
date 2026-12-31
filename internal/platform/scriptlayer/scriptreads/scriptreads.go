// Package scriptreads is which commands of manage_script read each of its
// arguments, and the refusal of a call that sends one its command does not
// read (#3688).
package scriptreads

import (
	"encoding/json"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/cmdargs"
	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
)

// The commands named more than twice below.
const (
	cmdRunDraft   = "run_draft"
	cmdUpdate     = "update"
	cmdDiff       = "diff"
	cmdList       = "list"
	cmdValidate   = "validate"
	cmdPatch      = "patch"
	cmdLocate     = "locate"
	cmdGetContent = "get_content"
	cmdRuns       = "runs"
	cmdState      = "state"
)

// The commands that take the same arguments, named for what they do.
var (
	// drafting is a source sent, edited or saved, acted on without saving it.
	drafting = []string{cmdRunDraft, "test", cmdValidate}
	saving   = []string{"create", cmdUpdate}
	// ofScript name one script and its owner.
	ofScript = slices.Concat(drafting, []string{
		cmdUpdate, "delete", "get", cmdPatch, cmdLocate, cmdGetContent, "outline", "stats", cmdDiff, "versions", cmdRuns, cmdState,
		handlercmd.Set, handlercmd.List, handlercmd.FormPreview,
	})
	set  = []string{handlercmd.Set}
	test = []string{handlercmd.Test}
	call = []string{handlercmd.Call}
	list = []string{cmdList}
)

// Table is the commands of manage_script that read each of its arguments. An
// argument the schema publishes is here, or a test fails: a command that is sent
// one it does not read refuses it (#3688).
var Table = cmdargs.Table{
	"name":        append([]string{"create"}, ofScript...),
	"owner_email": append([]string{cmdList}, ofScript...),

	// A script's own fields.
	"source":          slices.Concat(saving, drafting, []string{handlercmd.FormPreview}),
	"source_ref":      slices.Concat(saving, drafting),
	"params":          slices.Concat(saving, drafting, []string{cmdPatch}),
	"display_name":    append([]string{cmdPatch}, saving...),
	"description":     append([]string{cmdPatch}, saving...),
	"category":        append([]string{cmdPatch, cmdList}, saving...),
	"tags":            append([]string{cmdPatch, cmdList}, saving...),
	"enabled":         {cmdUpdate, cmdPatch, handlercmd.Set},
	"exclusive":       {cmdUpdate, cmdPatch},
	"status":          {cmdUpdate, cmdList},
	"superseded_by":   {cmdUpdate},
	"change_summary":  append([]string{cmdPatch, cmdValidate}, saving...),
	"user_agreed":     append([]string{cmdPatch, cmdValidate}, saving...),
	"rename_to":       {cmdUpdate},
	"reason":          {cmdUpdate},
	"add_group":       {cmdUpdate},
	"remove_group":    {cmdUpdate},
	"clear_values":    {cmdUpdate},
	"attributes":      {cmdUpdate, cmdList},
	"discard_pending": append([]string{cmdPatch, cmdUpdate}, drafting...),
	"base_version":    append([]string{cmdPatch, cmdUpdate}, drafting...),
	"edits":           append([]string{cmdPatch}, drafting...),
	"dry_run":         append([]string{cmdPatch}, drafting...),
	"verbose":         append([]string{cmdPatch, cmdValidate, cmdDiff}, saving...),
	"names":           {cmdPatch, cmdLocate},
	"scripts":         {cmdPatch, cmdLocate},

	// Listing.
	"search": list, "brief": list, "library": list, "behind_on": list, "project": {cmdList, handlercmd.Set}, "include_sub_projects": list,
	"limit": {cmdList, cmdLocate, cmdRuns, handlercmd.List},

	// Reading the source.
	"find": {cmdLocate}, "pattern": {cmdLocate}, "context_bytes": {cmdLocate}, "context_lines": {cmdLocate},
	"section": {cmdLocate, cmdGetContent}, "selector": {cmdLocate, cmdGetContent}, "occurrence": {cmdLocate, cmdGetContent},
	"line_start": {cmdGetContent}, "line_end": {cmdGetContent},
	"from_version": {cmdDiff}, "to_version": {cmdDiff},

	// Runs and state.
	"args":            {cmdRunDraft, handlercmd.Set},
	"allow_writes":    {cmdRunDraft},
	"application":     {cmdRunDraft, cmdLocate},
	"timeout_seconds": {cmdRunDraft, handlercmd.Set},
	"run_id":          {"get_run", "cancel_run", "recording", runlooked.Command},
	"include_state":   {"get_run"},
	"run_status":      {cmdRuns},
	"note":            {runlooked.Command},
	"state_action":    {cmdState},
	"state":           {cmdState},

	// Handlers.
	"kind":        {handlercmd.Set, handlercmd.List},
	"handler":     {handlercmd.Set, handlercmd.Get, handlercmd.Enable, handlercmd.Disable, handlercmd.Delete, handlercmd.Environment},
	"environment": {handlercmd.Set, handlercmd.Environment, handlercmd.Call},
	"cron":        set, "timezone": set, "ends_on": set, "file": set, "approvers": set,
	"sub_projects": set, "events": set, "only_when": set,
	// update answers event_source by naming handler_set.
	"event_source": {handlercmd.Set, cmdUpdate},
	"operations":   set, "personas": set, "users": set, "everyone": set, "conditions": set, "timeout_ms": set, "on_failure": set,
	"items_path": set, "writes": set, "protected": set, "order": set, "plan": set, "plan_margin": set, "approve": set, "version": set,
	"methods": set, "auth_mode": set, "callers": set, "token_audiences": set, "bot_check": set, "checked_methods": set,
	"max_memory_bytes": set, "max_body_bytes": set, "allowed_origins": set, "rate_limit": set, "caller_rate_limit": set,
	"response_mode": set, "page_cdns": set, "page_frame_origins": set, "page_connect_origins": set, "page_form_origins": set,
	"ip_rate_limit": set, "decrypt_personas": set,
	"endpoint":        {handlercmd.Set, handlercmd.Call},
	"path":            {handlercmd.Set, handlercmd.Call},
	"connection":      {handlercmd.Set, handlercmd.Test},
	"preview_version": {handlercmd.FormPreview},
	"tool":            test, "arguments": test, "as_user": test, "as_persona": test, "at": test, "result": test,
	"method": call, "query": call, "body": call, "binary_body": call,
}

// Refusal is why a call of command is refused for an argument it does not read,
// "" when there is none.
func Refusal(command string, raw json.RawMessage) string {
	refusal := Table.Refusal(command, raw)
	if refusal != "" && command == cmdRunDraft && slices.Contains(sentNames(raw), "environment") {
		refusal += " A draft runs in the application's first environment; a later one runs what its release holds."
	}
	return refusal
}

func sentNames(raw json.RawMessage) []string {
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)
	names := make([]string, 0, len(sent))
	for name, value := range sent {
		if string(value) != "null" {
			names = append(names, name)
		}
	}
	return names
}
