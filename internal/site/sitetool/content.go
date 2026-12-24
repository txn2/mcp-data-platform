package sitetool

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/sitefolder"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// The manage_asset actions a site reference answers.
const (
	actionGetContent = "get_content"
	actionOutline    = "outline"
	actionLocate     = "locate"
	actionStats      = "stats"
	actionDiff       = "diff"
	actionPatch      = "patch"
)

// The fields a content answer carries beside what describes the document.
const (
	fieldRef     = "asset_id"
	fieldVersion = "version"
	fieldType    = "content_type"
	fieldEnv     = "environment"
	fieldFiles   = "files"
	fieldTotal   = "total"
)

var contentActions = []string{actionGetContent, actionOutline, actionLocate, actionStats, actionDiff, actionPatch}

// Content answers manage_asset's content actions for a site reference (#2588),
// through the same service manage_site uses.
type Content struct {
	Service *sitesvc.Service
	// Compare diffs a page as two releases serve it (#3571).
	Compare *sitecompare.Service
	// ToolAllowed reports whether a persona holds manage_site: a change to a
	// site through manage_asset must not reach further than manage_site does.
	ToolAllowed func(persona string) bool
}

// contentCall is one site content request.
type contentCall struct {
	in  portalkit.SiteContentInput
	ref site.Ref
}

// Handle runs one content action.
func (c *Content) Handle(ctx context.Context, in portalkit.SiteContentInput) (*mcp.CallToolResult, any, error) {
	if !c.Service.Config.IsEnabled() {
		return errorResult("sites are turned off on this deployment (sites.enabled is false)")
	}
	if !slices.Contains(contentActions, in.Action) {
		return errorResult(fmt.Sprintf("manage_asset %s does not apply to a site file. A site reference takes %v; "+
			"sharing and deleting a site is manage_site's.", in.Action, contentActions))
	}
	ref, err := site.ParseRef(in.Target)
	if err != nil {
		return errorResult(err.Error())
	}
	ref.Rendered = in.Rendered
	if in.Action == actionPatch && !c.mayWrite(ctx) {
		return middleware.UnauthorizedResult("your persona does not hold manage_site, so it cannot change a site",
			"Ask an administrator to add manage_site to your persona."), nil, nil
	}
	fields, err := c.run(ctx, actorOf(ctx), contentCall{in: in, ref: ref})
	if err != nil {
		return fail(err), nil, nil
	}
	fields[fieldRef] = in.Target
	if guide := shownGuide(ctx, c.Service, actorOf(ctx), ref.Site); guide != nil {
		fields[fieldGuide] = guide
	}
	return jsonResult(fields)
}

func (c *Content) mayWrite(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && c.ToolAllowed != nil && c.ToolAllowed(pc.PersonaName)
}

func (c *Content) run(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	switch q.in.Action {
	case actionPatch:
		return c.patch(ctx, actor, q)
	case actionDiff:
		return c.diff(ctx, actor, q)
	}
	if !q.ref.IsFile() {
		return c.onTree(ctx, actor, q)
	}
	return c.onFile(ctx, actor, q)
}

// onFile answers a read of one file, with the fields an asset answers with.
func (c *Content) onFile(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	file, err := c.Service.ReadFile(ctx, actor, q.ref)
	if err != nil {
		return nil, err
	}
	syntax := textpatch.SyntaxForContentType(file.ContentType)
	var fields map[string]any
	switch q.in.Action {
	case actionOutline:
		fields = textpatch.OutlineFields(file.Body, syntax)
	case actionStats:
		fields = textpatch.StatsFields(file.Body)
	case actionLocate:
		fields, err = textpatch.LocateFields(file.Body, locateQuery(q.in), textpatch.Options{Syntax: syntax})
	default:
		fields, err = textpatch.ContentFields(file.Body, textpatch.ContentRequest{
			Syntax: syntax, Section: q.in.Section, Selector: q.in.Selector, Occurrence: q.in.Occurrence, LineStart: q.in.LineStart, LineEnd: q.in.LineEnd,
		})
	}
	if err != nil {
		return nil, err
	}
	fields[fieldVersion], fields[fieldType], fields[fieldEnv] = file.Release, file.ContentType, file.Environment
	return fields, nil
}

