package apigateway //nolint:revive // adapter types for cross-package wiring

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apischema"
	"github.com/txn2/mcp-data-platform/internal/bodyselect"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/calltransform"
	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/exportstream"
	"github.com/txn2/mcp-data-platform/internal/exporttrunc"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pagewalk"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/timeoutcap"
	"github.com/txn2/mcp-data-platform/internal/upstreamretry"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// exportToolName is the MCP tool name. The trino_export pattern
// established the *_export naming for tools whose purpose is "run
// something that produces a potentially-huge result, write it to a
// portal asset, return asset metadata not data". api_export does
// the same for upstream HTTP API responses.
const exportToolName = "api_export"

// defaultExportMaxBytes caps how much of an upstream response will
// be written to a portal asset when the operator has not configured
// a per-platform limit. 100 MiB matches trino_export's default and
// is generous enough for typical CRM / analytics pulls without
// inviting accidental DoS via a misconfigured upstream.
const defaultExportMaxBytes = int64(100 * 1024 * 1024)

// defaultExportTimeout / defaultMaxExportTimeout cap how long a
// single api_export call can run. The default is generous for
// large paginated pulls; the max prevents an operator-supplied
// timeout from holding the request handler indefinitely.
const (
	defaultExportTimeout    = 5 * time.Minute
	defaultMaxExportTimeout = 30 * time.Minute
)

// ExportAssetStore is the subset of portal.AssetStore needed by
// api_export. Defined locally to avoid an import cycle (portal →
// registry → apigateway). Mirrors trinokit.ExportAssetStore.
type ExportAssetStore interface {
	InsertExportAsset(ctx context.Context, asset ExportAsset) error
	GetByIdempotencyKey(ctx context.Context, ownerID, key string) (*ExportAssetRef, error)
}

// ExportVersionStore is the subset of portal.VersionStore needed
// by api_export.
type ExportVersionStore interface {
	CreateExportVersion(ctx context.Context, version ExportVersion) (int, error)
}

// ExportS3Client is the subset of portal.S3Client needed by
// api_export. It streams the upstream response straight to S3 without
// buffering the full body in heap (issue #537), so a large export no
// longer holds the whole payload in memory or competes for the global
// in-flight budget. The platform adapter implements it via the mcp-s3
// client's PutObjectStream.
type ExportS3Client interface {
	// PutObjectStream uploads body to bucket/key without buffering the
	// whole payload, returning the bytes written. The caller bounds the
	// size by wrapping body in a reader that errors past the cap; the
	// transfer manager aborts the incomplete multipart upload on that
	// read error, so no partial object or orphaned parts remain.
	PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (size int64, err error)
	// DeleteObject removes an uploaded export no row came to name (#1903).
	DeleteObject(ctx context.Context, bucket, key string) error
}

// ExportShareCreator creates public share links for exported
// assets. nil disables public-link creation.
type ExportShareCreator interface {
	CreatePublicShare(ctx context.Context, assetID, createdBy string) (shareURL string, err error)
}

// ExportAsset is the row inserted into portal_assets when an
// api_export call succeeds. Field shape mirrors trinokit.ExportAsset
// so the platform-side adapter can reuse its conversion logic.
type ExportAsset struct {
	ID             string
	OwnerID        string
	OwnerEmail     string
	Name           string
	Description    string
	ContentType    string
	S3Bucket       string
	S3Key          string
	SizeBytes      int64
	Tags           []string
	Provenance     ExportProvenance
	SessionID      string
	IdempotencyKey string
}

// ExportProvenance captures the chain of tool calls that produced
// an asset so portal viewers can render "exported via api_export
// from <connection> <method> <path>".
type ExportProvenance struct {
	ToolCalls []ExportProvenanceCall
	SessionID string
	UserID    string
	// DeclaredContentType is the upstream's Content-Type header, carried only
	// when detection stored the asset under a different type.
	DeclaredContentType string
}

// ExportProvenanceCall is one step in the provenance chain.
type ExportProvenanceCall struct {
	ToolName   string
	Timestamp  string
	Parameters map[string]any
}

// ExportAssetRef is returned by idempotency-key lookup. We only
// need the id + size for the response — the model doesn't see the
// existing asset's full row.
type ExportAssetRef struct {
	ID        string
	SizeBytes int64
	// Metadata records whether the export that wrote the asset was cut
	// (#2057).
	Metadata map[string]any
}

// ExportVersion is the row inserted into portal_asset_versions.
type ExportVersion struct {
	ID            string
	AssetID       string
	S3Key         string
	S3Bucket      string
	ContentType   string
	SizeBytes     int64
	CreatedBy     string
	ChangeSummary string
	// Metadata records a cut export on the version, and through it on the
	// asset (#2057). Nil for a complete one.
	Metadata map[string]any
}

// ExportConfig holds platform-level limits for api_export. MaxBytes
// caps any single export's size (above which the call returns an
// error rather than a truncated asset — partial-data assets would
// be misleading). DefaultTimeout / MaxTimeout bound how long a
// single call may run.
type ExportConfig struct {
	MaxBytes       int64
	DefaultTimeout time.Duration
	MaxTimeout     time.Duration
}

// applyExportDefaults fills zero values with defaults.
func applyExportDefaults(cfg ExportConfig) ExportConfig {
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = defaultExportMaxBytes
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultExportTimeout
	}
	if cfg.MaxTimeout <= 0 {
		cfg.MaxTimeout = defaultMaxExportTimeout
	}
	return cfg
}

// ExportUserContext holds user identity extracted from the request
// context. Populated by the GetUserContext callback provided in
// ExportDeps so the toolkit doesn't import middleware directly.
type ExportUserContext struct {
	UserID    string
	UserEmail string
	SessionID string
	// RunOutputKey, set when a managed-script run made the call, turns the
	// export's name into the script's output identity, so a named export
	// inside a run writes the next version of one asset (#1854). Nil
	// otherwise.
	RunOutputKey func(name string) string
}

