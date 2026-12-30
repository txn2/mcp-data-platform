package scriptlayer

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/libraryuse"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/openrun"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/drafted"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/listanswer"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/runview"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptpending"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
)

// logKeyError is the slog key for error values.
// Log attribute keys shared by the script tools.
const (
	logKeyError = "error"
	logKeyRunID = "run_id"
)

// newScript is the caller's script a create of input makes.
func newScript(ctx context.Context, input manageScriptInput) *script.Script {
	return &script.Script{
		Name: input.Name, DisplayName: input.DisplayName, Description: input.Description,
		Category: derefOr(input.Category), Source: input.Source, Params: input.Params,
		Tags:       orEmpty(input.Tags),
		OwnerEmail: resolveEmail(ctx), Enabled: true, Status: script.StatusActive,
	}
}

// handleCreate creates a script. The source is validated before the row exists,
// so a script that cannot parse never reaches the store: an unparseable script
// is not a draft, it is a typo, and keeping it out means every stored version
// is one a reviewer could meaningfully read.
func (h *Handle) handleCreate(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	sc := newScript(ctx, input)
	if err := sc.Validate(); err != nil {
		return errorResult(drafted.WithGateNote(ctx, sc.Source, err.Error())), nil, nil
	}
	if report := scriptrun.Validate(sc.Source); !report.OK {
		return jsonResult(h.keepPending(ctx, input, sc.Source, drafted.Unparsed("the source does not parse, so it was not saved", report)))
	}
	sent := sc.Source
	gated := h.gate.Check(ctx, h.saveRequest(ctx, nil, sc.Name, sent, input))
	if gated.Refused() {
		return jsonResult(h.keepPending(ctx, input, cmp.Or(gated.Lint.Source, sent), drafted.Refused(ctx, gated, input.Verbose)))
	}
	gated.Apply(sc)
	author := callerAuthor(ctx)
	if err := h.store.Create(ctx, sc, author); err != nil {
		slog.ErrorContext(ctx, "failed to create script", fieldName, input.Name, logKeyError, err)
		return errorResult("failed to create script"), nil, nil
	}
	h.gate.Saved(ctx, sc, h.saveCaller(ctx), 0)
	h.dropPending(ctx, sc.Name)
	out := map[string]any{
		fieldStatus: "created", "id": sc.ID, fieldName: sc.Name, fieldVersion: sc.Version,
		"next": "Saved, and it runs: run_script executes it under the access you held when you saved it, and a schedule you set will fire it. Use run_draft to iterate on changes before saving them.",
	}
	if sc.Library {
		out[fieldLibrary] = true
		out["next"] = fmt.Sprintf("Saved as a library, which is never run itself. A script loads this version with "+
			"load(\"lib:%s@%d\", \"<function>\"); every later save is a new version, and a script keeps the version it names.", sc.Name, sc.Version)
	}
	addDescriptionNotice(out, sc)
	drafted.GateNotes(out, sent, gated)
	return jsonResult(out)
}

// saveRequest is the gate's request for a save of source into existing (nil
// for a new script) by the caller, carrying the change summary they sent.
func (h *Handle) saveRequest(ctx context.Context, existing *script.Script, name, source string, input manageScriptInput) scriptsave.Request {
	return scriptsave.Request{
		Existing: existing, Name: name, Source: source, Params: declaredParams(existing, input),
		Caller:        h.saveCaller(ctx),
		ChangeSummary: input.ChangeSummary, Agreed: input.UserAgreed, AllShared: input.Verbose,
	}
}

// declaredParams is the parameters the source a call sends declares: the ones
// the call sends, else the saved script's.
func declaredParams(existing *script.Script, input manageScriptInput) []script.Param {
	if input.Params != nil || existing == nil {
		return input.Params
	}
	return existing.Params
}

// saveCaller is who saves: their address, and the authority a run of the
// version they save presents (#2080).
func (h *Handle) saveCaller(ctx context.Context) scriptsave.Caller {
	caller := scriptsave.Caller{Email: resolveEmail(ctx), Admin: h.isAdminPersona(ctx), Roles: callerAuthor(ctx).Roles, Agent: true}
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		caller.Persona = pc.PersonaName
		// The claims run_draft reads its res: loads under (#3103).
		caller.Resources = new(resourcewrite.CallerClaims(ctx))
	}
	return caller
}