func locateQuery(in portalkit.SiteContentInput) textpatch.LocateQuery {
	return textpatch.LocateQuery{
		Find: in.Find, Pattern: in.Pattern, Section: in.Section, Selector: in.Selector, Occurrence: in.Occurrence,
		ContextBytes: in.ContextBytes, ContextLines: in.ContextLines, Limit: in.Limit,
	}
}

// onTree answers a read of a whole tree or folder.
func (c *Content) onTree(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	switch q.in.Action {
	case actionLocate:
		found, err := c.Service.LocateTree(ctx, actor, q.ref, locateQuery(q.in), sitetree.Page{Offset: q.in.Offset, Release: q.in.Version})
		if err != nil {
			return nil, err
		}
		fields := map[string]any{
			fieldVersion: found.Release, fieldEnv: found.Environment, fieldFiles: found.Files, textpatch.FieldCount: found.Count,
			"files_scanned": found.FilesScanned, "files_skipped": found.FilesSkipped, textpatch.FieldTruncated: found.Truncated,
		}
		if found.NextOffset > 0 {
			fields["next_offset"] = found.NextOffset
			fields[fieldMessage] = fmt.Sprintf("More matches remain: call again with offset %d and version %d.", found.NextOffset, found.Release)
		}
		return fields, nil
	case actionOutline:
		list, err := c.Service.Tree(ctx, actor, q.ref, q.in.Offset, q.in.Limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{fieldVersion: list.Release, fieldEnv: list.Environment, fieldFiles: list.Files, fieldTotal: list.Total, textpatch.FieldTruncated: list.Truncated}, nil
	case actionStats:
		list, err := c.Service.Tree(ctx, actor, q.ref, 0, 1)
		if err != nil {
			return nil, err
		}
		return map[string]any{fieldVersion: list.Release, fieldEnv: list.Environment, fieldTotal: list.Total}, nil
	}
	return c.folder(ctx, actor, q)
}

// folder answers get_content of a folder or a whole site (#2963): each text
// file whole, from one release, as many as the caller's answer holds.
func (c *Content) folder(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	in := q.in
	if in.Section != "" || in.Selector != "" || in.LineStart != 0 || in.LineEnd != 0 {
		return nil, &sitesvc.RefusedError{Msg: "section, selector and line_start and line_end read part of one file: name one with mcp:site:<site>/<environment>/<path>"}
	}
	if err := sitepatch.CheckPattern(in.PathPattern); err != nil {
		return nil, err
	}
	open, err := c.Service.OpenFolder(ctx, actor, q.ref, in.Version)
	if err != nil {
		return nil, err
	}
	got, err := sitefolder.Read(ctx, open.Tree, sitefolder.Request{
		Match:  func(p string) bool { return sitepatch.Matches(in.PathPattern, p) },
		Offset: in.Offset, Limit: sitefolder.Limit(mcpcontext.ResultBudget(ctx)),
	})
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		fieldVersion: open.Release, fieldEnv: open.Environment, fieldFiles: got.Files, fieldTotal: got.Total,
		"skipped": got.Skipped, textpatch.FieldTruncated: got.More,
	}
	if got.More {
		fields["next_offset"] = got.Next
		fields[fieldMessage] = fmt.Sprintf("More files remain: call again with offset %d and version %d.", got.Next, open.Release)
	}
	return fields, nil
}