// ExportDeps holds platform-side dependencies injected into the
// api gateway toolkit. All types are defined locally to avoid
// import cycles. Mirrors trinokit.ExportDeps so the platform-side
// wiring can stay symmetric.
type ExportDeps struct {
	AssetStore   ExportAssetStore
	VersionStore ExportVersionStore
	S3Client     ExportS3Client
	ShareCreator ExportShareCreator
	// ResourceLander lands a response in a managed resource by path instead of
	// in a new asset (#1663). nil leaves the asset destination the only one,
	// which is what a deployment with no managed-resource library has.
	ResourceLander toolkit.ResourceLander
	S3Bucket       string
	S3Prefix       string
	BaseURL        string
	Config         ExportConfig
	GetUserContext func(ctx context.Context) *ExportUserContext
	// Background is the runner a long export runs in the background through
	// (#2212), read when a call asks for it. Nil, or a nil answer, runs every
	// export inline.
	Background func() exportasync.Runner
}

// SetExportDeps wires platform-side dependencies for api_export.
// Calling with nil-AssetStore deps is treated as "export disabled":
// registerExportTool checks t.exportDeps and skips registration so
// the model doesn't see a tool that would always fail.
func (t *Toolkit) SetExportDeps(deps ExportDeps) {
	deps.Config = applyExportDefaults(deps.Config)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.exportDeps = &deps
}

// exportInput is the parsed input for api_export. Fields parallel
// the api_invoke_endpoint input plus the portal-asset metadata
// fields trino_export takes (name, description, tags,
// idempotency_key, create_public_link).
type exportInput struct {
	Connection       string            `json:"connection"`
	Method           string            `json:"method,omitempty"`
	Path             string            `json:"path,omitempty"`
	OperationID      string            `json:"operation_id,omitempty"`
	Spec             string            `json:"spec,omitempty"`
	PathParams       map[string]string `json:"path_params,omitempty"`
	Host             string            `json:"host,omitempty"`
	Query            map[string]any    `json:"query_params"`
	Headers          map[string]string `json:"headers"`
	Body             any               `json:"body"`
	BodyRef          string            `json:"body_ref,omitempty"`
	TimeoutSeconds   int               `json:"timeout_seconds"`
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	Tags             []string          `json:"tags"`
	IdempotencyKey   string            `json:"idempotency_key"`
	CreatePublicLink bool              `json:"create_public_link"`
	// Async runs the export in the background (#2212). Nil runs a page walk
	// from a model client in the background and anything else inline.
	Async *bool `json:"async,omitempty"`
	// Paginate, when set, makes the export a page walk (issue #1535): the
	// merged array is streamed into the one asset as pages arrive.
	Paginate *PaginateInput `json:"paginate,omitempty"`
	// Select, when set, is the JMESPath expression whose result is written in
	// place of the response, or of each page's items (#3014).
	Select string `json:"select,omitempty"`
	// Resource, when set, lands the response in the managed resource at that
	// path instead of in a new portal asset (#1663).
	Resource *toolkit.ResourceDestination `json:"resource,omitempty"`
	// Options decide what a walk stopped at its page bound, or an unexpected
	// item count, does (#2057).
	exporttrunc.Options
	// withheld is set for a call whose arguments are not kept (#3183): what
	// the export stores, and every sentence it answers with, name the
	// operation in place of the path.
	withheld *callargs.Call
	// rawQuery and ruled are InvokeInput's, set with Path once the call is
	// addressed.
	rawQuery, ruled string
}

// exportOutput is the response returned to the model. Mirrors
// trino_export's output: asset metadata, no body bytes.
type exportOutput struct {
	AssetID string `json:"asset_id,omitempty"`
	// AssetVersion is the version this export wrote: 1 for a new asset, the
	// next one for a named export a script run repeats (#1854).
	AssetVersion int    `json:"asset_version,omitempty"`
	PortalURL    string `json:"portal_url,omitempty"`
	ShareURL     string `json:"share_url,omitempty"`
	ContentType  string `json:"content_type,omitempty"`
	Status       int    `json:"upstream_status"`
	SizeBytes    int64  `json:"size_bytes"`
	// SelectNote names each field select read from the response's objects
	// that none of them has, with the closest key they do have (#3090).
	SelectNote string `json:"select_note,omitempty"`
	// Resource is where a resource destination landed the response (#1663):
	// the reference and uri to hand to the next call, the version written, and
	// what the write did to the tables registered over the file. Set instead of
	// asset_id, never beside it.
	Resource *toolkit.ResourceLanding `json:"resource,omitempty"`
	// ResourceUnchanged, UpstreamHeaders and the advice are set instead of
	// Resource when the upstream did not answer a resource export
	// successfully: nothing landed, and this is what it said (#1859).
	ResourceUnchanged bool                `json:"resource_unchanged,omitempty"`
	UpstreamHeaders   map[string][]string `json:"upstream_headers,omitempty"`
	upstreamretry.Advice
	// TimeoutCap reports a timeout_seconds longer than the deployment's
	// export max_timeout, and the timeout applied in its place (#2210).
	timeoutcap.Cap
	Message string `json:"message"`
	// FilesSent is each stored file the call sent, and its version (#3201).
	FilesSent []requestbody.Sent `json:"files_sent,omitempty"`
	// WalkStats is set on a page walk; nil on a single-page export.
	*WalkStats
	// Report says whether the walk's page bound cut it and whose bound it was
	// (#2057). Set on a page walk, and on an idempotency hit for an asset a
	// cut walk wrote; nil otherwise, since one response has no bound to cut.
	*exporttrunc.Report
}

// registerExportTool registers api_export on the MCP server. No-op
// when ExportDeps were never wired (admin or single-replica
// deployment without portal asset store).
func (t *Toolkit) registerExportTool(s *mcp.Server) {
	t.mu.RLock()
	deps := t.exportDeps
	t.mu.RUnlock()
	if deps == nil {
		return
	}
	toolkit.AddTool(s, &mcp.Tool{
		Name:  exportToolName,
		Title: "Export API Endpoint Response",
		Description: "Invoke an upstream API endpoint and stream the response into a portal asset INSTEAD of returning it through the model context. " +
			"Use this when api_invoke_endpoint reports body_truncated, when you expect a response too large to be useful through the model, or when you want to hand off the data to trino_query / s3_object / a portal share. " +
			"Address the operation either by operation_id (with any path template values in path_params) or by method+path directly, exactly like api_invoke_endpoint; supply one form, not both. " +
			"Pass `paginate` to walk every page of a paginated collection in this one call: the merged array is streamed into the asset as pages arrive, and the result reports pages_fetched, items_merged, and stopped_by. " +
			"Pass `select`, a JMESPath expression, to write only the fields you need, as JSON. " +
			"Pass `resource` to land the response in a MANAGED RESOURCE at a path instead of a new asset: the same path next time is the NEXT VERSION of that one file, keeping its id, its mcp:// URI, the assets that reference it and the tables registered over it. That is the destination for a recurring pull of one source. " +
			toolkit.ResourceLandingResultSentence + " " +
			"NAMING: keep `name` short and portable, ASCII letters / digits / spaces / hyphens / dots only. " +
			"The name doubles as the download filename.",
		InputSchema: apischema.Export,
		// An export lands a new asset, or the next version of a managed
		// resource with the earlier versions kept, so it only adds.
		Annotations: toolkit.WriteAnnotations(false),
	}, t.handleExport)
}

