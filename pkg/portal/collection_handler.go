package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachapi"
)

// Common error messages for collection handlers.
const (
	errCollectionNotFound = "collection not found"
	errCollectionDeleted  = "collection has been deleted"
	errInvalidRequestBody = "invalid request body"
)

// --- Create Collection ---

type createCollectionRequest struct {
	Name        string `json:"name" example:"Q4 Analysis"`
	Description string `json:"description,omitempty" example:"Quarterly analysis collection"`
	// AssetID, when set, makes the asset the new collection's first item, in
	// one untitled section (#2260). The caller must be able to open it.
	AssetID string `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// createCollection handles POST /api/v1/portal/collections.
//
// @Summary      Create collection
// @Description  Creates a new collection for the current user. With asset_id, the asset is the collection's first item, in one untitled section.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        body  body  createCollectionRequest  true  "Collection details"
// @Success      201  {object}  portaldomain.Collection
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections [post]
func (h *Handler) createCollection(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	var req createCollectionRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}

	if err := ValidateCollectionName(req.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := ValidateCollectionDescription(req.Description); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.AssetID != "" {
		if status, msg := h.assetAddable(r.Context(), req.AssetID, user); status != 0 {
			writeError(w, status, msg)
			return
		}
	}

	coll := Collection{
		ID:          uuid.New().String(),
		OwnerID:     user.UserID,
		OwnerEmail:  user.Email,
		Name:        req.Name,
		Description: req.Description,
	}

	if err := h.deps.CollectionStore.Insert(r.Context(), coll); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create collection")
		return
	}
	if err := h.seedCollection(r.Context(), coll.ID, req.AssetID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to add the asset to the new collection")
		return
	}

	// Re-read to get server-generated timestamps.
	created, err := h.deps.CollectionStore.Get(r.Context(), coll.ID)
	if err != nil {
		writeJSON(w, http.StatusCreated, coll)
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

// --- List Collections ---

type listCollectionsResponse struct {
	Data           []portaldomain.Collection `json:"data"`
	Total          int                       `json:"total" example:"10"`
	Limit          int                       `json:"limit" example:"20"`
	Offset         int                       `json:"offset" example:"0"`
	ShareSummaries map[string]ShareSummary   `json:"share_summaries,omitempty"`
	// Permissions is the caller's share permission on each listed collection
	// they do not own (#2500).
	Permissions map[string]portaldomain.SharePermission `json:"permissions,omitempty"`
}

// listCollections handles GET /api/v1/portal/collections.
//
// @Summary      List collections
// @Description  Returns paginated collections the current user can open in the given scope: mine (owned, the default), shared (named by an active collection share to them, their address or their persona) or all. share_summaries covers the collections the caller owns; permissions gives the caller's permission on each one they do not.
// @Tags         Collections
// @Produce      json
// @Param        scope   query  string   false  "mine, shared or all (default: mine)"  Enums(mine, shared, all)
// @Param        owner   query  []string false  "Filter by owner address; repeat it for several"  collectionFormat(multi)
// @Param        search  query  string   false  "Search term"
// @Param        limit   query  integer  false  "Results per page (default: 20)"
// @Param        offset  query  integer  false  "Offset for pagination (default: 0)"
// @Param        sort    query  string   false  "Sort column (default: updated_at)"  Enums(updated_at, created_at, name)
// @Param        dir     query  string   false  "Sort direction (default: desc)"     Enums(asc, desc)
// @Success      200  {object}  listCollectionsResponse
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections [get]
func (h *Handler) listCollections(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	filter := CollectionFilter{Reach: reachapi.Reach(r, user, portaldomain.ScopeMine), Owners: reachapi.Owners(r)}
	filter.SortBy, filter.SortDir = sortParams(r)
	if v := r.URL.Query().Get("search"); v != "" {
		filter.Search = v
	}
	if v := r.URL.Query().Get(paramLimit); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			filter.Limit = n
		}
	}
	if v := r.URL.Query().Get(paramOffset); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			filter.Offset = n
		}
	}

	collections, total, err := h.deps.CollectionStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list collections")
		return
	}

	if collections == nil {
		collections = []Collection{}
	}

	// Share summaries are the owner's to see, so only owned rows carry one.
	summaries, _ := h.deps.ShareStore.ListActiveCollectionShareSummaries(r.Context(), reachapi.OwnedCollectionIDs(collections, user))

	writeJSON(w, http.StatusOK, listCollectionsResponse{
		Data:           collections,
		Total:          total,
		Limit:          filter.EffectiveLimit(),
		Offset:         filter.Offset,
		ShareSummaries: summaries,
		Permissions:    h.reach.CollectionPermissions(r.Context(), collections, user),
	})
}

// --- Get Collection ---

// getCollectionResponse is the response for GET /api/v1/portal/collections/{id}.
//
// CanEdit and CanManage are the two authorities the collection routes actually
// gate on, resolved once by the server and reported to the reader so the page
// offers exactly the actions that will succeed. IsOwner remains what it says —
// whose collection this is — and is no longer a stand-in for what may be done
// with it: an Editor may edit but not manage, and an admin may do both without
// owning it.
type getCollectionResponse struct {
	portaldomain.Collection
	IsOwner         bool                         `json:"is_owner" example:"true"`
	SharePermission portaldomain.SharePermission `json:"share_permission,omitempty" example:"viewer"`
	// CanEdit reports the right to change the collection itself: its name,
	// description, settings, sections and thumbnail.
	CanEdit bool `json:"can_edit" example:"true"`
	// CanManage reports owner authority: delete, share, and read the share list.
	CanManage bool `json:"can_manage" example:"true"`
}

// getCollection handles GET /api/v1/portal/collections/{id}.
//
// @Summary      Get collection
// @Description  Returns a single collection by ID. Non-owners need share access.
// @Tags         Collections
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {object}  getCollectionResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id} [get]
func (h *Handler) getCollection(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	coll, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errCollectionNotFound)
		return
	}
	if coll.DeletedAt != nil {
		writeError(w, http.StatusGone, errCollectionDeleted)
		return
	}

	isOwner := coll.OwnerID == user.UserID

	// If not owner, check if the user has share access.
	var perm SharePermission
	if !isOwner {
		perm = h.collectionSharePermission(r, id, user)
		if perm == "" {
			writeError(w, http.StatusForbidden, errAccessDenied)
			return
		}
	}

	if coll.Sections == nil {
		coll.Sections = []CollectionSection{}
	}
	for i := range coll.Sections {
		if coll.Sections[i].Items == nil {
			coll.Sections[i].Items = []CollectionItem{}
		}
	}

	canManage := h.access.CanManage(coll.OwnerID, user)
	writeJSON(w, http.StatusOK, getCollectionResponse{
		Collection:      *coll,
		IsOwner:         isOwner,
		SharePermission: perm,
		CanEdit:         canManage || access.GrantsEdit(perm),
		CanManage:       canManage,
	})
}

// collectionSharePermission returns the highest share permission for a user on a collection.
func (h *Handler) collectionSharePermission(r *http.Request, collectionID string, user *User) SharePermission {
	return h.access.CollectionSharePermission(r.Context(), collectionID, user)
}

// userCanViewCollection reports whether the user may view the collection (owner or
// any share), without writing an HTTP response.
func (h *Handler) userCanViewCollection(r *http.Request, c *Collection, user *User) bool {
	return h.access.CanViewCollection(r.Context(), c, user)
}

// --- Update Collection ---

// updateCollectionRequest is one save of a collection. A part left out keeps
// what is stored; config and sections, when sent, replace what is stored.
type updateCollectionRequest struct {
	Name        *string           `json:"name,omitempty" example:"Updated Collection Name"`
	Description *string           `json:"description,omitempty" example:"Updated description"`
	Config      *CollectionConfig `json:"config,omitempty"`
	Sections    *[]sectionInput   `json:"sections,omitempty"`
}

// editableCollection reads the collection the request names, for a caller who
// may edit it. It answers the request itself and returns nil otherwise;
// refusal is what a caller without edit rights is told.
func (h *Handler) editableCollection(w http.ResponseWriter, r *http.Request, refusal string) (coll *Collection, user *User) {
	user = GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, nil
	}
	coll, err := h.deps.CollectionStore.Get(r.Context(), r.PathValue(pathKeyID))
	if err != nil {
		writeError(w, http.StatusNotFound, errCollectionNotFound)
		return nil, nil
	}
	if !h.access.CanEditCollection(r.Context(), coll, user) {
		writeError(w, http.StatusForbidden, refusal)
		return nil, nil
	}
	return coll, user
}

// writeStoredCollection answers a finished write with the collection as it is
// now stored.
func (h *Handler) writeStoredCollection(w http.ResponseWriter, r *http.Request, id string) {
	updated, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch updated collection")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// updateCollection handles PUT /api/v1/portal/collections/{id}.
//
// @Summary      Update collection
// @Description  Updates a collection's name, description, display configuration and sections. A field left out is unchanged; sections, when sent, replace every section. All of it is saved, or none of it is. The owner, an admin, or a collection Editor.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        id    path  string                    true  "Collection ID"
// @Param        body  body  updateCollectionRequest    true  "Fields to update"
// @Success      200  {object}  portaldomain.Collection
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id} [put]
func (h *Handler) updateCollection(w http.ResponseWriter, r *http.Request) {
	coll, user := h.editableCollection(w, r, "only the owner or an editor can update this collection")
	if coll == nil {
		return
	}

	var req updateCollectionRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}

	name, description, valErr := ResolveCollectionUpdate(coll, req.Name, req.Description)
	if valErr != nil {
		writeError(w, http.StatusBadRequest, valErr.Error())
		return
	}

	edit := portaldomain.CollectionEdit{Name: name, Description: description, Config: req.Config}
	if req.Sections != nil {
		sections, status, msg := h.resolveSections(r.Context(), coll, user, *req.Sections)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
		edit.Sections = sections
	}
	if err := h.saveCollection(r.Context(), coll.ID, edit); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update collection")
		return
	}

	h.writeStoredCollection(w, r, coll.ID)
}

// saveCollection writes the edit in one step. A store that cannot is refused
// an edit it would have to write in parts.
func (h *Handler) saveCollection(ctx context.Context, id string, edit portaldomain.CollectionEdit) error {
	var err error
	if saver, ok := h.deps.CollectionStore.(portaldomain.CollectionSaver); edit.Config == nil && edit.Sections == nil {
		err = h.deps.CollectionStore.Update(ctx, id, edit.Name, edit.Description)
	} else if ok {
		err = saver.Save(ctx, id, edit)
	} else {
		err = errors.New("the store cannot save every part at once")
	}
	if err != nil {
		return fmt.Errorf("saving collection: %w", err)
	}
	return nil
}

// ResolveCollectionUpdate merges a partial name/description update over an
// existing collection and validates the result, returning the values to store.
// A nil field leaves the stored value untouched, which the store's full-record
// Update requires the caller to resolve.
//
// It is exported because the admin route updates the same collections under a
// different authorization rule (#1292): one merge means an admin edit can never
// write a name or description the owner's own edit would have refused.
func ResolveCollectionUpdate(coll *Collection, name, description *string) (resolvedName, resolvedDesc string, err error) {
	resolvedName = coll.Name
	if name != nil {
		resolvedName = *name
		if err := ValidateCollectionName(resolvedName); err != nil {
			return "", "", err
		}
	}

	resolvedDesc = coll.Description
	if description != nil {
		resolvedDesc = *description
		if err := ValidateCollectionDescription(resolvedDesc); err != nil {
			return "", "", err
		}
	}

	return resolvedName, resolvedDesc, nil
}

// --- Delete Collection ---

// deleteCollection handles DELETE /api/v1/portal/collections/{id}.
//
// @Summary      Delete collection
// @Description  Soft-deletes a collection. The owner or an admin; an Editor share does not grant deletion.
// @Tags         Collections
// @Param        id  path  string  true  "Collection ID"
// @Success      204
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id} [delete]
func (h *Handler) deleteCollection(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	coll, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errCollectionNotFound)
		return
	}
	// Deleting is owner authority, not editing: an Editor share never destroys
	// the collection it was granted on.
	if !h.access.CanManage(coll.OwnerID, user) {
		writeError(w, http.StatusForbidden, "only the owner can delete this collection")
		return
	}

	if err := h.deps.CollectionStore.SoftDelete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete collection")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// --- Update Config ---

// updateCollectionConfig handles PUT /api/v1/portal/collections/{id}/config.
//
// @Summary      Update collection config
// @Description  Updates the collection's display configuration. The owner, an admin, or a collection Editor.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        id    path  string            true  "Collection ID"
// @Param        body  body  portaldomain.CollectionConfig  true  "Configuration object"
// @Success      200  {object}  portaldomain.Collection
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/config [put]
func (h *Handler) updateCollectionConfig(w http.ResponseWriter, r *http.Request) {
	coll, _ := h.editableCollection(w, r, "only the owner or an editor can update collection settings")
	if coll == nil {
		return
	}

	var config CollectionConfig
	if err := httpjson.DecodeBody(w, r, &config, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}

	if err := h.deps.CollectionStore.UpdateConfig(r.Context(), coll.ID, config); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update config")
		return
	}

	h.writeStoredCollection(w, r, coll.ID)
}

// --- Set Sections ---

type setSectionsRequest struct {
	Sections []sectionInput `json:"sections"`
}

type sectionInput struct {
	Title       string      `json:"title" example:"Key Findings"`
	Description string      `json:"description,omitempty" example:"Summary of key findings"`
	Items       []itemInput `json:"items"`
}

type itemInput struct {
	AssetID string `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// setCollectionSections handles PUT /api/v1/portal/collections/{id}/sections.
//
// @Summary      Set collection sections
// @Description  Replaces all sections and items in a collection. The owner, an admin, or a collection Editor.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Collection ID"
// @Param        body  body  setSectionsRequest  true  "Sections with items"
// @Success      200  {object}  portaldomain.Collection
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/sections [put]
func (h *Handler) setCollectionSections(w http.ResponseWriter, r *http.Request) {
	coll, user := h.editableCollection(w, r, "only the owner or an editor can modify sections")
	if coll == nil {
		return
	}

	var req setSectionsRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}

	sections, status, msg := h.resolveSections(r.Context(), coll, user, req.Sections)
	if status != 0 {
		writeError(w, status, msg)
		return
	}

	if err := h.deps.CollectionStore.SetSections(r.Context(), coll.ID, sections); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update sections")
		return
	}

	h.writeStoredCollection(w, r, coll.ID)
}

