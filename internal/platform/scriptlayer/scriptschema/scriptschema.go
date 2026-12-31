// Package scriptschema is the input schemas of manage_script and run_script,
// apart from the package that answers them for its size budget.
package scriptschema

import (
	"fmt"
	"maps"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/runview"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/several"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

const (
	fieldName     = "name"
	fieldStatus   = "status"
	fieldSource   = "source"
	fieldOwner    = "owner_email"
	fieldCategory = "category"
	fieldTags     = "tags"
	fieldCommand  = "command"
)

// JSON schema key constants used in manageScriptSchema.
const (
	keyType        = "type"
	keyDescription = "description"
	keyEnum        = "enum"
	keyItems       = "items"
	valString      = "string"
	valArray       = "array"
	valObject      = "object"
	valInteger     = "integer"
	valBoolean     = "boolean"
)

// Manage is the closed input schema. It is written out rather than
// generated so the command enum, the argument descriptions, and the shared
// textpatch grammar all reach the model, and so unknown arguments are refused
// instead of silently dropped (#1057).
func Manage(commands []string) any {
	props := map[string]any{
		fieldCommand: map[string]any{
			keyType: valString,
			keyEnum: commands,
			keyDescription: "The operation to perform. Call 'help' first if you have not written a " +
				"script for this platform before: it states the dialect and what is available.",
		},
		fieldName: map[string]any{
			keyType:        valString,
			keyDescription: "Script name (lowercase letters, digits, hyphens, underscores), or, for a saved script, the mcp:script:<id> reference search returns.",
		},
		"display_name": map[string]any{
			keyType:        valString,
			keyDescription: fmt.Sprintf("Human-readable display name, at most %d characters.", script.MaxDisplayNameLen),
		},
		keyDescription: map[string]any{
			keyType: valString,
			keyDescription: "What the script is for, in markdown. This is documentation rather than a " +
				"caption: write what the script produces, what each parameter means in the reader's " +
				"terms, what it assumes about the data, and anything somebody re-reading it in six " +
				"months would need. It is rendered as markdown on the script's page and is part of " +
				"what search matches the script on.",
		},
		fieldCategory: map[string]any{
			keyType: valString,
			keyDescription: "One lowercase slug filing the script under a category (letters, digits and " +
				"hyphens, starting with a letter), which the listings filter on. Reuse an existing " +
				"category from list rather than coining a near-duplicate; send an empty string to " +
				"file the script under nothing.",
		},
		fieldSource: map[string]any{
			keyType: valString,
			keyDescription: "The Starlark source. Call 'help' for the dialect contract and worked examples. " +
				"validate, test and run_draft act on this source when it is sent, else on your pending change " +
				"to the script, else on its saved version, which is how an edit is checked and executed before it " +
				"becomes the version run_script and a schedule execute; send edits instead to change part of it. run_draft also runs source sent under a " +
				"name you have no saved script by, as the script it would be saved as: its args bind " +
				"against the params sent with it, it reads empty state, and nothing is saved.",
		},
		"params": map[string]any{
			keyType: valArray,
			keyDescription: "Typed parameter contract: {name, type: string|int|float|bool|date|enum|connection|list|date_range, required, default, description, values}. " +
				"A connection parameter takes the name of a platform connection; the surfaces that ask for one offer the set this script may reach. " +
				"A list takes items (string|int|float|date|enum; an enum list lists values) and optional min_items/max_items, binds a JSON array, and reaches the script as a list that platform.query binds as IN (...). " +
				"A date_range binds {\"from\": \"YYYY-MM-DD\", \"to\": \"YYYY-MM-DD\"} with from on or before to. " +
				"Form metadata: label (the field's name; description is its help text), order, group, min/max (numbers and dates), pattern (strings, anchored) with pattern_help (what it asks for, in words), and ui (an opaque hint stored for whatever builds the form). " +
				"bind: \"caller.<claim>\" takes the value from the calling identity (an API key's attribute, an OIDC claim) instead of the arguments: an argument for it is refused, a caller without the claim cannot run the script, and it cannot be scheduled.",
			keyItems: map[string]any{keyType: valObject},
		},
		fieldOwner: map[string]any{keyType: valString, keyDescription: "Owner of the script, to address another person's. A read or run that names none finds the one script with the name when you have none by it; a change to another person's script always names its owner. Anyone may read another person's script this way with get, get_content, outline, stats, locate, diff and versions; only an admin may run it, change it or its handlers, or read its runs and state. On list it narrows the list to that person's scripts."},
		fieldTags: map[string]any{
			keyType: valArray, keyItems: map[string]any{keyType: valString},
			keyDescription: "Free-form tags. On list they narrow the result to the scripts carrying any of them.",
		},
		"enabled": map[string]any{keyType: valBoolean, keyDescription: "For update and patch: whether the script is available. For handler_set: whether the handler is on; one that is there keeps what it has when this is left out, and a new one is on."},
		"exclusive": map[string]any{keyType: []string{valString, valBoolean}, keyEnum: []any{"off", "refuse", "queue", true, false}, keyDescription: "Set with update: whether the script's runs may overlap, whatever starts them. " +
			"refuse: while a run is pending or running, a scheduled fire is recorded as skipped_overlap naming that run, and run_script and a portal run are refused naming it, with nothing queued. " +
			"queue: another run is accepted and stays pending until no other run of the script is running, then runs; use it to start several runs by hand against an upstream that takes one request at a time. " +
			"off (the default): runs of one script may overlap (a run_script run beside a scheduled one, or two run_script runs), and the state check at save time is the only guard: the later run fails with state_conflict after its side effects have happened. " +
			"true and false are read as refuse and off."},
		"event_source": map[string]any{keyType: valString, keyDescription: "For handler_set kind=webhook: the webhook source the script runs for. Each event it stores (a post, a form submission, a filed message) enqueues one run, trigger event, reading run.event (id, type, key, received_at, source, payload) under the script's saved roles; " +
			"one run per event id, at most scripts.events.max_queued waiting for this handler (past it, skipped_backlog), one at a time when exclusive. Several scripts may run for one source and one script for several. An administrator names any source; the owner only their own form's (form-<endpoint>)."},
		"environment":   map[string]any{keyType: valString, keyDescription: "For handler_set kind=schedule, webhook, data or project, and handler_environment: the application environment (dev, prod, ...) the handler runs in, on a script an application holds: its runs execute the version that environment's release pins and read its variables through platform.env (#2696). A new handler that names none runs in the application's last environment. For handler_call: the environment the request runs in, required on an application's endpoint."},
		fieldStatus:     map[string]any{keyType: valString, keyEnum: []string{script.StatusActive, script.StatusDeprecated, script.StatusSuperseded}, keyDescription: "Lifecycle transition to apply."},
		"superseded_by": map[string]any{keyType: valString, keyDescription: "Name of the replacing script when superseding."},
		"search":        map[string]any{keyType: valString, keyDescription: "Substring filter for list."},
		"limit":         map[string]any{keyType: valInteger, keyDescription: "Maximum rows for list (at most 200; a cut list reports total), or matches for locate."},
		"brief":         map[string]any{keyType: valBoolean, keyDescription: "On list, each script's id, name, display name, owner, category, tags, status and version, without its description."},
		"args": map[string]any{
			keyType: valObject,
			keyDescription: "Parameter values for run_draft, or the bound values a schedule handler fires with, " +
				"checked against the script's declared params. A schedule's value may contain " +
				script.FireDateToken + ", which expands to the date of the fire in the schedule's timezone; so do ${fire_date-7} (days before it) and ${last_month_first} and ${last_month_last}, also as the from and to of a date_range.",
		},
		"application": map[string]any{
			keyType: valString,
			keyDescription: "For run_draft: the application (name or id) to draft in, for a script that is not one of " +
				"its parts yet. The draft runs in the application's first environment, as its run role with that " +
				"environment's schema as the search path, so unqualified SQL (FROM invoices) reads that " +
				"environment's tables. A script already a part of an application drafts in its first environment " +
				"without it. The application's owner and administrators may. " +
				"For locate, in place of name: the application whose scripts to search.",
		},
		"allow_writes": map[string]any{
			keyType: valBoolean,
			keyDescription: "For run_draft: let the draft persist. A draft refuses write-class calls " +
				"(manage_resource create, manage_table register, api_export, trino_execute and the rest) " +
				"and previews every platform.export, so a landing pipeline can be exercised without " +
				"landing. Set it when the next step of the pipeline reads what the last one created: " +
				"the run then writes for real, platform.export included, so an export to resources " +
				"hands back the reference to register and a register= argument makes the table, and " +
				"the response lists each distinct call under writes with its count and every written output under exports " +
				"with preview false. platform.save_state still reports the state rather than saving " +
				"it. A draft of a script that is not saved yet cannot write to the portal destination, " +
				"which is the saved script's own asset; it can write to resources and to a bucket.",
		},
		"change_summary": map[string]any{
			keyType: valString,
			keyDescription: "For create, update and patch: what this version of the automation will do " +
				"differently, in plain words for the person it runs for, not code. A save whose replay of " +
				"the script's recent runs or whose reach differs from the saved version is refused " +
				"without it, naming the differences; validate lists them without saving.",
		},
		"user_agreed": map[string]any{
			keyType: valBoolean,
			keyDescription: "With change_summary: true once the person the automation runs for has " +
				"read the summary and agreed to the change. Both are kept on the version.",
		},
		"discard_pending": map[string]any{
			keyType: valBoolean,
			keyDescription: "For patch, validate, test and run_draft: drop your pending change to this script (an edit a save refused, " +
				"or edits you drafted, which these otherwise carry on from) and act on the saved version.",
		},
		"cron": map[string]any{
			keyType: valString,
			keyDescription: "For handler_set kind=schedule: the cadence, a standard five-field cron expression " +
				"(\"0 7 * * 1-5\" is 07:00 on weekdays) or a descriptor (@daily, @hourly, @every 30m); " +
				"L as the day of the month is its last day (\"0 7 L * *\"). " +
				"A schedule may fire at most once a minute.",
		},
		"timezone": map[string]any{
			keyType:        valString,
			keyDescription: "IANA timezone the cron expression is read in (default UTC), for example America/Los_Angeles.",
		},
		"ends_on": map[string]any{
			keyType:        valString,
			keyDescription: "For handler_set kind=schedule: the last day it fires, 2026-12-31, in its timezone. Empty removes it; left out keeps it.",
		},
		"include_state": includeStateSchema(),
		"run_id": map[string]any{
			keyType:        valString,
			keyDescription: "Identifies one run for get_run, cancel_run, mark_looked_at and recording; run_script, run_draft and the runs listing report it.",
		},
		"run_status": map[string]any{
			keyType: valString,
			keyEnum: []string{
				script.RunStatusPending, script.RunStatusRunning,
				script.RunStatusSucceeded, script.RunStatusFailed,
				script.RunStatusSkippedOverlap, script.RunStatusCanceled, runstate.StatusSkippedBacklog,
				runwait.StatusWaiting, runwait.StatusApproved, runwait.StatusDeclined, runwait.StatusWithdrawn, runwait.StatusExpired,
			},
			keyDescription: "Filters the runs listing to one run status.",
		},
		"state_action": map[string]any{
			keyType: valString,
			keyEnum: []string{"get", "set", "clear"},
			keyDescription: "What the state command does: get (the default) reads the script's state, " +
				"the one JSON object a run reads as run.state and saves with platform.save_state; " +
				"set replaces it with the object in state; clear resets it to {} so the next run starts over. " +
				"A reset moves the revision, and a run in flight that read the old one fails at its write.",
		},
		"state": map[string]any{
			keyType: valObject,
			keyDescription: fmt.Sprintf("The whole state object for state_action=set, at most %d bytes serialized. "+
				"Keys mean whatever the script says they mean; a watermark is state[\"synced_through\"].",
				script.MaxStateBytes),
		},
	}
	// The shared content-editing grammar verbatim (#1804): pkg/textpatch owns
	// its property set and wording, as manage_asset and manage_prompt splice it.
	maps.Copy(props, textpatch.PropertiesMap())
	props["edits"] = draftable(props["edits"], "On patch the result is saved. On validate, test and run_draft it is kept as your pending "+
		"change to the script instead, which they and patch read next.")
	props["dry_run"] = draftable(props["dry_run"], "On patch it also runs the save gate on the result and answers ok, save_refusal, "+
		"the tests and the differences, leaving your pending change as it was.")
	maps.Copy(props, several.Properties())
	maps.Copy(props, epcmd.Properties())
	maps.Copy(props, scriptshare.ListProperties())
	maps.Copy(props, handlercmd.Properties())
	maps.Copy(props, scriptrename.Properties())
	maps.Copy(props, runlooked.Properties())
	maps.Copy(props, linkfilter.Properties("update", "automations (list)"))
	props["project"] = map[string]any{keyType: valString, keyDescription: "A project's id, from manage_project. For list: only the automations linked to it; one " +
		"you are not on the team of is refused. For handler_set kind=project: the project whose events run the script, which you lead; an administrator names any, or " +
		handlercmd.EveryProject + " for every one."}
	props["timeout_seconds"] = map[string]any{keyType: "integer", keyDescription: "For run_draft: how long the draft may run. " +
		"Up to 60 for anyone, and for an administrator up to the deployment's draft_max_seconds, which help reports; asking for more runs at that limit " +
		"and timeout_note says so. An administrator's draft asking for more than 60 runs in the background, even when its limit was lowered: run_draft " +
		"answers its run_id at once and get_run reads it; runs with the draft's name lists your background drafts of a script never saved. " +
		"For an endpoint handler: how long one request may run."}
	props["source_ref"] = map[string]any{keyType: valString, keyDescription: "For create, update, validate, test and run_draft: a managed " +
		"resource whose text is the source, as mcp:resource:<id> or its mcp:// uri, instead of sending source. " +
		"Write the file once with manage_resource and draft, test and save from it; you must be able to read it."}
	props["verbose"] = map[string]any{keyType: "boolean", keyDescription: "Show in full what a response shortens: " +
		"a changed line longer than 400 characters in a patch or diff (shown otherwise as the span that changed), " +
		"and the formatted source validate or a refused save would otherwise leave out."}
	return map[string]any{
		keyType:                valObject,
		"properties":           props,
		"required":             []string{fieldCommand},
		"additionalProperties": false,
	}
}

// draftable is one property of the shared editing grammar with what it does on
// this tool's own commands added to its description.
func draftable(shared any, here string) map[string]any {
	prop, _ := shared.(map[string]any)
	prop = maps.Clone(prop)
	prop[keyDescription] = fmt.Sprintf("%v %s", prop[keyDescription], here)
	return prop
}

// includeStateSchema is the include_state property of run_script and get_run.
func includeStateSchema() map[string]any {
	return map[string]any{keyType: valString, keyEnum: []string{"summary", runview.StateFull}, keyDescription: "For a run's result: " +
		"full returns the state the run read and saved. Without it their revisions and sizes are returned."}
}

// Run is run_script's input schema, with the wait's default and cap in seconds.
func Run(defaultWait, maxWait int) any {
	return map[string]any{
		keyType: valObject,
		"properties": map[string]any{
			fieldName: map[string]any{
				keyType:        valString,
				keyDescription: "The script to run: its name, or the mcp:script:<id> reference search returns.",
			},
			fieldOwner: map[string]any{
				keyType:        valString,
				keyDescription: "Owner of the script, needed when you have none by this name and several other people do. Only an admin runs another person's script.",
			},
			"args": map[string]any{
				keyType:        valObject,
				keyDescription: "Parameter values, checked against the script's declared parameters.",
			},
			"include_state": includeStateSchema(),
			"wait_seconds": map[string]any{
				keyType: valInteger,
				keyDescription: fmt.Sprintf(
					"How long to wait for the run to finish, in seconds (default %d, maximum %d). A negative value queues the run and returns immediately.",
					defaultWait, maxWait),
			},
		},
		"required":             []string{fieldName},
		"additionalProperties": false,
	}
}
