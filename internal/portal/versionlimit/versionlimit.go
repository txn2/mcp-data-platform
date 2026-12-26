// Package versionlimit says what a limit on the versions of an asset would
// delete, before it is saved (#3365).
package versionlimit

import (
	"database/sql"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalversions"
)

// Kept is what a limit on the versions of an asset does.
type Kept struct {
	// Keep is the limit in force: the one asked about, or the platform's.
	// 0 keeps every version.
	Keep int `json:"keep" example:"20"`
	// Deletes is how many versions are deleted when the next one is saved.
	Deletes int `json:"deletes" example:"34"`
}

// Mount adds the route that says what a limit on versions deletes.
// platform is the limit of an asset without its own.
func Mount(db *sql.DB, assets portaldomain.AssetStore, platform *int) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		mux.HandleFunc("GET /api/v1/portal/assets/{id}/versions/keep-preview", (&keeper{db, assets, checker, platform}).preview)
	}
}

type keeper struct {
	db       *sql.DB
	assets   portaldomain.AssetStore
	access   *access.Checker
	platform *int
}

// preview handles GET /api/v1/portal/assets/{id}/versions/keep-preview.
//
// @Summary      What a limit on versions deletes
// @Description  How many versions are deleted when the next one is saved and the newest keep are kept (#3365). Nothing is changed. A version readers are served, a release pins or a run reads is kept past the limit and not counted. Without keep, the platform's own limit. For people who can change the asset.
// @Tags         Assets
// @Produce      json
// @Param        id    path   string  true   "Asset ID"
// @Param        keep  query  int     false  "Versions to keep, 0 for all"
// @Success      200  {object}  Kept
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/versions/keep-preview [get]
func (k *keeper) preview(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id := r.PathValue("id")
	asset, err := k.assets.Get(r.Context(), id)
	if err != nil || asset == nil || asset.DeletedAt != nil || (!k.access.CanManageAsset(asset, user) && !k.access.CanEditAssetSilent(r.Context(), id, user)) {
		httpjson.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	asked, ok := askedAbout(r)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, "Enter how many versions to keep, or 0 for all.")
		return
	}
	out := Kept{Keep: portaldomain.EffectiveMaxVersions(asked, k.platform)}
	out.Deletes, err = portalversions.CountPruned(r.Context(), k.db, id, asset.CurrentVersion, out.Keep)
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// askedAbout is the limit a request names, nil without one; ok is false for a
// limit an asset cannot have.
func askedAbout(r *http.Request) (limit *int, ok bool) {
	q := r.URL.Query().Get("keep")
	if q == "" {
		return nil, true
	}
	n, err := strconv.Atoi(q)
	if err != nil || portaldomain.ValidateMaxVersions(n) != nil {
		return nil, false
	}
	return &n, true
}
