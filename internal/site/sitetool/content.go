package sitetool

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/cmdargs"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/sitefolder"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
)

// The commands on the text of a site's files (#3692).
const (
	CmdGetContent = "get_content"
	CmdOutline    = "outline"
	CmdLocate     = "locate"
	CmdStats      = "stats"
	CmdDiff       = "diff"
	CmdPatch      = "patch"
)

// The fields a content answer carries beside what describes the document.
const (
	fieldType  = "content_type"
	fieldEnv   = "environment"
	fieldPath  = "path"
	fieldFiles = "files"
	fieldTotal = "total"
)

// contentReads is what each content command takes beside contentCommon.
var contentReads = map[string][]string{
	CmdOutline:    {argRendered, argLimit, argOffset},
	CmdStats:      {argRendered},
	CmdLocate:     {argRendered, argPathPattern, "find", "pattern", "section", "selector", "occurrence", "context_bytes", "context_lines", argLimit, argOffset, fieldRelease},
	CmdGetContent: {argRendered, argPathPattern, "section", "selector", "occurrence", "line_start", "line_end", argOffset, fieldRelease},
	CmdDiff:       {argRendered, argFromVersion, argToVersion},
	CmdPatch:      {textpatch.FieldEdits, argFileEdits, argPathPattern, argBaseVersion, argDryRun, argVerbose, argNote},
}

// contentCommon is what every content command takes.
var contentCommon = []string{fieldCommand, keySite, fieldEnv, fieldPath}

// ContentArgs are the arguments only the content commands read: the shared
// editing grammar's (pkg/textpatch), and FileEdits, files each with edits of
// its own (#2948).
type ContentArgs struct {
	Edits        []textpatch.Edit      `json:"edits,omitempty"`
	FileEdits    []sitepatch.FileEdits `json:"file_edits,omitempty"`
	BaseVersion  int                   `json:"base_version,omitempty"`
	Find         string                `json:"find,omitempty"`
	Pattern      string                `json:"pattern,omitempty"`
	Section      string                `json:"section,omitempty"`
	Selector     string                `json:"selector,omitempty"`
	Occurrence   string                `json:"occurrence,omitempty"`
	LineStart    int                   `json:"line_start,omitempty"`
	LineEnd      int                   `json:"line_end,omitempty"`
	ContextBytes int                   `json:"context_bytes,omitempty"`
	ContextLines *int                  `json:"context_lines,omitempty"`
	FromVersion  int                   `json:"from_version,omitempty"`
	ToVersion    int                   `json:"to_version,omitempty"`
}

// contentCall is one content command and the files it names.
type contentCall struct {
	in  Input
	ref site.Ref
}

// content runs one content command (#2588, #3692): reads by who may read the
// environment, and a patch by who manages the site, both decided by the
// service.
func (t *Tool) content(ctx context.Context, actor sitesvc.Actor, in Input) *mcp.CallToolResult {
	ref := site.Ref{
		Site: in.Site, Environment: cmp.Or(in.Environment, site.EnvDev), Path: strings.TrimLeft(in.Path, "/"),
		Rendered: in.Rendered != nil && *in.Rendered,
	}
	fields, err := t.runContent(ctx, actor, contentCall{in: in, ref: ref})
	if err != nil {
		return fail(err)
	}
	fields[keySite], fields[fieldEnv], fields[fieldPath] = ref.Site, ref.Environment, ref.Path
	if guide := shownGuide(ctx, t.Service, actor, ref.Site); guide != nil {
		fields[fieldGuide] = guide
	}
	res, _, _ := jsonResult(fields)
	return res
}

func (t *Tool) runContent(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	switch {
	case q.ref.Site == "":
		return nil, &sitesvc.RefusedError{Msg: "site is required: the site whose files to read or edit, by name or id"}
	case q.in.Command == CmdPatch:
		return t.patch(ctx, actor, q)
	case q.in.Command == CmdDiff:
		return t.diff(ctx, actor, q)
	case q.ref.IsFile():
		return t.onFile(ctx, actor, q)
	}
	return t.onTree(ctx, actor, q)
}

// onFile answers a read of one file, with the fields an asset answers with.
func (t *Tool) onFile(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	if err := oneFile(q.in); err != nil {
		return nil, err
	}
	file, err := t.Service.ReadFile(ctx, actor, q.ref)
	if err != nil {
		return nil, err
	}
	syntax := textpatch.SyntaxForContentType(file.ContentType)
	var fields map[string]any
	switch q.in.Command {
	case CmdOutline:
		fields = textpatch.OutlineFields(file.Body, syntax)
	case CmdStats:
		fields = textpatch.StatsFields(file.Body)
	case CmdLocate:
		fields, err = textpatch.LocateFields(file.Body, locateQuery(q.in), textpatch.Options{Syntax: syntax})
	default:
		fields, err = textpatch.ContentFields(file.Body, textpatch.ContentRequest{
			Syntax: syntax, Section: q.in.Section, Selector: q.in.Selector, Occurrence: q.in.Occurrence, LineStart: q.in.LineStart, LineEnd: q.in.LineEnd,
		})
	}
	if err != nil {
		return nil, err
	}
	fields[fieldRelease], fields[fieldType] = file.Release, file.ContentType
	return fields, nil
}