// resolveSections validates the sections a write sends, answering a refusal as
// a status and its text, or a zero status when they may be stored.
func (h *Handler) resolveSections(ctx context.Context, coll *Collection, user *User, inputs []sectionInput) (sections []CollectionSection, status int, msg string) {
	sections, err := convertSectionInputs(inputs)
	if err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	// The collection's share opens every asset it holds, so each asset this
	// write adds must be one the caller may add, as Add to collection checks.
	for _, assetID := range portaldomain.AddedAssets(coll, sections) {
		if status, msg := h.assetAddable(ctx, assetID, user); status != 0 {
			return nil, status, fmt.Sprintf("asset %s: %s", assetID, msg)
		}
	}
	return sections, 0, ""
}

// convertSectionInputs validates and converts section inputs to domain types.
func convertSectionInputs(inputs []sectionInput) ([]CollectionSection, error) {
	sections := make([]CollectionSection, len(inputs))
	for i, s := range inputs {
		if err := ValidateSectionTitle(s.Title); err != nil {
			return nil, fmt.Errorf("section %d: %s", i, err.Error())
		}
		if err := ValidateSectionDescription(s.Description); err != nil {
			return nil, fmt.Errorf("section %d: %s", i, err.Error())
		}

		items := make([]CollectionItem, len(s.Items))
		for j, item := range s.Items {
			if item.AssetID == "" {
				return nil, fmt.Errorf("section %d, item %d: asset_id is required", i, j)
			}
			items[j] = CollectionItem{
				ID:      uuid.New().String(),
				AssetID: item.AssetID,
			}
		}

		sections[i] = CollectionSection{
			ID:          uuid.New().String(),
			Title:       s.Title,
			Description: s.Description,
			Items:       items,
		}
	}

	// Validate totals.
	if err := ValidateSections(sections); err != nil {
		return nil, err
	}

	return sections, nil
}

