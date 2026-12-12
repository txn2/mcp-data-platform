package scriptlayer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptfmt"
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
	return h.contentVerb(ctx, input, func(body string) (map[string]any, error) {
		return textpatch.LocateFields(body, textpatch.LocateQuery{
			Find:         input.Find,
			Pattern:      input.Pattern,
			Section:      input.Section,
			Selector:     input.Selector,
			Occurrence:   input.Occurrence,
			ContextBytes: input.ContextBytes,
			ContextLines: input.ContextLines,
			Limit:        input.Limit,
		}, textpatch.Options{Syntax: scriptSyntax})
	})
}

// handlePatch applies anchored edits to a script's source and lands the result
// through the same gate as any other source edit. The patched source is
// validated before it is saved, on the same reasoning as create: a patch that
// leaves the script unparseable is a mistake caught now rather than at the next
// run.
func (h *Handle) handlePatch(ctx context.Context, input manageScriptInput) (*mcp.CallToolResult, any, error) {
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
		report["dry_run"] = true
		report["message"] = "Dry run: no version was created."
		return jsonResult(report)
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
		addGateNotes(report, res.Body, *gated)
	}
	applyFields(existing, input)
	// The record check that create and update both run. Without it a patch is
	// the one way past it: an edit that deletes the whole body leaves an empty
	// source that parses fine, and repeated inserts walk a script past the size
	// cap that bounds the parser, the history, and the review surface.
	if err := existing.Validate(); err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return h.persist(ctx, &before, existing, report)
}

// patched is a patch's result: its edits to the caller's pending change of the
// script (#2919), or to the saved source when there is none. Agreement to a
// pending change is to the source the gate described, so one the edits change
// drops it. The refused patch sent again is the pending change itself.
func (h *Handle) patched(ctx context.Context, sc *script.Script, input *manageScriptInput) (textpatch.Result, *mcp.CallToolResult, error) {
	opts := textpatch.Options{Syntax: scriptSyntax}
	p, errResult := h.resume(ctx, sc, input)
	if errResult != nil {
		return textpatch.Result{}, errResult, nil
	}
	if p == nil {
		res, err := textpatch.Apply(sc.Source, input.Edits, opts)
		return res, nil, err //nolint:wrapcheck // patchmcp reads it by type
	}
	res := textpatch.Result{
		Body: p.Source, Edits: []textpatch.EditResult{}, Diff: textpatch.UnifiedDiff(sc.Source, p.Source, 0),
		SizeBytes: len(p.Source), Lines: textpatch.CountLines(p.Source),
	}
	var err error
	if len(input.Edits) > 0 {
		again, sameErr := textpatch.Apply(sc.Source, input.Edits, opts)
		if sameErr == nil && scriptfmt.Format(again.Body) == p.Source {
			res, res.Body = again, p.Source
		} else {
			res, err = textpatch.Apply(p.Source, input.Edits, opts)
		}
	}
	input.UserAgreed = input.UserAgreed && p.Agreed(res.Body)
	return res, nil, err //nolint:wrapcheck // patchmcp reads it by type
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
	from, to, err := resolveDiffVersions(history, sc, input)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	oldBody, err := versionSource(ctx, versions, history, sc, from)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	newBody, err := versionSource(ctx, versions, history, sc, to)
	if err != nil {
		return errorResult(err.Error()), nil, nil
	}
	return jsonResult(map[string]any{
		fieldName: sc.Name, "from_version": from, "to_version": to,
		textpatch.FieldDiff: shortened(textpatch.UnifiedDiffLabeled(
			oldBody, newBody, fmt.Sprintf("v%d", from), fmt.Sprintf("v%d", to), 0), input),
	})
}

// resolveDiffVersions picks the two versions a diff compares.
func resolveDiffVersions(history []script.Version, sc *script.Script, input manageScriptInput) (from, to int, err error) {
	from, to = input.FromVersion, input.ToVersion
	if to <= 0 {
		to = sc.Version
	}
	if from <= 0 {
		from = sc.Version
		if from == to {
			from = to - 1
		}
	}
	if from < 1 || to < 1 {
		return 0, 0, errors.New("this script has no earlier version to compare against")
	}
	return from, to, nil
}

// versionSource returns one version's source, preferring the already-listed
// history and falling back to the live row for the version it carries.
func versionSource(ctx context.Context, versions script.VersionStore, history []script.Version, sc *script.Script, version int) (string, error) {
	for _, v := range history {
		if v.Version == version {
			return v.Source, nil
		}
	}
	v, err := versions.GetVersion(ctx, sc.ID, version)
	if err != nil {
		return "", fmt.Errorf("failed to read version %d", version)
	}
	if v == nil {
		if version == sc.Version {
			return sc.Source, nil
		}
		return "", fmt.Errorf("version %d not found", version)
	}
	return v.Source, nil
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
		entries = append(entries, versionFields(&history[i], withRoles))
	}
	return jsonResult(map[string]any{
		fieldName: sc.Name, fieldOwner: sc.OwnerEmail,
		"versions": entries, fieldCount: len(entries),
	})
}

// versionFields renders one version for a history response: what was saved,
// who saved it, and, when withRoles, the authority they held at that save.
func versionFields(v *script.Version, withRoles bool) map[string]any {
	fields := map[string]any{
		fieldVersion: v.Version, "author": v.Author,
		fieldStatus: v.Status, "created_at": v.CreatedAt.UTC(),
		"display_name": v.DisplayName, "description": v.Description,
		fieldCategory: v.Category, fieldTags: orEmpty(v.Tags),
	}
	if withRoles {
		fields["author_roles"] = orEmpty(v.AuthorRoles)
	}
	// What the version does differently, as the person it runs for agreed to
	// it (#1942).
	if v.ChangeSummary != "" {
		fields["change_summary"], fields["change_agreed_by"] = v.ChangeSummary, v.ChangeAgreedBy
		fields["change_agreed_at"] = v.ChangeAgreedAt
	}
	return fields
}

// shortened is a diff with its long changed lines cut to the span that
// changed (#2115), or whole when the caller asked for verbose.
func shortened(diff string, input manageScriptInput) string {
	if input.Verbose {
		return diff
	}
	return textpatch.ElideDiff(diff, 0)
}
