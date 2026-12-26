package middleware

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// errResourceBlobMissing marks a read failure where the resource row exists but
// its backing object is gone (an orphaned resource). handleManagedRead checks
// for it to self-heal by pruning the dead row.
var errResourceBlobMissing = errors.New("backing object missing")

// resourcePruner is the optional capability to delete a resource row. The
// configured Store (resource.Store) implements it; ResourceListProvider does
// not require it, so the read path type-asserts and prunes only when available.
type resourcePruner interface {
	Delete(ctx context.Context, id string) error
}

const (
	methodListResources = "resources/list"
	methodReadResource  = "resources/read"
	logKeyURI           = "uri"
	logKeyUserID        = "user_id"
	logKeyError         = "error"

	// mimeTypeJSON is the MIME type for JSON content.
	mimeTypeJSON = "application/json"

	// userIDAnonymous is the stable label used in log lines when no
	// authenticated PlatformContext is available (auth failed or wasn't
	// attempted). Keeps log queries groupable on user_id.
	userIDAnonymous = "anonymous"
)

// ResourceListProvider loads managed resources for a given set of scope
// filters, and the one at an address.
type ResourceListProvider interface {
	List(ctx context.Context, filter resource.Filter) ([]resource.Resource, int, error)
	GetByURI(ctx context.Context, uri string) (*resource.Resource, error)
}

// ResourceBlobReader fetches resource content from blob storage.
type ResourceBlobReader interface {
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
}

// PersonasForRoles resolves all persona names a user belongs to from their roles.
type PersonasForRoles func(roles []string) []string

// ManagedResourceConfig configures the managed resources middleware.
type ManagedResourceConfig struct {
	Store            ResourceListProvider
	S3Client         ResourceBlobReader
	S3Bucket         string
	URIScheme        string
	PersonasForRoles PersonasForRoles // resolves roles → persona names
	Authenticator    Authenticator    // authenticates users for resources/list and resources/read
	// AdminRule reports whether roles resolve to the administrator persona:
	// the persona registry's one admin rule (persona.Registry.AdminRule), so
	// an external persona carrying the administrator's name, and a person who
	// merely shares a role with it, is not one (#2257).
	AdminRule func(roles []string) bool
	// ReadRecorder audits content served through resources/read. Nil when
	// audit is disabled, which silences the events without affecting reads.
	// Listing is not recorded: only content served counts as a read (#1014).
	ReadRecorder resource.ReadRecorder
	// HiddenURI is a registered resource no list shows: what the platform adds
	// for a moment to have the SDK notify its sessions.
	HiddenURI string
}

// MCPManagedResourceMiddleware intercepts resources/list and resources/read
// to add managed (database-backed) resources to the SDK's static ones, those in
// the caller's visible scopes derived from PlatformContext.
func MCPManagedResourceMiddleware(cfg ManagedResourceConfig) mcp.Middleware {
	slog.Debug("MCPManagedResourceMiddleware: registered",
		"store_nil", cfg.Store == nil,
		"s3_nil", cfg.S3Client == nil,
		"auth_nil", cfg.Authenticator == nil,
		"scheme", cfg.URIScheme,
	)
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case methodListResources:
				return handleManagedList(ctx, next, method, req, cfg)
			case methodReadResource:
				return handleManagedRead(ctx, next, method, req, cfg)
			default:
				return next(ctx, method, req)
			}
		}
	}
}

// managedCursor begins the cursor of a page that continues within the managed
// resources; the id of the last one given follows. The SDK's own cursors are
// base64, which has no colon.
const managedCursor = "managed:"