// oneFile refuses the arguments that read several files beside a path that names
// one.
func oneFile(in Input) error {
	switch {
	case in.PathPattern != "":
		return &sitesvc.RefusedError{Msg: patternNeedsFolder}
	case in.Offset != 0 || in.Release != 0 || in.Limit != 0 && in.Command != CmdLocate:
		return &sitesvc.RefusedError{Msg: "limit, offset and release page a folder or the whole site, and path names one file, read whole as the environment serves it: send the call again without them"}
	}
	return nil
}

func locateQuery(in Input) textpatch.LocateQuery {
	return textpatch.LocateQuery{
		Find: in.Find, Pattern: in.Pattern, Section: in.Section, Selector: in.Selector, Occurrence: in.Occurrence,
		ContextBytes: in.ContextBytes, ContextLines: in.ContextLines, Limit: in.Limit,
	}
}

// patternNeedsFolder refuses a pattern beside a path that names one file.
const patternNeedsFolder = "file_edits and path_pattern edit or read several files: leave path out for the whole site, or name a folder, its path ending in /"

// onTree answers a read of a whole tree or folder.
func (t *Tool) onTree(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	switch q.in.Command {
	case CmdLocate:
		found, err := t.Service.LocateTree(ctx, actor, q.ref, locateQuery(q.in), sitepatch.Page{Offset: q.in.Offset, Release: q.in.Release, PathPattern: q.in.PathPattern})
		if err != nil {
			return nil, err
		}
		fields := map[string]any{
			fieldRelease: found.Release, fieldFiles: found.Files, textpatch.FieldCount: found.Count,
			"files_scanned": found.FilesScanned, "files_skipped": found.FilesSkipped, textpatch.FieldTruncated: found.Truncated,
		}
		if q.in.Offset == 0 {
			fields["matching_files"], fields["matching_files_total"] = found.Matching, found.MatchingTotal
		}
		if found.NextOffset > 0 {
			fields["next_offset"] = found.NextOffset
			fields[fieldMessage] = fmt.Sprintf("More matches remain: call again with offset %d and release %d.", found.NextOffset, found.Release)
		}
		return fields, nil
	case CmdOutline:
		list, err := t.Service.Tree(ctx, actor, q.ref, q.in.Offset, q.in.Limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{fieldRelease: list.Release, fieldFiles: list.Files, fieldTotal: list.Total, textpatch.FieldTruncated: list.Truncated}, nil
	case CmdStats:
		list, err := t.Service.Tree(ctx, actor, q.ref, 0, 1)
		if err != nil {
			return nil, err
		}
		return map[string]any{fieldRelease: list.Release, fieldTotal: list.Total}, nil
	}
	return t.folder(ctx, actor, q)
}

// folder answers get_content of a folder or a whole site (#2963): each text
// file whole, from one release, as many as the caller's answer holds.
func (t *Tool) folder(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	in := q.in
	if in.Section != "" || in.Selector != "" || in.Occurrence != "" || in.LineStart != 0 || in.LineEnd != 0 {
		return nil, &sitesvc.RefusedError{Msg: "section, selector, occurrence, line_start and line_end read part of one file: name one with path"}
	}
	if err := sitepatch.CheckPattern(in.PathPattern); err != nil {
		return nil, err
	}
	open, err := t.Service.OpenFolder(ctx, actor, q.ref, in.Release)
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
		fieldRelease: open.Release, fieldFiles: got.Files, fieldTotal: got.Total,
		"skipped": got.Skipped, textpatch.FieldTruncated: got.More,
	}
	if got.More {
		fields["next_offset"] = got.Next
		fields[fieldMessage] = fmt.Sprintf("More files remain: call again with offset %d and release %d.", got.Next, open.Release)
	}
	return fields, nil
}

// patchNote is what a patch's release is said to be for: the caller's words, or
// how many edits it makes.
func patchNote(in Input) string {
	if in.Note != "" {
		return in.Note
	}
	n := len(in.Edits)
	for _, f := range in.FileEdits {
		n += len(f.Edits)
	}
	if n == 1 {
		return "1 edit via patch"
	}
	return fmt.Sprintf("%d edits via patch", n)
}

