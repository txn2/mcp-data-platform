package resource

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/exporttrunc"
	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

// changeSummaryField is the form field a revision says why it happened in. It
// is optional: a plain re-upload says nothing beyond that the file changed,
// while an edit made through a portal editor or a correction saved by a table
// registration both name what they did.
const changeSummaryField = "change_summary"

// maxVersionNote bounds what a person says about a version, in characters
// (#3353).
const maxVersionNote = 300

// pathParamVersion is the path segment carrying a version number; it doubles as
// the log key for the version a line is about.
const pathParamVersion = "version"

// logKeyResourceID is the slog key carrying a resource's id.
const logKeyResourceID = "resource_id"

// msgVersioningUnavailable is returned when a deployment has no version store
// or no blob storage wired: content revision needs both, and saying so is more
// useful than a generic failure.
const msgVersioningUnavailable = "content revision not available"

// registerContentRoutes adds the content-revision and version-history routes.
// Split from the metadata CRUD routes so the two surfaces stay legible.
func (h *Handler) registerContentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/resources/{id}/content", h.handleReplaceContent)
	mux.HandleFunc("GET /api/v1/resources/{id}/versions", h.handleListVersions)
	mux.HandleFunc("GET /api/v1/resources/{id}/versions/{version}/content", h.handleGetVersionContent)
	mux.HandleFunc("POST /api/v1/resources/{id}/versions/{version}/restore", h.handleRestoreVersion)
}

// maxVersions returns the configured retention cap, normalized.
func (h *Handler) maxVersions() int {
	return NormalizeMaxVersions(h.deps.MaxVersions)
}

// maxUploadBytes returns the deployment's upload ceiling, normalized. Both
// write routes bound the body and refuse an oversize file by this number, so
// they cannot drift apart (#1628).
func (h *Handler) maxUploadBytes(ctx context.Context) int64 {
	if h.deps.UploadLimit != nil {
		return NormalizeMaxUploadBytes(h.deps.UploadLimit(ctx))
	}
	return NormalizeMaxUploadBytes(h.deps.MaxUploadBytes)
}

// resolveReadable loads the named resource and confirms the caller may see it.
// A resource the caller cannot access is reported as not found, never as
// forbidden: the two are indistinguishable to a caller who should not learn the
// resource exists.
func (h *Handler) resolveReadable(w http.ResponseWriter, r *http.Request) (*Resource, *Claims, bool) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return nil, nil, false
	}
	res, err := h.deps.Store.Get(r.Context(), r.PathValue(pathParamID))
	if err != nil {
		writeError(w, http.StatusNotFound, msgNotFound)
		return nil, nil, false
	}
	if !CanAccessResource(*claims, res) {
		writeError(w, http.StatusNotFound, msgNotFound)
		return nil, nil, false
	}
	return res, claims, true
}

// resolveRevisable loads the named resource, confirms the caller may revise it,
// and confirms the deployment can store a revision at all.
func (h *Handler) resolveRevisable(w http.ResponseWriter, r *http.Request) (*Resource, *Claims, bool) {
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return nil, nil, false
	}
	if !CanEditResource(*claims, res) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return nil, nil, false
	}
	if h.deps.Versions == nil || h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, msgVersioningUnavailable)
		return nil, nil, false
	}
	return res, claims, true
}

// --- Replace content ---