// handleManagedList answers the SDK's own resources, page by page, and after
// the last of them the managed resources in the caller's scopes, read from the
// store. The store is the only place they are listed from: it is the same for
// every replica, and a cursor names the last resource given rather than a place
// in the memory of the replica that gave it, so any of them continues a list
// (#3615).
//
// What cannot be read is an error and not a shorter list, which a client would
// keep as the whole one.
func handleManagedList(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request, cfg ManagedResourceConfig) (mcp.Result, error) {
	after, within := strings.CutPrefix(listCursor(req), managedCursor)
	result := &mcp.ListResourcesResult{Resources: []*mcp.Resource{}}
	if !within {
		static, err := next(ctx, method, req)
		if err != nil {
			return static, err
		}
		page, ok := static.(*mcp.ListResourcesResult)
		if !ok {
			return static, nil
		}
		page.Resources = slices.DeleteFunc(page.Resources, func(r *mcp.Resource) bool { return r.URI == cfg.HiddenURI })
		if page.NextCursor != "" {
			return page, nil
		}
		result, after = page, ""
	}
	if cfg.Store == nil {
		return result, nil
	}

	pc, why := getOrAuthenticatePC(ctx, req, cfg.Authenticator, cfg.PersonasForRoles, cfg.AdminRule)
	if refused := unchecked(why); refused != nil {
		return nil, refused
	}
	if pc == nil {
		return result, nil
	}
	managed, left, err := cfg.Store.List(ctx, resource.Filter{
		Scopes: scopesFromPlatformContext(pc, cfg), ByID: true, AfterID: after, Limit: resource.MaxListLimit,
	})
	if err != nil {
		slog.ErrorContext(ctx, "managed resources list: reading the records failed",
			logKeyError, logsan.SanitizeForLog(err.Error()), logKeyUserID, userIDForLog(pc), "persona", personaForLog(pc))
		return nil, errors.New("the resources could not be listed; try again")
	}
	result.Resources = append(result.Resources, listedResources(ctx, managed)...)
	if left > len(managed) && len(managed) > 0 {
		result.NextCursor = managedCursor + managed[len(managed)-1].ID
	}
	return result, nil
}

// listCursor is where a resources/list request asks to continue, "" at its
// start.
func listCursor(req mcp.Request) string {
	if req == nil {
		return ""
	}
	params, ok := req.GetParams().(*mcp.ListResourcesParams)
	if !ok || params == nil {
		return ""
	}
	return params.Cursor
}

// listedResources is managed resources as the protocol lists them. An address
// can carry a name an outside sender chose (a mailbox attachment), and clients
// that parse addresses drop the whole list for one that is none, so such a
// resource is left out (#3119). It is still read at its address.
func listedResources(ctx context.Context, managed []resource.Resource) []*mcp.Resource {
	out := make([]*mcp.Resource, 0, len(managed))
	for i := range managed {
		r := &managed[i]
		if _, err := url.Parse(r.URI); err != nil {
			slog.DebugContext(ctx, "managed resources list: leaving out an address that does not parse", "id", r.ID)
			continue
		}
		out = append(out, &mcp.Resource{URI: r.URI, Name: r.DisplayName, Description: r.Description, MIMEType: r.MIMEType})
	}
	return out
}

// userIDForLog returns a stable user attribution for the filter log line.
// userIDAnonymous when no PlatformContext is present (auth failed or
// skipped); concrete UserID otherwise. Keeps the log line shape stable
// across the authenticated and anonymous paths so log queries can group
// on user_id.
func userIDForLog(pc *PlatformContext) string {
	if pc == nil || pc.UserID == "" {
		return userIDAnonymous
	}
	return pc.UserID
}

// personaForLog mirrors userIDForLog for the persona attribution column.
func personaForLog(pc *PlatformContext) string {
	if pc == nil || pc.PersonaName == "" {
		return ""
	}
	return pc.PersonaName
}

// managedURIPrefix returns the URI prefix for managed resources.
func managedURIPrefix(cfg ManagedResourceConfig) string {
	scheme := cfg.URIScheme
	if scheme == "" {
		scheme = resource.DefaultURIScheme
	}
	return scheme + "://"
}