func (t *Tool) patch(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	summary := patchNote(q.in)
	if !q.ref.IsFile() || len(q.in.FileEdits) > 0 || q.in.PathPattern != "" {
		return t.patchFiles(ctx, actor, q, summary)
	}
	done, err := t.Service.PatchFile(ctx, actor, sitesvc.PatchRequest{
		Ref: q.ref, Base: q.in.BaseVersion, Edits: q.in.Edits, Summary: summary, DryRun: q.in.DryRun,
	})
	if err != nil {
		return nil, err
	}
	fields := textpatch.PatchFields(done.Result, q.in.Verbose)
	maps.Copy(fields, map[string]any{fieldRelease: done.Release, fieldType: done.ContentType, argNote: summary, "address": done.Address})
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
func (t *Tool) patchFiles(ctx context.Context, actor sitesvc.Actor, q contentCall, summary string) (map[string]any, error) {
	if q.ref.IsFile() {
		return nil, &sitesvc.RefusedError{Msg: patternNeedsFolder}
	}
	if q.ref.Rendered {
		return nil, &sitesvc.RefusedError{Msg: "patch edits the source, never what is rendered from it: send it without rendered"}
	}
	req := sitesvc.PatchRequest{Ref: q.ref, Base: q.in.BaseVersion, Summary: summary}
	tree, release, err := t.Service.OpenSource(ctx, actor, req)
	if err != nil {
		return nil, err
	}
	res, err := sitepatch.Apply(ctx, *tree, sitepatch.Request{
		Folder: q.ref.Path, Edits: q.in.Edits, PathPattern: q.in.PathPattern, Named: q.in.FileEdits,
		MaxBytes: int(t.Service.Config.Limits().MaxFileBytes),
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
	pub, err := t.Service.Publish(ctx, actor, sitesvc.PublishRequest{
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
		fieldRelease: pub.Release.Number, argNote: summary, "address": pub.Address,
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

func (t *Tool) diff(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	if q.ref.Rendered {
		return t.pageDiff(ctx, actor, q)
	}
	got, err := t.Service.Diff(ctx, actor, q.ref, q.in.FromVersion, q.in.ToVersion)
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
func (t *Tool) pageDiff(ctx context.Context, actor sitesvc.Actor, q contentCall) (map[string]any, error) {
	if !q.ref.IsFile() {
		return nil, &sitesvc.RefusedError{Msg: "diff with rendered is of one page: name it with path. compare lists every page that changed"}
	}
	from, to := sitecompare.Side{Site: q.ref.Site, Release: q.in.FromVersion}, sitecompare.Side{Site: q.ref.Site, Release: q.in.ToVersion}
	if to.Release == 0 {
		to.Environment = q.ref.Environment
	}
	got, err := t.Compare.Page(ctx, actor, from, to, q.ref.Path)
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
	props[argPathPattern] = map[string]any{keyType: typString, keyDesc: "compare, get_content, locate, patch: only the paths this matches: *.html is every HTML file in any folder, blog/**/*.md every Markdown file under blog. " +
		"compare's counts stay the whole site's. Not with a path that names one file. In a patch, a file no edit matches is left as it is, and an edit that matches no file refuses the call."}
	props["change"] = map[string]any{keyType: typString, keyEnum: sitecompare.Changes, keyDesc: "compare: only the paths of this group; every group without it."}
}

// The arguments named in more than one place.
const (
	argBaseVersion = "base_version"
	argDryRun      = "dry_run"
	argFileEdits   = "file_edits"
	argFromVersion = "from_version"
	argLimit       = "limit"
	argNote        = "note"
	argOffset      = "offset"
	argPathPattern = "path_pattern"
	argRendered    = "rendered"
	argToVersion   = "to_version"
	argVerbose     = "verbose"
)

// contentSchema adds the shared editing grammar, whose versions are releases
// here, and the files a patch names.
func contentSchema(props map[string]any) {
	for name, prop := range textpatch.PropertiesMap() {
		if props[name] == nil {
			props[name] = prop
		}
	}
	version := func(name, desc string) { props[name] = map[string]any{keyType: typInteger, keyDesc: desc} }
	version(argBaseVersion, "patch: the release the edits were composed against; when dev serves another by now, nothing is written (PATCH_STALE_BASE).")
	version(argFromVersion, "diff: the earlier release (the one before to_version when left out).")
	version(argToVersion, "diff: the later release (what environment serves when left out).")
	props[argFileEdits] = map[string]any{
		keyType: typArray, "minItems": 1, "maxItems": sitepatch.MaxFiles,
		keyDesc: "patch: several files in one release, each with its own edits, in place of edits. Either every edit of every file resolves or nothing is written.",
		keyItems: map[string]any{
			keyType: typObject, keyExtra: false, keyReq: []string{fieldPath},
			keyProps: map[string]any{
				fieldPath:            map[string]any{keyType: typString, keyDesc: "The file's path from the site's root."},
				textpatch.FieldEdits: map[string]any{keyType: typArray, keyDesc: "The file's edits, each written as an entry of edits is.", keyItems: map[string]any{keyType: typObject}},
				"create":             map[string]any{keyType: typBool, keyDesc: "Add this path as a new file with content, in place of edits. A path the site holds is refused."},
				fieldContent:         map[string]any{keyType: typString, keyDesc: "The whole content of a file create adds."},
			},
		},
	}
}

// contentRefusal is why a content command cannot be answered as raw sent it:
// it names an argument the command does not read.
func contentRefusal(command string, raw json.RawMessage) string {
	props, _ := schema()[keyProps].(map[string]any)
	reads := slices.Concat(contentCommon, contentReads[command])
	return cmdargs.Only(command, reads, slices.Collect(maps.Keys(props)), raw)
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
