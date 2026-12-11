package portal

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// JSON result keys the asset verbs add on top of the shared body fields.
const (
	fieldVersion     = "version"
	fieldContentType = "content_type"
	// fieldTableChanges carries the sentences a content write reports about
	// the tables registered over the file it changed. It is named apart from
	// the `tables` a fetched document carries, which are rows a caller queries
	// (#1666).
	fieldTableChanges = "table_changes"
)

// assetIdentity is the asset half of every content-verb response: which asset,
// at which version, in what type. The body half comes from pkg/textpatch, so
// the two tools answer the same shape.
func assetIdentity(asset *portal.Asset) map[string]any {
	return map[string]any{
		fieldAssetID:     asset.ID,
		fieldVersion:     asset.CurrentVersion,
		fieldContentType: asset.ContentType,
	}
}

// contentVerb runs a read-only content verb: load the asset's text, build the
// body fields under the asset's region syntax, and stamp the asset's identity
// onto them.
func (t *Toolkit) contentVerb(
	ctx context.Context,
	assetID string,
	build func(body string, syntax textpatch.Syntax) (map[string]any, error),
) (*mcp.CallToolResult, any, error) {
	asset, body, errResult := t.readAssetText(ctx, assetID)
	if errResult != nil {
		return errResult, nil, nil
	}
	fields, err := build(body, textpatch.SyntaxForContentType(asset.ContentType))
	if err != nil {
		return patchmcp.ErrorResult(err), nil, nil
	}
	maps.Copy(fields, assetIdentity(asset))
	return toolkit.JSONResultTyped(fields)
}

// handleOutline returns the asset's heading tree — level, line, and byte size
// per section — plus, for an HTML/JSX/SVG asset, its addressable landmarks. It
// is the cheapest way to decide where to patch without reading any of the body.
func (t *Toolkit) handleOutline(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.contentVerb(ctx, input.AssetID, func(body string, syntax textpatch.Syntax) (map[string]any, error) {
		return textpatch.OutlineFields(body, syntax), nil
	})
}

// handleStats returns the asset's size, line count, current version, content
// type, and body hash, with none of the body.
func (t *Toolkit) handleStats(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.contentVerb(ctx, input.AssetID, func(body string, _ textpatch.Syntax) (map[string]any, error) {
		return textpatch.StatsFields(body), nil
	})
}

// handleGetContent reads a span of the asset: the whole body, one section or
// selector-addressed element, or a line range, always with the document's size,
// line count, version, and type.
func (t *Toolkit) handleGetContent(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.contentVerb(ctx, input.AssetID, func(body string, syntax textpatch.Syntax) (map[string]any, error) {
		return textpatch.ContentFields(body, textpatch.ContentRequest{
			Syntax:     syntax,
			Section:    input.Section,
			Selector:   input.Selector,
			Occurrence: input.Occurrence,
			LineStart:  input.LineStart,
			LineEnd:    input.LineEnd,
		})
	})
}

// handleLocate reports every match of a literal or regex anchor: line number,
// byte offset, enclosing section, and a context window wide enough to copy
// verbatim into a patch anchor.
func (t *Toolkit) handleLocate(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.contentVerb(ctx, input.AssetID, func(body string, syntax textpatch.Syntax) (map[string]any, error) {
		return textpatch.LocateFields(body, textpatch.LocateQuery{
			Find:         input.Find,
			Pattern:      input.Pattern,
			Section:      input.Section,
			Selector:     input.Selector,
			Occurrence:   input.Occurrence,
			ContextBytes: input.ContextBytes,
			ContextLines: input.ContextLines,
			Limit:        input.Limit,
		}, t.patchOptions(syntax))
	})
}