// handleExport is the MCP handler for api_export. The flow:
//  1. Validate input + resolve connection (auth, route policy,
//     same gates as api_invoke_endpoint).
//  2. Resolve user context — required for OwnerID/OwnerEmail on
//     the asset row.
//  3. Idempotency check — if (user, key) matches an existing
//     asset, return its metadata without re-running the upstream.
//  4. Build + send the upstream request, capped at deps.Config.MaxBytes.
//  5. Reject the call (no partial asset) if the response exceeds
//     the cap — partial data in a portal asset would be misleading.
//  6. PutObject to S3, insert asset row, insert version row,
//     optionally create a public share.
//  7. Return asset metadata.
func (t *Toolkit) handleExport(ctx context.Context, req *mcp.CallToolRequest, in exportInput) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	deps := t.exportDeps
	policy := t.routePolicy
	t.mu.RUnlock()
	if deps == nil {
		return toolkit.ErrorResult("api_export is not configured (portal asset store unavailable)"), nil, nil
	}
	if in.Connection == "" {
		return toolkit.ErrorResult("connection is required"), nil, nil
	}
	ctx = t.withSecrets(ctx, in.Connection)
	c, connOK := t.serving(ctx, in.Connection)
	if !connOK {
		return toolkit.ErrorResult(fmt.Sprintf("connection %q not found (use list_connections to discover api connections)", in.Connection)), nil, nil
	}
	if err := in.check(); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	runner := exportasync.RunnerOf(deps.Background)
	read, prior, handled := exportasync.Resume(ctx, runner, exportToolName, in.IdempotencyKey, exportasync.HowToReadAgain(exportToolName, in.IdempotencyKey))
	if handled {
		return read, nil, nil
	}
	if denial := checkResourceDestination(ctx, deps, in); denial != nil {
		return denial, nil, nil
	}
	uc := resolveExportUser(ctx, deps)
	if uc == nil {
		return toolkit.ErrorResult("authentication required for api_export"), nil, nil
	}

	args := runExportArgs{
		deps: deps, cfg: c.cfg, auth: c.auth, client: c.client, specs: c.specs,
		webdavRoutes: c.webdavRoutes(), uc: uc, meta: callMeta(req),
	}
	return t.exportOn(ctx, c, in, args, exportRun{policy: policy, runner: runner, prior: prior})
}

// check refuses an export whose own arguments do not make one.
func (in exportInput) check() error {
	if in.Name == "" {
		return errors.New("name is required (the asset's download filename, or the display name of the managed resource a 'resource' destination lands in)")
	}
	return in.ValidateWalk(in.Paginate != nil)
}

// exportRun is how an accepted export is run: the policy its routes are read
// against, and the runner that takes one asked for in the background, after the
// prior run of the same key.
type exportRun struct {
	policy RoutePolicy
	runner exportasync.Runner
	prior  *exportasync.Run
}

// exportOn addresses an accepted export on its connection, holds it to the
// route policy, and runs it.
func (t *Toolkit) exportOn(ctx context.Context, c *conn, in exportInput, args runExportArgs, run exportRun) (*mcp.CallToolResult, any, error) {
	// api_export takes the operation_id shortcut api_invoke_endpoint does
	// (issue #1046).
	at := InvokeInput{Method: in.Method, Path: in.Path, OperationID: in.OperationID, Spec: in.Spec, PathParams: in.PathParams, Host: in.Host}
	if err := c.address(&at); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	in.Method, in.Path, in.Host, in.withheld = at.Method, at.Path, at.Host, callargs.From(ctx)
	in.rawQuery, in.ruled = at.rawQuery, at.ruled
	ctx = withOperation(ctx, c, at, in.OperationID)

	// Honor the same route policy that api_invoke_endpoint does so
	// a persona scoped to GET /v1/users cannot export from
	// DELETE /v1/users/{id}.
	if denial := exportDenial(ctx, run.policy, c, in); denial != nil {
		return denial, nil, nil
	}

	if existing := checkExportIdempotency(ctx, args.deps, args.uc, in); existing != nil {
		return toolkit.JSONResult(existing), existing, nil
	}

	selector, selErr := compileSelect(ctx, exportInvokeInput(in))
	if selErr != nil {
		return toolkit.ErrorResult(selErr.Error()), nil, nil
	}

	args.selector, args.in = selector, in
	t.mu.RLock()
	args.budget = t.memBudget
	t.mu.RUnlock()
	if in.Paginate != nil {
		args.authorizeOn = func(ctx context.Context) func(InvokeInput) error { return pageAuthorizer(ctx, run.policy, c) }
	}
	if exportasync.Wanted(run.runner, in.Async, in.Paginate != nil, mcpcontext.ResultBudget(ctx) > 0) {
		return t.exportInBackground(ctx, run.runner, args, run.prior), nil, nil
	}
	res, out := t.exportNow(ctx, args)
	return res, out, nil
}

// exportDenial is the refusal of a method the gateway does not send or a route
// the persona may not call, or nil.
func exportDenial(ctx context.Context, policy RoutePolicy, c *conn, in exportInput) *mcp.CallToolResult {
	if _, err := validateMethod(in.Method); err != nil {
		return toolkit.ErrorResult(err.Error())
	}
	asked := exportInvokeInput(in)
	return checkRoutePolicy(ctx, policy, asked, routeTemplateFor(policy, c, asked))
}

