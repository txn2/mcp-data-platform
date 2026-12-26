package assetlist

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Place is where an asset stands in the list the request asks for.
func (s *Store) Place(ctx context.Context, c Caller, in Asked, id string) (listquery.Place, error) {
	ask, err := s.questionOf(ctx, c, in)
	if err != nil {
		return listquery.Place{}, err
	}
	out, err := ask.list.Place(ctx, s.DB, ask.req, "portal_assets.id", id)
	return out, wrapped(err)
}

// placeOfAsset handles GET /api/v1/portal/assets/{id}/place.
//
// @Summary      Where an asset stands in a list
// @Description  The assets before and after one, its position and how many there are, in the list that the same filters, search and sort give at /portal/assets/list (#3363). unused=true is the list of assets nobody opens. position is 0 when that list does not hold the asset, which is also the answer for one the caller cannot open.
// @Tags         Assets
// @Produce      json
// @Param        id      path   string  true   "Asset ID"
// @Param        unused  query  bool    false  "The caller's own assets, as /portal/unused/list"
// @Success      200  {object}  listquery.Place
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/place [get]
func (a *api) placeOfAsset(w http.ResponseWriter, r *http.Request) {
	c, ok := CallerOf(w, r, a.access)
	if !ok {
		return
	}
	c.OwnedOnly = r.URL.Query().Get("unused") == "true"
	in, err := read(r, c)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	if c.OwnedOnly && len(in.Filters[filterUnopened]) == 0 {
		in.Filters[filterUnopened] = []string{defaultUnopened}
	}
	place, err := a.store.Place(r.Context(), c, in, r.PathValue("id"))
	answerPlace(w, r, place, err)
}

// placeOfCollection handles GET /api/v1/portal/collections/{id}/place.
//
// @Summary      Where a collection stands in a list
// @Description  As for an asset, in the list that the same filters, search and sort give at /portal/collections/list (#3361).
// @Tags         Collections
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {object}  listquery.Place
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/place [get]
func (a *api) placeOfCollection(w http.ResponseWriter, r *http.Request) {
	c, ok := CallerOf(w, r, a.access)
	if !ok {
		return
	}
	in, err := readCollections(r, c)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	ask, err := collectionsOf(r.Context(), c, in)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	place, err := ask.list.Place(r.Context(), a.store.DB, ask.req, collectionID, r.PathValue("id"))
	answerPlace(w, r, place, wrappedCollections(err))
}

func answerPlace(w http.ResponseWriter, r *http.Request, place listquery.Place, err error) {
	if err != nil {
		Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, place)
}