// handlePatch applies an ordered list of anchored edits and writes the result
// as an ordinary new version, so revert and version history keep working.
//
// Nothing is written unless every edit resolves, and the response never echoes
// the new body: the point of patching is that the document crosses the wire in
// neither direction.
func (t *Toolkit) handlePatch(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	asset, body, errResult := t.readAssetText(ctx, input.AssetID)
	if errResult != nil {
		return errResult, nil, nil
	}
	if !t.isAdmin(ctx) && !ownsResource(ctx, asset.OwnerID, asset.OwnerEmail) && !t.canEditAsset(ctx, asset) {
		return middleware.UnauthorizedResult(errNotEditor("patch"), hintNotEditor), nil, nil
	}
	if input.BaseVersion > 0 && input.BaseVersion != asset.CurrentVersion {
		return patchmcp.ErrorResult(textpatch.StaleBaseError(input.BaseVersion, asset.CurrentVersion)), nil, nil
	}
	// A patch that writes an <img> pointing at a managed resource declares the
	// reference in the same call, so the URI it just wrote resolves on the
	// first render rather than on a follow-up update. Validated before the
	// patch is applied, and refused as a whole if the author cannot read one.
	declaredRefs, hasRefs, refResult := t.resolveRefs(ctx, input.References, asset.ID)
	if refResult != nil {
		return refResult, nil, nil
	}

	res, err := textpatch.Apply(body, input.Edits, t.patchOptions(textpatch.SyntaxForContentType(asset.ContentType)))
	if err != nil {
		return patchmcp.ErrorResult(err), nil, nil
	}

	if refused := contentRefusal(res.Body, asset.ContentType); refused != nil {
		return refused, nil, nil
	}

	summary := patchChangeSummary(input.ChangeSummary, len(input.Edits))
	result := patchResponse(asset, res, summary, input.Verbose)
	undeclared := t.undeclaredRefs(ctx, asset.ID, res.Body, input.References)
	if input.DryRun {
		result["dry_run"] = true
		result[fieldVersion] = asset.CurrentVersion
		result[fieldMessage] = "Dry run: no version was created."
		addUndeclaredFields(result, undeclared)
		return toolkit.JSONResultTyped(result)
	}

	undo, widenResult := t.widenRefs(ctx, asset.ID, declaredRefs, hasRefs)
	if widenResult != nil {
		return widenResult, nil, nil
	}
	version, tables, err := t.uploadContentUpdate(ctx, asset, contentEdit{
		content:      res.Body,
		declaredType: asset.ContentType,
		summary:      summary,
		sources:      input.Sources,
	})
	if err != nil {
		undo()
		return toolkit.ErrorResult("failed to write patched content: " + err.Error()), nil, nil
	}
	refCount, applyResult := t.applyRefs(ctx, asset.ID, declaredRefs, hasRefs)
	if applyResult != nil {
		return applyResult, nil, nil
	}
	result[fieldVersion] = version
	result[fieldMessage] = fmt.Sprintf("Patched asset; new version %d.", version)
	addRefFields(result, refCount)
	addTableFields(result, tableFields(version, tables))
	addUndeclaredFields(result, undeclared)
	return toolkit.JSONResultTyped(result)
}

// patchResponse builds the per-edit report and diff shared by a dry run and a
// real patch, so a dry run reports exactly what the write would.
func patchResponse(asset *portal.Asset, res textpatch.Result, summary string, verbose bool) map[string]any {
	fields := textpatch.PatchFields(res, verbose)
	fields[fieldAssetID] = asset.ID
	fields[fieldContentType] = asset.ContentType
	fields["change_summary"] = summary
	return fields
}

// patchChangeSummary returns the caller's summary, or a generated one, so
// version history reads as a list of changes rather than a repeated constant.
func patchChangeSummary(supplied string, edits int) string {
	if supplied != "" {
		return supplied
	}
	if edits == 1 {
		return "1 edit via patch"
	}
	return fmt.Sprintf("%d edits via patch", edits)
}

