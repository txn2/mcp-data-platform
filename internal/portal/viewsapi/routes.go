package viewsapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// list handles GET /api/v1/portal/views.
//
// @Summary      List my views
// @Description  The caller's saved views and the views shared with them, most recently changed first, each with the caller's permission: owner, editor or viewer (#2505). A view shared with everyone signed in is not listed for a person of an external persona.
// @Tags         Views
// @Produce      json
// @Success      200  {object}  ViewsResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views [get]
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	_, reach, ok := a.caller(w, r)
	if !ok {
		return
	}
	list, err := a.cfg.Store.List(r.Context(), reach)
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ViewsResponse{Views: list})
}

// create handles POST /api/v1/portal/views.
//
// @Summary      Save a view
// @Description  Saves a named set of filters over assets, owned by the caller (#2505). The view stores the filters, not the assets: opening it lists what matches then, for the person opening it. A person of an external persona creates none.
// @Tags         Views
// @Accept       json
// @Produce      json
// @Param        body  body  CreateRequest  true  "The view"
// @Success      201  {object}  views.View
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views [post]
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	user, reach, ok := a.caller(w, r)
	if !ok {
		return
	}
	if reach.External {
		httpjson.WriteError(w, http.StatusForbidden, errExternal)
		return
	}
	var body CreateRequest
	if !decode(w, r, &body) {
		return
	}
	v := &views.View{
		OwnerID: user.UserID, OwnerEmail: user.Email, Name: body.Name, Description: body.Description,
		Filters: body.Filters, Sort: body.Sort, Layout: body.Layout,
	}
	if body.List != nil {
		v.Set(*body.List)
	}
	if err := a.cfg.Lists.Prepare(r.Context(), reach, v); err != nil {
		writeSaveError(w, r, err)
		return
	}
	if err := a.cfg.Store.Create(r.Context(), v); err != nil {
		writeSaveError(w, r, err)
		return
	}
	a.answer(w, r, http.StatusCreated, reach, v)
}

// get handles GET /api/v1/portal/views/{id}.
//
// @Summary      Read a view
// @Description  A view's definition, filter values included, with the caller's permission on it (#2505). A view that does not exist, is deleted, or is not shared with the caller answers 404.
// @Tags         Views
// @Produce      json
// @Param        id  path  string  true  "View id"
// @Success      200  {object}  views.View
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id} [get]
func (a *API) get(w http.ResponseWriter, r *http.Request) {
	if o, ok := a.open(w, r); ok {
		a.answer(w, r, http.StatusOK, o.reach, o.view)
	}
}

// update handles PATCH /api/v1/portal/views/{id}.
//
// @Summary      Change a view
// @Description  Changes a view's name, description, filters, sort or layout; a field the body leaves out is kept (#2505). The owner, an editor share's recipient or an administrator may; a viewer share's recipient is refused with 403.
// @Tags         Views
// @Accept       json
// @Produce      json
// @Param        id        path    string  true   "View id"
// @Param        If-Match  header  string  false  "The updated_at the change began from; a view saved since answers 409"
// @Param        body  body  UpdateRequest  true  "The fields to change"
// @Success      200  {object}  views.View
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id} [patch]
func (a *API) update(w http.ResponseWriter, r *http.Request) {
	o, ok := a.open(w, r)
	if !ok {
		return
	}
	v := o.view
	if !v.Permission.CanEdit() {
		httpjson.WriteError(w, http.StatusForbidden, errNotEditor)
		return
	}
	var body UpdateRequest
	if !decode(w, r, &body) {
		return
	}
	body.apply(v)
	if err := a.cfg.Lists.Prepare(r.Context(), o.reach, v); err != nil {
		writeSaveError(w, r, err)
		return
	}
	if err := a.cfg.Store.Update(r.Context(), v); err != nil {
		writeSaveError(w, r, err)
		return
	}
	a.answer(w, r, http.StatusOK, o.reach, v)
}

// apply copies the fields the request carries onto v.
func (u UpdateRequest) apply(v *views.View) {
	if u.Name != nil {
		v.Name = *u.Name
	}
	if u.Description != nil {
		v.Description = *u.Description
	}
	if u.Filters != nil {
		v.Filters = *u.Filters
	}
	if u.Sort != nil {
		v.Sort = *u.Sort
	}
	if u.List != nil {
		v.Set(*u.List)
	}
	if u.Layout != nil {
		v.Layout = *u.Layout
	}
}

