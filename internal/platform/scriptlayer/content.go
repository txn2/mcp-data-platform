package scriptlayer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/drafted"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/several"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/versionview"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
)

// scriptSyntax is the textpatch syntax scripts are navigated with. Starlark is
// indentation-structured source, not markdown and not an element tree, so
// neither region grammar applies: SyntaxNone gives anchored and line-addressed
// editing, which is what an author fixing one function actually wants, and
// refuses a section or selector with a message naming what the document
// supports instead of silently matching a `#` comment as a heading.
const scriptSyntax = textpatch.SyntaxNone

// handleOutline returns the script's structure.
func (h *Handle) handleOutline(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	return h.contentVerb(ctx, input, func(body string) (map[string]any, error) {
		return textpatch.OutlineFields(body, scriptSyntax), nil
	})
}

// handleStats returns the script's size, line count, and body hash, with none
// of the source.
func (h *Handle) handleStats(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	return h.contentVerb(ctx, input, func(body string) (map[string]any, error) {
		return textpatch.StatsFields(body), nil
	})
}

// handleGetContent reads the whole source, one section, or a line range.
func (h *Handle) handleGetContent(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	return h.contentVerb(ctx, input, func(body string) (map[string]any, error) {
		return textpatch.ContentFields(body, textpatch.ContentRequest{
			Syntax:     scriptSyntax,
			Section:    input.Section,
			Selector:   input.Selector,
			Occurrence: input.Occurrence,
			LineStart:  input.LineStart,
			LineEnd:    input.LineEnd,
		})
	})
}

// handleLocate reports every match of a literal or regex anchor, so an author
// can pick a unique anchor before patching.
func (h *Handle) handleLocate(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	q := textpatch.LocateQuery{
		Find:         input.Find,
		Pattern:      input.Pattern,
		Section:      input.Section,
		Selector:     input.Selector,
		Occurrence:   input.Occurrence,
		ContextBytes: input.ContextBytes,
		ContextLines: input.ContextLines,
		Limit:        input.Limit,
	}
	if input.Given() || input.Application != "" {
		return severalAnswer(h.several(ctx, input).Locate(ctx, severalCall(input), q))
	}
	return h.contentVerb(ctx, input, func(body string) (map[string]any, error) {
		return textpatch.LocateFields(body, q, textpatch.Options{Syntax: scriptSyntax})
	})
}

// several is what a locate or a patch over several scripts is made of
// (#3200): each step as the caller's call of one script takes it.
func (h *Handle) several(ctx context.Context, input manageScriptInput) several.Layer {
	return several.Layer{
		Store: h.store, Author: callerAuthor(ctx), Parts: h.partsOf,
		Landed: func(ctx context.Context, before, after *script.Script, out map[string]any) {
			h.landed(ctx, before, after, 0, out)
		},
		Find: func(ctx context.Context, name, owner string, change bool) (*script.Script, string) {
			one := manageScriptInput{Name: name, OwnerEmail: owner}
			find := h.viewable
			if change {
				find = h.editable
				if h.pendingCreate(ctx, one) != nil {
					return nil, fmt.Sprintf("script %q is not saved yet: patch it by itself", name)
				}
			}
			sc, refused := find(ctx, one)
			return sc, refusalText(refused)
		},
		Held: func(ctx context.Context, sc *script.Script) string {
			if input.DiscardPending || h.change(ctx, sc) == nil {
				return ""
			}
			return "you have a pending change to this script: patch it by itself, or send discard_pending=true to drop it"
		},
		Check: func(ctx context.Context, sc *script.Script, source string) scriptsave.Result {
			return h.gate.Check(ctx, h.saveRequest(ctx, sc, sc.Name, source, input))
		},
	}
}

// severalCall is input as a call over several scripts.
func severalCall(input manageScriptInput) several.Call {
	return several.Call{
		Named: input.Named, Name: input.Name, Application: input.Application, Owner: input.OwnerEmail,
		Edits: input.Edits, BaseVersion: input.BaseVersion, DryRun: input.DryRun, Verbose: input.Verbose,
	}
}

// severalAnswer renders what a call over several scripts came to.
func severalAnswer(out map[string]any, err error) (*mcp.CallToolResult, any, error) {
	var refused several.RefusedError
	switch {
	case errors.As(err, &refused):
		return errorResult(refused.Error()), nil, nil
	case err != nil:
		return editError(err), nil, nil
	default:
		return jsonResult(out)
	}
}

// patchSeveral makes one change of several scripts.
func (h *Handle) patchSeveral(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	if input.DisplayName != "" || input.Description != "" || input.Category != nil || input.Params != nil ||
		input.Tags != nil || input.Enabled != nil || input.Exclusive != nil {
		return errorResult("a patch of several scripts changes their source alone; send a script's other fields in a patch or update of its own"), nil, nil
	}
	return severalAnswer(h.several(ctx, input).Patch(ctx, severalCall(input)))
}