// --- Collection Thumbnail ---

// getCollectionThumbnail handles GET /api/v1/portal/collections/{id}/thumbnail.
//
// @Summary      Get collection thumbnail
// @Description  Downloads the collection's PNG thumbnail image. The dark variant is the mosaic of the members' dark tiles, and is the light mosaic for a collection composed before it had one.
// @Tags         Collections
// @Produce      png
// @Param        id  path  string  true  "Collection ID"
// @Param        variant  query  string  false  "Thumbnail variant"  Enums(light, dark)
// @Success      200  {file}  binary
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/thumbnail [get]
func (h *Handler) getCollectionThumbnail(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	variant, ok := parseThumbnailVariant(w, r)
	if !ok {
		return
	}
	id := r.PathValue(pathKeyID)
	coll, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil || coll.ThumbnailS3Key == "" {
		writeError(w, http.StatusNotFound, "thumbnail not found")
		return
	}

	if coll.OwnerID != user.UserID {
		perm := h.collectionSharePermission(r, id, user)
		if perm == "" {
			writeError(w, http.StatusForbidden, errAccessDenied)
			return
		}
	}

	if h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	data, contentType, err := h.collectionMosaic(r, coll, variant)
	if err != nil {
		writeError(w, http.StatusNotFound, "thumbnail not found")
		return
	}

	w.Header().Set(headerContentType, contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) // #nosec G705 -- content served from S3, content-type set by uploader
}