// handleReplaceContent handles POST /api/v1/resources/{id}/content.
//
// @Summary      Replace resource content
// @Description  Uploads new content for an existing resource, recording a version and keeping the resource ID, URI, and filename stable so existing references and prompt attachments keep resolving. A new version of a file attached to a project's discussion is scanned as the file was, and one the scanner refuses answers 422 and leaves the file as it is.
// @Tags         Resources
// @Accept       multipart/form-data
// @Produce      json
// @Param        id    path      string  true  "Resource ID"
// @Param        change_summary  formData  string  false  "Why the content changed, at most 300 characters, recorded on the version this writes so the version panel says what a revision did. Must precede the file part. Empty for a plain re-upload, which says nothing beyond that the file was replaced"
// @Param        index  formData  string  false  "How search indexes the file from now on: full, metadata or none. Absent keeps the policy the file has. Must precede the file part"  Enums(full, metadata, none)
// @Param        file  formData  file    true  "Replacement file; at most the upload limit set in Admin > Settings > Resources, else resources.managed.max_upload_bytes (default 1 GiB). It must be the last part of the multipart form: it is streamed to blob storage where the walk finds it"
// @Success      200  {object}  resource.revisedResource
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      422  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/content [post]
func (h *Handler) handleReplaceContent(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveRevisable(w, r)
	if !ok {
		return
	}

	mr, limit, canRead := h.openUpload(w, r, "resource revision")
	if !canRead {
		return
	}

	// The fields precede the file part, so what the walk collected is in hand
	// by the time it stops at the file.
	fields := url.Values{}
	file, err := walkUpload(mr, limit, fields)
	if err != nil {
		writeError(w, http.StatusBadRequest, refusalFor(err, limit))
		return
	}
	note := strings.TrimSpace(fields.Get(changeSummaryField))
	if len([]rune(note)) > maxVersionNote {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The note about the version can have at most %d characters.", maxVersionNote))
		return
	}
	// A replacement keeps the file's index policy unless it names one (#2111).
	index := fields.Get("index")
	if index != "" {
		if _, err := indexpolicy.Parse(index); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// The uploaded file's own name is deliberately ignored. The canonical URI
	// embeds the resource's filename, and a revision that changed the URI would
	// break every mcp:resource:<id> citation and prompt attachment pointing at
	// it — the exact breakage this route exists to end.
	// A caller that says why the content changed has it recorded on the
	// version, which is where the version panel reads it from. The correction a
	// table registration saves has always written one; an edit made in the
	// portal is the same kind of event and was indistinguishable from a
	// re-upload without it.
	revised, err := h.storeRevision(r.Context(), res, claims, RevisionUpload{
		Content:       file.body,
		MIMEType:      file.mimeType,
		ChangeSummary: note,
		Index:         index,
	})
	if err != nil {
		writeUploadError(w, err, limit)
		return
	}

	writeJSON(w, http.StatusOK, revised.toldTo(*claims))
	// The URI is unchanged, so this re-registers the same resource with its new
	// type and size and fires resources/list_changed; a client holding the old
	// content re-reads it.
	h.notifyCreate(revised.Resource)
}

// revisedResource is the resource as a revision route answers it: the record,
// and what the revision did to the tables registered over the file (#1536).
// The record is embedded so the response stays the resource every client of
// these routes already reads, with one field beside it.
type revisedResource struct {
	*Resource
	// TableChanges is one sentence per registered table -- followed onto the
	// new version, or pinned and now behind it -- and absent when there are
	// none. It reports what the revision did, which is why it is not named
	// `tables`: those are the rows a caller queries (#1666).
	TableChanges []string `json:"table_changes,omitempty"`
}

// toldTo is the answer as c may read it.
func (r *revisedResource) toldTo(c Claims) *revisedResource {
	return &revisedResource{Resource: r.ToldTo(c), TableChanges: r.TableChanges}
}

// RevisionUpload is the content a revision writes: the bytes, the type they are
// stored under, and the version a restore re-promoted (nil for fresh content).
type RevisionUpload struct {
	// Content is read as it is written, so a replacement crosses the platform
	// without existing in it whole (#1631) -- the same path a create takes. A
	// caller already holding the bytes passes a bytes.Reader over them. Nil
	// records an empty revision.
	Content  io.Reader
	MIMEType string
	// RestoredFrom names the version a restore re-promoted, nil otherwise.
	RestoredFrom *int
	// ChangeSummary says why the content changed, for a revision written on the
	// uploader's behalf. Empty for an upload the uploader picked themselves.
	ChangeSummary string
	// SkipIfSHA256, when set, is the hash of the content the resource holds
	// now. Bytes that hash the same are not recorded: the blob just written is
	// removed and ReviseContent answers errContentUnchanged (#1862).
	SkipIfSHA256 string
	// Metadata is what the writer records about the content (#2057). Nil
	// records none.
	Metadata map[string]any
	// Index changes how search indexes the file (#2111). Empty keeps the
	// policy the resource has.
	Index string
	// Origin is the writer a rule matches the change by; empty reads as an
	// upload unless the caller is a script or the webhook receiver.
	Origin indexpolicy.Origin
	// VisibleFrom and VisibleUntil change when sites show the file (#3253), an
	// ISO 8601 time with its zone or "" to clear it; naming neither keeps
	// the times the file has.
	VisibleFrom, VisibleUntil *string
}

// errContentUnchanged reports a revision that was not recorded because its
// bytes are the ones the resource already holds.
var errContentUnchanged = errors.New("the content is the one the resource already holds")

// ReviseContent writes the bytes to a fresh per-revision key, records the
// revision (which moves the head), prunes beyond the retention cap, and returns
// the updated resource. A failure after the blob is written removes it, so a
// failed revision leaves neither a dangling object nor a moved head.
//
// It is exported because the revision trail is where a corrected copy of a
// resource belongs, and the surface that corrects one is not this handler: a
// registration that has to rewrite a CSV before it can be read as a table
// writes the corrected bytes through here (#1441), so a revision made on
// somebody's behalf is the same kind of revision as one they uploaded, in the
// same trail, with the same retention.
func ReviseContent(
	ctx context.Context, deps Deps, res *Resource, claims *Claims, up RevisionUpload,
) (*Resource, *Version, error) {
	times, err := parseTimes(res, siteTimes{From: up.VisibleFrom, Until: up.VisibleUntil})
	if err != nil {
		return nil, nil, err
	}
	revisionID, err := GenerateID()
	if err != nil {
		return nil, nil, fmt.Errorf("generating revision ID: %w", err)
	}
	key := BuildRevisionS3Key(res.Scope, res.ScopeID, res.ID, revisionID, res.Filename)

	// The size is the write's own count, for the reason a create's is: a
	// streamed body has no declared length, so what reached storage is the
	// only account of it.
	stored, err := storeContent(ctx, deps, key, up.Content, up.MIMEType)
	if err != nil {
		return nil, nil, contentWriteError("resource revision", err)
	}
	if up.SkipIfSHA256 != "" && stored.sha256 == up.SkipIfSHA256 {
		_ = deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key)
		return res, nil, errContentUnchanged
	}
	if err := deps.admitRevision(ctx, *res, key, stored.size); err != nil {
		deps.dropContent(ctx, key)
		return nil, nil, err
	}

	// A revision keeps the policy the resource has unless the writer names
	// one; an empty policy on the revision is what says so to the store.
	var (
		policy   string
		explicit bool
	)
	if up.Index != "" {
		decision, err := decideIndex(deps, indexpolicy.File{
			Path: res.Path, MIMEType: up.MIMEType, SizeBytes: stored.size,
			Scope: string(res.Scope), Origin: originOf(claims, up.Origin),
		}, up.Index)
		if err != nil {
			_ = deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key)
			return nil, nil, err
		}
		policy, explicit = string(decision.Policy), decision.Explicit
	}
	version, err := deps.Versions.AddRevision(ctx, Revision{
		IndexPolicy:   policy,
		IndexExplicit: explicit,
		ResourceID:    res.ID,
		MIMEType:      up.MIMEType,
		SizeBytes:     stored.size,
		S3Key:         key,
		UploaderSub:   claims.Sub,
		UploaderEmail: PersonAddress(*claims),
		RestoredFrom:  up.RestoredFrom,
		ChangeSummary: up.ChangeSummary,
		ContentSHA256: stored.sha256,
		Metadata:      up.Metadata,
		Times:         times,
	})
	if err != nil {
		_ = deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key)
		if isInvalid(err) {
			return nil, nil, err
		}
		slog.Error("resource revision: recording revision failed", msgError, err)
		return nil, nil, fmt.Errorf("recording revision: %w", err)
	}
	slog.Info("resource revision recorded",
		logKeyResourceID, res.ID, // #nosec G706 -- server-generated ID
		pathParamVersion, version.Version,
		"size_bytes", version.SizeBytes,
	)

	noteProducer(ctx, deps, claims, producedby.Write{TargetID: res.ID, Version: version.Version})
	pruneRevisions(ctx, deps, res)

	updated, err := deps.Store.Get(ctx, res.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("reading revised resource: %w", err)
	}
	return updated, version, nil
}