// remove handles DELETE /api/v1/portal/views/{id}.
//
// @Summary      Delete a view
// @Description  Deletes a view: it goes to Trash for 30 days, and stops being listed for everyone it was shared with (#2505, #3358). Only the owner or an administrator may; the assets it listed are untouched.
// @Tags         Views
// @Param        id  path  string  true  "View id"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id} [delete]
func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	_, v, ok := a.owned(w, r)
	if !ok {
		return
	}
	if err := a.cfg.Store.Delete(r.Context(), v.ID); err != nil && !errors.Is(err, views.ErrNotFound) {
		fail(w, r, errWrite, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// run handles GET /api/v1/portal/views/{id}/run.
//
// @Summary      Run a view
// @Description  The assets the view's filters match that the caller can open, a page at a time, with the counts per status and per tag a board lays out (#2505). The view is run for the caller, never with its owner's access: an asset the caller cannot open is not returned and not counted. A view with a query is ranked by relevance, as asset search ranks, and its counts are over the ranked page.
// @Tags         Views
// @Produce      json
// @Param        id      path   string   true   "View id"
// @Param        limit   query  integer  false  "Results per page (default 50, at most 200)"
// @Param        offset  query  integer  false  "Offset into the results (default 0)"
// @Success      200  {object}  RunResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id}/run [get]
func (a *API) run(w http.ResponseWriter, r *http.Request) {
	o, ok := a.open(w, r)
	if !ok {
		return
	}
	user, reach, v := o.user, o.reach, o.view
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	res, err := a.cfg.Runner.Run(r.Context(), v, reach, limit, offset)
	if err != nil {
		fail(w, r, errRun, err)
		return
	}
	rows := a.describe.DescribeAssets(r.Context(), res.Assets, reach, user)
	httpjson.WriteJSON(w, http.StatusOK, RunResponse{
		View: *v, Data: res.Assets, Total: res.Total, Limit: res.Limit, Offset: res.Offset, Groups: res.Groups,
		ShareSummaries: rows.Summaries, Permissions: rows.Permissions, Starred: rows.Starred,
	})
}

// shares handles GET /api/v1/portal/views/{id}/shares.
//
// @Summary      List a view's shares
// @Description  Who a view is shared with and as what (#2505). Only the owner or an administrator may list them.
// @Tags         Views
// @Produce      json
// @Param        id  path  string  true  "View id"
// @Success      200  {object}  SharesResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id}/shares [get]
func (a *API) shares(w http.ResponseWriter, r *http.Request) {
	_, v, ok := a.owned(w, r)
	if !ok {
		return
	}
	list, err := a.cfg.Store.Shares(r.Context(), v.ID)
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, SharesResponse{Shares: list})
}

// addShare handles POST /api/v1/portal/views/{id}/shares.
//
// @Summary      Share a view
// @Description  Shares a view with a person (by user id or address), a persona, or everyone signed in, as viewer or editor (#2505). Everyone signed in leaves out people whose persona is external; a guest gets a view only through a share to their persona or address, and as a viewer. Sharing a view shares its definition only: each recipient sees the assets they can open. Sharing the same audience again replaces its permission. Only the owner or an administrator may.
// @Tags         Views
// @Accept       json
// @Produce      json
// @Param        id    path  string        true  "View id"
// @Param        body  body  ShareRequest  true  "The audience and permission"
// @Success      201  {object}  views.Share
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id}/shares [post]
func (a *API) addShare(w http.ResponseWriter, r *http.Request) {
	user, v, ok := a.owned(w, r)
	if !ok {
		return
	}
	if !a.mayShare(user) {
		httpjson.WriteError(w, http.StatusForbidden, errSharing)
		return
	}
	var body ShareRequest
	if !decode(w, r, &body) {
		return
	}
	sh := &views.Share{
		ViewID: v.ID, SharedWithUserID: body.SharedWithUserID, SharedWithEmail: body.SharedWithEmail,
		SharedWithPersona: body.SharedWithPersona, Everyone: body.Everyone, Permission: body.Permission,
		CreatedBy: user.Email,
	}
	if err := views.CheckShare(sh); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if sh.SharedWithPersona != "" && !a.personaAllowed(sh.SharedWithPersona) {
		httpjson.WriteError(w, http.StatusBadRequest, errPersona)
		return
	}
	if err := a.cfg.Store.AddShare(r.Context(), sh); err != nil {
		writeSaveError(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, sh)
}

// revokeShare handles DELETE /api/v1/portal/views/{id}/shares/{shareId}.
//
// @Summary      Stop sharing a view
// @Description  Revokes one share of a view (#2505): its audience stops seeing the view at once. Only the owner or an administrator may.
// @Tags         Views
// @Param        id       path  string  true  "View id"
// @Param        shareId  path  string  true  "Share id"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/views/{id}/shares/{shareId} [delete]
func (a *API) revokeShare(w http.ResponseWriter, r *http.Request) {
	_, v, ok := a.owned(w, r)
	if !ok {
		return
	}
	err := a.cfg.Store.RevokeShare(r.Context(), v.ID, r.PathValue("shareId"))
	if errors.Is(err, views.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "share not found")
		return
	}
	if err != nil {
		fail(w, r, errWrite, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decode reads a bounded JSON body into dst, writing 400 when it is not one.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(dst); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return false
	}
	return true
}

// writeSaveError answers a refused definition with 400 naming what is wrong,
// a vanished view with 404, and anything else with 500.
func writeSaveError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *views.InvalidError
	var refused *listquery.RefusedError
	switch {
	case errors.As(err, &refused):
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case errors.As(err, &invalid):
		httpjson.WriteError(w, http.StatusBadRequest, invalid.Error())
	case errors.Is(err, views.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
	default:
		fail(w, r, errWrite, err)
	}
}
