// Package libraryapi serves a person's library over the portal (#2504,
// #2509): recents and favorites, and the trash, unused assets and possible
// duplicates an owner tidies their assets from.
//
// Every route is mounted on the portal's authenticated mux (portal.Deps
// Mounts) and decides access with the portal's authorization core. Starring
// or recording an open needs the caller to open the item, and every list of
// recents or favorites holds each item to its own section's rule (#3654), so
// nothing here names an item the caller cannot open. The trash, unused and duplicates lists are the
// caller's own rows; an administrator may ask for everyone's.
package libraryapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// Refusals the routes answer with.
const (
	errAuthRequired = "authentication required"
	errBadKind      = "kind must be asset or collection"
	errBadEntryKind = "kind must be project, asset, collection, view, page, file, prompt, automation, application or site"
	errStarKind     = "kind must be project, asset, collection, view, page, prompt, automation, application or site"
	errNoStar       = "a file cannot be a favorite"
	errBadSort      = "sort must be added or name"
	errNotFound     = "not found"
	errBadBody      = "invalid request body"
	errEveryone     = "only an administrator can list everyone's"
	errRead         = "the list could not be read"
	errWrite        = "the change could not be saved"
)

// maxBody bounds a request body.
const maxBody = 4 << 10

// Library is the store the routes read and write.
type Library interface {
	RecordOpen(ctx context.Context, userID string, kind library.Kind, id string) error
	RecentEntries(ctx context.Context, userID string, reach *portaldomain.Reach, q library.Query, by library.Opener) ([]library.Item, error)
	Star(ctx context.Context, userID string, kind library.Kind, id string) error
	Unstar(ctx context.Context, userID string, kind library.Kind, id string) error
	StarredIDs(ctx context.Context, userID string, kind library.Kind, by library.Opener) ([]string, error)
	FavoriteEntries(ctx context.Context, userID string, reach *portaldomain.Reach, q library.Query, by library.Opener) ([]library.Item, error)
	Trash(ctx context.Context, scope library.Scope, retention time.Duration, limit, offset int) (library.Page[library.TrashItem], error)
	Restore(ctx context.Context, kind library.Kind, id string) error
	Unused(ctx context.Context, scope library.Scope, since time.Time, limit, offset int) (library.Page[library.UnusedItem], error)
	Duplicates(ctx context.Context, userID string, scope library.Scope) ([]library.DuplicateGroup, error)
	Dismiss(ctx context.Context, userID, digest string) error
	Undismiss(ctx context.Context, userID, digest string) error
}

// ViewReader reads a saved view the reach's person may open
// (internal/portal/views).
type ViewReader interface {
	Get(ctx context.Context, r *portaldomain.Reach, id string) (*views.View, error)
}

// Purger removes one deleted item for good (internal/portal/portalpurge).
type Purger interface {
	PurgeAsset(ctx context.Context, id string) error
	PurgeCollection(ctx context.Context, id string) error
}

// Held is another kind of thing that is kept in Trash (#3358, #3349). Both
// answer library.ErrNotDeleted for an item that is not in Trash and for one
// the caller of r may not manage, and a ConflictError when it cannot be done now.
type Held interface {
	Restore(r *http.Request, id string) error
	Purge(r *http.Request, id string) error
}

// ConflictError is why an item in Trash cannot be restored now, in words for
// the person who asked.
type ConflictError struct{ Reason error }

func (e *ConflictError) Error() string { return e.Reason.Error() }

func (e *ConflictError) Unwrap() error { return e.Reason }

// Config is what the routes read.
type Config struct {
	// Held are the kinds in Trash besides assets and collections, by name.
	Held        map[library.Kind]Held
	Library     Library
	Assets      portaldomain.AssetStore
	Collections portaldomain.CollectionStore
	// Views reads a saved view a person may open (#2505); nil refuses
	// starring or recording a view.
	Views ViewReader
	// Opener says which items of the other sections the caller of a request
	// opens (#3654); nil serves assets, collections and views alone.
	Opener func(r *http.Request) library.Opener
	// Purger removes a trash item for good; nil leaves Delete permanently
	// to the retention sweep.
	Purger Purger
	// Retention is how long a deleted item stays in the trash
	// (portal.deleted_retention_days).
	Retention time.Duration
	// Now is the clock the unused cutoff is read from; nil is time.Now.
	Now func() time.Time
}