// exportNow runs one export to its end and answers with it. The stored files
// it sends are opened here, on the context the export runs on.
func (t *Toolkit) exportNow(ctx context.Context, args runExportArgs) (result *mcp.CallToolResult, out any) {
	ctx, done := requestbody.With(ctx, t.storedFiles(), args.meta)
	defer done()
	result, out = t.exported(ctx, args)
	requestbody.Record(ctx, result)
	return result, out
}

func (t *Toolkit) exported(ctx context.Context, args runExportArgs) (result *mcp.CallToolResult, out any) {
	_, capped := resolveExportTimeout(args.in.TimeoutSeconds, args.deps.Config)
	if args.in.Paginate != nil {
		if args.authorizeOn != nil {
			args.authorize = args.authorizeOn(ctx)
		}
		walked, runErr := t.runExportWalk(ctx, args)
		if runErr != nil {
			return budgetOrErrorResult(runErr), nil
		}
		walked.Cap, walked.SelectNote = capped, args.selector.MissingNote()
		result = toolkit.JSONResult(walked)
		stampWalkMeta(result, walked.WalkStats)
		return result, walked
	}
	written, runErr := t.runExport(ctx, args)
	if runErr != nil {
		return budgetOrErrorResult(runErr), nil
	}
	written.Cap, written.SelectNote, written.FilesSent = capped, args.selector.MissingNote(), requestbody.SentBy(ctx)
	return toolkit.JSONResult(written), written
}

// exportInBackground starts the export as a background export (#2212),
// answering at once with the run and the key it is read again by. The
// addressing, route policy and destination were settled before this.
func (t *Toolkit) exportInBackground(ctx context.Context, runner exportasync.Runner, args runExportArgs, prior *exportasync.Run) *mcp.CallToolResult {
	launch := exportasync.Launch{
		Runner: runner, Tool: exportToolName, Prior: prior, Key: &args.in.IdempotencyKey,
		Timeout: &args.in.TimeoutSeconds, MaxTimeout: args.deps.Config.MaxTimeout,
	}
	if args.in.Resource != nil {
		// A resource destination keeps no key on what it writes: its repeat
		// call is the file's next version, and the key reads the run alone.
		key := args.in.IdempotencyKey
		launch.Key, args.in.IdempotencyKey = &key, ""
	}
	return exportasync.Start(ctx, launch, func(ctx context.Context) (*mcp.CallToolResult, error) {
		res, _ := t.exportNow(ctx, args)
		return res, nil
	})
}

// resolveExportUser fetches the platform-injected user context. nil
// (no GetUserContext callback) or a nil result both yield nil — the
// caller surfaces "authentication required". Without owner identity
// the asset row would have no owner and be unreachable from the
// portal "my exports" view.
func resolveExportUser(ctx context.Context, deps *ExportDeps) *ExportUserContext {
	if deps.GetUserContext == nil {
		return nil
	}
	return deps.GetUserContext(ctx)
}

// checkExportIdempotency returns an existing asset's metadata when
// the idempotency key is set and matches. Returns nil when no key
// was supplied, the lookup found nothing, or the lookup errored
// (lookup errors fall through to a fresh run — better to
// accidentally double-export than to fail closed when the DB is
// degraded).
func checkExportIdempotency(ctx context.Context, deps *ExportDeps, uc *ExportUserContext, in exportInput) *exportOutput {
	if in.IdempotencyKey == "" {
		return nil
	}
	existing, err := deps.AssetStore.GetByIdempotencyKey(ctx, uc.UserID, in.IdempotencyKey)
	if err != nil || existing == nil {
		return nil
	}
	out := &exportOutput{
		AssetID:   existing.ID,
		PortalURL: buildExportPortalURL(deps.BaseURL, existing.ID),
		SizeBytes: existing.SizeBytes,
		Message:   "Asset already exists (idempotency key matched).",
		Report:    exporttrunc.FromMetadata(existing.Metadata),
	}
	if out.Report != nil {
		out.Message += fmt.Sprintf(" That export was truncated at %d %s; the file is incomplete.", out.LimitApplied, out.LimitUnit)
	}
	return out
}

// runExportArgs bundles the inputs runExport needs. Splitting into
// a struct keeps the function under revive's argument-limit ceiling
// and makes the call site self-documenting.
type runExportArgs struct {
	deps         *ExportDeps
	cfg          Config
	auth         Authenticator
	client       *http.Client
	specs        map[string]*specState
	webdavRoutes []webdavRoute
	uc           *ExportUserContext
	in           exportInput
	// meta is the call's _meta.
	meta map[string]any
	// selector is the call's select; nil when it sent none.
	selector *bodyselect.Selector
	// budget is the in-flight memory budget a body read whole is read
	// against: each page of a walk, and a response select is applied to.
	budget *MemBudget
	// authorize is the page walk's route policy check, run on every page's
	// address (nil when no policy is installed).
	authorize func(InvokeInput) error
	// authorizeOn builds authorize over the context the walk runs on, which
	// for a background export (#2212) is not the request's.
	authorizeOn func(ctx context.Context) func(InvokeInput) error
}

// exportedAnswer is what an export writes of a response.
type exportedAnswer struct {
	body io.Reader
	// declaredType is what the upstream called it, contentType what it is.
	declaredType, contentType string
}

// exportedBody is a response as the export writes it: what select gives for
// it, its type as its bytes say, and what a transform leaves of it.
func (a runExportArgs) exportedBody(ctx context.Context, resp *http.Response) (exportedAnswer, error) {
	declaredType, answer, err := a.selected(ctx, resp)
	if err != nil {
		return exportedAnswer{}, err
	}
	// An upstream that omits Content-Type, or answers a JSON endpoint with
	// text/plain, would otherwise produce an asset the viewer can only show as
	// raw text. Detection reads a bounded prefix and hands back a reader that
	// replays it, so the body still streams to storage unbuffered.
	contentType, body, err := contenttype.DetectStream(declaredType, answer)
	if err != nil {
		return exportedAnswer{}, fmt.Errorf("reading upstream response: %s", scrubTransportError(ctx, err))
	}
	// A transform covering the caller changes the body before any is written (#2634).
	if body, err = calltransform.Export(ctx, "api_export", body, a.deps.Config.MaxBytes); err != nil {
		return exportedAnswer{}, err
	}
	return exportedAnswer{body: body, declaredType: declaredType, contentType: contentType}, nil
}

