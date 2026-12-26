// Package viewsapi serves the portal's saved views (#2505) under
// /api/v1/portal/views: a person's views and the ones shared with them, each
// view's definition, its shares, and its run.
//
// A run is the view's filters under the reach of the person opening it
// (internal/portal/reachstore), never its owner's, so a view shared with a
// persona shows each member what they can open and counts only that. The
// owner or an administrator changes a view's shares and deletes it; an editor
// share also changes its name, description, filters, sort and layout. A
// person of an external persona opens a view shared with their persona or
// address, as a viewer, and creates none.
//
// Every route is mounted on the portal's authenticated mux (portal.Deps
// Mounts) and decides access with the portal's authorization core.
package viewsapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachapi"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// Refusals the routes answer with.
const (
	errAuthRequired = "authentication required"
	errNotFound     = "view not found"
	errBadBody      = "invalid request body"
	errNotEditor    = "only the view's owner or an editor can change it"
	errNotOwner     = "only the view's owner or an administrator can do that"
	errExternal     = "a guest opens the views shared with them and creates none"
	errSharing      = "your persona does not share"
	errPersona      = "no persona of that name"
	errRead         = "the view could not be read"
	errWrite        = "the change could not be saved"
	errRun          = "the view could not be run"
)

// maxBody bounds a request body.
const maxBody = 16 << 10

// Store is what the routes read and write views through (*views.Store).
type Store interface {
	List(ctx context.Context, r *portaldomain.Reach) ([]views.View, error)
	OwnerNames(ctx context.Context, of []views.View) (map[string]string, error)
	Get(ctx context.Context, r *portaldomain.Reach, id string) (*views.View, error)
	GetAny(ctx context.Context, id string) (*views.View, error)
	Create(ctx context.Context, v *views.View) error
	Update(ctx context.Context, v *views.View) error
	Delete(ctx context.Context, id string) error
	Shares(ctx context.Context, viewID string) ([]views.Share, error)
	AddShare(ctx context.Context, sh *views.Share) error
	RevokeShare(ctx context.Context, viewID, shareID string) error
}

// Config is what the routes read.
type Config struct {
	Store  Store
	Runner *views.Runner
	// Shares is the asset share store a run's rows are described from (who
	// else an owned row is shared with).
	Shares portaldomain.ShareStore
	// Personas lists the persona names a share may be addressed to; nil
	// refuses every persona share.
	Personas func() []string
	// MayShare reports whether the caller's persona shares (#2241); nil
	// lets everyone share.
	MayShare func(user *access.User) bool
	// Versions reads a published version's record for a row the person only
	// reads (#2510).
	Versions portaldomain.VersionReader
	// Lists reads and checks views as requests for the asset list (#3358).
	Lists Lists
	// Stars says which views a person starred, by id.
	Stars func(ctx context.Context, user *access.User) (map[string]bool, error)
}

// Lists is a view as a request for the asset list (*assetlist.Store).
type Lists interface {
	// Requests are the views as the reach's person may read them.
	Requests(ctx context.Context, reach *portaldomain.Reach, all []*views.View) ([]views.ListRequest, error)
	// Prepare readies a view to be saved, or refuses it.
	Prepare(ctx context.Context, reach *portaldomain.Reach, v *views.View) error
}

// asList adds to each view the request for the asset list it stands for.
func (a *API) asList(ctx context.Context, reach *portaldomain.Reach, all ...*views.View) error {
	reqs, err := a.cfg.Lists.Requests(ctx, reach, all)
	if err != nil {
		return fmt.Errorf("reading views as lists: %w", err)
	}
	for i, v := range all {
		v.List = &reqs[i]
	}
	return nil
}

// answer writes one view.
func (a *API) answer(w http.ResponseWriter, r *http.Request, status int, reach *portaldomain.Reach, v *views.View) {
	if err := a.asList(r.Context(), reach, v); err != nil {
		fail(w, r, errRead, err)
		return
	}
	httpjson.WriteJSON(w, status, v)
}

// API serves the view routes.
type API struct {
	cfg      Config
	access   *access.Checker
	describe *reachapi.Handler
}

