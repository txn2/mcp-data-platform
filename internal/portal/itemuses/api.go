package itemuses

import (
	"database/sql"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

type api struct {
	db     *sql.DB
	assets portaldomain.AssetStore
	access *access.Checker
}

// Mount adds the route of an asset; that of a file is with its other pages.
func Mount(db *sql.DB, assets portaldomain.AssetStore) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{db: db, assets: assets, access: checker}
		mux.HandleFunc("GET /api/v1/portal/assets/{id}/uses", a.asset)
	}
}

// asset handles GET /api/v1/portal/assets/{id}/uses.
//
// @Summary      What uses an asset and what it uses
// @Description  used_by is the assets, collections, prompts, automations, knowledge pages and projects that use the asset, and uses the assets, files and connections it takes from (#3364). total counts what the caller cannot open too, which hidden is the number of.
// @Tags         Assets
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/uses [get]
func (a *api) asset(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id := r.PathValue("id")
	asset, err := a.assets.Get(r.Context(), id)
	if err != nil || asset == nil || asset.DeletedAt != nil ||
		(!a.access.CanManageAsset(asset, user) && !a.access.CanViewAsset(r.Context(), id, asset, user)) {
		httpjson.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	out, err := OfAsset(r.Context(), a.db, id)
	if err != nil {
		reqlog.Failed(r, "what uses an asset", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the usage of this item could not be loaded; try again")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