// handlePatch applies anchored edits to a script's source and lands the result
// through the same gate as any other source edit. The patched source is
// validated before it is saved, on the same reasoning as create: a patch that
// leaves the script unparseable is a mistake caught now rather than at the next
// run.
func (h *Handle) handlePatch(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	if input.Given() {
		return h.patchSeveral(ctx, input)
	}
	if p := h.pendingCreate(ctx, input); p != nil {
		return h.patchPending(ctx, input, p)
	}
	existing, errResult := h.editable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	if input.BaseVersion > 0 && input.BaseVersion != existing.Version {
		return patchmcp.ErrorResult(textpatch.StaleBaseError(input.BaseVersion, existing.Version)), nil, nil
	}
	res, errResult, err := h.patched(ctx, existing, &input)
	if errResult != nil {
		return errResult, nil, nil
	}
	if err != nil {
		return patchmcp.ErrorResult(err), nil, nil
	}
	report := textpatch.PatchFields(res, input.Verbose)
	if input.DryRun {
		maps.Copy(report, identity(existing))
		after := *existing
		applyFields(&after, input)
		after.Source = res.Body
		return h.dryRunPatch(ctx, existing, &after, input, report)
	}
	before := *existing
	gated, errResult := h.gateSource(ctx, existing, res.Body, "the patch", input)
	if errResult != nil {
		return errResult, nil, nil
	}
	if gated == nil {
		// A patch that deleted the whole body; the record check below refuses it.
		existing.Source = res.Body
	} else {
		drafted.GateNotes(report, res.Body, *gated)
	}
	applyFields(existing, input)
	// The record check that create and update both run. Without it a patch is
	// the one way past it: an edit that deletes the whole body leaves an empty
	// source that parses fine, and repeated inserts walk a script past the size
	// cap that bounds the parser, the history, and the review surface.
	if err := existing.Validate(); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return h.persist(ctx, edited{before: &before, after: existing, extra: report})
}

// dryRunPatch answers a dry run of a patch that would leave after: the edits'
// report, and what a save of it would say (#3168). It saves nothing and leaves
// the pending change as it was. existing is nil for a pending create.
func (h *Handle) dryRunPatch(
	ctx context.Context, existing, after *script.Script, input manageScriptInput, report map[string]any,
) (*mcp.CallToolResult, any, error) {
	drafted.WouldSave(report, after, func() scriptsave.Result {
		return h.gate.Check(ctx, h.saveRequest(ctx, existing, after.Name, after.Source, input))
	})
	return jsonResult(report)
}

// patched is a patch's result: its edits to the caller's pending change of the
// script (#2919), or to the saved source when there is none. The refused
// patch sent again is the pending change itself. Agreement sent with it is to
// the source this call gates, whatever was pending before (#3167).
func (h *Handle) patched(ctx context.Context, sc *script.Script, input *manageScriptInput) (textpatch.Result, *mcp.CallToolResult, error) {
	opts := textpatch.Options{Syntax: scriptSyntax}
	p, errResult := h.resume(ctx, sc, input)
	if errResult != nil {
		return textpatch.Result{}, errResult, nil
	}
	if p != nil {
		res, err := drafted.Carried(sc.Source, p.Source, input.Edits, opts)
		return res, nil, err
	}
	res, err := textpatch.Apply(sc.Source, input.Edits, opts)
	return res, nil, err
}

// handleDiff compares two versions of a script. With no versions named it
// compares the live version against the one before it, which is the question a
// reader of a recent edit actually has.
func (h *Handle) handleDiff(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	sc, errResult := h.viewable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	versions, ok := h.store.(script.VersionStore)
	if !ok {
		return errorResult("script versioning is unavailable on this deployment"), nil, nil
	}
	history, err := versions.ListVersions(ctx, sc.ID)
	if err != nil {
		// Swallowing this would report "version N not found" for a script whose
		// history is intact and whose store merely blinked.
		slog.ErrorContext(ctx, "failed to list script versions", fieldName, sc.Name, logKeyError, err)
		return errorResult("failed to read the version history"), nil, nil
	}
	from, to, err := versionview.Between(sc.Version, input.FromVersion, input.ToVersion)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	oldBody, err := versionview.Source(ctx, versions, history, sc, from)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	newBody, err := versionview.Source(ctx, versions, history, sc, to)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return jsonResult(map[string]any{
		fieldName: sc.Name, "from_version": from, "to_version": to,
		textpatch.FieldDiff: shortened(textpatch.UnifiedDiffLabeled(
			oldBody, newBody, fmt.Sprintf("v%d", from), fmt.Sprintf("v%d", to), 0), input),
	})
}

// handleVersions returns the script's version history: who wrote each version
// and the authority they held, newest first.
//
// It answers a different question from get. `owner_email` is where the script
// is filed now, and an administrator can move a script to somebody else
// (#1404), so after a transfer that field names a person who may never have
// written a line of it. The author is recorded per version and does not move,
// which is why the oldest entry still names whoever created the script.
//
// The source stays out. A history entry carries the whole body, and returning
// every version's would turn one call into the complete edit history of the
// file; the body of an earlier version is read through command=diff.
func (h *Handle) handleVersions(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
	sc, errResult := h.viewable(ctx, input)
	if errResult != nil {
		return errResult, nil, nil
	}
	if h.versions == nil {
		return errorResult("script versioning is unavailable on this deployment"), nil, nil
	}
	history, err := h.versions.ListVersions(ctx, sc.ID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list script versions", fieldName, sc.Name, logKeyError, err)
		return errorResult("failed to read the version history"), nil, nil
	}
	// The roles each version was saved with are its author's identity data,
	// shown to the owner and an administrator (#1866).
	withRoles := h.ownsOrAdmin(ctx, sc)
	entries := make([]map[string]any, 0, len(history))
	for i := range history {
		entries = append(entries, versionview.Fields(&history[i], withRoles))
	}
	return jsonResult(map[string]any{
		fieldName: sc.Name, fieldOwner: sc.OwnerEmail,
		"versions": entries, fieldCount: len(entries),
	})
}

// shortened is a diff with its long changed lines cut to the span that
// changed (#2115), or whole when the caller asked for verbose.
func shortened(diff string, input manageScriptInput) string {
	if input.Verbose {
		return diff
	}
	return textpatch.ElideDiff(diff, 0)
}