// runExport executes the upstream call, uploads the response to
// S3, and inserts the asset + version rows.
func (*Toolkit) runExport(ctx context.Context, a runExportArgs) (*exportOutput, error) {
	deps, cfg, auth, client, specs, uc, in := a.deps, a.cfg, a.auth, a.client, a.specs, a.uc, a.in
	timeout, _ := resolveExportTimeout(in.TimeoutSeconds, deps.Config)
	requestbody.Limit(ctx, timeout)
	req, err := buildExportRequest(ctx, exportRequestParams{cfg: cfg, auth: auth, specs: specs, webdavRoutes: a.webdavRoutes, in: in})
	if err != nil {
		return nil, err
	}
	// Started once the request is built, as invoke does: a one-time code's
	// wait for its period is not the upstream's time.
	exportCtx, cancel := context.WithTimeout(req.Context(), timeout)
	defer cancel()
	req = req.WithContext(exportCtx)

	// #nosec G107 G704 -- req.URL is constructed via buildURL which
	// parses the operator-configured base_url independently and
	// asserts the joined URL's scheme + host equal the base's;
	// validatePath rejects path shapes (//, @, CR/LF/NUL) that
	// would let url.Parse be tricked into changing the host. Same
	// SSRF guards as api_invoke_endpoint, same #nosec rationale.
	resp, err := client.Do(req)
	requestbody.Answered(req)
	if err != nil {
		return nil, &transportError{msg: "upstream request: " + scrubTransportError(ctx, err)}
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	// Reject before any S3 write when the upstream declares a length over
	// the cap — the common case, and the same all-or-nothing contract the
	// buffered path had (a partial asset would mislead the operator).
	// Chunked/undeclared-length bodies are bounded during the stream by
	// MaxBytes in persistExportAsset, which aborts and cleans up the
	// incomplete multipart upload past the cap (issue #537).
	// The cap is the ASSET destination's. A managed-resource destination is
	// bounded by the library's own upload ceiling instead, applied by the
	// lander, so a file this platform accepts at its upload form is one an
	// export can land whatever portal.export.max_bytes says (#1663).
	if in.Resource == nil && resp.ContentLength > 0 && resp.ContentLength > deps.Config.MaxBytes {
		return nil, fmt.Errorf("upstream response (%d bytes) exceeds api_export cap of %d bytes — narrow the request (smaller page, fewer fields) or raise platform.export.max_bytes", resp.ContentLength, deps.Config.MaxBytes)
	}

	if in.Resource != nil && !successful(resp.StatusCode) {
		return unchangedResource(in, resp), nil
	}

	ans, err := a.exportedBody(ctx, resp)
	if err != nil {
		return nil, err
	}

	if in.Resource != nil {
		return landExport(ctx, deps, in, upstreamAnswer{body: ans.body, contentType: ans.contentType, status: resp.StatusCode})
	}

	// Stream the upstream body straight to S3 (no full-body buffer). Bound
	// the read by the export timeout via resp.Body, which is tied to
	// exportCtx.
	obj, err := persistExportAsset(ctx, persistExportArgs{
		deps: deps, uc: uc, in: in, body: ans.body, maxBytes: deps.Config.MaxBytes,
		contentType: ans.contentType, declaredType: ans.declaredType, status: resp.StatusCode,
	})
	if err != nil {
		return nil, err
	}
	assetID, size := obj.assetID, obj.size

	shareURL := maybeCreateExportShare(ctx, deps, in, assetID, uc.UserEmail)

	method, _ := validateMethod(in.Method)
	return &exportOutput{
		AssetID:      assetID,
		AssetVersion: obj.version,
		PortalURL:    buildExportPortalURL(deps.BaseURL, assetID),
		ShareURL:     shareURL,
		ContentType:  ans.contentType,
		Status:       resp.StatusCode,
		SizeBytes:    size,
		Message:      fmt.Sprintf("Exported %d bytes from %s %s.", size, method, in.withheld.Path(in.Path)),
	}, nil
}

// exportRequestParams bundles the inputs buildExportRequest needs so
// the call site stays under revive's argument-limit ceiling now that
// the connection's OpenAPI catalog (specs) participates in the
// Content-Type decision (issue #453).
type exportRequestParams struct {
	cfg          Config
	auth         Authenticator
	specs        map[string]*specState
	webdavRoutes []webdavRoute
	in           exportInput
}

// buildExportRequest assembles the *http.Request for the upstream
// call. It delegates to buildUpstreamRequest so the SSRF guards,
// reserved-header checks, Content-Type negotiation, and credential
// injection are byte-for-byte the same ones api_invoke_endpoint and the
// raw passthrough use — there is exactly one place those rules live.
func buildExportRequest(ctx context.Context, p exportRequestParams) (*http.Request, error) {
	return buildUpstreamRequest(ctx, p.cfg, p.auth, catalogView{specs: p.specs, webdavRoutes: p.webdavRoutes}, exportInvokeInput(p.in))
}

// persistExportArgs bundles the inputs persistExportAsset needs.
type persistExportArgs struct {
	deps     *ExportDeps
	uc       *ExportUserContext
	in       exportInput
	body     io.Reader
	maxBytes int64
	// contentType is the type the asset is stored under, after detection.
	contentType string
	// declaredType is what the upstream's Content-Type header said, recorded
	// in provenance when detection replaced it.
	declaredType string
	status       int
	// cut is a page walk's judgment (#2057): the asset is tagged and its
	// version records it. Nil for a single response. meta is the same record
	// for a resource destination, filled before the walk's stream ends.
	cut  *exporttrunc.Report
	meta map[string]any
}

// persistExportAsset streams the response body to S3 and inserts the
// asset row + version row. Returns what was stored: the asset id, the
// version written, and the number of bytes. Version-row failure is non-fatal — the asset row
// is already in place and the model has an id; failing the whole call
// would orphan the S3 object. An over-cap stream aborts the multipart
// upload (no orphaned parts, no asset row) and returns the all-or-nothing
// rejection error.
func persistExportAsset(ctx context.Context, p persistExportArgs) (exportObject, error) {
	obj, err := putExportObject(ctx, p)
	if err != nil {
		return exportObject{}, err
	}
	prov := buildExportProvenance(p.uc, p.in, p.status, replacedDeclaration(p.declaredType, p.contentType))
	obj.assetID, obj.version, err = recordExportAsset(ctx, p, obj, prov)
	return obj, err
}

// exportObject is what putExportObject stored: the asset id it minted,
// the key the bytes live under, and how many were written.
type exportObject struct {
	assetID     string
	s3Key       string
	size        int64
	contentType string
	// version is the asset version the record wrote (#1854).
	version int
}

// putExportObject streams p.body to storage under a fresh asset id. Bound
// the stream at the cap with a reader that errors past it; the transfer
// manager aborts the incomplete multipart upload on that read error, so
// no partial object or orphaned parts remain. The exceeded flag (not the
// SDK's wrapped error) is what distinguishes an over-cap body from a
// transient storage error.
func putExportObject(ctx context.Context, p persistExportArgs) (exportObject, error) {
	deps, contentType := p.deps, p.contentType
	assetID, err := generateExportAssetID()
	if err != nil {
		return exportObject{}, fmt.Errorf("generating asset id: %w", err)
	}
	s3Key := buildExportS3Key(deps.S3Prefix, p.uc.UserID, assetID, contentType)
	capped := exportstream.NewCappedReader(p.body, p.maxBytes)
	size, err := deps.S3Client.PutObjectStream(ctx, deps.S3Bucket, s3Key, capped, contentType)
	if err != nil {
		if capped.Exceeded() {
			return exportObject{}, fmt.Errorf("upstream response exceeded api_export cap of %d bytes — narrow the request (smaller page, fewer fields) or raise platform.export.max_bytes", p.maxBytes)
		}
		return exportObject{}, fmt.Errorf("streaming export to storage failed: %w", err)
	}
	return exportObject{assetID: assetID, s3Key: s3Key, size: size, contentType: contentType}, nil
}

// recordExportAsset inserts the asset row and the version row for a
// stored object, and reports the asset and version it recorded. A named
// export a script run made is recorded under the script's output identity
// instead: the next version of one asset (#1854).
func recordExportAsset(ctx context.Context, p persistExportArgs, obj exportObject, prov ExportProvenance) (assetID string, version int, err error) {
	deps, uc, in := p.deps, p.uc, p.in
	assetID = obj.assetID
	s3Key, size, contentType := obj.s3Key, obj.size, obj.contentType
	asset := ExportAsset{
		ID:             assetID,
		OwnerID:        uc.UserID,
		OwnerEmail:     uc.UserEmail,
		Name:           in.Name,
		Description:    in.Description,
		ContentType:    contentType,
		S3Bucket:       deps.S3Bucket,
		S3Key:          s3Key,
		SizeBytes:      size,
		Tags:           in.Tags,
		Provenance:     prov,
		SessionID:      uc.SessionID,
		IdempotencyKey: in.IdempotencyKey,
	}
	var cutMeta map[string]any
	if p.cut != nil {
		asset.Tags, cutMeta = exporttrunc.WithTag(asset.Tags, *p.cut), p.cut.Metadata()
	}
	if key := runOutputKey(uc, in); key != "" {
		assetID, version, err = recordRunVersion(ctx, deps, asset, key, runVersion{createdBy: uc.UserEmail, metadata: cutMeta})
		if errors.Is(err, toolkit.ErrObjectUnreferenced) {
			discardExport(ctx, deps, s3Key)
		}
		return assetID, version, err
	}
	if err := deps.AssetStore.InsertExportAsset(ctx, asset); err != nil {
		discardExport(ctx, deps, s3Key)
		return "", 0, fmt.Errorf("insert asset row: %w", err)
	}
	versionID, vidErr := generateExportAssetID()
	if vidErr != nil {
		// Generating an id should never fail (crypto/rand). If it
		// somehow does, the asset row is already in place — log
		// and return the asset id so the model has a usable handle.
		slog.Warn("api_export: generating version id failed",
			"asset_id", assetID, "error", vidErr)
		return assetID, 1, nil
	}
	if _, vErr := deps.VersionStore.CreateExportVersion(ctx, ExportVersion{
		ID:            versionID,
		AssetID:       assetID,
		S3Key:         s3Key,
		S3Bucket:      deps.S3Bucket,
		ContentType:   contentType,
		SizeBytes:     size,
		CreatedBy:     uc.UserEmail,
		ChangeSummary: "Exported from API endpoint",
		Metadata:      cutMeta,
	}); vErr != nil {
		// Version-row failure is non-fatal: the asset row is
		// already in place and the model has the id. Surface via
		// slog so operators can spot DB issues — silently
		// dropping the error would let portal_asset_versions
		// drift out of sync with portal_assets indefinitely.
		slog.Warn("api_export: failed to create version record",
			"asset_id", assetID, "error", vErr)
	}
	return assetID, 1, nil
}

// discardExport deletes an uploaded export no asset or version row names,
// which is otherwise an object nothing can find (#1903). A failure is logged:
// the call's own outcome has already been decided.
func discardExport(ctx context.Context, deps *ExportDeps, key string) {
	if deps.S3Client == nil {
		return
	}
	if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key); err != nil {
		slog.Warn("api_export: removing an upload no asset names failed",
			"key", logsan.SanitizeForLog(key), "error", logsan.SanitizeForLog(err.Error()))
	}
}