// admitRevision is AdmitRevision asked of the content just stored for res.
func (d Deps) admitRevision(ctx context.Context, res Resource, key string, size int64) error {
	if d.AdmitRevision == nil {
		return nil
	}
	res.S3Key, res.SizeBytes = key, size
	return d.AdmitRevision(ctx, &res)
}

// storeRevision writes a revision through the handler's own dependencies and
// follows the tables registered over the file. The routes report the resource
// and what the revision did to its tables; the version number itself is what
// only a caller acting on somebody's behalf has to say back to them.
func (h *Handler) storeRevision(ctx context.Context, res *Resource, claims *Claims, up RevisionUpload) (*revisedResource, error) {
	updated, version, err := ReviseContent(ctx, h.deps, res, claims, up)
	if err != nil {
		return nil, err
	}
	out := &revisedResource{Resource: updated}
	if h.deps.OnRevised != nil {
		out.TableChanges = h.deps.OnRevised(ctx, res.ID, version.Version)
	}
	return out, nil
}

// pruneRevisions enforces the retention cap, deleting the blobs of the versions
// the store dropped and the tiles drawn beside them (#1903). A tile the row
// still names is kept: it is served until the new head is drawn, which removes
// it then. It is best-effort on purpose: the revision itself has already
// committed, and failing the caller's request because an old object could not
// be removed would turn a storage-cleanup problem into a failed edit. A blob
// left behind is logged so it can be reclaimed.
func pruneRevisions(ctx context.Context, deps Deps, res *Resource) {
	resourceID := res.ID
	pruned, err := deps.Versions.PruneVersions(ctx, resourceID, NormalizeMaxVersions(deps.MaxVersions))
	if err != nil {
		slog.Warn("resource revision: pruning old versions failed", msgError, err,
			logKeyResourceID, resourceID) // #nosec G706 -- server-generated ID
		return
	}
	for _, v := range pruned {
		if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, v.S3Key); err != nil {
			slog.Warn("resource revision: pruned version blob not deleted", msgError, err,
				logKeyResourceID, resourceID, // #nosec G706 -- server-generated ID
				pathParamVersion, v.Version)
			continue
		}
		slog.Debug("resource revision: pruned version blob",
			logKeyResourceID, resourceID, pathParamVersion, v.Version) // #nosec G706 -- server-generated ID
		for _, key := range tileKeysBeside(v.S3Key) {
			if key == res.ThumbnailS3Key || key == res.ThumbnailDarkS3Key {
				continue
			}
			if err := deps.S3Client.DeleteObject(ctx, deps.S3Bucket, key); err != nil {
				slog.Warn("resource revision: pruned version tile not deleted", msgError, err,
					logKeyResourceID, resourceID, // #nosec G706 -- server-generated ID
					pathParamVersion, v.Version)
			}
		}
	}
}