// addDescriptionNotice attaches the non-blocking signal that a description has
// outgrown the script it documents. It is advisory in the response for the same
// reason it is advisory in the domain: the write already succeeded, and this is
// a suggestion about where the prose might live better, not a complaint about
// the script.
func addDescriptionNotice(out map[string]any, sc *script.Script) {
	if notice := script.DescriptionNotice(sc.Description); notice != "" {
		out["description_notice"] = notice
	}
}

// derefOr reads an optional string, yielding "" when the caller sent nothing.
func derefOr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// orEmpty normalizes a nil slice to an empty one.
func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// handleUpdate edits a script through the domain's one gate. Which fields the
// caller sent is decided by their zero value except for enabled, which is a
// pointer precisely because false is a meaningful value.
func (h *Handle) handleUpdate(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	existing, errResult := h.editable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	attributes, err := input.PlanAttributes(ctx, linkfilter.KindAutomation, existing.ID)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	base := 0 // the version whole new code sent here says it replaces
	if input.Source != "" {
		base = input.BaseVersion
	}
	if input.Source == "" && (input.UserAgreed || input.ChangeSummary != "") {
		p, errResult := h.resume(ctx, existing, &input)
		if errResult != nil {
			return errResult, nil, nil
		}
		if p != nil {
			input.Source = p.Source
		}
	}
	before := *existing
	gated, errResult := h.applyUpdates(ctx, existing, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	extra := map[string]any{}
	if gated != nil {
		drafted.GateNotes(extra, input.Source, *gated)
	}
	return h.persist(ctx, edited{before: &before, after: existing, extra: extra, base: base, attributes: attributes})
}

// applyUpdates mutates the script in place from the sent fields, then validates
// the resulting record as a whole. The gates' result is returned when source
// was sent, nil otherwise.
func (h *Handle) applyUpdates(ctx context.Context, sc *script.Script, input manageScriptInput) (*scriptsave.Result, *mcp.CallToolResult) {
	gated, errResult := h.gateSource(ctx, sc, input.Source, "the edit", input)
	if errResult != nil {
		return nil, errResult
	}
	applyFields(sc, input)
	if input.EventSource != nil {
		return nil, errorResult("event_source on update was removed: run the script for a webhook source with " +
			"handler_set kind=webhook event_source=<source> (#2434)")
	}
	if errResult := h.applyStatus(ctx, sc, input); errResult != nil {
		return nil, errResult
	}
	if err := sc.Validate(); err != nil {
		return nil, errorResult(drafted.WithGateNote(ctx, sc.Source, err.Error()))
	}
	return gated, nil
}

// gateSource puts new source for sc through the validator and the save gate
// (internal/platform/scriptsave) and, when both pass, sets it as the formatted
// source with the change it carries. Empty source means none was sent:
// nothing is checked and nil is returned. what names the change in a refusal
// ("the edit", "the patch").
func (h *Handle) gateSource(ctx context.Context, sc *script.Script, source, what string, input manageScriptInput) (*scriptsave.Result, *mcp.CallToolResult) {
	if source == "" {
		return nil, nil
	}
	if report := scriptrun.Validate(source); !report.OK {
		out := drafted.Unparsed("the source does not parse, so "+what+" was not saved", report)
		result, _, _ := jsonResult(h.keepChange(ctx, sc, input, source, out))
		return nil, result
	}
	gated := h.gate.Check(ctx, h.saveRequest(ctx, sc, sc.Name, source, input))
	if gated.Refused() {
		result, _, _ := jsonResult(h.keepChange(ctx, sc, input, cmp.Or(gated.Lint.Source, source), drafted.Refused(ctx, gated, input.Verbose)))
		return nil, result
	}
	gated.Apply(sc)
	return &gated, nil
}

// applyFields copies the fields besides the source that a caller sent.
func applyFields(sc *script.Script, input manageScriptInput) {
	if input.Params != nil {
		sc.Params = input.Params
	}
	if input.Tags != nil {
		sc.Tags = input.Tags
	}
	if input.Enabled != nil {
		sc.Enabled = *input.Enabled
	}
	if input.Exclusive != nil {
		sc.Exclusive = *input.Exclusive
	}
	if input.DisplayName != "" {
		sc.DisplayName = input.DisplayName
	}
	if input.Description != "" {
		sc.Description = input.Description
	}
	if input.Category != nil {
		sc.Category = *input.Category
	}
}

// applyStatus applies the lifecycle change, the one edit that needs an
// authority check and a transition rule. Ownership is not editable here: moving
// a script to another person is an administrator's action with its own route
// and its own record (script.Script.Transfer).
func (h *Handle) applyStatus(ctx context.Context, sc *script.Script, input manageScriptInput) *mcp.CallToolResult {
	if input.Status != "" && input.Status != sc.Status {
		if !h.isAdminPersona(ctx) {
			return errorResult("only admins can change a script's lifecycle status")
		}
		if err := sc.ApplyStatusTransition(input.Status, input.SupersededBy, time.Now().UTC()); err != nil {
			return errorResult(err.Error())
		}
	}
	return nil
}

// edited is a script before and after an edit. extra carries command-specific
// fields (a patch report) into the response, base is Gate.Saved's, and
// attributes, when given, writes the attributes checked before the edit.
type edited struct {
	before, after *script.Script
	extra         map[string]any
	base          int
	attributes    func(context.Context) error
}

// persist lands an edit through script.ApplyEdit and reports the outcome.
func (h *Handle) persist(ctx context.Context, e edited) (*mcp.CallToolResult, any, error) {
	after := e.after
	err := script.ApplyEdit(ctx, h.store, script.Edit{
		Before: e.before, After: after, Author: callerAuthor(ctx),
	})
	if err != nil {
		return editError(err), nil, nil
	}
	out := map[string]any{fieldName: after.Name, fieldVersion: after.Version}
	maps.Copy(out, e.extra)
	h.landed(ctx, e.before, after, e.base, out)
	if e.attributes != nil {
		if err := e.attributes(ctx); err != nil {
			return errorResult(err.Error()), nil, nil
		}
		out["attributes"] = linkfilter.HeldBy(ctx, linkfilter.KindAutomation, after.ID)
	}
	out[fieldStatus] = "updated"
	return jsonResult(out)
}

// landed is what a saved edit does after its version is written, whether it
// was saved alone or with others (#3200), and what out says of it.
func (h *Handle) landed(ctx context.Context, before, after *script.Script, base int, out map[string]any) {
	if after.Source != before.Source {
		if did := h.gate.Saved(ctx, after, h.saveCaller(ctx), base); did != nil {
			out["handler_approval"] = did
		}
		h.dropChange(ctx, after)
		if h.partFindings != nil {
			if found := h.partFindings(ctx, after.ID, before.Version); len(found) > 0 {
				out["application_findings"] = found
			}
		}
	}
	addDescriptionNotice(out, after)
	lister, _ := h.environments.(appenv.Lister)
	out[fieldMessage] = appenv.SavedMessage(ctx, lister, after)
}

// editError maps an edit failure to a caller-facing message. The one the
// caller can act on is named; anything else is an internal failure whose
// detail stays in the log.
func editError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, script.ErrVersionConflict):
		return errorResult(err.Error())
	case errors.Is(err, openrun.ErrOpen):
		return errorResult(openrun.BlockedMessage)
	default:
		slog.Error("failed to update script", logKeyError, err)
		return errorResult("failed to update script")
	}
}

