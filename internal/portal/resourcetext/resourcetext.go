// Package resourcetext is manage_resource's actions on the text of a file in the
// resource library (#3088, #3692): patch, locate, get_content, outline, stats and
// diff on a file named by its mcp:resource:<id> reference or its mcp://
// address. A read needs the right to read the file, a patch the right to
// replace its content (resource.CanModifyResource, the rule replace_content
// writes under), and the patched text is recorded by the tool's own
// replace_content write, which Service.Revise is.
package resourcetext

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The actions a resource takes here.
const (
	ActionPatch      = "patch"
	ActionDiff       = "diff"
	ActionGetContent = "get_content"
	ActionLocate     = "locate"
	ActionOutline    = "outline"
	ActionStats      = "stats"
)

const (
	fieldVersion = "version"
	fieldMessage = "message"
)

// reads is what each action takes beside the action and the reference.
var reads = map[string][]string{
	ActionOutline: nil,
	ActionStats:   nil,
	ActionLocate:  {"find", "pattern", "section", "selector", "occurrence", "context_bytes", "context_lines", "limit"},
	ActionGetContent: {
		"section", "selector", "occurrence", "line_start", "line_end",
	},
	ActionDiff:  {"from_version", "to_version"},
	ActionPatch: {textpatch.FieldEdits, "base_version", "dry_run", "verbose", "change_summary"},
}

// Is reports whether action is one on the text of a file.
func Is(action string) bool { _, ok := reads[action]; return ok }

// Reads is every argument action takes.
func Reads(action string) []string { return append([]string{"action", "reference"}, reads[action]...) }

// Texts reads a managed resource's text (scriptsrc.Reader): the version its
// current content was recorded as, and one version's bytes as UTF-8 text of at
// most limit bytes.
type Texts interface {
	Head(ctx context.Context, res *resource.Resource) (int, error)
	Text(ctx context.Context, res *resource.Resource, version int, limit int64) (string, error)
}

// Request is the arguments a content action reads.
type Request struct {
	Action, Reference string
	Edits             []textpatch.Edit
	BaseVersion       int
	DryRun, Verbose   bool
	// ChangeSummary is the summary the version is recorded with.
	ChangeSummary                           string
	Find, Pattern, Section, Selector        string
	Occurrence                              string
	LineStart, LineEnd, ContextBytes, Limit int
	ContextLines                            *int
	FromVersion, ToVersion                  int
}

// Revision is what recording a patch came to: the version, what the tables
// over the file did, and the sentences the write adds (a site serving the
// folder), already joined.
type Revision struct {
	Version      int
	TableChanges []string
	Note         string
}

// Service answers the content actions.
type Service struct {
	Lookup resourcebatch.Lookup
	Texts  Texts
	// Limit is the most bytes a file is read and patched as text.
	Limit int64
	// Options are the patch options for a file of a syntax.
	Options func(textpatch.Syntax) textpatch.Options
	// Revise records body as the file's next version, as replace_content does.
	Revise func(ctx context.Context, res *resource.Resource, body, summary string) (Revision, *mcp.CallToolResult)
}

// Handle answers one content action on the file req.Reference names.
func (s Service) Handle(ctx context.Context, claims resource.Claims, req Request) *mcp.CallToolResult {
	switch req.Action {
	case ActionPatch:
		return s.patch(ctx, claims, req)
	case ActionDiff:
		return s.diff(ctx, claims, req)
	case ActionGetContent, ActionLocate, ActionOutline, ActionStats:
		return s.read(ctx, claims, req)
	}
	return toolkit.ErrorResult(fmt.Sprintf("%q is not an action on a file's text", req.Action))
}

// text is a file the caller may read, its current version and its text.
type text struct {
	res     *resource.Resource
	version int
	body    string
}

// load resolves the file ref names, as the caller may read it, and reads its
// current text. A file that is not text is refused with the reason; a file
// the caller cannot read reads as one that is not there.
func (s Service) load(ctx context.Context, claims resource.Claims, ref string) (*text, *mcp.CallToolResult) {
	res, reason := s.Lookup.Find(ctx, claims, resourcebatch.Target{Reference: strings.TrimSpace(ref)})
	if res == nil {
		return nil, middleware.NotFoundResult(reason, "Call manage_resource action=list or search to find the file's reference.")
	}
	version, err := s.Texts.Head(ctx, res)
	if err != nil {
		return nil, toolkit.ErrorResult(err.Error())
	}
	body, err := s.Texts.Text(ctx, res, 0, s.Limit)
	if err != nil {
		return nil, notText(res, err.Error())
	}
	if strings.ContainsRune(body, 0) {
		return nil, notText(res, fmt.Sprintf("file %s holds NUL bytes, so it is not text", res.URI))
	}
	return &text{res: res, version: version, body: body}, nil
}

// notText refuses a content action on a file it cannot read as text.
func notText(res *resource.Resource, reason string) *mcp.CallToolResult {
	return middleware.BuildErrorResult(middleware.ClientInputError(textpatch.CodeNotText, reason,
		fmt.Sprintf("These actions read UTF-8 text of at most the content size limit; %s is stored as %s. "+
			"Download it with manage_resource action=download_link instead.", res.Filename, res.MIMEType)))
}