func (c *Content) patch(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	summary := q.in.ChangeSummary
	if summary == "" {
		n := len(q.in.Edits)
		for _, f := range q.in.Files {
			n += len(f.Edits)
		}
		summary = fmt.Sprintf("%d edits via patch", n)
		if n == 1 {
			summary = "1 edit via patch"
		}
	}
	if !q.ref.IsFile() || len(q.in.Files) > 0 || q.in.PathPattern != "" {
		return c.patchFiles(ctx, actor, q, summary)
	}
	done, err := c.Service.PatchFile(ctx, actor, sitesvc.PatchRequest{
		Ref: q.ref, Base: q.in.BaseVersion, Edits: q.in.Edits, Summary: summary, DryRun: q.in.DryRun,
	})
	if err != nil {
		return nil, err
	}
	fields := textpatch.PatchFields(done.Result, q.in.Verbose)
	maps.Copy(fields, map[string]any{fieldVersion: done.Release, fieldType: done.ContentType, "change_summary": summary, "address": done.Address})
	addRendered(fields, done.Builds, done.Warnings)
	switch {
	case q.in.DryRun:
		fields["dry_run"], fields[fieldMessage], fields["outputs_changed"] = true, "Dry run: no release was created.", done.OutputsChanged
		fields["outputs"] = done.Outputs
	case done.Unchanged:
		fields["unchanged"], fields[fieldMessage] = true, "The edits left the file as it was, so no release was created."
	default:
		fields[fieldMessage] = fmt.Sprintf("Patched %s; new release %d.", done.Path, done.Release)
	}
	return fields, nil
}

// patchFiles edits several files in one release (#2948).
func (c *Content) patchFiles(ctx context.Context, actor sitesvc.Actor, q contentCall, summary string) (map[string]any, error) {
	if q.ref.IsFile() || q.ref.Rendered {
		return nil, &sitesvc.RefusedError{Msg: "files and path_pattern edit several source files: name the site or a folder in asset_id, mcp:site:<site>/dev or mcp:site:<site>/dev/<folder>/, without rendered"}
	}
	req := sitesvc.PatchRequest{Ref: q.ref, Base: q.in.BaseVersion, Summary: summary}
	tree, release, err := c.Service.OpenSource(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	res, err := sitepatch.Apply(ctx, *tree, sitepatch.Request{
		Folder: q.ref.Path, Edits: q.in.Edits, PathPattern: q.in.PathPattern, Named: q.in.Files,
		MaxBytes: int(c.Service.Config.Limits().MaxFileBytes),
	})
	if err != nil {
		return nil, err
	}
	files, changed := make([]sitesvc.InputFile, len(res.Changes)), make([]map[string]any, len(res.Changes))
	for i, ch := range res.Changes {
		files[i] = sitesvc.InputFile{Path: ch.Path, Body: []byte(ch.Result.Body)}
		changed[i] = textpatch.PatchFields(ch.Result, q.in.Verbose)
		changed[i]["path"], changed[i][fieldType] = ch.Path, ch.ContentType
		if ch.Created {
			changed[i]["created"] = true
		}
		if len(changed) > maxDiffs && !q.in.Verbose {
			delete(changed[i], textpatch.FieldDiff)
		}
	}
	pub, err := c.Service.Publish(ctx, actor, sitesvc.PublishRequest{
		Site: q.ref.Site, Environment: q.ref.Environment, Source: fmt.Sprintf("patch %d files", len(files)), Note: summary,
		DryRun: q.in.DryRun, Base: release, Files: files,
	})
	if err != nil {
		return nil, err
	}
	return patchedFields(q, pub, changed, res, summary), nil
}

// addRendered adds what a patch's render reported.
func addRendered[W any](fields map[string]any, builds []sitebuild.Report, warnings []W) {
	if len(builds) > 0 {
		fields[fieldBuilds] = builds
	}
	if len(warnings) > 0 {
		fields["warnings"] = warnings
	}
}

// patchedFields is the answer to a patch of several files.
func patchedFields(q contentCall, pub *sitesvc.Published, changed []map[string]any, res *sitepatch.Result, summary string) map[string]any {
	fields := map[string]any{
		fieldFiles: changed, "files_changed": len(changed), "files_unmatched": res.Unmatched, "files_skipped": res.NotRead,
		fieldVersion: pub.Release.Number, "change_summary": summary, "address": pub.Address,
	}
	addRendered(fields, pub.Builds, pub.Warnings)
	switch {
	case q.in.DryRun:
		fields["dry_run"], fields[fieldMessage] = true, "Dry run: no release was created."
		fields["outputs_changed"], fields["outputs"] = pub.OutputsChanged, pub.Outputs
	case pub.Unchanged:
		fields["unchanged"], fields[fieldMessage] = true, "The edits left the files as they were, so no release was created."
	default:
		fields[fieldMessage] = fmt.Sprintf("Patched %d files; new release %d.", len(changed), pub.Release.Number)
	}
	return fields
}

// fieldMessage is an answer's sentence.
const fieldMessage = "message"

// maxDiffs is how many files' diffs an answer carries unless it is verbose.
const maxDiffs = 20

func (c *Content) diff(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	if q.ref.Rendered {
		return c.pageDiff(ctx, actor, q)
	}
	got, err := c.Service.Diff(ctx, actor, q.ref, q.in.FromVersion, q.in.ToVersion)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"from_version": got.From, "to_version": got.To}
	if got.Comparison != nil {
		maps.Copy(fields, map[string]any{
			"changed": got.Comparison.Changed, "added": got.Comparison.Added, "removed": got.Comparison.Removed,
			"redirects_added": got.Comparison.RedirectsAdded, "redirects_removed": got.Comparison.RedirectsRemoved,
		})
		return fields, nil
	}
	fields[textpatch.FieldDiff] = got.Diff
	return fields, nil
}