// Mount returns the hook that registers the view routes on the portal's
// authenticated mux with its authorization core.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		api := New(cfg, checker)
		mux.HandleFunc("GET /api/v1/portal/views", api.list)
		mux.HandleFunc("GET /api/v1/portal/views/list", api.page)
		mux.HandleFunc("POST /api/v1/portal/views", api.create)
		mux.HandleFunc("GET /api/v1/portal/views/{id}", api.get)
		mux.HandleFunc("PATCH /api/v1/portal/views/{id}", api.update)
		mux.HandleFunc("DELETE /api/v1/portal/views/{id}", api.remove)
		mux.HandleFunc("GET /api/v1/portal/views/{id}/run", api.run)
		mux.HandleFunc("GET /api/v1/portal/views/{id}/shares", api.shares)
		mux.HandleFunc("POST /api/v1/portal/views/{id}/shares", api.addShare)
		mux.HandleFunc("DELETE /api/v1/portal/views/{id}/shares/{shareId}", api.revokeShare)
	}
}

// New builds the routes' handler; Mount registers it.
func New(cfg Config, checker *access.Checker) *API {
	var assets any
	if cfg.Runner != nil {
		assets = cfg.Runner.Assets
	}
	return &API{cfg: cfg, access: checker, describe: reachapi.New(reachapi.Config{
		Assets: assets, Shares: cfg.Shares, Access: checker, Versions: cfg.Versions,
	})}
}

// Reach is the person a view is listed and run for: everything they can open,
// marked external when their persona is (#2092), which keeps a view shared
// with everyone signed in from them.
func Reach(ctx context.Context, user *access.User, checker *access.Checker) *portaldomain.Reach {
	r := portaldomain.NewReach(user.UserID, user.Email, portaldomain.CallerPersona(ctx), portaldomain.ScopeAll)
	r.External = checker != nil && checker.Portal(user).External
	return r
}

// caller reads the signed-in caller and their reach, writing 401 when there
// is none.
func (a *API) caller(w http.ResponseWriter, r *http.Request) (*access.User, *portaldomain.Reach, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, nil, false
	}
	return user, Reach(r.Context(), user, a.access), true
}

// opened is a view read for its caller, with who they are and what they reach.
type opened struct {
	user  *access.User
	reach *portaldomain.Reach
	view  *views.View
}

// open reads the view in the path for the caller, writing the refusal itself.
func (a *API) open(w http.ResponseWriter, r *http.Request) (opened, bool) {
	user, reach, ok := a.caller(w, r)
	if !ok {
		return opened{}, false
	}
	v, err := views.Open(r.Context(), a.cfg.Store, reach, r.PathValue("id"), a.access != nil && a.access.IsAdmin(user))
	if errors.Is(err, views.ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return opened{}, false
	}
	if err != nil {
		fail(w, r, errRead, err)
		return opened{}, false
	}
	return opened{user: user, reach: reach, view: v}, true
}

// owned reads the view in the path for its owner or an administrator,
// writing 404 when the caller cannot open it and 403 when they cannot manage
// it.
func (a *API) owned(w http.ResponseWriter, r *http.Request) (*access.User, *views.View, bool) {
	o, ok := a.open(w, r)
	if !ok {
		return nil, nil, false
	}
	if o.view.Permission != views.PermissionOwner {
		httpjson.WriteError(w, http.StatusForbidden, errNotOwner)
		return nil, nil, false
	}
	return o.user, o.view, true
}

// personaAllowed reports a persona a share may name.
func (a *API) personaAllowed(name string) bool {
	return a.cfg.Personas != nil && slices.Contains(a.cfg.Personas(), name)
}

// mayShare reports whether the caller's persona shares.
func (a *API) mayShare(user *access.User) bool {
	if a.access != nil && a.access.IsAdmin(user) {
		return true
	}
	return a.cfg.MayShare == nil || a.cfg.MayShare(user)
}

// fail answers a store failure with msg, logging what went wrong.
func fail(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.WarnContext(r.Context(), "view route failed", "path", logsan.SanitizeForLog(r.URL.Path), "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, msg)
}