// handleDelete removes a script and its version history. A script is one
// person's, so a delete takes its schedule and its history with it and nobody
// else loses anything; the caller has already been established as its owner or
// an administrator by editable.
//
// It answers with the same account of the cascade the portal route answers
// with, composed by script.DeleteMessage: an agent deleting a script on
// somebody's behalf has to be able to tell them what went with it and what
// stayed, and a bare status left it inventing the answer (#1593).
func (h *Handle) handleDelete(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	existing, errResult := h.editable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	removed, err := h.store.Delete(ctx, existing.ID)
	var inUse *libraryuse.InUseError
	if errors.As(err, &inUse) {
		return errorResult(inUse.Error()), nil, nil
	}
	if err != nil {
		slog.ErrorContext(ctx, "failed to delete script", fieldName, existing.Name, logKeyError, err)
		return errorResult("failed to delete script"), nil, nil
	}
	return jsonResult(map[string]any{
		fieldStatus: "deleted", fieldName: existing.Name,
		fieldMessage: script.DeleteMessage(existing.Name, removed),
	})
}

// handleGet returns one script with its full source and parameter contract. A
// built-in example resolves here too, so an author reads a worked script with
// the same command they read their own with.
func (h *Handle) handleGet(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	sc, errResult := h.viewable(ctx, input)
	if errResult != nil {
		if p := h.pendingCreate(ctx, input); p != nil {
			return jsonResult(p.Fields())
		}
		// A built-in example answers only when no stored script does, so a real
		// script named after an example is never shadowed by it.
		if ex, ok := scriptexamples.Lookup(input.Name); ok {
			return jsonResult(ex.Fields())
		}
		if ex, ok := scriptexamples.LookupVendor(ctx, input.Name); ok {
			return jsonResult(ex.Fields())
		}
		return errResult, nil, nil
	}
	if !sc.OwnedBy(resolveEmail(ctx)) && input.OwnerEmail == "" {
		// The caller's own pending create of the name comes before another
		// person's script of it.
		if p := h.pendingCreate(ctx, input); p != nil {
			return jsonResult(p.Fields())
		}
	}
	fields := scriptFields(sc)
	fields["attributes"] = linkfilter.HeldBy(ctx, linkfilter.KindAutomation, sc.ID)
	scriptlib.PinFields(ctx, h.store, scriptlib.PinScript{Name: sc.Name, Library: sc.Library, Loads: sc.Loads}, fields) // each library's newest version, and who is behind on a library (#3252)
	if p := h.change(ctx, sc); p != nil {
		fields["pending_change"] = map[string]any{"base_version": p.BaseVersion, fieldSource: p.Source, "updated_at": p.UpdatedAt}
	}
	// The runs are the owner's: what a run returned and logged was produced
	// with its author's roles (#1866).
	if h.ownsOrAdmin(ctx, sc) {
		fields["live_runs"] = h.liveRuns(ctx, sc)
		fields[fieldHandlers] = h.handlerRows(ctx, sc.ID)
	}
	return jsonResult(fields)
}