// handleManagedRead answers a read of a managed resource's address, and falls
// through to the SDK's handler for anything else: a static or template
// resource, and an address with nothing at it the caller may open.
//
// The rule is the one every surface that takes a file by name asks
// (Claims.FindAt), with the caller's shares and folder grants (#3191), not the
// membership rule resources/list filters by. Both answers the SDK then gives,
// to an address with no file and to one the caller may not open, are its own
// not-found, so neither says which it was.
func handleManagedRead(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request, cfg ManagedResourceConfig) (mcp.Result, error) {
	params, err := readParams(req)
	if err != nil || !isManagedURI(params.URI, cfg) {
		slog.DebugContext(ctx, "managed resources read: not a managed address, falling through", logKeyError, err)
		return next(ctx, method, req)
	}
	uri := params.URI

	pc, why := getOrAuthenticatePC(ctx, req, cfg.Authenticator, cfg.PersonasForRoles, cfg.AdminRule)
	if refused := unchecked(why); refused != nil {
		return nil, refused
	}
	if pc == nil {
		slog.WarnContext(ctx, "managed resources read: auth failed, falling through to SDK", logKeyURI, logsan.SanitizeForLog(uri))
		return next(ctx, method, req)
	}
	claims := claimsFromPC(pc, cfg).WithFolderGrants(ctx).WithShares(ctx)
	res, err := claims.FindAt(ctx, cfg.Store, cfg.URIScheme, uri)
	switch {
	case errors.Is(err, resource.ErrNoSuchResource):
		slog.DebugContext(ctx, "managed resources read: nothing there the caller may open",
			logKeyURI, logsan.SanitizeForLog(uri), logKeyUserID, pc.UserID, "persona", pc.PersonaName)
		return next(ctx, method, req)
	case err != nil:
		slog.ErrorContext(ctx, "managed resources read: reading the record failed",
			logKeyURI, logsan.SanitizeForLog(uri), logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil, errors.New("the resource could not be read; try again")
	}
	if asked, _ := params.Meta[scriptcallsite.RecordKey].(bool); asked {
		recordManagedRead(ctx, cfg, res, pc)
		return resourceRecord(res), nil
	}
	if asked, ok := params.Meta[scriptcallsite.VersionKey]; ok {
		return serveManagedVersion(ctx, cfg, res, pc, asked)
	}
	return serveManagedRead(ctx, cfg, res, pc)
}

// serveManagedVersion is the content of one version of a resource the caller
// may open (scriptcallsite.VersionKey).
func serveManagedVersion(ctx context.Context, cfg ManagedResourceConfig, res *resource.Resource, pc *PlatformContext, asked any) (mcp.Result, error) {
	n, _ := asked.(float64)
	versions, ok := cfg.Store.(resource.VersionStore)
	if !ok {
		return nil, errors.New("this deployment keeps no versions of its resources")
	}
	v, err := versions.GetVersion(ctx, res.ID, int(n))
	switch {
	case resource.IsNotFound(err):
		return nil, fmt.Errorf("no version %v of the resource is kept", asked)
	case err != nil:
		slog.ErrorContext(ctx, "managed resources read: reading the version failed", logKeyURI, res.URI, logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil, errors.New("the resource could not be read; try again")
	}
	at := *res
	at.MIMEType, at.SizeBytes, at.S3Key = v.MIMEType, v.SizeBytes, v.S3Key
	result, err := fetchResourceContent(ctx, cfg, &at)
	if err == nil {
		recordManagedRead(ctx, cfg, res, pc)
	}
	return result, err
}

// serveManagedRead is the content of a resource the caller may open.
func serveManagedRead(ctx context.Context, cfg ManagedResourceConfig, res *resource.Resource, pc *PlatformContext) (mcp.Result, error) {
	slog.DebugContext(ctx, "managed resources read: serving content", logKeyURI, res.URI, "mime_type", res.MIMEType, "s3_key", res.S3Key)
	result, err := fetchResourceContent(ctx, cfg, res)
	// Recorded only when content was actually served. A deployment with no blob
	// storage gets a placeholder body from the fetch above, and counting that as
	// a read would report usage for a file nobody has ever received.
	if err == nil && cfg.S3Client != nil {
		recordManagedRead(ctx, cfg, res, pc)
	}
	_, held := producedby.RunOf(ctx).Held(producedby.TargetResource, res.ID) // served an older version (#2439), which says nothing of the newest
	if err != nil && errors.Is(err, errResourceBlobMissing) && !held {
		// Self-heal: the backing object is confirmed gone, so the row is a
		// permanent orphan that would keep appearing in resources/list and
		// failing every read. Best-effort prune it so the list/read divergence
		// closes the moment an orphan is actually accessed.
		pruneOrphanedResource(ctx, cfg, res)
	}
	return result, err
}

// resourceRecord answers a read that asked for the record (scriptcallsite.RecordKey).
func resourceRecord(res *resource.Resource) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
		URI: res.URI, MIMEType: res.MIMEType,
		Meta: mcp.Meta{scriptcallsite.RecordIDKey: res.ID},
	}}}
}

// isManagedURI reports whether uri is an address the deployment files
// resources under, or the default form of one.
func isManagedURI(uri string, cfg ManagedResourceConfig) bool {
	return strings.HasPrefix(uri, managedURIPrefix(cfg)) || strings.HasPrefix(uri, resource.DefaultURIScheme+"://")
}

// recordManagedRead reports a served resources/read to the bound recorder.
// No-op without one (audit disabled). The identity comes from the
// PlatformContext this request already resolved, so the event names the caller
// even on the direct-authentication path, where no tool-call middleware ran.
func recordManagedRead(ctx context.Context, cfg ManagedResourceConfig, res *resource.Resource, pc *PlatformContext) {
	if cfg.ReadRecorder == nil {
		return
	}
	ev := resource.ReadEvent{
		ResourceID: res.ID,
		URI:        res.URI,
		Surface:    resource.SurfaceMCPRead,
	}
	if pc != nil {
		ev.UserID = pc.UserID
		ev.UserEmail = pc.UserEmail
		ev.Persona = pc.PersonaName
		ev.SessionID = pc.SessionID
		ev.RequestID = pc.RequestID
	}
	cfg.ReadRecorder.RecordRead(ctx, ev)
}

