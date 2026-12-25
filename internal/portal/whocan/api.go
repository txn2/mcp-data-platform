package whocan

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// notHere answers for an item that is not there, was deleted or the caller
// cannot open, the same for all.
const notHere = "not found"

type api struct {
	rd          Reader
	assets      portaldomain.AssetStore
	collections portaldomain.CollectionStore
	access      *access.Checker
}

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(rd Reader, assets portaldomain.AssetStore, collections portaldomain.CollectionStore) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{rd: rd, assets: assets, collections: collections, access: checker}
		mux.HandleFunc("GET /api/v1/portal/assets/{id}/who-can-open", a.asset)
		mux.HandleFunc("GET /api/v1/portal/collections/{id}/who-can-open", a.collection)
	}
}

// asset handles GET /api/v1/portal/assets/{id}/who-can-open.
//
// @Summary      Who can open an asset
// @Description  The people who can open an asset and why: its owner, whom it is shared with, the people of a persona it is shared with, and those a shared collection lets in (#3363). The owner and an administrator get names (named is true); someone who can change the asset gets the number; anyone else gets neither. link is whether it has a public link.
// @Tags         Assets
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/who-can-open [get]
func (a *api) asset(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id := r.PathValue("id")
	asset, err := a.assets.Get(r.Context(), id)
	if err != nil || asset == nil || asset.DeletedAt != nil {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	manages := a.access.CanManageAsset(asset, user)
	if !manages && !a.access.CanViewAsset(r.Context(), id, asset, user) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	counts := manages || a.access.CanEditAssetSilent(r.Context(), id, user)
	Write(w, r, manages, counts, func(ctx context.Context) (*Answer, error) {
		return a.rd.Asset(ctx, id, asset.OwnerEmail, user.Email, manages)
	})
}

// collection handles GET /api/v1/portal/collections/{id}/who-can-open.
//
// @Summary      Who can open a collection
// @Description  As for an asset (#3361): names for the owner and an administrator, the number for someone who can change the collection, and whether it has a public link for everyone who can open it.
// @Tags         Collections
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/who-can-open [get]
func (a *api) collection(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id := r.PathValue("id")
	coll, err := a.collections.Get(r.Context(), id)
	if err != nil || coll == nil || coll.DeletedAt != nil {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	manages := a.access.CanManage(coll.OwnerID, user)
	if !manages && !a.access.CanViewCollection(r.Context(), coll, user) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return
	}
	counts := manages || a.access.CanEditCollection(r.Context(), coll, user)
	Write(w, r, manages, counts, func(ctx context.Context) (*Answer, error) {
		return a.rd.Collection(ctx, id, coll.OwnerEmail, user.Email, manages)
	})
}

// Write writes what read finds, held to what the caller may know.
func Write(w http.ResponseWriter, r *http.Request, named, counted bool, read func(context.Context) (*Answer, error)) {
	out, err := read(r.Context())
	if err != nil {
		reqlog.Failed(r, "who can open an item", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "who can open this could not be read; try again")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out.For(named, counted))
}

// For is the answer for someone who may know the names, the number or neither.
func (a *Answer) For(named, counted bool) *Answer {
	if named {
		return a
	}
	out := &Answer{Counted: counted, People: []Person{}, Personas: []Persona{}, Everyone: a.Everyone, Link: a.Link}
	if counted {
		out.Total = a.Total
	}
	return out
}