// recordRunVersion records a named export a script run made under the
// script's output identity: the next version of the asset the key names, or
// the new asset carrying it (#1854).
func recordRunVersion(ctx context.Context, deps *ExportDeps, asset ExportAsset, key string, rv runVersion) (assetID string, version int, err error) {
	assetID, version, err = toolkit.PersistRunAsset(ctx, key, asset.ID, toolkit.RunAssetWrite{
		Lookup: func(ctx context.Context, key string) (string, bool) {
			ref, err := deps.AssetStore.GetByIdempotencyKey(ctx, asset.OwnerID, key)
			if err != nil || ref == nil {
				return "", false
			}
			return ref.ID, true
		},
		Insert: func(ctx context.Context, key string) error {
			asset.IdempotencyKey = key
			return deps.AssetStore.InsertExportAsset(ctx, asset)
		},
		Version: func(ctx context.Context, assetID string) (int, error) {
			versionID, err := generateExportAssetID()
			if err != nil {
				return 0, err
			}
			return deps.VersionStore.CreateExportVersion(ctx, ExportVersion{
				ID: versionID, AssetID: assetID, S3Key: asset.S3Key, S3Bucket: asset.S3Bucket,
				ContentType: asset.ContentType, SizeBytes: asset.SizeBytes,
				CreatedBy: rv.createdBy, ChangeSummary: "Exported from API endpoint", Metadata: rv.metadata,
			})
		},
	})
	if err != nil {
		return "", 0, fmt.Errorf("api_export: %w", err)
	}
	return assetID, version, nil
}