// pruneOrphanedResource best-effort deletes a resource row whose backing object
// is missing, so it stops appearing in resources/list. It only runs on a
// confirmed not-found (errResourceBlobMissing), never on a transient failure,
// and a delete error is logged but not surfaced (the read already returned the
// actionable error to the caller).
func pruneOrphanedResource(ctx context.Context, cfg ManagedResourceConfig, res *resource.Resource) {
	pruner, ok := cfg.Store.(resourcePruner)
	if !ok || res.ID == "" {
		return
	}
	if delErr := pruner.Delete(ctx, res.ID); delErr != nil {
		slog.WarnContext(ctx, "managed resource: failed to prune orphaned row", logKeyURI, res.URI, "id", res.ID, logKeyError, delErr)
		return
	}
	slog.InfoContext(ctx, "managed resource: pruned orphaned row (backing object missing)", logKeyURI, res.URI, "id", res.ID)
}

// fetchResourceContent fetches resource content from S3 and builds the read result.
func fetchResourceContent(ctx context.Context, cfg ManagedResourceConfig, res *resource.Resource) (*mcp.ReadResourceResult, error) {
	if cfg.S3Client == nil {
		slog.WarnContext(ctx, "managed resource read: S3 client nil, returning placeholder", logKeyURI, res.URI)
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      res.URI,
				MIMEType: res.MIMEType,
				Text:     "(blob storage not configured)",
			}},
		}, nil
	}

	body, _, s3Err := cfg.S3Client.GetObject(ctx, cfg.S3Bucket, res.S3Key)
	if s3Err != nil {
		if resource.IsObjectNotFound(s3Err) {
			// The resource row exists but its backing object is gone: an
			// orphaned managed resource (it still appears in resources/list).
			// Return a distinct, actionable message instead of an opaque
			// failure, so the caller learns the content is permanently missing
			// (and an operator can prune or re-upload it) rather than concluding
			// resource reads are broken.
			slog.WarnContext(ctx, "managed resource read: backing object missing (orphaned resource)",
				logKeyURI, res.URI, "s3_key", res.S3Key)
			return nil, fmt.Errorf("resource content unavailable for %q: %w (orphaned resource; remove or re-upload it)", res.URI, errResourceBlobMissing)
		}
		slog.ErrorContext(ctx, "managed resource read: s3 get failed", logKeyError, s3Err, logKeyURI, res.URI)
		return nil, fmt.Errorf("error reading resource content for %q", res.URI)
	}

	// For text types at or under the inline threshold, return inline. Otherwise,
	// return as blob. The threshold and the text-family test are the shared ones
	// (resource.MaxInlineContentBytes, contenttype.IsTextual) so this path and the
	// search `fetch` reference make the same call for the same file (#1012).
	//
	// Text is a JSON string on the wire, which cannot carry a byte that is
	// not UTF-8: one would arrive replaced, and a reader hashing what it got
	// would hash something else (#2616). Such a file goes as a blob.
	if contenttype.IsTextual(res.MIMEType) && int64(len(body)) <= resource.MaxInlineContentBytes && utf8.Valid(body) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      res.URI,
				MIMEType: res.MIMEType,
				Text:     string(body),
			}},
		}, nil
	}

	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:      res.URI,
			MIMEType: res.MIMEType,
			Blob:     body,
		}},
	}, nil
}

// scopesFromPlatformContext derives resource visibility scopes from a known PlatformContext.
func scopesFromPlatformContext(pc *PlatformContext, cfg ManagedResourceConfig) []resource.ScopeFilter {
	claims := claimsFromPC(pc, cfg)
	return resource.VisibleScopes(claims)
}

// claimsFromPC builds resource Claims from PlatformContext. The persona set
// comes from the configured resolver when one is wired (a caller can hold
// several personas), otherwise from the single resolved persona on the context.
func claimsFromPC(pc *PlatformContext, cfg ManagedResourceConfig) resource.Claims {
	claims := resource.BuildClaims(pc.UserID, pc.UserEmail, pc.PersonaName, pc.Roles, pc.IsAdmin).
		ActingFor(pc.OnBehalfOfEmail, pc.OnBehalfOfSub)
	if cfg.PersonasForRoles != nil {
		claims.Personas = cfg.PersonasForRoles(pc.Roles)
	}
	return claims
}

