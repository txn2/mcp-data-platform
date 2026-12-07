package scriptlayer

import (
	"context"
	"fmt"
	"maps"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptcontract"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/internal/removedvalue"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolNameManageScript is the MCP tool name of the script-management tool,
// exported for composition roots that bind UI apps to it.
const ToolNameManageScript = "manage_script"

// Command names.
const (
	cmdCreate     = "create"
	cmdUpdate     = "update"
	cmdDelete     = "delete"
	cmdGet        = "get"
	cmdList       = "list"
	cmdValidate   = "validate"
	cmdRunDraft   = "run_draft"
	cmdHelp       = "help"
	cmdPatch      = "patch"
	cmdLocate     = "locate"
	cmdGetContent = "get_content"
	cmdOutline    = "outline"
	cmdStats      = "stats"
	cmdDiff       = "diff"
	cmdVersions   = "versions"
	cmdRuns       = "runs"
	cmdGetRun     = "get_run"
	cmdCancelRun  = "cancel_run"
	cmdState      = "state"
	cmdTest       = "test"
	cmdRecording  = "recording"
)

// JSON field names shared between the schema and result maps.
const (
	fieldName     = "name"
	fieldStatus   = "status"
	fieldVersion  = "version"
	fieldSource   = "source"
	fieldMessage  = "message"
	fieldCount    = "count"
	fieldOwner    = "owner_email"
	fieldCategory = "category"
	fieldTags     = "tags"
	fieldLibrary  = "library"
	fieldHandlers = "handlers"
	fieldCommand  = "command"
)

// manageScriptInput is the input schema for the manage_script tool. Every field
// here is published by manageScriptSchema and vice versa; the pairing is pinned
// by a test, because a field the schema advertises but the struct drops is
// silently ignored input (#1057).
type manageScriptInput struct {
	Command string `json:"command"`

	Name        string `json:"name,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
	// Category is a pointer for the reason Enabled is: an empty category is a
	// meaningful value (the script is filed under nothing) and has to be
	// distinguishable from "not sent". Its two siblings above keep the
	// zero-value convention they were written with; this one is new (#1369) and
	// is clearable, as the tag list beside it already was.
	Category *string `json:"category,omitempty"`
	Source   string  `json:"source,omitempty"`
	// SourceRef names a managed resource whose text is the source (#2114).
	SourceRef  string         `json:"source_ref,omitempty"`
	Params     []script.Param `json:"params,omitempty"`
	OwnerEmail string         `json:"owner_email,omitempty"`
	Tags       []string       `json:"tags,omitempty"`
	// Enabled is a pointer so "not sent" (leave it alone) is distinct from
	// false (disable it).
	Enabled *bool `json:"enabled,omitempty"`
	// Exclusive is a pointer for the same reason: an update that does not
	// send it leaves the setting alone (#1986).
	Exclusive *runstate.ExclusiveMode `json:"exclusive,omitempty"`
	// EventSource is a webhook handler's source (#2434); update refuses it.
	EventSource  *string `json:"event_source,omitempty"`
	Environment  string  `json:"environment,omitempty"`
	Status       string  `json:"status,omitempty"`
	SupersededBy string  `json:"superseded_by,omitempty"`

	// List filters.
	Search string `json:"search,omitempty"`
	Limit  int    `json:"limit,omitempty"`

	// Args binds parameter values for run_draft, checked against the script's
	// declared params before the run starts.
	Args map[string]any `json:"args,omitempty"`

	// AllowWrites lets a run_draft persist (#1664, #1822): through
	// platform.call, and through platform.export, which then writes rather
	// than previews. A draft refuses write-class calls by default, which is
	// what makes it a rehearsal; this is how an author exercises a pipeline
	// whose next step reads what the last one created.
	AllowWrites bool `json:"allow_writes,omitempty"`

	// Application is the application a run_draft of a script that is not yet
	// one of its parts runs in (#2709): its first environment's schema and
	// role, so unqualified SQL reads that environment's tables.
	Application string `json:"application,omitempty"`

	// ChangeSummary and UserAgreed carry a behavior change on a save (#1942):
	// what the new version does differently, in plain language, and the
	// confirmation that the person the automation runs for agreed to it.
	ChangeSummary string `json:"change_summary,omitempty"`
	UserAgreed    bool   `json:"user_agreed,omitempty"`

	// Cron and Timezone carry a schedule handler's cadence. Args carries the
	// schedule's bound parameter values — the same vocabulary run_draft binds,
	// which is why it is the same argument, with the addition that a schedule's
	// values may contain the ${fire_date} token.
	Cron     string `json:"cron,omitempty"`
	Timezone string `json:"timezone,omitempty"`

	// RunID names one run for get_run, and RunStatus filters the runs listing.
	// RunStatus is separate from Status because the two are different
	// vocabularies: Status is a lifecycle transition to APPLY to the script,
	// while this selects runs already recorded.
	RunID     string `json:"run_id,omitempty"`
	RunStatus string `json:"run_status,omitempty"`
	// IncludeState is get_run's: "full" returns the state objects (#2918).
	IncludeState string `json:"include_state,omitempty"`

	// StateAction selects what the state command does — get, set or clear —
	// and State carries the whole object a set replaces the state with
	// (#1537). It is its own field rather than Args because it is not
	// parameter values: it is what the next run reads as run.state.
	StateAction string         `json:"state_action,omitempty"`
	State       map[string]any `json:"state,omitempty"`

	// Content editing and navigation arguments, shared verbatim with
	// manage_prompt and manage_asset through pkg/textpatch.
	Edits        []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion  int              `json:"base_version,omitempty"`
	DryRun       bool             `json:"dry_run,omitempty"`
	Find         string           `json:"find,omitempty"`
	Pattern      string           `json:"pattern,omitempty"`
	Section      string           `json:"section,omitempty"`
	Selector     string           `json:"selector,omitempty"`
	Occurrence   string           `json:"occurrence,omitempty"`
	LineStart    int              `json:"line_start,omitempty"`
	LineEnd      int              `json:"line_end,omitempty"`
	ContextBytes int              `json:"context_bytes,omitempty"`
	FromVersion  int              `json:"from_version,omitempty"`
	ToVersion    int              `json:"to_version,omitempty"`
	// TimeoutSeconds is how long an administrator's run_draft may run (#2117).
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// Verbose restores what a response shortens (#2115, #2114): long changed
	// lines in full, and a refused save's formatted source.
	Verbose bool `json:"verbose,omitempty"`

	// The handler commands' fields (#2441), an endpoint handler's settings
	// (#2171), and list's library filter (#2273).
	handlercmd.Target
	epcmd.Input
	scriptshare.ListInput
	// A tool-call handler's settings and handler_test's call (#2436).
	handlercmd.CallSettings
	// update's rename (#2875).
	scriptrename.Fields
}

// RegisterTool registers manage_script and, where the deployment can execute
// saved scripts, run_script. It also captures the server the two run paths open their in-memory sessions
// against. No-op on a nil Handle or a no-database deployment (there is nowhere
// to keep a script).
func (h *Handle) RegisterTool(server *mcp.Server) {
	if h == nil || h.store == nil || server == nil {
		return
	}
	h.server = server
	for command, replacement := range handlercmd.Removed {
		removedvalue.Register(ToolNameManageScript, fieldCommand, command, replacement+" (#2441)")
	}

	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolNameManageScript,
		Title:       "Manage Scripts",
		Description: scriptcontract.ManageScriptDescription,
		InputSchema: manageScriptSchema(),
		// delete removes a script, and update and the content verbs
		// overwrite one.
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, input manageScriptInput) (*mcp.CallToolResult, any, error) {
		if input.Command == cmdUpdate && input.RenameTo != "" {
			return h.rename(ctx, req, input), nil, nil
		}
		return h.handleManageScript(ctx, input)
	})
	h.registerRunScript(server)
}

// commandHandler handles one manage_script command.
type commandHandler func(context.Context, manageScriptInput) (*mcp.CallToolResult, any, error)

// commands is the dispatch table, built per call because the handlers are bound
// to the receiver. A table rather than a switch keeps dispatch flat as the
// command set grows, mirroring manage_prompt.
func (h *Handle) commands() map[string]commandHandler {
	return map[string]commandHandler{
		cmdCreate:     h.handleCreate,
		cmdUpdate:     h.handleUpdate,
		cmdDelete:     h.handleDelete,
		cmdGet:        h.handleGet,
		cmdList:       h.handleList,
		cmdValidate:   h.handleValidate,
		cmdRunDraft:   h.handleRunDraft,
		cmdHelp:       h.handleHelp,
		cmdPatch:      h.handlePatch,
		cmdLocate:     h.handleLocate,
		cmdGetContent: h.handleGetContent,
		cmdOutline:    h.handleOutline,
		cmdStats:      h.handleStats,
		cmdDiff:       h.handleDiff,
		cmdVersions:   h.handleVersions,
		cmdRuns:       h.handleRuns,
		cmdGetRun:     h.handleGetRun,
		cmdCancelRun:  h.handleCancelRun,
		cmdState:      h.handleState,
		cmdTest:       h.handleTest,
		cmdRecording:  h.handleRecording,

		handlercmd.Set:         h.handleHandlerSet,
		handlercmd.List:        h.handleHandlerList,
		handlercmd.Get:         h.handleHandlerGet,
		handlercmd.Enable:      h.handleHandlerEnable,
		handlercmd.Disable:     h.handleHandlerDisable,
		handlercmd.Delete:      h.handleHandlerDelete,
		handlercmd.Test:        h.handleHandlerTest,
		handlercmd.Environment: h.handleHandlerEnvironment,
		epcmd.CmdFormPreview:   h.handleFormPreview,
	}
}

// scriptWritingCommands are the manage_script commands a script run may not
// issue: everything that changes what exists or what will execute.
//
// A run may READ the script surface — get, list, validate, the content verbs,
// its own run history — because reading changes nothing and refusing it would
// take away the obvious way for a script to describe the automation it is part
// of. It may not author, edit, delete, or schedule (#1419).
//
// Two reasons, and the second is the sharper one:
//
//   - Runaway work. A run that can create a script and set a cadence can start
//     unbounded work across runs, which is the cycle refuseReentrantRun exists
//     to stop; guarding only the two execution verbs would leave the door next
//     to the one that was locked.
//   - Authority laundering. Inside a run the caller identity is the script's
//     own — resolveEmail is the OWNER's address and pc.Roles are the executing
//     version's AUTHOR roles — so a run that could patch a script would write a
//     new version capturing those roles under that address. A role set captured
//     once, for one save, would become permanent and attributed to somebody who
//     never held it. Nothing about a run should be able to author authority.
var scriptWritingCommands = map[string]bool{
	cmdCreate: true, cmdUpdate: true, cmdPatch: true, cmdDelete: true,
	handlercmd.Set: true, handlercmd.Enable: true, handlercmd.Disable: true, handlercmd.Delete: true,
	cmdCancelRun: true,
}

// handleManageScript dispatches manage_script commands.
func (h *Handle) handleManageScript(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	if replacement, gone := handlercmd.Removed[input.Command]; gone {
		return errorResult(fmt.Sprintf("%s was removed: use %s (#2441)", input.Command, replacement)), nil, nil
	}
	handler, ok := h.commands()[input.Command]
	if !ok {
		return errorResult(fmt.Sprintf("unknown command: %s", input.Command)), nil, nil
	}
	if scriptWritingCommands[input.Command] {
		if errResult := refuseScriptAuthoring(ctx, ToolNameManageScript+" "+input.Command); errResult != nil {
			return errResult, nil, nil
		}
	}
	return handler(ctx, input)
}

// errorResult builds a tool error result carrying a caller-safe message.
func errorResult(msg string) *mcp.CallToolResult {
	result := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
	return result
}

// jsonResult creates a JSON tool result.
func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := wirejson.Marshal(v)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to marshal result: %v", err)), nil, nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

// identity is the script half of every content-verb response; the body half
// comes from pkg/textpatch, so manage_script, manage_prompt, and manage_asset
// answer the same shape for the same question.
func identity(sc *script.Script) map[string]any {
	return map[string]any{
		fieldName:    sc.Name,
		fieldVersion: sc.Version,
		fieldStatus:  sc.Status,
	}
}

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

// manageScriptSchema is the closed input schema. It is written out rather than
// generated so the command enum, the argument descriptions, and the shared
// textpatch grammar all reach the model, and so unknown arguments are refused
// instead of silently dropped (#1057).
func manageScriptSchema() any {
	props := map[string]any{
		fieldCommand: map[string]any{
			keyType: valString,
			keyEnum: append([]string{
				cmdCreate, cmdUpdate, cmdDelete, cmdGet, cmdList, cmdValidate,
				cmdRunDraft, cmdHelp, cmdPatch, cmdLocate, cmdGetContent,
				cmdOutline, cmdStats, cmdDiff, cmdVersions, cmdRuns, cmdGetRun, cmdCancelRun, cmdState,
				cmdTest, cmdRecording,
			}, handlercmd.Commands...),
			keyDescription: "The operation to perform. Call 'help' first if you have not written a " +
				"script for this platform before: it states the dialect and what is available.",
		},
		fieldName: map[string]any{
			keyType:        valString,
			keyDescription: "Script name (lowercase letters, digits, hyphens, underscores).",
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
				"validate and run_draft act on this source when it is sent and on the script's saved " +
				"version when it is not, which is how an edit is checked and executed before it becomes " +
				"the version run_script and a schedule execute. run_draft also runs source sent under a " +
				"name you have no saved script by, as the script it would be saved as: its args bind " +
				"against the params sent with it, it reads empty state, and nothing is saved.",
		},
		"params": map[string]any{
			keyType: valArray,
			keyDescription: "Typed parameter contract: {name, type: string|int|float|bool|date|enum|connection|list|date_range, required, default, description, values}. " +
				"A connection parameter takes the name of a platform connection; the surfaces that ask for one offer the set this script may reach. " +
				"A list takes items (string|int|float|date|enum; an enum list lists values) and optional min_items/max_items, binds a JSON array, and reaches the script as a list that platform.query binds as IN (...). " +
				"A date_range binds {\"from\": \"YYYY-MM-DD\", \"to\": \"YYYY-MM-DD\"} with from on or before to. " +
				"Form metadata: label (the field's name; description is its help text), order, group, min/max (numbers and dates), pattern (strings, anchored), and ui (an opaque hint stored for whatever builds the form). " +
				"bind: \"caller.<claim>\" takes the value from the calling identity (an API key's attribute, an OIDC claim) instead of the arguments: an argument for it is refused, a caller without the claim cannot run the script, and it cannot be scheduled.",
			keyItems: map[string]any{keyType: valObject},
		},
		fieldOwner: map[string]any{keyType: valString, keyDescription: "Owner of the script, to address another person's. Anyone may read another person's script this way with get, get_content, outline, stats, locate, diff and versions; only an admin may run it, change it or its handlers, or read its runs and state."},
		fieldTags: map[string]any{
			keyType: valArray, keyItems: map[string]any{keyType: valString},
			keyDescription: "Free-form tags. On list they narrow the result to the scripts carrying any of them.",
		},
		"enabled": map[string]any{keyType: valBoolean, keyDescription: "Whether the script is available."},
		"exclusive": map[string]any{keyType: []string{valString, valBoolean}, keyEnum: []any{"off", "refuse", "queue", true, false}, keyDescription: "Set with update: whether the script's runs may overlap, whatever starts them. " +
			"refuse: while a run is pending or running, a scheduled fire is recorded as skipped_overlap naming that run, and run_script and a portal run are refused naming it, with nothing queued. " +
			"queue: another run is accepted and stays pending until no other run of the script is running, then runs; use it to start several runs by hand against an upstream that takes one request at a time. " +
			"off (the default): runs of one script may overlap (a run_script run beside a scheduled one, or two run_script runs), and the state check at save time is the only guard: the later run fails with state_conflict after its side effects have happened. " +
			"true and false are read as refuse and off."},
		"event_source": map[string]any{keyType: valString, keyDescription: "For handler_set kind=webhook: the webhook source the script runs for. Each event it stores (a post, a form submission, a filed message) enqueues one run, trigger event, reading run.event (id, type, key, received_at, source, payload) under the script's saved roles; " +
			"one run per event id, at most scripts.events.max_queued waiting for this handler (past it, skipped_backlog), one at a time when exclusive. Several scripts may run for one source and one script for several. An administrator names any source; the owner only their own form's (form-<endpoint>)."},
		"environment":   map[string]any{keyType: valString, keyDescription: "For handler_environment: the application environment (dev, prod, ...) the schedule or webhook handler named by handler runs in, on a script an application holds: its runs execute the version that environment's release pins and read its variables through platform.env (#2696). A new handler runs in the application's last environment."},
		fieldStatus:     map[string]any{keyType: valString, keyEnum: []string{script.StatusActive, script.StatusDeprecated, script.StatusSuperseded}, keyDescription: "Lifecycle transition to apply."},
		"superseded_by": map[string]any{keyType: valString, keyDescription: "Name of the replacing script when superseding."},
		"search":        map[string]any{keyType: valString, keyDescription: "Substring filter for list."},
		"limit":         map[string]any{keyType: valInteger, keyDescription: "Maximum rows for list, or matches for locate."},
		"args": map[string]any{
			keyType: valObject,
			keyDescription: "Parameter values for run_draft, or the bound values a schedule handler fires with, " +
				"checked against the script's declared params. A schedule's value may contain " +
				script.FireDateToken + ", which expands to the date of the fire in the schedule's timezone.",
		},
		"application": map[string]any{
			keyType: valString,
			keyDescription: "For run_draft: the application (name or id) to draft in, for a script that is not one of " +
				"its parts yet. The draft runs in the application's first environment, as its run role with that " +
				"environment's schema as the search path, so unqualified SQL (FROM invoices) reads that " +
				"environment's tables. A script already a part of an application drafts in its first environment " +
				"without it. The application's owner and administrators may.",
		},
		"allow_writes": map[string]any{
			keyType: valBoolean,
			keyDescription: "For run_draft: let the draft persist. A draft refuses write-class calls " +
				"(manage_resource create, manage_table register, api_export, trino_execute and the rest) " +
				"and previews every platform.export, so a landing pipeline can be exercised without " +
				"landing. Set it when the next step of the pipeline reads what the last one created: " +
				"the run then writes for real, platform.export included, so an export to resources " +
				"hands back the reference to register and a register= argument makes the table, and " +
				"the response lists every call under writes and every written output under exports " +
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
		"cron": map[string]any{
			keyType: valString,
			keyDescription: "For handler_set kind=schedule: the cadence, a standard five-field cron expression " +
				"(\"0 7 * * 1-5\" is 07:00 on weekdays) or a descriptor (@daily, @hourly, @every 30m). " +
				"A schedule may fire at most once a minute.",
		},
		"timezone": map[string]any{
			keyType:        valString,
			keyDescription: "IANA timezone the cron expression is read in (default UTC), for example America/Los_Angeles.",
		},
		"include_state": includeStateSchema(),
		"run_id": map[string]any{
			keyType:        valString,
			keyDescription: "Identifies one run for get_run, cancel_run and recording; run_script, run_draft and the runs listing report it.",
		},
		"run_status": map[string]any{
			keyType: valString,
			keyEnum: []string{
				script.RunStatusPending, script.RunStatusRunning,
				script.RunStatusSucceeded, script.RunStatusFailed,
				script.RunStatusSkippedOverlap, script.RunStatusCanceled,
			},
			keyDescription: "Filters the runs listing to one run status.",
		},
		"state_action": map[string]any{
			keyType: valString,
			keyEnum: []string{stateActionGet, stateActionSet, stateActionClear},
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
	maps.Copy(props, epcmd.Properties())
	maps.Copy(props, scriptshare.ListProperties())
	maps.Copy(props, handlercmd.Properties())
	maps.Copy(props, scriptrename.Properties())
	props["timeout_seconds"] = map[string]any{keyType: "integer", keyDescription: "For run_draft: how long the draft may run. " +
		"Up to 60 for anyone; an administrator may ask for up to scripts.draft.max_seconds, and a draft longer " +
		"than 60 runs in the background: run_draft answers its run_id at once and get_run reads it. " +
		"For an endpoint handler: how long one request may run."}
	props["source_ref"] = map[string]any{keyType: valString, keyDescription: "For create and update: a managed " +
		"resource whose text is the source, as mcp:resource:<id> or its mcp:// uri, instead of sending source. " +
		"Write the file once with manage_resource and save from it; you must be able to read it."}
	props["verbose"] = map[string]any{keyType: "boolean", keyDescription: "Show in full what a response shortens: " +
		"a changed line longer than 400 characters in a patch or diff (shown otherwise as the span that changed), " +
		"and the formatted source a refused save would otherwise leave out."}
	return map[string]any{
		keyType:                valObject,
		"properties":           props,
		"required":             []string{fieldCommand},
		"additionalProperties": false,
	}
}