// pageDiff answers a page's diff as two releases serve it (#3571).
func (c *Content) pageDiff(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	if !q.ref.IsFile() {
		return nil, &sitesvc.RefusedError{Msg: "diff with rendered is of one page: name it with mcp:site:<site>/<environment>/<path>. manage_site compare lists every page that changed"}
	}
	from, to := sitecompare.Side{Site: q.ref.Site, Release: q.in.FromVersion}, sitecompare.Side{Site: q.ref.Site, Release: q.in.ToVersion}
	if to.Release == 0 {
		to.Environment = q.ref.Environment
	}
	got, err := c.Compare.Page(ctx, actor, from, to, q.ref.Path)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		"from_version": got.From.Release, "to_version": got.To.Release,
		"change": got.Change, textpatch.FieldDiff: got.Diff, textpatch.FieldTruncated: got.Truncated,
	}
	if got.Note != "" {
		fields[fieldMessage] = got.Note
	}
	return fields, nil
}

// CmdCompare answers what changed in what two releases serve (#3571).
const CmdCompare = "compare"

func (t *Tool) compare(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	from, err := sitecompare.ParseSide(in.Site, in.From)
	if err != nil {
		return nil, err
	}
	to, err := sitecompare.ParseSide(in.Site, in.To)
	if err != nil {
		return nil, err
	}
	req := sitecompare.Request{From: from, To: to, PathPattern: in.PathPattern, Limit: in.Limit, Offset: in.Offset}
	if in.Change != "" {
		req.Changes = []string{in.Change}
	}
	return t.Compare.Compare(ctx, actor, req)
}

// compareSchema adds compare's own arguments.
func compareSchema(props map[string]any) {
	props["path_pattern"] = map[string]any{keyType: typString, keyDesc: "compare: only the paths this matches: *.html is every HTML file in any folder, blog/**/*.html the ones under blog. The counts stay the whole site's."}
	props["change"] = map[string]any{keyType: typString, keyEnum: sitecompare.Changes, keyDesc: "compare: only the paths of this group; every group without it."}
}

// fail is the result for an error: an edit's own code where it has one, so an
// agent can branch on it as it does on an asset.
func fail(err error) *mcp.CallToolResult {
	var editErr *textpatch.Error
	switch {
	case errors.As(err, &editErr):
		return patchmcp.ErrorResult(err)
	case errors.Is(err, site.ErrNotAllowed):
		return middleware.UnauthorizedResult(err.Error(), "Ask the site's owner for access.")
	case errors.Is(err, site.ErrStale):
		return patchmcp.ErrorResult(textpatch.ConcurrentWriteError())
	}
	res, _, _ := errorResult(message(err))
	return res
}