// collectionMosaic reads one variant of a collection's mosaic. The dark mosaic
// is stored beside the light one rather than recorded (#1789), so a collection
// composed before it had one is served its light mosaic in both modes until
// the renderer composes it again.
func (h *Handler) collectionMosaic(r *http.Request, coll *Collection, variant string) (data []byte, contentType string, err error) {
	if variant == thumbnailVariantDark {
		key := portaldomain.CollectionDarkThumbnailKey(coll.ThumbnailS3Key)
		if data, contentType, err = h.deps.S3Client.GetObject(r.Context(), h.deps.S3Bucket, key); err == nil {
			return data, contentType, nil
		}
	}
	data, contentType, err = h.deps.S3Client.GetObject(r.Context(), h.deps.S3Bucket, coll.ThumbnailS3Key)
	if err != nil {
		return nil, "", fmt.Errorf("reading the collection's mosaic: %w", err)
	}
	return data, contentType, nil
}

// --- Collection Sharing ---

// createCollectionShare handles POST /api/v1/portal/collections/{id}/shares.
//
// @Summary      Create collection share
// @Description  Creates a share link or user-targeted share for a collection. A person or persona already holding a share has its permission changed instead (200, outcome changed, or unchanged when there was nothing to change, #3187). The owner or an admin; an Editor share does not grant re-sharing.
// @Tags         Shares
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Collection ID"
// @Param        body  body  createShareRequest  true  "Share configuration"
// @Success      200  {object}  shareResponse
// @Success      201  {object}  shareResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/shares [post]
func (h *Handler) createCollectionShare(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	coll, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errCollectionNotFound)
		return
	}
	// Sharing is owner authority, not editing: an Editor share never grants the
	// right to hand that access on to someone else.
	if !h.access.CanManage(coll.OwnerID, user) {
		writeError(w, http.StatusForbidden, "only the owner can share this collection")
		return
	}
	if !h.sharingAllowed(user) {
		writeError(w, http.StatusForbidden, access.ErrSharingNotAllowed)
		return
	}

	var req createShareRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidRequestBody)
		return
	}

	if !h.allowedSharePersona(w, user, req) {
		return
	}
	share, buildErr := h.buildGrant(r.Context(), shareTarget{CollectionID: id}, user.Email, req)
	if buildErr != nil {
		writeError(w, http.StatusBadRequest, buildErr.Error())
		return
	}

	granted, err := assetshare.Grant(r.Context(), h.deps.ShareStore, &share, req.Permission != "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create share")
		return
	}

	if req.wantsNotify() && granted.Tells(share) {
		h.notifyShareRecipients(r.Context(), &share, ShareEvent{
			Kind: "collection", ItemID: coll.ID, ItemTitle: coll.Name, Message: req.Message,
		})
	}
	h.writeGranted(w, share, granted)
}

