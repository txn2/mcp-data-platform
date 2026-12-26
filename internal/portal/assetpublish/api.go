package assetpublish

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Refusals the routes answer with.
const (
	errNoEdit  = "only the owner or an editor can publish this asset"
	errBadBody = "invalid request body"
	errStore   = "the published version could not be saved"
)

// maxBody bounds a publish request body.
const maxBody = 1 << 10

// API serves an asset's published-version routes.
type API struct {
	svc  *Service
	gate assetstatus.Gate
}

// Mount returns the hook pkg/portal registers the published-version routes
// through.
func Mount(svc *Service, assets portaldomain.AssetStore) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		api := &API{svc: svc, gate: assetstatus.Gate{Assets: assets, Access: checker}}
		mux.HandleFunc("PUT /api/v1/portal/assets/{id}/published-version", api.publish)
		mux.HandleFunc("POST /api/v1/portal/assets/{id}/published-version/latest", api.publishLatest)
		mux.HandleFunc("DELETE /api/v1/portal/assets/{id}/published-version", api.unpublish)
	}
}

// publishRequest is the body of a publish.
type publishRequest struct {
	// Version is the version readers are served from now on.
	Version int `json:"version" example:"3"`
}

// latestRequest is the body of a publish of the newest version; it may be left
// out.
type latestRequest struct {
	// Version is the version that was looked at. When a newer one was saved
	// since, nothing is published. Without it the newest is published.
	Version int `json:"version,omitempty" example:"3"`
}

// publish publishes one version of an asset.
//
// @Summary      Publish a version of an asset
// @Description  Makes one version of an asset the version its readers (viewer shares, persona shares, a collection's shares, share links) are served from every content route, while the owner and editors keep seeing the newest (#2510). The owner, an administrator and an editor may publish. An asset in a released application is served its release's version and answers 409.
// @Tags         Portal
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Asset ID"
// @Param        body  body  publishRequest  true  "Version"
// @Success      200  {object}  portaldomain.Asset
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/published-version [put]
func (a *API) publish(w http.ResponseWriter, r *http.Request) {
	asset, user := a.editable(w, r)
	if asset == nil {
		return
	}
	var req publishRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil || req.Version < 1 {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return
	}
	_, err := a.svc.Publish(r.Context(), asset, req.Version, assetstatus.Actor(user))
	a.answer(w, r, asset.ID, err)
}

// publishLatest publishes an asset's newest version.
//
// @Summary      Publish an asset's newest version
// @Description  Makes the asset's newest version the one its readers are served (#2510). Versions saved later are seen by the owner and editors only, until the next publish. With version, the one that was looked at, nothing is published when a newer one was saved since: 409 with both. The owner, an administrator and an editor may publish.
// @Tags         Portal
// @Accept       json
// @Produce      json
// @Param        id    path  string         true   "Asset ID"
// @Param        body  body  latestRequest  false  "The version that was looked at"
// @Success      200  {object}  portaldomain.Asset
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Newer
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/published-version/latest [post]
func (a *API) publishLatest(w http.ResponseWriter, r *http.Request) {
	asset, user := a.editable(w, r)
	if asset == nil {
		return
	}
	var req latestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); (err != nil && !errors.Is(err, io.EOF)) || req.Version < 0 {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return
	}
	_, err := a.svc.PublishLatest(r.Context(), asset, req.Version, assetstatus.Actor(user))
	a.answer(w, r, asset.ID, err)
}

// unpublish stops pinning an asset's published version.
//
// @Summary      Stop pinning an asset's published version
// @Description  Clears the asset's published version, so every reader is served the newest again (#2510). The owner, an administrator and an editor may do so.
// @Tags         Portal
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  portaldomain.Asset
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/published-version [delete]
func (a *API) unpublish(w http.ResponseWriter, r *http.Request) {
	asset, user := a.editable(w, r)
	if asset == nil {
		return
	}
	_, err := a.svc.Unpublish(r.Context(), asset, assetstatus.Actor(user))
	a.answer(w, r, asset.ID, err)
}

// editable resolves an asset the caller may open and edit: the owner, an
// administrator, or an editor by a direct share or a collection's. It writes
// the refusal and returns nil otherwise. The status routes' edit check reads
// a direct share alone; publishing follows the content routes, where a
// collection's editor share makes an editor too.
func (a *API) editable(w http.ResponseWriter, r *http.Request) (*portaldomain.Asset, *access.User) {
	asset, user := a.gate.Resolve(w, r, false, "")
	if asset == nil {
		return nil, nil
	}
	if !a.gate.Access.EditsAsset(r.Context(), asset, user) {
		httpjson.WriteError(w, http.StatusForbidden, errNoEdit)
		return nil, nil
	}
	return asset, user
}

// answer writes the refusal for a service error, or the asset as it now
// reads.
func (a *API) answer(w http.ResponseWriter, r *http.Request, id string, err error) {
	switch {
	case err == nil:
	case basedon.Write(w, err):
		return
	case errors.Is(err, ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, ErrReleased):
		httpjson.WriteError(w, http.StatusConflict, ErrReleased.Error())
		return
	case errors.Is(err, ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
		return
	default:
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	asset, err := a.gate.Assets.Get(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, asset)
}