// --- Version history ---

// handleListVersions handles GET /api/v1/resources/{id}/versions.
//
// @Summary      List resource versions
// @Description  Lists the recorded content revisions of a resource, newest first.
// @Tags         Resources
// @Produce      json
// @Param        id   path  string  true  "Resource ID"
// @Success      200  {object}  resource.versionListResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/versions [get]
func (h *Handler) handleListVersions(w http.ResponseWriter, r *http.Request) {
	res, _, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}
	if h.deps.Versions == nil {
		writeError(w, http.StatusServiceUnavailable, msgVersioningUnavailable)
		return
	}

	versions, err := h.deps.Versions.ListVersions(r.Context(), res.ID)
	if err != nil {
		slog.Error("resource versions: list failed", msgError, err)
		writeError(w, http.StatusInternalServerError, "listing versions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"versions":     versions,
		"current":      currentVersion(versions, res.S3Key),
		"max_versions": h.maxVersions(),
	})
}

// currentVersion returns the version number whose blob the resource head points
// at, or 0 when the trail records none (a resource whose history was pruned
// away cannot happen — the head's row is never pruned — so 0 means the store
// has no rows for it at all).
func currentVersion(versions []Version, headKey string) int {
	for _, v := range versions {
		if v.S3Key == headKey {
			return v.Version
		}
	}
	return 0
}

// versionListResponse is the JSON envelope returned by the versions endpoint.
// Used by swagger annotations only.
type versionListResponse struct { //nolint:unused // swagger model
	Versions    []Version `json:"versions"`
	Current     int       `json:"current" example:"3"`
	MaxVersions int       `json:"max_versions" example:"10"`
}

// handleGetVersionContent handles GET /api/v1/resources/{id}/versions/{version}/content.
//
// @Summary      Download a resource version
// @Description  Downloads the content of one recorded revision.
// @Tags         Resources
// @Produce      octet-stream
// @Param        id       path  string  true  "Resource ID"
// @Param        version  path  int     true  "Version number"
// @Success      200  {file}  binary
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/versions/{version}/content [get]
func (h *Handler) handleGetVersionContent(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}
	version, v, ok := h.resolveVersion(w, r, res)
	if !ok {
		return
	}

	h.recordRead(r.Context(), res, claims, SurfaceDownload, version)
	// The served name carries the version: every revision shares the resource's
	// filename, so downloading two of them would otherwise land two different
	// files under one name.
	opts := blobserve.Options{
		Name:        fmt.Sprintf("v%d-%s", version, res.DownloadName()),
		ContentType: v.MIMEType,
		ModTime:     v.CreatedAt,
	}
	// Read by range, as the current content is (#2395).
	if v.MIMEType != "" && blobserve.ServeRanged(w, r, opts, blobserve.Object{
		Store: h.deps.S3Client, Bucket: h.deps.S3Bucket, Key: v.S3Key, Size: v.SizeBytes,
	}) {
		return
	}

	body, contentType, err := h.deps.S3Client.GetObject(r.Context(), h.deps.S3Bucket, v.S3Key)
	if err != nil {
		slog.Error("resource version content: s3 get failed", msgError, err)
		if IsObjectNotFound(err) {
			writeError(w, http.StatusNotFound, msgContentMissing)
			return
		}
		writeError(w, http.StatusInternalServerError, msgContentUnavailable)
		return
	}
	opts.ContentType = cmp.Or(contentType, v.MIMEType)
	opts.Data = body
	blobserve.Serve(w, r, opts)
}