// handlerRows is what starts the script (#2441), for its owner's get; a read
// that fails lists none rather than failing the script's own read.
func (h *Handle) handlerRows(ctx context.Context, scriptID string) []scripthandler.Handler {
	if h.handlers == nil {
		return []scripthandler.Handler{}
	}
	rows, _, err := h.handlers.List(ctx, scripthandler.Filter{ScriptIDs: []string{scriptID}}, scripthandler.Caller{Admin: true})
	if err != nil {
		slog.WarnContext(ctx, "failed to read a script's handlers", logKeyError, logsan.SanitizeForLog(err.Error()))
		return []scripthandler.Handler{}
	}
	return rows
}

// liveRunsLimit caps the runs a script lists as not yet ended.
const liveRunsLimit = 20

// liveRuns lists the script's runs that have not ended, with who holds each
// and whether that worker is still reporting (#1860), so an orphaned or
// looping run is seen by anyone looking at the script, not only by someone who
// already knows its run id. A read that fails lists none rather than failing
// the script's own read.
func (h *Handle) liveRuns(ctx context.Context, sc *script.Script) []map[string]any {
	out := []map[string]any{}
	if h.runs == nil {
		return out
	}
	runs, err := h.runs.ListRuns(ctx, script.RunFilter{ScriptID: sc.ID, Live: true, Limit: liveRunsLimit})
	if err != nil {
		slog.WarnContext(ctx, "failed to list a script's live runs", fieldName, sc.Name, logKeyError, err)
		return out
	}
	for i := range runs {
		summary := runview.Summary(sc, &runs[i])
		if msg := runview.Liveness(&runs[i], time.Now()); msg != "" {
			summary[fieldMessage] = msg
		}
		out = append(out, handlercmd.Seen(summary, runs[i].Trigger, h.isAdminPersona(ctx)))
	}
	return out
}

// scriptFields renders one script for a get response.
func scriptFields(sc *script.Script) map[string]any {
	return map[string]any{
		"id": sc.ID, fieldName: sc.Name, "display_name": sc.DisplayName,
		"description": sc.Description, fieldSource: sc.Source, "params": sc.Params,
		fieldOwner:    sc.OwnerEmail,
		fieldCategory: sc.Category, fieldTags: sc.Tags, "enabled": sc.Enabled, fieldStatus: sc.Status,
		"exclusive":       sc.Exclusive,
		fieldVersion:      sc.Version,
		"executable_note": script.ExecutionNote(sc),
		"created_at":      sc.CreatedAt, "updated_at": sc.UpdatedAt,
	}
}

