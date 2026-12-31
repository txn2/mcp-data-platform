package scriptlayer

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcall"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptcontract"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/scriptreads"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/scriptschema"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/several"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/runexclusive"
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
	fieldName        = "name"
	fieldStatus      = "status"
	fieldVersion     = "version"
	fieldSource      = "source"
	fieldMessage     = "message"
	fieldCount       = "count"
	fieldOwner       = "owner_email"
	fieldCategory    = "category"
	fieldTags        = "tags"
	fieldLibrary     = "library"
	fieldHandlers    = "handlers"
	fieldCommand     = "command"
	fieldStateAction = "state_action"
)

// manageScriptInput is the input schema for the manage_script tool. Every field
// here is published by manageScriptSchema and vice versa; the pairing is pinned
// by a test, because a field the schema advertises but the struct drops is
// silently ignored input (#1057).
type manageScriptInput struct {
	Command string `json:"command"`
	// Filter narrows list to a project (#2990).
	linkfilter.Filter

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
	Exclusive *runexclusive.Mode `json:"exclusive,omitempty"`
	// EventSource is a webhook handler's source (#2434); update refuses it.
	EventSource  *string `json:"event_source,omitempty"`
	Environment  string  `json:"environment,omitempty"`
	Status       string  `json:"status,omitempty"`
	SupersededBy string  `json:"superseded_by,omitempty"`

	// List filters.
	Search string `json:"search,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	// Brief lists each script without its description (#3127).
	Brief bool `json:"brief,omitempty"`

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
	// role, so unqualified SQL reads that environment's tables. On locate it
	// is the one whose scripts are searched (#3200).
	Application string `json:"application,omitempty"`

	// ChangeSummary and UserAgreed carry a behavior change on a save (#1942):
	// what the new version does differently, in plain language, and the
	// confirmation that the person the automation runs for agreed to it.
	ChangeSummary string `json:"change_summary,omitempty"`
	UserAgreed    bool   `json:"user_agreed,omitempty"`
	// DiscardPending drops a patch's pending change (#2919).
	DiscardPending bool `json:"discard_pending,omitempty"`

	// Cron, Timezone and EndsOn (#3410) carry a schedule handler's cadence,
	// and Args its parameter values, as run_draft takes them, where a day may
	// be the ${fire_date} token.
	Cron     string  `json:"cron,omitempty"`
	Timezone string  `json:"timezone,omitempty"`
	EndsOn   *string `json:"ends_on,omitempty"`

	// RunID names one run for get_run, and RunStatus filters the runs listing.
	// RunStatus is separate from Status because the two are different
	// vocabularies: Status is a lifecycle transition to APPLY to the script,
	// while this selects runs already recorded.
	RunID     string `json:"run_id,omitempty"`
	RunStatus string `json:"run_status,omitempty"`
	// Note is what the caller found on looking at a failed run (#3170).
	Note string `json:"note,omitempty"`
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
	ContextLines *int             `json:"context_lines,omitempty"`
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
	handlercmd.DataSettings
	handlercmd.ProjectSettings
	epcmd.Input
	scriptshare.ListInput
	// A tool-call handler's settings and handler_test's call (#2436).
	handlercmd.CallSettings
	// handler_call's request (#3171).
	epcall.Sent
	// update's rename (#2875).
	scriptrename.Fields
	// The scripts of a locate or a patch over several (#3200).
	several.Named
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
	handlercmd.RegisterRemoved(ToolNameManageScript, fieldCommand)

	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolNameManageScript,
		Title:       "Manage Scripts",
		Description: scriptcontract.ManageScriptDescription,
		InputSchema: manageScriptSchema(),
		// delete removes a script, and update and the content verbs
		// overwrite one.
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, input manageScriptInput) (*mcp.CallToolResult, any, error) {
		if refused := h.refuseSent(ctx, req, input); refused != nil {
			return refused, nil, nil
		}
		if input.Command == cmdUpdate && input.RenameTo != "" {
			return h.rename(ctx, req, input), nil, nil
		}
		return h.handleManageScript(ctx, input)
	})
	h.registerRunScript(server)
}

// refuseSent refuses a call by what was sent: one that a run may never make,
// told first since dropping an argument does not make it possible, then one with
// an argument its command does not read (#3688).
func (h *Handle) refuseSent(ctx context.Context, req *mcp.CallToolRequest, input manageScriptInput) *mcp.CallToolResult {
	if _, known := h.commands()[input.Command]; !known {
		return nil
	}
	if refused := refuseInRun(ctx, ToolNameManageScript, map[string]any{fieldCommand: input.Command, fieldStateAction: input.StateAction}); refused != nil {
		return refused
	}
	if refusal := scriptreads.Refusal(input.Command, req.Params.Arguments); refusal != "" {
		return errorResult(refusal)
	}
	return nil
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

		runlooked.Command: h.handleMarkLookedAt,

		handlercmd.Set:         h.handleHandlerSet,
		handlercmd.List:        h.handleHandlerList,
		handlercmd.Get:         h.handleHandlerGet,
		handlercmd.Enable:      h.handleHandlerEnable,
		handlercmd.Disable:     h.handleHandlerDisable,
		handlercmd.Delete:      h.handleHandlerDelete,
		handlercmd.Test:        h.handleHandlerTest,
		handlercmd.Environment: h.handleHandlerEnvironment,
		handlercmd.Call:        h.handleHandlerCall,
		handlercmd.FormPreview: h.handleFormPreview,
	}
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
	if errResult := refuseInRun(ctx, ToolNameManageScript, map[string]any{fieldCommand: input.Command, fieldStateAction: input.StateAction}); errResult != nil {
		return errResult, nil, nil
	}
	if sourceRefCommands[input.Command] {
		if errResult := h.sourceFromRef(ctx, &input); errResult != nil {
			return errResult, nil, nil
		}
	}
	return handler(ctx, input)
}

// sourceRefCommands are the commands that read their source from source_ref
// (#2114, #2942).
var sourceRefCommands = map[string]bool{cmdCreate: true, cmdUpdate: true, cmdValidate: true, cmdRunDraft: true, cmdTest: true}

// errorResult builds a tool error result carrying a caller-safe message.
func errorResult(msg string) *mcp.CallToolResult {
	result := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
	return result
}

// refusalText is the message of a tool error result, "" for none.
func refusalText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	return text.Text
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
		fieldOwner:   sc.OwnerEmail,
		fieldVersion: sc.Version,
		fieldStatus:  sc.Status,
	}
}

// manageScriptSchema is manage_script's input schema (scriptschema.Manage).
func manageScriptSchema() any {
	return scriptschema.Manage(append([]string{
		cmdCreate, cmdUpdate, cmdDelete, cmdGet, cmdList, cmdValidate,
		cmdRunDraft, cmdHelp, cmdPatch, cmdLocate, cmdGetContent,
		cmdOutline, cmdStats, cmdDiff, cmdVersions, cmdRuns, cmdGetRun, cmdCancelRun, cmdState,
		cmdTest, cmdRecording, runlooked.Command,
	}, handlercmd.Commands...))
}