// handleDiff compares two stored versions of an asset and returns a unified
// diff. from_version defaults to the version before to_version, and to_version
// defaults to the current version.
func (t *Toolkit) handleDiff(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return middleware.MissingParameterResult(fieldAssetID), nil, nil
	}
	asset, errResult := t.loadReadableAsset(ctx, input.AssetID)
	if errResult != nil {
		return errResult, nil, nil
	}
	// A diff reads at least one version before the current one.
	newest, history, _ := t.versionReach(ctx, asset)
	if !history {
		return historyRefusal(), nil, nil
	}

	to := input.ToVersion
	if to <= 0 {
		to = newest
	}
	from := input.FromVersion
	if from <= 0 {
		from = to - 1
	}
	if !readsVersion(asset, newest, to) || !readsVersion(asset, newest, from) {
		return middleware.UnauthorizedResult(fmt.Sprintf("versions after %d are not published", newest),
			fmt.Sprintf("Compare versions up to %d, or ask the owner for editor access.", newest)), nil, nil
	}
	if from < 1 {
		return middleware.BuildErrorResult(middleware.ClientInputError(middleware.CodeMissingParameter,
			"there is no earlier version to compare against",
			"This asset has only one version. Call action=list_versions once it has more.")), nil, nil
	}

	// The two versions are independent reads, each a store lookup plus an
	// object fetch, so they run concurrently rather than one round trip
	// after the other.
	var oldBody, newBody string
	var oldErr, newErr *mcp.CallToolResult
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		oldBody, oldErr = t.readVersionText(ctx, asset, from)
	}()
	go func() {
		defer wg.Done()
		newBody, newErr = t.readVersionText(ctx, asset, to)
	}()
	wg.Wait()

	// Report the older side's failure first so the message names the version
	// the caller is most likely to have gotten wrong.
	if oldErr != nil {
		return oldErr, nil, nil
	}
	if newErr != nil {
		return newErr, nil, nil
	}

	return toolkit.JSONResultTyped(map[string]any{
		fieldAssetID:   asset.ID,
		"from_version": from,
		"to_version":   to,
		textpatch.FieldDiff: textpatch.UnifiedDiffLabeled(
			oldBody, newBody, fmt.Sprintf("v%d", from), fmt.Sprintf("v%d", to), 0),
	})
}

// readVersionText loads one stored version's bytes, refusing a non-textual one.
func (t *Toolkit) readVersionText(ctx context.Context, asset *portal.Asset, version int) (string, *mcp.CallToolResult) {
	ver, err := t.versionStore.GetByVersion(ctx, asset.ID, version)
	if err != nil {
		return "", middleware.NotFoundResult(fmt.Sprintf("version %d not found: %v", version, err),
			"Call manage_asset action=list_versions to see valid version numbers.")
	}
	if !contenttype.IsTextual(ver.ContentType) {
		return "", patchmcp.ErrorResult(textpatch.NotTextError(ver.ContentType))
	}
	if t.s3Client == nil {
		return "", middleware.UnavailableResult("content storage not configured",
			"This deployment has no object storage bound to the portal toolkit.")
	}
	data, _, err := t.s3Client.GetObject(ctx, ver.S3Bucket, ver.S3Key)
	if err != nil {
		return "", toolkit.ErrorResult(fmt.Sprintf("failed to read version %d content: %v", version, err))
	}
	return string(data), nil
}

// patchOptions binds the deployment's content-size ceiling and the asset's
// region syntax to the edit engine, so a patch can never grow an asset past what
// save_asset would accept and names its regions by the asset's own grammar.
func (t *Toolkit) patchOptions(syntax textpatch.Syntax) textpatch.Options {
	return textpatch.Options{Syntax: syntax, MaxResultBytes: t.maxContentSize}
}