// API serves the library routes.
type API struct {
	cfg    Config
	access *access.Checker
}

// Mount returns the hook that registers the library routes on the portal's
// authenticated mux with its authorization core.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		api := &API{cfg: cfg, access: checker}
		mux.HandleFunc("GET /api/v1/portal/recents", api.listRecents)
		mux.HandleFunc("POST /api/v1/portal/recents", api.recordOpen)
		mux.HandleFunc("GET /api/v1/portal/favorites", api.favorites)
		mux.HandleFunc("GET /api/v1/portal/favorites/ids", api.starredIDs)
		mux.HandleFunc("PUT /api/v1/portal/favorites/{kind}/{id}", api.star)
		mux.HandleFunc("DELETE /api/v1/portal/favorites/{kind}/{id}", api.unstar)
		mux.HandleFunc("GET /api/v1/portal/trash", api.trash)
		mux.HandleFunc("POST /api/v1/portal/trash/{kind}/{id}/restore", api.restore)
		mux.HandleFunc("DELETE /api/v1/portal/trash/{kind}/{id}", api.purge)
		mux.HandleFunc("GET /api/v1/portal/unused", api.unused)
		mux.HandleFunc("GET /api/v1/portal/duplicates", api.duplicates)
		mux.HandleFunc("POST /api/v1/portal/duplicates/dismissals", api.dismiss)
		mux.HandleFunc("DELETE /api/v1/portal/duplicates/dismissals/{digest}", api.undismiss)
	}
}

// recents handles GET /api/v1/portal/recents.
//
// @Summary      List what I opened recently
// @Description  What the caller opened in the portal, newest first, that they can still open (#2504): projects, assets, collections, saved views, knowledge pages (page), files, prompts, automations, applications and sites (#3654). kind chooses some of them before the number of entries is counted. An application and a site have their name as the id. Each item says what its kind's row shows, such as the open and late Work items of a project. An item whose access ended is left out, with no placeholder or count.
// @Tags         Library
// @Produce      json
// @Param        kind   query  []string  false  "Only these kinds: project, asset, collection, view, page, file, prompt, automation, application, site"  collectionFormat(multi)
// @Param        limit  query  int       false  "Entries (default 20, at most 200)"
// @Success      200  {object}  ItemsResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/recents [get]
func (a *API) listRecents(w http.ResponseWriter, r *http.Request) {
	a.listItems(w, r, a.cfg.Library.RecentEntries)
}

// favorites handles GET /api/v1/portal/favorites.
//
// @Summary      List my favorites
// @Description  What the caller starred, the last added first or by name, that they can still open (#2504): every kind GET /portal/recents lists but files (#3654). Favorites are private to the caller and grant nothing.
// @Tags         Library
// @Produce      json
// @Param        kind   query  []string  false  "Only these kinds: project, asset, collection, view, page, prompt, automation, application, site"  collectionFormat(multi)
// @Param        sort   query  string    false  "added (default) or name"
// @Param        limit  query  int       false  "Entries (default 20, at most 200)"
// @Success      200  {object}  ItemsResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/favorites [get]
func (a *API) favorites(w http.ResponseWriter, r *http.Request) {
	a.listItems(w, r, a.cfg.Library.FavoriteEntries)
}

// StarredResponse is which items of a kind the caller starred.
type StarredResponse struct {
	IDs []string `json:"ids" example:"prj_01"`
}