// identity is the file half of every answer.
func identity(res *resource.Resource, version int) map[string]any {
	return map[string]any{
		"resource_id":  res.ID,
		"reference":    refscheme.Resource + res.ID,
		"uri":          res.URI,
		fieldVersion:   version,
		"content_type": res.MIMEType,
	}
}

// read answers get_content, locate, outline and stats on the current text.
func (s Service) read(ctx context.Context, claims resource.Claims, req Request) *mcp.CallToolResult {
	t, errResult := s.load(ctx, claims, req.Reference)
	if errResult != nil {
		return errResult
	}
	syntax := textpatch.SyntaxForContentType(t.res.MIMEType)
	var (
		fields map[string]any
		err    error
	)
	switch req.Action {
	case ActionOutline:
		fields = textpatch.OutlineFields(t.body, syntax)
	case ActionStats:
		fields = textpatch.StatsFields(t.body)
	case ActionGetContent:
		fields, err = textpatch.ContentFields(t.body, textpatch.ContentRequest{
			Syntax: syntax, Section: req.Section, Selector: req.Selector, Occurrence: req.Occurrence,
			LineStart: req.LineStart, LineEnd: req.LineEnd,
		})
	default:
		fields, err = textpatch.LocateFields(t.body, textpatch.LocateQuery{
			Find: req.Find, Pattern: req.Pattern, Section: req.Section, Selector: req.Selector,
			Occurrence: req.Occurrence, ContextBytes: req.ContextBytes, ContextLines: req.ContextLines, Limit: req.Limit,
		}, s.Options(syntax))
	}
	if err != nil {
		return patchmcp.ErrorResult(err)
	}
	maps.Copy(fields, identity(t.res, t.version))
	return jsonResult(fields)
}

// patch applies anchored edits to the file's text and records the result as
// its next version.
func (s Service) patch(ctx context.Context, claims resource.Claims, req Request) *mcp.CallToolResult {
	t, errResult := s.load(ctx, claims, req.Reference)
	if errResult != nil {
		return errResult
	}
	if !resource.CanModifyResource(claims, t.res) {
		return middleware.UnauthorizedResult("you can read this file but not change it, so it cannot be patched",
			"Ask for write access to its folder, or copy it with action=copy and patch the copy.")
	}
	if req.BaseVersion > 0 && req.BaseVersion != t.version {
		return patchmcp.ErrorResult(textpatch.StaleBaseError(req.BaseVersion, t.version))
	}
	applied, err := textpatch.Apply(t.body, req.Edits, s.Options(textpatch.SyntaxForContentType(t.res.MIMEType)))
	if err != nil {
		return patchmcp.ErrorResult(err)
	}
	fields := textpatch.PatchFields(applied, req.Verbose)
	maps.Copy(fields, identity(t.res, t.version))
	fields["change_summary"] = req.ChangeSummary
	if req.DryRun {
		fields["dry_run"] = true
		fields[fieldMessage] = "Dry run: no version was created."
		return jsonResult(fields)
	}
	rev, errResult := s.Revise(ctx, t.res, applied.Body, req.ChangeSummary)
	if errResult != nil {
		return errResult
	}
	msg := fmt.Sprintf("Patched; recorded as version %d, restorable from the file's version history. "+
		"The id, uri and filename are unchanged.", rev.Version)
	if len(rev.TableChanges) > 0 {
		msg += " " + strings.Join(rev.TableChanges, " ")
		fields["table_changes"] = rev.TableChanges
	}
	fields[fieldVersion] = rev.Version
	fields[fieldMessage] = msg + rev.Note
	return jsonResult(fields)
}

// diff compares two recorded versions of the file. from_version defaults to
// the one before to_version, and to_version to the current one.
func (s Service) diff(ctx context.Context, claims resource.Claims, req Request) *mcp.CallToolResult {
	t, errResult := s.load(ctx, claims, req.Reference)
	if errResult != nil {
		return errResult
	}
	to := req.ToVersion
	if to <= 0 {
		to = t.version
	}
	from := req.FromVersion
	if from <= 0 {
		from = to - 1
	}
	if from < 1 || to > t.version {
		return middleware.BuildErrorResult(middleware.ClientInputError(middleware.CodeMissingParameter,
			fmt.Sprintf("there is no version %d and %d of this file to compare: it has versions 1 to %d", from, to, t.version),
			"Name two versions the file's version history lists."))
	}
	bodies := [2]string{}
	for i, v := range []int{from, to} {
		body, err := s.Texts.Text(ctx, t.res, v, s.Limit)
		if err != nil {
			return notText(t.res, err.Error())
		}
		bodies[i] = body
	}
	fields := identity(t.res, t.version)
	fields["from_version"], fields["to_version"] = from, to
	fields[textpatch.FieldDiff] = textpatch.UnifiedDiffLabeled(bodies[0], bodies[1], fmt.Sprintf("v%d", from), fmt.Sprintf("v%d", to), 0)
	return jsonResult(fields)
}

// jsonResult is an answer as the tool hands it.
func jsonResult(fields map[string]any) *mcp.CallToolResult {
	res, _, err := toolkit.JSONResultTyped(fields)
	if err != nil {
		return toolkit.ErrorResult(err.Error())
	}
	return res
}