// listCollectionShares handles GET /api/v1/portal/collections/{id}/shares.
//
// @Summary      List collection shares
// @Description  Returns all shares for a collection. The owner or an admin.
// @Tags         Shares
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {array}   Share
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/shares [get]
func (h *Handler) listCollectionShares(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	coll, err := h.deps.CollectionStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errCollectionNotFound)
		return
	}
	// Who else holds access is share management, which stays with the owner and
	// admins for the same reason creating a share does.
	if !h.access.CanManage(coll.OwnerID, user) {
		writeError(w, http.StatusForbidden, "only the owner can view shares for this collection")
		return
	}

	shares, err := h.deps.ShareStore.ListByCollection(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list shares")
		return
	}

	if shares == nil {
		shares = []Share{}
	}
	writeJSON(w, http.StatusOK, shares)
}

// --- Shared Collections With Me ---

type listSharedCollectionsResponse struct {
	Data   []SharedCollection `json:"data"`
	Total  int                `json:"total" example:"5"`
	Limit  int                `json:"limit" example:"20"`
	Offset int                `json:"offset" example:"0"`
}

// listSharedCollections handles GET /api/v1/portal/shared-collections.
//
// @Summary      List collections shared with me
// @Description  Returns paginated collections that other users have shared with the current user.
// @Tags         Shares
// @Produce      json
// @Param        limit   query  integer  false  "Results per page (default: 20)"
// @Param        offset  query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  listSharedCollectionsResponse
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/shared-collections [get]
func (h *Handler) listSharedCollections(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	limit := defaultLimit
	if v := r.URL.Query().Get(paramLimit); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	var offset int
	if v := r.URL.Query().Get(paramOffset); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}

	collections, total, err := h.deps.ShareStore.ListSharedCollectionsWithUser(r.Context(), user.UserID, user.Email, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list shared collections")
		return
	}

	if collections == nil {
		collections = []SharedCollection{}
	}

	writeJSON(w, http.StatusOK, listSharedCollectionsResponse{
		Data:   collections,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	})
}