// handleList returns the scripts the caller may see, which is every script on
// the platform (#1795).
//
// It used to be the caller's own unless they held an admin persona. Widening
// it is the point: an agent asked to write a weekly report should be able to
// see that one already exists rather than writing a second copy of it. Each
// row carries name, display name, description, owner, status, version,
// category and tags, and no source: that is a payload choice, since a listing
// runs to hundreds of rows. The source is everyone signed in's to read, with
// command=get_content (#2027).
func (h *Handle) handleList(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	filter := script.ListFilter{
		OwnerEmail: input.OwnerEmail,
		Status:     input.Status, Search: input.Search, Limit: input.Limit,
		Category: derefOr(input.Category), Tags: input.Tags, Library: input.Library, BehindOn: input.BehindOn,
	}
	ids, narrows, err := input.IDs(ctx, linkfilter.KindAutomation)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	if narrows {
		filter.IDs = ids
	}
	scripts, err := h.store.List(ctx, filter)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list scripts", logKeyError, err)
		return errorResult("failed to list scripts"), nil, nil
	}
	items := make([]map[string]any, 0, len(scripts))
	for i := range scripts {
		items = append(items, listanswer.Row(&scripts[i], input.Brief))
	}
	out := map[string]any{"scripts": items, fieldCount: len(items)}
	if len(items) > 0 && len(items) >= listanswer.Cap(input.Limit) {
		// A count that fails leaves the list without a total it cannot state.
		if total, err := h.store.Count(ctx, filter); err == nil {
			listanswer.AddTotal(out, len(items), total)
		}
	}
	return jsonResult(out)
}

// contentVerb runs a read-only content verb over a script's source: resolve the
// script, build the body fields, stamp the script's identity onto them.
func (h *Handle) contentVerb(
	ctx context.Context,
	input manageScriptInput,
	build func(body string) (map[string]any, error),
) (*mcp.CallToolResult, any, error) {
	sc, errResult := h.viewable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	fields, err := build(sc.Source)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	maps.Copy(fields, identity(sc))
	return jsonResult(fields)
}

// validateTarget is the script a validate call's source would be saved into:
// the one named, when the caller could save into it, or nil for a new script.
func (h *Handle) validateTarget(ctx context.Context, input manageScriptInput) *script.Script {
	if input.Name == "" {
		return nil
	}
	sc, errResult := h.owned(ctx, input)
	if errResult != nil {
		return nil
	}
	return sc
}

// sourceFromRef reads the source a create or an update names by reference
// instead of carrying it (#2114): the agent writes the file once with
// manage_resource and saves from it.
func (h *Handle) sourceFromRef(ctx context.Context, input *manageScriptInput) *mcp.CallToolResult {
	if input.SourceRef == "" {
		return nil
	}
	if input.Source != "" {
		return errorResult("pass source or source_ref, not both")
	}
	text, err := h.sources.Source(ctx, input.SourceRef, resourcewrite.CallerClaims(ctx), script.MaxSourceBytes)
	if err != nil {
		return errorResult(err.Error())
	}
	input.Source = text
	return nil
}

// keepPending keeps the source of a create the gates refused, for the author
// to patch, and says so on the refusal.
func (h *Handle) keepPending(ctx context.Context, input manageScriptInput, source string, out map[string]any) map[string]any {
	if h.pending == nil || input.Name == "" {
		return out
	}
	err := h.pending.Put(ctx, resolveEmail(ctx), scriptpending.Create{
		Name: input.Name, DisplayName: input.DisplayName, Description: input.Description,
		Category: input.Category, Params: input.Params, Tags: input.Tags, Source: source,
	})
	if err != nil {
		slog.WarnContext(ctx, "scripts: keeping a refused create failed", fieldName, input.Name, logKeyError, err)
		return out
	}
	out["pending"] = scriptpending.Notice(input.Name)
	return out
}

// dropPending removes a pending create once its name is saved.
func (h *Handle) dropPending(ctx context.Context, name string) {
	if h.pending == nil {
		return
	}
	if err := h.pending.Delete(ctx, resolveEmail(ctx), name); err != nil {
		slog.WarnContext(ctx, "scripts: removing a saved pending create failed", fieldName, name, logKeyError, err)
	}
}

// pendingCreate is the caller's pending create of the name a command names,
// when the caller has no saved script by that name.
func (h *Handle) pendingCreate(ctx context.Context, input manageScriptInput) *scriptpending.Create {
	if h.pending == nil || input.Name == "" || (input.OwnerEmail != "" && input.OwnerEmail != resolveEmail(ctx)) {
		return nil
	}
	if saved, err := h.store.GetByName(ctx, resolveEmail(ctx), input.Name); err != nil || saved != nil {
		return nil
	}
	p, err := h.pending.Get(ctx, resolveEmail(ctx), input.Name)
	if err != nil {
		slog.WarnContext(ctx, "scripts: reading a pending create failed", fieldName, input.Name, logKeyError, err)
		return nil
	}
	return p
}

