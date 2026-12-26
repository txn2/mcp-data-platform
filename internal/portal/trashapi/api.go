package trashapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/d2render"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

const (
	base         = "/api/v1/portal/trash"
	errNotFound  = "not found"
	errSignIn    = "authentication required"
	errTooLarge  = "this file is too large to show here: restore it to open it"
	previewBytes = 25 << 20
)

// Objects reads stored content.
type Objects interface {
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
}

// Config is what the routes read.
type Config struct {
	Store       *Store
	Assets      portaldomain.AssetStore
	Collections portaldomain.CollectionStore
	// Files restores files and says what the caller may do with one; nil on a
	// deployment without files.
	Files *Files
	// AssetObjects and FileObjects hold the stored content.
	AssetObjects, FileObjects Objects
	FileBucket                string
}

type api struct {
	cfg    Config
	access *access.Checker
	routes http.Handler
}

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{cfg: cfg, access: checker, routes: mux}
		mux.HandleFunc("GET "+base+"/list", a.list)
		mux.HandleFunc("POST "+base+"/bulk", a.bulk)
		mux.HandleFunc("POST "+base+"/empty", a.empty)
		mux.HandleFunc("GET "+base+"/{kind}/{id}/content", a.content)
		mux.HandleFunc("GET "+base+"/collection/{id}/assets", a.assets)
	}
}

func (a *api) caller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errSignIn)
		return Caller{}, false
	}
	c := Caller{Owner: access.AssetOwnerOf(user), Email: user.Email}
	c.Everyone, _ = strconv.ParseBool(r.URL.Query().Get("everyone"))
	if c.Everyone && !a.access.IsAdmin(user) {
		httpjson.WriteError(w, http.StatusForbidden, "only an administrator can list everyone's")
		return Caller{}, false
	}
	if a.cfg.Files != nil {
		claims, err := a.cfg.Files.Claims(r)
		if err != nil {
			assetlist.Refuse(w, r, err)
			return Caller{}, false
		}
		c.Files = claims
	}
	return c, true
}

// list handles GET /api/v1/portal/trash/list.
//
// @Summary      List Trash with filters and counts
// @Description  What the caller can bring back, one page at a time, the last deleted first (#3357): the assets, collections and views they own, and the files they deleted, uploaded or had in their own library (#3349, #3358). Each item says who deleted it, the days left until it is removed for good, and how many other items link to it. q finds words in the name, the description, the owner and who deleted it. everyone=true lists everybody's, for an administrator.
// @Tags         Library
// @Produce      json
// @Param        q             query  string    false  "Words to find"
// @Param        f.kind        query  []string  false  "asset, collection, view or resource"  collectionFormat(multi)
// @Param        f.owner       query  []string  false  "Owner addresses"  collectionFormat(multi)
// @Param        f.deleted_by  query  []string  false  "Addresses of the people who deleted"  collectionFormat(multi)
// @Param        f.left        query  string    false  "7d: seven days or less are left"
// @Param        sort          query  string    false  "name, kind, owner, deleted_by, deleted, left or size; a leading minus turns it around"
// @Param        page          query  int       false  "Page, from 1"
// @Param        per_page      query  int       false  "Items a page, at most 200 (default 50)"
// @Param        everyone      query  bool      false  "Everybody's; administrators only"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/trash/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, a.cfg.Store.listing(c).Fields())
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	for _, name := range []string{byOwner, byDeleter} {
		for i, v := range req.Filters[name] {
			req.Filters[name][i] = strings.ToLower(v)
		}
	}
	page, err := a.cfg.Store.List(r.Context(), c, req)
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

func restoring(id string, _ json.RawMessage) (bulkroute.Call, error) {
	path, err := pathOf(id)
	return bulkroute.Call{Method: http.MethodPost, Path: path + "/restore"}, err
}

func removing(id string, _ json.RawMessage) (bulkroute.Call, error) {
	path, err := pathOf(id)
	return bulkroute.Call{Method: http.MethodDelete, Path: path}, err
}

func pathOf(id string) (string, error) {
	kind, rest, ok := strings.Cut(id, ":")
	if !ok || rest == "" || !slices.Contains([]string{kindAsset, kindCollection, kindView, kindFile}, kind) {
		return "", errors.New(`each id is a kind and an id, such as "asset:asset_01HK7R8Z"`)
	}
	return base + "/" + kind + "/" + url.PathEscape(rest), nil
}

// bulk handles POST /api/v1/portal/trash/bulk.
//
// @Summary      Restore or remove several items
// @Description  Restores (action restore) or removes for good (action purge) up to 500 items in Trash, each by its own route's rules, and says for each one that was skipped why (#3357). An id is the kind and the id: asset:asset_01HK, collection:col_01, view:view_01 or resource:3f1c.
// @Tags         Library
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "restore or purge, and the ids"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/trash/bulk [post]
func (a *api) bulk(w http.ResponseWriter, r *http.Request) {
	if access.GetUser(r.Context()) == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errSignIn)
		return
	}
	bulkroute.Handler(a.routes, map[string]bulkroute.Action{"restore": restoring, "purge": removing})(w, r)
}