// starredIDs handles GET /api/v1/portal/favorites/ids.
//
// @Summary      List which items of a kind I starred
// @Description  The ids of every item of one kind the caller starred, for a page or a list that shows a star beside each (#3654). An application and a site have their name as the id. Of a kind other than asset, collection and view, one the caller can no longer open is left out.
// @Tags         Library
// @Produce      json
// @Param        kind  query  string  true  "project, asset, collection, view, page, prompt, automation, application or site"
// @Success      200  {object}  StarredResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/favorites/ids [get]
func (a *API) starredIDs(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	kind, ok := library.ParseEntryKind(r.URL.Query().Get("kind"))
	if !ok || !kind.Starred() {
		httpjson.WriteError(w, http.StatusBadRequest, errStarKind)
		return
	}
	ids, err := a.cfg.Library.StarredIDs(r.Context(), library.UserKey(user.UserID, user.Email), kind, a.opener(r))
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, StarredResponse{IDs: ids})
}

type itemsReader func(ctx context.Context, userID string, reach *portaldomain.Reach, q library.Query, by library.Opener) ([]library.Item, error)

func (a *API) listItems(w http.ResponseWriter, r *http.Request, read itemsReader) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	q, refusal := queryOf(r)
	if refusal != "" {
		httpjson.WriteError(w, http.StatusBadRequest, refusal)
		return
	}
	items, err := read(r.Context(), library.UserKey(user.UserID, user.Email), a.reach(r, user), q, a.opener(r))
	if err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ItemsResponse{Items: items})
}

// queryOf reads which entries a request asks for, or why it is refused.
func queryOf(r *http.Request) (q library.Query, refusal string) {
	in := r.URL.Query()
	q.Limit, _ = strconv.Atoi(in.Get("limit"))
	for _, k := range in["kind"] {
		kind, ok := library.ParseEntryKind(k)
		if !ok {
			return q, errBadEntryKind
		}
		q.Kinds = append(q.Kinds, kind)
	}
	q.Sort = in.Get("sort")
	if !slices.Contains([]string{"", library.ByAdded, library.ByName}, q.Sort) {
		return q, errBadSort
	}
	return q, ""
}

func (a *API) opener(r *http.Request) library.Opener {
	if a.cfg.Opener == nil {
		return nil
	}
	return a.cfg.Opener(r)
}

