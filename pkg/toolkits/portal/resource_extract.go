package portal

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/portal/extractanswer"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ResourceExtractor writes the members of an archive stored as a managed
// resource out as managed resources of their own (#1879).
//
// The acting caller is the claims this toolkit derives from the call, as on
// ResourceWriter. A failure part way through returns what was written before it
// alongside the error, so the result never leaves a written file unreported.
type ResourceExtractor interface {
	ExtractArchive(
		ctx context.Context, req ArchiveExtraction, claims resource.Claims,
	) (*ExtractedArchive, error)
	// MeasureArchive reads how many members an extraction would write and
	// their size, before anything is written, refusing what the extraction
	// would refuse (#3141).
	MeasureArchive(ctx context.Context, req ArchiveExtraction, claims resource.Claims) (ArchiveMeasure, error)
}

// ArchiveMeasure is how large an extraction would be (#3141).
type ArchiveMeasure = extractanswer.Measure

// ArchiveExtraction is what manage_resource extract asks of the extractor.
type ArchiveExtraction = extractanswer.Request

// ExtractedMember is one member written: its name in the archive, and the
// resource it landed as.
type ExtractedMember = extractanswer.Member

// ExtractedArchive is what an extraction wrote. On a failure part way through,
// Members are the ones written before it.
type ExtractedArchive = extractanswer.Archive

// extractOutput is what an extraction reports.
type extractOutput = extractanswer.Output

// SetResourceExtractor binds the extractor behind manage_resource extract.
// Without it the action reports that the deployment cannot extract archives.
func (t *Toolkit) SetResourceExtractor(x ResourceExtractor) {
	t.resourceExtractor = x
}

// resourceExtractUnavailable is what extract answers on a deployment whose
// resource library cannot read part of a stored file.
const resourceExtractUnavailable = "This deployment cannot extract archives: it needs a managed-resource " +
	"library whose storage can be read by range. Nothing was written."

// handleExtractResource writes an archive's members, or a bucket prefix's
// objects, out as managed resources, or reads a background extract's job.
func (t *Toolkit) handleExtractResource(
	ctx context.Context, input manageResourceInput,
) (*mcp.CallToolResult, any, error) {
	if job := strings.TrimSpace(input.Job); job != "" {
		return extractanswer.ReadJob(ctx, exportasync.RunnerOf(t.background), ManageResourceToolName, job), nil, nil
	}
	if input.FromBucket != nil {
		return t.handleExtractPrefix(ctx, input)
	}
	if t.resourceExtractor == nil {
		return toolkit.ErrorResult(resourceExtractUnavailable), nil, nil
	}
	req, err := extractionOf(input)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	claims := t.fileClaims(ctx)
	x := extractanswer.Call{Archive: strings.TrimSpace(input.Reference), Folder: strings.TrimSpace(input.Path)}
	return t.extractOrStart(ctx, input, x, func() (ArchiveMeasure, error) {
		return t.resourceExtractor.MeasureArchive(ctx, req, claims)
	}, func(ctx context.Context, x extractanswer.Call) *mcp.CallToolResult {
		out, err := t.resourceExtractor.ExtractArchive(ctx, req, claims)
		return extractanswer.Answer(ctx, x, out, err)
	}), nil, nil
}

// extractOrStart runs an extract (#3141): summarized for a model client
// unless summary says otherwise, and past the background sizes a job.
func (t *Toolkit) extractOrStart(ctx context.Context, input manageResourceInput, x extractanswer.Call,
	measure func() (ArchiveMeasure, error), run func(context.Context, extractanswer.Call) *mcp.CallToolResult,
) *mcp.CallToolResult {
	model := mcpcontext.ResultBudget(ctx) > 0
	x.Summary, x.Tool, x.Lander = model, ManageResourceToolName, t.exportLander
	if input.Summary != nil {
		x.Summary, x.Asked = *input.Summary, *input.Summary
	}
	var runner exportasync.Runner
	if model {
		runner = exportasync.RunnerOf(t.background)
	}
	return extractanswer.Extract(ctx, runner, x, measure, run)
}

// extractionOf validates the arguments an extract needs and builds the request.
func extractionOf(input manageResourceInput) (ArchiveExtraction, error) {
	if strings.TrimSpace(input.Reference) == "" {
		return ArchiveExtraction{}, errors.New("reference is required for extract: pass the " +
			"mcp:resource:<id> reference of the archive, as a create, an export with a resource destination, " +
			"or a search hit reported it")
	}
	id, err := parseResourceReference(input.Reference)
	if err != nil {
		return ArchiveExtraction{}, err
	}
	if strings.TrimSpace(input.Path) == "" {
		return ArchiveExtraction{}, errors.New("path is required for extract: it is the folder the " +
			"members are filed under, for example pipelines/feed/staging, or \"/\" for the top level of the library; " +
			"a member's own folders are created beneath it")
	}
	if err := validateIfExists(input.IfExists); err != nil {
		return ArchiveExtraction{}, err
	}
	if err := validateIndex(input.Index); err != nil {
		return ArchiveExtraction{}, err
	}
	return ArchiveExtraction{
		ArchiveID: id,
		Scope:     input.Scope, ScopeID: input.ScopeID, Path: input.Path,
		Members:       input.Members,
		Filename:      input.Filename,
		Replace:       replaceIfExists(input.IfExists),
		Description:   input.Description,
		Tags:          normalizeTags(input.Tags),
		ChangeSummary: input.ChangeSummary,
		Index:         input.Index,
		Types:         input.ContentTypesByExtension,
	}, nil
}