// Emptied is what emptying Trash did.
type Emptied struct {
	Removed int                 `json:"removed" example:"212"`
	Skipped []bulkroute.Skipped `json:"skipped"`
	// Left is how many items are still in the caller's Trash.
	Left int `json:"left" example:"0"`
}

// empty handles POST /api/v1/portal/trash/empty.
//
// @Summary      Empty my Trash
// @Description  Removes for good what is in the caller's own Trash, up to 500 items a request, those deleted longest ago first (#3357). left says how many are still there: ask again until it is 0 or nothing more is removed. Nobody else's Trash is touched, an administrator's request included.
// @Tags         Library
// @Produce      json
// @Success      200  {object}  Emptied
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/trash/empty [post]
func (a *api) empty(w http.ResponseWriter, r *http.Request) {
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	c.Everyone = false
	ids, total, err := a.cfg.Store.held(r.Context(), c, bulkroute.MaxItems)
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	calls := make([]bulkroute.Call, len(ids))
	for i, id := range ids {
		if calls[i], err = removing(id, nil); err != nil {
			assetlist.Refuse(w, r, err)
			return
		}
	}
	out := Emptied{Skipped: []bulkroute.Skipped{}, Left: total}
	for i, reason := range bulkroute.Run(r, a.routes, calls) {
		if reason == "" {
			out.Removed++
			out.Left--
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: ids[i], Reason: reason})
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// stored is the content of an item in Trash.
type stored struct {
	name, contentType, bucket, key string
	size                           int64
	at                             time.Time
	objects                        Objects
}

// content handles GET /api/v1/portal/trash/{kind}/{id}/content.
//
// @Summary      Look at an item in Trash
// @Description  The newest content of an asset or a file in Trash, for who may restore it (#3357). Anything over 25 MB is refused with 413.
// @Tags         Library
// @Produce      octet-stream
// @Param        kind  path  string  true  "asset or resource"
// @Param        id    path  string  true  "Item id"
// @Success      200  {file}    binary
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/trash/{kind}/{id}/content [get]
func (a *api) content(w http.ResponseWriter, r *http.Request) {
	if access.GetUser(r.Context()) == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errSignIn)
		return
	}
	it, ok := a.stored(r)
	switch {
	case !ok || it.objects == nil:
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return
	case it.size > previewBytes:
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, errTooLarge)
		return
	}
	data, contentType, err := it.objects.GetObject(r.Context(), it.bucket, it.key)
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	served := cmp.Or(contentType, it.contentType)
	if d2render.Serve(w, r, it.name, served, data) {
		return
	}
	blobserve.Serve(w, r, blobserve.Options{Name: it.name, ContentType: served, ModTime: it.at, Data: data, Revalidate: contenttype.IsTextual(served)})
}

// stored finds what the caller may restore; anything else is not there.
func (a *api) stored(r *http.Request) (stored, bool) {
	id := r.PathValue("id")
	switch r.PathValue("kind") {
	case kindAsset:
		asset, err := a.cfg.Assets.Get(r.Context(), id)
		if err != nil || asset == nil || asset.DeletedAt == nil || !a.access.CanManageAsset(asset, access.GetUser(r.Context())) {
			return stored{}, false
		}
		return stored{asset.Name, asset.ContentType, asset.S3Bucket, asset.S3Key, asset.SizeBytes, asset.UpdatedAt, a.cfg.AssetObjects}, true
	case kindFile:
		if a.cfg.Files == nil {
			return stored{}, false
		}
		file, _, err := a.cfg.Files.may(r, id)
		if err != nil {
			return stored{}, false
		}
		return stored{file.Filename, file.MIMEType, a.cfg.FileBucket, file.S3Key, file.SizeBytes, file.UpdatedAt, a.cfg.FileObjects}, true
	default:
		return stored{}, false
	}
}

// Inside is the assets a deleted collection holds. They are still in Assets.
type Inside struct {
	Items []InsideItem `json:"items"`
	Total int          `json:"total" example:"8"`
	// Hidden is how many of them the caller cannot open.
	Hidden int `json:"hidden" example:"0"`
}

// InsideItem is one asset of a deleted collection.
type InsideItem struct {
	ID          string `json:"id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name        string `json:"name" example:"Weekly sales"`
	ContentType string `json:"content_type" example:"text/csv"`
	OwnerEmail  string `json:"owner_email" example:"jane@example.com"`
}

// assets handles GET /api/v1/portal/trash/collection/{id}/assets.
//
// @Summary      List the assets of a deleted collection
// @Description  The assets a collection in Trash holds, in its order, for who may restore it (#3357). They were not deleted with it. An asset the caller cannot open is counted in hidden and not named.
// @Tags         Library
// @Produce      json
// @Param        id  path  string  true  "Collection id"
// @Success      200  {object}  Inside
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/trash/collection/{id}/assets [get]
func (a *api) assets(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errSignIn)
		return
	}
	coll, err := a.cfg.Collections.Get(r.Context(), r.PathValue("id"))
	if err != nil || coll == nil || coll.DeletedAt == nil || !a.access.CanManage(coll.OwnerID, user) {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return
	}
	reach := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(r.Context()), portaldomain.ScopeAll)
	out, err := a.cfg.Store.inside(r.Context(), coll.ID, reach, a.access.IsAdmin(user))
	if err != nil {
		assetlist.Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