// resolveVersion parses the version path parameter and loads that revision,
// reporting the storage and not-found conditions.
func (h *Handler) resolveVersion(w http.ResponseWriter, r *http.Request, res *Resource) (int, *Version, bool) {
	if h.deps.Versions == nil || h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, msgVersioningUnavailable)
		return 0, nil, false
	}
	version, err := strconv.Atoi(r.PathValue(pathParamVersion))
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "invalid version")
		return 0, nil, false
	}
	v, err := h.deps.Versions.GetVersion(r.Context(), res.ID, version)
	if err != nil {
		if IsNotFound(err) {
			writeError(w, http.StatusNotFound, msgNotFound)
			return 0, nil, false
		}
		slog.Error("resource version: read failed", msgError, err)
		writeError(w, http.StatusInternalServerError, "reading version")
		return 0, nil, false
	}
	return version, v, true
}

// handleRestoreVersion handles POST /api/v1/resources/{id}/versions/{version}/restore.
//
// @Summary      Restore a resource version
// @Description  Re-promotes a prior revision's content as a new head revision. The resource ID, URI, and filename are unchanged, and the trail records which version was restored.
// @Tags         Resources
// @Produce      json
// @Param        id       path  string  true  "Resource ID"
// @Param        version  path  int     true  "Version number to restore"
// @Success      200  {object}  resource.revisedResource
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      422  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/versions/{version}/restore [post]
func (h *Handler) handleRestoreVersion(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveRevisable(w, r)
	if !ok {
		return
	}
	version, v, ok := h.resolveVersion(w, r, res)
	if !ok {
		return
	}

	body, _, err := h.deps.S3Client.GetObject(r.Context(), h.deps.S3Bucket, v.S3Key)
	if err != nil {
		slog.Error("resource restore: s3 get failed", msgError, err)
		writeError(w, http.StatusInternalServerError, "retrieving version content")
		return
	}

	// The restore writes the old bytes forward as a new revision rather than
	// rewinding the head, so the trail stays append-only and the restored
	// content is itself restorable.
	// Whether an export cut the restored content comes back with it (#2057).
	revised, err := h.storeRevision(r.Context(), res, claims, RevisionUpload{
		Content: bytes.NewReader(body), MIMEType: v.MIMEType, RestoredFrom: &version,
		Metadata: exporttrunc.Carry(v.Metadata),
	})
	if err != nil {
		// A storage refusal answers 503 here for the reason it does on the two
		// write routes: the cause is outside the platform and nothing was
		// written, so retrying is the response, not checking for a half-made
		// revision. There is no ceiling to reach -- the bytes came from a
		// version this deployment already accepted. A version of a discussion's
		// file the scanner no longer finds clean is refused (#3595).
		writeUploadError(w, err, 0)
		return
	}

	writeJSON(w, http.StatusOK, revised.toldTo(*claims))
	h.notifyCreate(revised.Resource)
}

// --- Read recording ---

// recordRead reports a served read to the bound recorder. No-op without one
// (audit disabled, or no database), and never fails the read.
func (h *Handler) recordRead(ctx context.Context, res *Resource, claims *Claims, surface string, version int) {
	if h.deps.ReadRecorder == nil {
		return
	}
	h.deps.ReadRecorder.RecordRead(ctx, ReadEvent{
		ResourceID: res.ID,
		URI:        res.URI,
		Surface:    surface,
		Version:    version,
		UserID:     claims.Sub,
		UserEmail:  claims.Email,
	})
}

// applyUsage fills the resource's audit-derived usage from the bound reader.
// No-op without one; a read failure logs and leaves usage absent rather than
// failing the caller's read, because usage is decoration on a detail view and
// the metadata is what was asked for.
func (h *Handler) applyUsage(ctx context.Context, res *Resource) {
	if h.deps.Usage == nil || res == nil {
		return
	}
	usage, err := h.deps.Usage.ResourceUsage(ctx, []string{res.ID})
	if err != nil {
		slog.Warn("resource usage: read failed", msgError, err)
		return
	}
	if u, ok := usage[res.ID]; ok {
		res.Usage = &u
	}
}