// runOutputKey is the script output identity a named export made inside a run
// writes under, or "" when the call is not a run's, names nothing, or carries
// its own idempotency key, which keeps its own meaning.
func runOutputKey(uc *ExportUserContext, in exportInput) string {
	if uc.RunOutputKey == nil || in.Name == "" || in.IdempotencyKey != "" {
		return ""
	}
	return uc.RunOutputKey(in.Name)
}

// runExportWalk is api_export as a page walk (issue #1535). The walk
// writes each page's items into one end of a pipe as they arrive and
// storage reads the other, so memory holds one page at a time whatever
// the page count. The asset is one JSON document whose content is the
// merged array. A page that fails, fails the call: the pipe closes with
// the page's error, the upload aborts, and no asset row is written,
// which is api_export's all-or-nothing contract.
func (*Toolkit) runExportWalk(ctx context.Context, a runExportArgs) (*exportOutput, error) {
	deps, uc, in := a.deps, a.uc, a.in
	timeout, _ := resolveExportTimeout(in.TimeoutSeconds, deps.Config)
	exportCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	inv := invocation{cfg: a.cfg, auth: a.auth, client: a.client, specs: a.specs, webdavRoutes: a.webdavRoutes, budget: a.budget, selector: a.selector}
	pr, pw := io.Pipe()
	arr := exportstream.NewJSONArrayWriter(pw)
	walk, err := newPageWalk(inv, exportInvokeInput(in), a.authorize, calltransform.Pages(ctx, "api_export", arr.Write), nil)
	if err != nil {
		return nil, err
	}
	// The walk is judged as it ends, before the document is closed: a cut the
	// caller did not accept closes the stream with the refusal instead, so the
	// upload or the landing aborts and nothing is written (#2057).
	var cut exporttrunc.Outcome
	meta := map[string]any{}
	done := make(chan error, 1)
	go func() {
		walkErr := walk.Run(exportCtx)
		if walkErr == nil {
			if cut = judgeWalk(walk, in); cut.Refusal != "" {
				walkErr = errors.New("api_export: " + cut.Refusal)
			}
		}
		if walkErr == nil {
			maps.Copy(meta, cut.Report.Metadata())
			walkErr = arr.Close()
		}
		_ = pw.CloseWithError(walkErr) // a pipe close never fails
		done <- walkErr
	}()

	persist := persistExportArgs{
		deps: deps, uc: uc, in: in, body: pr, maxBytes: deps.Config.MaxBytes, contentType: applicationJSON,
		cut: &cut.Report, meta: meta,
	}
	landed, consumeErr := consumeWalkOutput(ctx, persist)
	// Unblock the walk if the consumer stopped reading first, then take its
	// verdict: a failed page is the cause the caller should see; a walk that
	// only stopped because its reader went away defers to the reader's error.
	_ = pr.Close() // a pipe close never fails
	if walkErr := <-done; walkErr != nil && !errors.Is(walkErr, exportstream.ErrConsumerStopped) {
		return nil, walkErr
	}
	if consumeErr != nil {
		return nil, consumeErr
	}
	if landed.landing != nil {
		return walkResourceOutput(in, walk, landed.landing, cut), nil
	}
	return finishWalkAsset(ctx, persist, walk, landed.obj, cut)
}

// walkConsumed is where a walk's merged document went: an object under a fresh
// asset id, or a version of the managed resource at the destination's path.
// Exactly one is set.
type walkConsumed struct {
	obj     exportObject
	landing *toolkit.ResourceLanding
}

// consumeWalkOutput reads the merged document out of the walk's pipe into
// whichever destination the call named. Both destinations stream, so memory
// holds one page at a time however many pages there are and whichever one was
// named.
func consumeWalkOutput(ctx context.Context, p persistExportArgs) (walkConsumed, error) {
	if p.in.Resource == nil {
		obj, err := putExportObject(ctx, p)
		return walkConsumed{obj: obj}, err
	}
	dest := exportDestinationOf(p.in)
	dest.Metadata = p.meta
	landing, err := p.deps.ResourceLander.LandResource(ctx, dest, p.body, applicationJSON)
	if err != nil {
		return walkConsumed{}, err
	}
	return walkConsumed{landing: landing}, nil
}

// finishWalkAsset records the asset row and version row for a completed walk and
// reports the asset the pages were merged into.
func finishWalkAsset(ctx context.Context, persist persistExportArgs, walk *pagewalk.Walk, obj exportObject, cut exporttrunc.Outcome) (*exportOutput, error) {
	deps, uc, in := persist.deps, persist.uc, persist.in
	prov := buildExportProvenance(uc, in, walk.Last.Status, "")
	prov.ToolCalls[0].Parameters["pages_fetched"] = walk.Stats.PagesFetched
	prov.ToolCalls[0].Parameters["items_merged"] = walk.Stats.ItemsMerged
	prov.ToolCalls[0].Parameters["stopped_by"] = walk.Stats.StoppedBy
	if in.withheld == nil {
		prov.ToolCalls[0].Parameters["paginate"] = in.Paginate
		prov.ToolCalls[0].Parameters["final_cursor"] = pagewalk.FinalCursor(walk.Lead)
	}
	var err error
	if obj.assetID, obj.version, err = recordExportAsset(ctx, persist, obj, prov); err != nil {
		return nil, err
	}
	shareURL := maybeCreateExportShare(ctx, deps, in, obj.assetID, uc.UserEmail)
	method, _ := validateMethod(in.Method)
	return &exportOutput{
		AssetID:      obj.assetID,
		AssetVersion: obj.version,
		PortalURL:    buildExportPortalURL(deps.BaseURL, obj.assetID),
		ShareURL:     shareURL,
		ContentType:  applicationJSON,
		Status:       walk.Last.Status,
		SizeBytes:    obj.size,
		Message: exporttrunc.Sentences(fmt.Sprintf("Exported %d items from %d pages of %s %s (%d bytes).",
			walk.Stats.ItemsMerged, walk.Stats.PagesFetched, method, in.withheld.Path(in.Path), obj.size), cut.Note, walk.Stats.WalkNote),
		WalkStats: &walk.Stats,
		Report:    &cut.Report,
	}, nil
}