// readAssetText loads an asset's current bytes for the text verbs, refusing a
// binary asset rather than corrupting it or dumping it as garbage.
func (t *Toolkit) readAssetText(ctx context.Context, assetID string) (*portal.Asset, string, *mcp.CallToolResult) {
	if assetID == "" {
		return nil, "", middleware.MissingParameterResult(fieldAssetID)
	}
	asset, errResult := t.loadReadableAsset(ctx, assetID)
	if errResult != nil {
		return nil, "", errResult
	}
	// A reader reads the version the asset serves readers (#2411, #2510);
	// the owner, an administrator and an editor read the newest.
	_, _, editor := t.versionReach(ctx, asset)
	served, err := portaldomain.ServedFor(ctx, t.versionStore, asset, editor)
	if err != nil {
		return nil, "", toolkit.ErrorResult("failed to read asset content: " + err.Error())
	}
	asset = served
	if !contenttype.IsTextual(asset.ContentType) {
		return nil, "", patchmcp.ErrorResult(textpatch.NotTextError(asset.ContentType))
	}
	if t.s3Client == nil {
		return nil, "", middleware.UnavailableResult("content storage not configured",
			"This deployment has no object storage bound to the portal toolkit.")
	}
	data, _, err := t.s3Client.GetObject(ctx, asset.S3Bucket, asset.S3Key)
	if err != nil {
		return nil, "", toolkit.ErrorResult("failed to read asset content: " + err.Error())
	}
	return asset, string(data), nil
}

// loadReadableAsset resolves an asset the caller may read: one they own, or one
// shared with them directly or through a collection.
func (t *Toolkit) loadReadableAsset(ctx context.Context, assetID string) (*portal.Asset, *mcp.CallToolResult) {
	asset, err := t.assetStore.Get(ctx, assetID)
	if err != nil {
		return nil, middleware.NotFoundResult("asset not found: "+err.Error(), assetNotFoundHint)
	}
	if asset.DeletedAt != nil {
		return nil, middleware.NotFoundResult("asset has been deleted", assetNotFoundHint)
	}
	if !t.canReadAsset(ctx, asset) {
		return nil, middleware.UnauthorizedResult("you do not have access to this asset",
			"Ask the owner to share it with you, or call manage_asset action=list to see the assets you can read.")
	}
	return asset, nil
}

// seesHistory reports whether the caller may read the asset's earlier
// versions (#2226, #2290): an administrator, the owner, and an editor, by a
// direct share or a collection's, always; a viewer only when their persona
// lets its people read them, as on the asset's page.
func (t *Toolkit) seesHistory(ctx context.Context, asset *portal.Asset) bool {
	_, history, _ := t.versionReach(ctx, asset)
	return history
}

// versionReach is what the caller may read of the asset's versions, as on its
// page (access.VersionReach, #2510): the newest version, whether they read
// history, and whether they edit the asset. A reader's history stops at the
// published version.
func (t *Toolkit) versionReach(ctx context.Context, asset *portal.Asset) (newest int, history, editor bool) {
	if t.isAdmin(ctx) || ownsResource(ctx, asset.OwnerID, asset.OwnerEmail) {
		return asset.CurrentVersion, true, true
	}
	newest = asset.CurrentVersion
	if asset.NewerThanPublished() {
		newest = asset.PublishedVersion
	}
	shared := t.sharedPermission(ctx, asset)
	if shared == portal.PermissionEditor {
		return asset.CurrentVersion, true, true
	}
	pc := middleware.GetPlatformContext(ctx)
	return newest, shared != "" && t.historyAllowed != nil && pc != nil && t.historyAllowed(pc.PersonaName), false
}

// canEditAsset reports whether the caller holds an active editor share on the
// asset, directly or through a collection, as the portal's editor check does
// (access.CanEditAssetSilent, #2975): a viewer share, a revoked or expired
// share and a share to a person of an external persona grant no edit. The
// owner and an administrator are checked by the caller.
func (t *Toolkit) canEditAsset(ctx context.Context, asset *portal.Asset) bool {
	if asset == nil || asset.DeletedAt != nil {
		return false
	}
	if pc := middleware.GetPlatformContext(ctx); pc != nil && t.externalRoles != nil && t.externalRoles(pc.Roles) {
		return false
	}
	return t.sharedPermission(ctx, asset) == portal.PermissionEditor
}