// ResolvePlatformContext resolves the caller's PlatformContext for a request
// handled outside the tools/call middleware chain — resources, prompts, and
// completions. It returns the context-carried PlatformContext when present
// (set by MCPToolCallMiddleware), otherwise authenticates directly from the
// request headers, returning nil when authentication fails or no authenticator
// is configured. It is exported so facade-internal seams (e.g. the completion
// handler) resolve identity through the same token-bridge path as the resource
// and prompt middleware rather than duplicating it.
func ResolvePlatformContext(ctx context.Context, req mcp.Request, auth Authenticator, personasForRoles PersonasForRoles, isAdmin func([]string) bool) *PlatformContext {
	pc, _ := getOrAuthenticatePC(ctx, req, auth, personasForRoles, isAdmin)
	return pc
}

// getOrAuthenticatePC returns the PlatformContext from the context if available
// (set by MCPToolCallMiddleware for tools/call), or authenticates the user
// directly for resources/list and resources/read methods. Returns nil with the
// reason if authentication fails or no authenticator is configured.
func getOrAuthenticatePC(ctx context.Context, req mcp.Request, auth Authenticator, personasForRoles PersonasForRoles, isAdmin func([]string) bool) (*PlatformContext, error) {
	if pc := GetPlatformContext(ctx); pc != nil {
		slog.DebugContext(ctx, "getOrAuthenticatePC: using existing PlatformContext", logKeyUserID, pc.UserID)
		return pc, nil
	}
	userInfo, err := directUser(ctx, req, auth)
	if err != nil {
		return nil, err
	}
	// A run's author rides along as on the tool-call path (mcp.go), so a run
	// reads what its author reads here too: their own library (#2616).
	pc := &PlatformContext{
		UserID:          userInfo.UserID,
		UserEmail:       userInfo.Email,
		Roles:           userInfo.Roles,
		OnBehalfOfEmail: userInfo.OnBehalfOf,
		OnBehalfOfSub:   userInfo.OnBehalfOfSub,
	}
	if personasForRoles != nil {
		personas := personasForRoles(userInfo.Roles)
		if len(personas) > 0 {
			pc.PersonaName = personas[0]
		}
	}
	// Admin is the persona the roles resolve to, never a membership the roles
	// share with it (#2257).
	pc.IsAdmin = isAdmin != nil && isAdmin(userInfo.Roles)
	return pc, nil
}

// directUser is who a resources method was sent by when no tool-call
// middleware ran: the user the server's own context was opened for (a
// managed-script run's in-process session, the admin console), as on the
// tool-call path, else whoever the request's token authenticates. Nil with the
// reason when neither answers.
func directUser(ctx context.Context, req mcp.Request, auth Authenticator) (*UserInfo, error) {
	if userInfo := GetPreAuthenticatedUser(ctx); userInfo != nil {
		slog.DebugContext(ctx, "getOrAuthenticatePC: using pre-authenticated user", logKeyUserID, userInfo.UserID, "auth_type", userInfo.AuthType)
		return userInfo, nil
	}
	if auth == nil {
		slog.DebugContext(ctx, "getOrAuthenticatePC: no authenticator configured")
		return nil, errNoCaller
	}
	// Bridge auth token from per-request headers (Streamable HTTP).
	if req != nil {
		ctx = bridgeAuthToken(ctx, req)
	}
	slog.DebugContext(ctx, "getOrAuthenticatePC: attempting direct auth", "token_present", GetToken(ctx) != "")
	userInfo, err := auth.Authenticate(ctx)
	if err == nil && userInfo == nil {
		err = errNoCaller
	}
	if err != nil {
		slog.DebugContext(ctx, "getOrAuthenticatePC: auth failed", logKeyError, err)
		return nil, fmt.Errorf("authenticating the caller: %w", err)
	}
	slog.DebugContext(ctx, "getOrAuthenticatePC: auth succeeded", logKeyUserID, userInfo.UserID, "email", userInfo.Email)
	return userInfo, nil
}

// readParams is what a resources/read request asks for.
func readParams(req mcp.Request) (*mcp.ReadResourceParams, error) {
	if req == nil {
		return nil, errors.New("nil request")
	}
	params, ok := req.GetParams().(*mcp.ReadResourceParams)
	if !ok || params == nil {
		return nil, fmt.Errorf("unexpected params type: %T", req.GetParams())
	}
	return params, nil
}
