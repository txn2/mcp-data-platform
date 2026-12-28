package assetlist

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	listPath   = "/api/v1/portal/assets/list"
	unusedPath = "/api/v1/portal/unused/list"
)

// defaultUnopened is how long nobody opened what the list of unused assets
// shows, unless the request says otherwise.
const defaultUnopened = "90d"

type api struct {
	store  *Store
	access *access.Checker
}

// Mount returns the hook that registers the lists on the portal's mux.
func Mount(store *Store) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{store: store, access: checker}
		mux.HandleFunc("GET "+listPath, a.list)
		mux.HandleFunc("GET "+unusedPath, a.unused)
		mux.HandleFunc("GET "+collectionsPath, a.collections)
		mux.HandleFunc("GET /api/v1/portal/assets/{id}/place", a.placeOfAsset)
		mux.HandleFunc("GET /api/v1/portal/collections/{id}/place", a.placeOfCollection)
	}
}

// CallerOf is the caller of r as the lists of the portal know them, refused in
// the answer when nobody is signed in or when someone who is no administrator
// asks for everyone's.
func CallerOf(w http.ResponseWriter, r *http.Request, checker *access.Checker) (Caller, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return Caller{}, false
	}
	everyone, _ := strconv.ParseBool(r.URL.Query().Get("everyone"))
	if everyone && !checker.IsAdmin(user) {
		httpjson.WriteError(w, http.StatusForbidden, "only an administrator can list everyone's")
		return Caller{}, false
	}
	reach := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(r.Context()), portaldomain.ScopeAll)
	reach.External = checker.Portal(user).External
	return Caller{Reach: reach, Everyone: everyone, Key: library.UserKey(user.UserID, user.Email)}, true
}

// list handles GET /api/v1/portal/assets/list.
//
// @Summary      List assets with filters and counts
// @Description  The assets the caller can open, their own and the ones shared with them, one page at a time (#3354). Every filter works beside every other; several values of one filter widen the list. filters gives each filter's values with how many assets each would show. q finds words in the name, description, tags and owner, and assets near them in meaning, best match first. attr narrows by an attribute, written <group>.<attribute>:<op>:<value>. everyone=true lists every asset, for an administrator. A project the caller cannot open is left out and named in removed_filters. size_bytes adds up every match.
// @Tags         Assets
// @Produce      json
// @Param        q               query  string    false  "Words to find, at most 200 characters"
// @Param        f.scope         query  []string  false  "mine, shared"  collectionFormat(multi)
// @Param        f.kind          query  []string  false  "Kinds, such as csv, web or pdf"  collectionFormat(multi)
// @Param        f.content_type  query  []string  false  "Media types"  collectionFormat(multi)
// @Param        f.tag           query  []string  false  "Any of these tags, without case"  collectionFormat(multi)
// @Param        f.every_tag     query  []string  false  "Every one of these tags"  collectionFormat(multi)
// @Param        f.owner         query  []string  false  "Owner addresses"  collectionFormat(multi)
// @Param        f.owner_state   query  []string  false  "left, key or person; with everyone=true"  collectionFormat(multi)
// @Param        f.status        query  []string  false  "draft, published, deprecated or none"  collectionFormat(multi)
// @Param        f.verified      query  string    false  "yes"
// @Param        f.starred       query  string    false  "yes"
// @Param        f.incomplete    query  string    false  "yes: exports cut at a limit"
// @Param        f.collection    query  []string  false  "Collections the caller can open"  collectionFormat(multi)
// @Param        f.project       query  []string  false  "A project id with its sub-projects, only:<id> without them, or none"  collectionFormat(multi)
// @Param        f.access        query  []string  false  "owner, people, persona, signed_in, link, or shared_with_you"  collectionFormat(multi)
// @Param        f.created       query  []string  false  "7d, 30d, 90d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        f.updated       query  []string  false  "As f.created"  collectionFormat(multi)
// @Param        f.connection    query  []string  false  "Connections the asset was made from"  collectionFormat(multi)
// @Param        f.source        query  []string  false  "Tables and operations the asset was made from, of the chosen connections"  collectionFormat(multi)
// @Param        f.unopened      query  []string  false  "Not opened for 30d, 90d, 180d, or never; the caller's own assets only"  collectionFormat(multi)
// @Param        attr            query  []string  false  "Attribute filters, at most 10"  collectionFormat(multi)
// @Param        sort            query  string    false  "name, kind, owner, status, updated, created, size, opens or last_opened; a leading minus turns it around"
// @Param        page            query  int       false  "Page, from 1"
// @Param        per_page        query  int       false  "Assets a page, at most 200 (default 50)"
// @Param        tz              query  string    false  "The time zone days are in"
// @Param        everyone        query  bool      false  "Every asset; administrators only"
// @Param        only            query  string    false  "rows: without the numbers beside the filters and size_bytes; total is as far as this page, and capped is set when more follow"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	c, ok := CallerOf(w, r, a.access)
	if !ok {
		return
	}
	in, err := read(r, c)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	page, err := a.store.List(r.Context(), c, in)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// UnusedPage is a page of the assets nobody opens.
type UnusedPage struct {
	*Page
	// Since is when opens were first counted: an asset may have been opened
	// before.
	Since *string `json:"opens_counted_since" example:"2026-10-02T08:00:00Z"`
}

// unused handles GET /api/v1/portal/unused/list.
//
// @Summary      List the assets nobody opens
// @Description  The caller's own assets that nobody opened for f.unopened (30d, 90d, 180d or never; 90d without one), with the filters, orders and pages of GET /portal/assets/list and the size of all of them (#3355). opens_counted_since is the day opens were first counted. everyone=true lists everybody's, for an administrator.
// @Tags         Assets
// @Produce      json
// @Param        q           query  string    false  "Words to find"
// @Param        f.unopened  query  string    false  "30d, 90d, 180d or never"
// @Param        sort        query  string    false  "As GET /portal/assets/list"
// @Param        page        query  int       false  "Page, from 1"
// @Param        per_page    query  int       false  "Assets a page, at most 200 (default 50)"
// @Param        everyone    query  bool      false  "Everybody's; administrators only"
// @Success      200  {object}  UnusedPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/unused/list [get]
func (a *api) unused(w http.ResponseWriter, r *http.Request) {
	c, ok := CallerOf(w, r, a.access)
	if !ok {
		return
	}
	c.OwnedOnly = true
	in, err := read(r, c)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	if len(in.Filters[filterUnopened]) == 0 {
		in.Filters[filterUnopened] = []string{defaultUnopened}
	}
	page, err := a.store.List(r.Context(), c, in)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	since, err := a.store.Since(r.Context())
	if err != nil {
		Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, UnusedPage{Page: page, Since: since})
}

func read(r *http.Request, c Caller) (Asked, error) {
	req, err := listquery.Read(r, Fields(c))
	if err != nil {
		return Asked{}, wrapped(err)
	}
	rows, err := listquery.ReadOnly(r)
	if err != nil {
		return Asked{}, wrapped(err)
	}
	cond, err := linkfilter.Attributed(r.Context(), r, linkfilter.KindAsset, "portal_assets.id")
	return Asked{Request: req, Attributes: cond, OnlyRows: rows}, wrapped(err)
}

// Refuse answers a list that could not be read: a request it cannot answer in
// its own words, and a failure without its detail.
func Refuse(w http.ResponseWriter, r *http.Request, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	reqlog.FailedAt(r, "a list could not be read", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "the list could not be read")
}