// recordOpen handles POST /api/v1/portal/recents.
//
// @Summary      Record that I opened an item
// @Description  The portal reports each page of an item a person opens, of any kind GET /portal/recents lists, which is what Recently opened and the Unused counts read (#2504, #2509, #3654). An item the caller cannot open answers 404 and records nothing.
// @Tags         Library
// @Accept       json
// @Param        body  body  OpenRequest  true  "The item opened"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/recents [post]
func (a *API) recordOpen(w http.ResponseWriter, r *http.Request) {
	var body OpenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return
	}
	kind, known := library.ParseEntryKind(body.Kind)
	if !known {
		httpjson.WriteError(w, http.StatusBadRequest, errBadEntryKind)
		return
	}
	user, ok := a.opens(w, r, kind, body.ID)
	if !ok {
		return
	}
	if err := a.cfg.Library.RecordOpen(r.Context(), library.UserKey(user.UserID, user.Email), kind, body.ID); err != nil {
		fail(w, r, errWrite, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// star handles PUT /api/v1/portal/favorites/{kind}/{id}.
//
// @Summary      Star an item
// @Description  Adds an item the caller can open to their favorites (#2504), of any kind but a file (#3654). Starring grants nothing and is private to the caller; an item the caller cannot open answers 404, as one that does not exist does.
// @Tags         Library
// @Param        kind  path  string  true  "project, asset, collection, view, page, prompt, automation, application or site"
// @Param        id    path  string  true  "Item id; the name of an application or a site"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/favorites/{kind}/{id} [put]
func (a *API) star(w http.ResponseWriter, r *http.Request) {
	kind, ok := entryKind(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	user, ok := a.opens(w, r, kind, id)
	if !ok {
		return
	}
	if err := a.cfg.Library.Star(r.Context(), library.UserKey(user.UserID, user.Email), kind, id); err != nil {
		fail(w, r, errWrite, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unstar handles DELETE /api/v1/portal/favorites/{kind}/{id}.
//
// @Summary      Remove a favorite
// @Description  Removes an item from the caller's favorites. Removing one that is not starred is not an error.
// @Tags         Library
// @Param        kind  path  string  true  "project, asset, collection, view, page, prompt, automation, application or site"
// @Param        id    path  string  true  "Item id; the name of an application or a site"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/favorites/{kind}/{id} [delete]
func (a *API) unstar(w http.ResponseWriter, r *http.Request) {
	kind, ok := entryKind(w, r)
	if !ok {
		return
	}
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	if err := a.cfg.Library.Unstar(r.Context(), library.UserKey(user.UserID, user.Email), kind, r.PathValue("id")); err != nil {
		fail(w, r, errWrite, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// opens checks the caller may open the live item, writing the refusal
// itself: 401 with no caller, 404 for an item that does not exist, is
// deleted, or the caller cannot open (one answer for all three).
func (a *API) opens(w http.ResponseWriter, r *http.Request, kind library.Kind, id string) (*access.User, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, false
	}
	if id == "" || !a.canOpen(r, user, kind, id) {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return nil, false
	}
	return user, true
}

func (a *API) canOpen(r *http.Request, user *access.User, kind library.Kind, id string) bool {
	ctx := r.Context()
	switch kind {
	case library.KindAsset:
		asset, err := a.cfg.Assets.Get(ctx, id)
		return err == nil && asset != nil && asset.DeletedAt == nil && a.access.CanViewAsset(ctx, id, asset, user)
	case library.KindCollection:
		return a.opensCollection(ctx, user, id)
	case library.KindView:
		return a.opensView(ctx, user, id)
	default:
		return a.opensOther(r, kind, id)
	}
}

func (a *API) opensCollection(ctx context.Context, user *access.User, id string) bool {
	if a.cfg.Collections == nil {
		return false
	}
	c, err := a.cfg.Collections.Get(ctx, id)
	return err == nil && c != nil && c.DeletedAt == nil && a.access.OpensCollection(ctx, c, user)
}

func (a *API) opensView(ctx context.Context, user *access.User, id string) bool {
	if a.cfg.Views == nil {
		return false
	}
	reach := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(ctx), portaldomain.ScopeAll)
	reach.External = a.access.Portal(user).External
	_, err := a.cfg.Views.Get(ctx, reach, id)
	return err == nil
}

// opensOther asks the rule of the item's own section.
func (a *API) opensOther(r *http.Request, kind library.Kind, id string) bool {
	by := a.opener(r)
	if by == nil || !by.Reaches(r.Context(), kind) {
		return false
	}
	found, err := by.Open(r.Context(), kind, []string{id})
	if err != nil {
		slog.WarnContext(r.Context(), "library item could not be read", "kind", logsan.SanitizeForLog(string(kind)), "error", logsan.SanitizeForLog(err.Error()))
		return false
	}
	_, ok := found[id]
	return ok
}

// reach is the caller's reach over everything they can open, marked
// external when their persona is, which keeps a view shared with everyone
// signed in from them (#2505).
func (a *API) reach(r *http.Request, user *access.User) *portaldomain.Reach {
	reach := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(r.Context()), portaldomain.ScopeAll)
	reach.External, reach.Admin = a.access.Portal(user).External, a.access.IsAdmin(user)
	return reach
}

// entryKind reads the kind of a favorite in the path: any but a file.
func entryKind(w http.ResponseWriter, r *http.Request) (library.Kind, bool) {
	kind, ok := library.ParseEntryKind(r.PathValue("kind"))
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, errBadEntryKind)
		return kind, false
	}
	if !kind.Starred() {
		httpjson.WriteError(w, http.StatusBadRequest, errNoStar)
		return kind, false
	}
	return kind, true
}

func pathKind(w http.ResponseWriter, r *http.Request) (library.Kind, bool) {
	kind, ok := library.ParseKind(r.PathValue("kind"))
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, errBadKind)
	}
	return kind, ok
}

// fail answers a store failure with msg, logging what went wrong.
func fail(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.WarnContext(r.Context(), "library route failed", "path", logsan.SanitizeForLog(r.URL.Path), "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, msg)
}