// patchPending applies a patch to a pending create and saves the result as a
// create: refused again, the patched source is kept for the next patch.
func (h *Handle) patchPending(ctx context.Context, input manageScriptInput, p *scriptpending.Create) (*mcp.CallToolResult, any, error) {
	res, err := textpatch.Apply(p.Source, input.Edits, textpatch.Options{Syntax: scriptSyntax})
	if err != nil {
		return patchmcp.ErrorResult(err), nil, nil
	}
	next := manageScriptInput{
		Command: cmdCreate, Name: p.Name, DisplayName: p.DisplayName, Description: p.Description,
		Category: p.Category, Params: p.Params, Tags: p.Tags, Source: res.Body,
		ChangeSummary: input.ChangeSummary, UserAgreed: input.UserAgreed, Verbose: input.Verbose,
	}
	if input.DryRun {
		report := textpatch.PatchFields(res, input.Verbose)
		report["pending"] = true
		return h.dryRunPatch(ctx, nil, newScript(ctx, next), next, report)
	}
	return h.handleCreate(ctx, next)
}

// change is the caller's pending change to sc (#2919), nil for none.
func (h *Handle) change(ctx context.Context, sc *script.Script) *scriptpending.Change {
	if h.changes == nil {
		return nil
	}
	p, err := h.changes.GetChange(ctx, sc.ID, resolveEmail(ctx))
	if err != nil {
		slog.WarnContext(ctx, "scripts: reading a pending change failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return p
}

// resume is the caller's pending change to sc, for a call that carries it on,
// its other fields read into the ones input does not send. Nil with none, or
// when the call drops it; refused when the saved version moved since.
func (h *Handle) resume(ctx context.Context, sc *script.Script, input *manageScriptInput) (*scriptpending.Change, *mcp.CallToolResult) {
	p := h.change(ctx, sc)
	if p == nil {
		return nil, nil
	}
	moved := p.BaseVersion != sc.Version
	if (moved || input.DiscardPending) && !input.DryRun {
		h.dropChange(ctx, sc)
	}
	if input.DiscardPending {
		return nil, nil
	}
	if moved {
		return nil, errorResult(p.Moved(sc.Version, !input.DryRun))
	}
	kept, err := overKept(p.Fields, *input)
	if err != nil {
		return nil, errorResult("the pending change could not be read; drop it with discard_pending=true")
	}
	*input = kept
	return p, nil
}

// keptFields is what an update sends besides its source.
func keptFields(in manageScriptInput) manageScriptInput {
	return manageScriptInput{
		DisplayName: in.DisplayName, Description: in.Description, Category: in.Category,
		Params: in.Params, Tags: in.Tags, Enabled: in.Enabled, Exclusive: in.Exclusive, Command: in.Command,
	}
}

// keepChange keeps an edit of sc the gates refused and says so on the refusal.
func (h *Handle) keepChange(ctx context.Context, sc *script.Script, input manageScriptInput, source string, out map[string]any) map[string]any {
	if h.changes == nil || sc.ID == "" {
		return out
	}
	if err := h.putChange(ctx, sc, input, source); err != nil {
		slog.WarnContext(ctx, "scripts: keeping a refused change failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return out
	}
	out["pending"] = scriptpending.ChangeNotice(sc.Name)
	return out
}

// putChange keeps source, and the rest of what input changes, as the caller's
// pending change to sc.
func (h *Handle) putChange(ctx context.Context, sc *script.Script, input manageScriptInput, source string) error {
	fields, err := json.Marshal(keptFields(input))
	if err != nil {
		return fmt.Errorf("encoding the change's fields: %w", err)
	}
	return h.changes.PutChange(ctx, scriptpending.Change{
		ScriptID: sc.ID, Author: resolveEmail(ctx), BaseVersion: sc.Version, Source: source, Fields: fields,
	})
}

// dropChange removes the caller's pending change to sc.
func (h *Handle) dropChange(ctx context.Context, sc *script.Script) {
	if h.changes == nil {
		return
	}
	if err := h.changes.DeleteChange(ctx, sc.ID, resolveEmail(ctx)); err != nil {
		slog.WarnContext(ctx, "scripts: removing a pending change failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// overKept is a kept change's fields with input's over them.
func overKept(fields []byte, input manageScriptInput) (manageScriptInput, error) {
	kept := input
	sent, err := json.Marshal(keptFields(input))
	if err == nil {
		err = errors.Join(json.Unmarshal(fields, &kept), json.Unmarshal(sent, &kept))
	}
	return kept, err //nolint:wrapcheck // the caller says what could not be read
}