// walkResourceOutput reports a walk that landed in a managed resource. It says
// both halves of what happened: how much of the upstream was walked, and what
// the write did to the file every reader of that path holds.
func walkResourceOutput(in exportInput, walk *pagewalk.Walk, landing *toolkit.ResourceLanding, cut exporttrunc.Outcome) *exportOutput {
	method, _ := validateMethod(in.Method)
	return &exportOutput{
		ContentType: landing.ContentType,
		Status:      walk.Last.Status,
		SizeBytes:   landing.SizeBytes,
		Resource:    landing,
		Message: exporttrunc.Sentences(fmt.Sprintf("Exported %d items from %d pages of %s %s.",
			walk.Stats.ItemsMerged, walk.Stats.PagesFetched, method, in.withheld.Path(in.Path)), cut.Note, walk.Stats.WalkNote, landing.Message),
		WalkStats: &walk.Stats,
		Report:    &cut.Report,
	}
}

// exportInvokeInput is the request template an export walk runs on: the
// same projection buildExportRequest makes, plus the paginate block.
func exportInvokeInput(in exportInput) InvokeInput {
	return InvokeInput{
		Connection:     in.Connection,
		Method:         in.Method,
		Path:           in.Path,
		Host:           in.Host,
		Query:          in.Query,
		Headers:        in.Headers,
		Body:           in.Body,
		BodyRef:        in.BodyRef,
		TimeoutSeconds: in.TimeoutSeconds,
		Paginate:       in.Paginate,
		Select:         in.Select,
		rawQuery:       in.rawQuery,
		ruled:          in.ruled,
	}
}

// resolveExportTimeout picks the timeout for a single api_export
// call. The model's timeout_seconds wins when supplied, capped at
// MaxTimeout, which is reported back as the cap (#2210); absent input
// falls back to DefaultTimeout.
func resolveExportTimeout(timeoutSeconds int, cfg ExportConfig) (time.Duration, timeoutcap.Cap) {
	if timeoutSeconds <= 0 {
		return cfg.DefaultTimeout, timeoutcap.Cap{}
	}
	if cfg.MaxTimeout <= 0 {
		return time.Duration(timeoutSeconds) * time.Second, timeoutcap.Cap{}
	}
	return timeoutcap.Apply(cfg.MaxTimeout, timeoutSeconds, timeoutcap.CappedByExportMaxTimeout)
}

// generateExportAssetID returns a 16-byte hex id. Same format as
// trino_export's ID so the portal "exports" view doesn't need to
// distinguish source.
func generateExportAssetID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("rand: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// buildExportS3Key composes the S3 key for a given asset:
// <prefix>/api_export/<user>/<asset>/content.<ext>. Falls back to "bin" when
// the content type doesn't yield a known extension.
//
// The object is alone in a directory of its own, the portal's convention for
// a version (#1851): a table registered over an asset points at the directory
// its content sits in and reads every file there, so an export written beside
// the same user's other exports could not be registered, and a version a
// script run writes onto an existing asset would land beside the one a pinned
// table reads.
func buildExportS3Key(prefix, userID, assetID, contentType string) string {
	ext := extensionForContentType(contentType)
	parts := []string{}
	if prefix != "" {
		parts = append(parts, strings.Trim(prefix, "/"))
	}
	parts = append(parts, "api_export", userID, assetID, "content."+ext)
	return path.Join(parts...)
}

// extensionForContentType picks the file extension (without its leading dot)
// for an object key. It delegates to the shared contenttype table so an export
// key names the same family the viewer resolves the asset into.
func extensionForContentType(contentType string) string {
	return strings.TrimPrefix(contenttype.Extension(contentType), ".")
}

// buildExportPortalURL composes the portal asset URL. Empty BaseURL
// (operator did not configure portal.public_base_url) yields ""
// and the model just gets the asset id.
func buildExportPortalURL(baseURL, assetID string) string {
	if baseURL == "" {
		return ""
	}
	return strings.TrimRight(baseURL, "/") + "/portal/assets/" + assetID
}

// replacedDeclaration returns the upstream's declared type when detection
// stored the asset under a different one, and "" when the declaration stood.
// Recording only the disagreement keeps provenance free of noise on the common
// path where the upstream labeled its response correctly.
func replacedDeclaration(declared, stored string) string {
	if declared == "" || contenttype.Normalize(declared) == stored {
		return ""
	}
	return declared
}

// buildExportProvenance records the api_export call so portal
// viewers can render where the asset came from.
func buildExportProvenance(uc *ExportUserContext, in exportInput, status int, declaredType string) ExportProvenance {
	prov := ExportProvenance{
		UserID:              uc.UserID,
		SessionID:           uc.SessionID,
		DeclaredContentType: declaredType,
		ToolCalls: []ExportProvenanceCall{
			{
				ToolName:   exportToolName,
				Timestamp:  time.Now().UTC().Format(time.RFC3339),
				Parameters: exportedParameters(in, status),
			},
		},
	}
	return prov
}

// exportedParameters is what an export's provenance keeps of the call.
func exportedParameters(in exportInput, status int) map[string]any {
	if in.withheld != nil {
		params := maps.Clone(in.withheld.Args)
		params["upstream_status"] = status
		return params
	}
	params := map[string]any{
		logKeyConnection:  in.Connection,
		"method":          in.Method,
		keyPath:           exportInvokeInput(in).writtenPath(),
		"query_params":    in.Query,
		"body":            in.Body,
		"upstream_status": status,
	}
	if in.Select != "" {
		params["select"] = in.Select
	}
	if in.BodyRef != "" {
		params["body_ref"] = in.BodyRef
	}
	return params
}

// maybeCreateExportShare creates a public share link when the
// model asked for one AND the platform wired a ShareCreator.
// Failures are non-fatal — the asset is already created; a missing
// share is a degraded but usable result.
func maybeCreateExportShare(ctx context.Context, deps *ExportDeps, in exportInput, assetID, createdBy string) string {
	if !in.CreatePublicLink || deps.ShareCreator == nil {
		return ""
	}
	url, err := deps.ShareCreator.CreatePublicShare(ctx, assetID, createdBy)
	if err != nil {
		return ""
	}
	return url
}