// hintNotEditor is what a caller without an edit grant is told to do.
const hintNotEditor = "Ask the owner for an editor share, or save your own copy with save_asset."

// errNotEditor is the refusal of an asset write by someone who neither owns
// the asset nor holds an editor share on it.
func errNotEditor(action string) string {
	return "you can " + action + " an asset you own or hold an editor share on; you hold no editor share on this one"
}

// ownerOnlyUpdate is the refusal of the parts of an update an editor share
// does not cover: version retention and the asset's status, which the portal
// leaves to the owner and administrators as well. "" when there is none.
func ownerOnlyUpdate(manager bool, input manageAssetInput) string {
	if manager {
		return ""
	}
	if input.MaxVersions.Present {
		return "only the owner or an administrator can change version retention (max_versions)"
	}
	if input.Status != "" {
		return "only the owner or an administrator can set an asset's status"
	}
	return ""
}

// sharedPermission is the highest permission a share grants the caller on the
// asset, directly or through a collection, "" for none.
func (t *Toolkit) sharedPermission(ctx context.Context, asset *portal.Asset) portal.SharePermission {
	if t.shareStore == nil {
		return ""
	}
	shareCtx, userID, email := shareIdentity(ctx)
	var direct portal.SharePermission
	if share, err := t.shareStore.GetActiveShareForTarget(shareCtx, threadTargetAsset, asset.ID, userID, email); err == nil && share != nil {
		direct = cmp.Or(share.Permission, portal.PermissionViewer)
	}
	if direct == portal.PermissionEditor {
		return direct
	}
	viaCollection, _ := t.shareStore.GetUserAssetPermissionViaCollection(shareCtx, asset.ID, userID, email)
	if viaCollection == portal.PermissionEditor {
		return viaCollection
	}
	return cmp.Or(direct, viaCollection)
}

// readsVersion reports whether a caller whose reach is newest may read version
// v: at or before newest, or anything when newest is the asset's newest (a
// version past it is answered as missing).
func readsVersion(asset *portal.Asset, newest, v int) bool {
	return v <= newest || newest == asset.CurrentVersion
}

// historyRefusal is what a viewer asking for an asset's history is told.
func historyRefusal() *mcp.CallToolResult {
	return middleware.UnauthorizedResult(access.ErrHistoryNotShared,
		"Read the current version with action=get_content, or ask the owner for editor access.")
}

// canReadAsset reports whether the caller owns the asset or holds any share
// grant on it, directly or through a collection. Read access is deliberately
// wider than the owner-only write checks: a viewer share is enough to read.
// An admin is unrestricted by design and reads any asset.
//
// Ownership is ownsResource's, so a managed-script run reads what its author
// owns. Reading it here matters as much as the write check does: every write
// path loads the asset through this gate first, so an id-only check would
// refuse a script at the read and the ownership check below would never be
// reached (#1419).
//
// Shares are NOT inherited: the lookup below is keyed on shareIdentity, which
// carries no address for a run, so a share addressed to a person admits that
// person and not their scripts. A run therefore reaches what its author OWNS,
// which is narrower than what its author can read, and deliberately so — a
// grant made to a person is not a grant to everything that person automates.
func (t *Toolkit) canReadAsset(ctx context.Context, asset *portal.Asset) bool {
	if t.isAdmin(ctx) {
		return true
	}
	if ownsResource(ctx, asset.OwnerID, asset.OwnerEmail) {
		return true
	}
	ctx, userID, email := shareIdentity(ctx)
	if t.shareStore == nil {
		return false
	}
	if share, err := t.shareStore.GetActiveShareForTarget(ctx, threadTargetAsset, asset.ID, userID, email); err == nil && share != nil {
		return true
	}
	perm, _ := t.shareStore.GetUserAssetPermissionViaCollection(ctx, asset.ID, userID, email)
	return perm != ""
}
