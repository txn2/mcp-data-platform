// Package collectionapi serves what the page of a collection shows (#3361,
// #3362): the collection without its contents, its assets a page at a time,
// taking one asset out, and a change of several collections (#3360).
package collectionapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/collitems"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	root    = "/api/v1/portal/collections/"
	notHere = "collection not found"

	defaultPerPage = 100
	maxPerPage     = 200
	maxSearch      = 200
)

// Config is what the routes work with.
type Config struct {
	Collections portaldomain.CollectionStore
	Lists       *assetlist.Store
	DB          *sql.DB
	Who         whocan.Reader
	Undo        *undo.Steps
	// Projects serves the routes of projects to the same callers.
	Projects http.Handler
}

type api struct {
	cfg    Config
	access *access.Checker
}

// Mount returns the hook that registers the routes on the portal's mux.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{cfg: cfg, access: checker}
		many := itembulk.New(itembulk.Bulk{
			Kind: "collection", Path: root, DB: cfg.DB, Routes: itembulk.Routes(mux, cfg.Projects),
			Revoke: func(string) string { return "/api/v1/portal/shares/" },
		}, cfg.Undo)
		mux.HandleFunc("GET "+root+"{id}/page", a.page)
		mux.HandleFunc("GET "+root+"{id}/assets/list", a.assets)
		mux.HandleFunc("DELETE "+root+"{id}/items/{item}", a.remove)
		mux.HandleFunc("POST "+root+"bulk", bulk(many))
	}
}

// bulk handles POST /api/v1/portal/collections/bulk.
//
// @Summary      Change several collections
// @Description  share, add_to_project or trash for up to 500 collections, each as its own route would for the caller (#3360). args.shares names people and personas; nobody is sent a message. applied and skipped say what became of each. undo.id takes a share or an add to a project back for ten minutes; Trash gives deleted collections back.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        body  body  itembulk.Asked  true  "The action and the collections"
// @Success      200  {object}  itembulk.Done
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/bulk [post]
func bulk(many *itembulk.Bulk) http.HandlerFunc { return many.ServeHTTP }

// Section is a part of a collection with how many assets it holds.
type Section struct {
	ID          string `json:"id"`
	Title       string `json:"title" example:"Key figures"`
	Description string `json:"description"`
	Assets      int    `json:"assets" example:"4"`
}

// Page is a collection without its assets.
type Page struct {
	ID          string                        `json:"id"`
	Name        string                        `json:"name" example:"Monday pack"`
	Description string                        `json:"description"`
	Config      portaldomain.CollectionConfig `json:"config"`
	OwnerID     string                        `json:"owner_id"`
	OwnerEmail  string                        `json:"owner_email" example:"jordan@example.com"`
	CreatedAt   time.Time                     `json:"created_at"`
	// UpdatedAt is the version a change is based on (If-Match), and UpdatedBy
	// who made the last one, empty when nobody recorded it and when it is
	// somebody a person of an external persona does not know.
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
	Sections  []Section `json:"sections"`
	// Assets is how many assets it holds, also those the caller cannot open.
	Assets int `json:"assets" example:"10"`
	// SharedBy is who shared it with the caller.
	SharedBy string `json:"shared_by,omitempty"`
	Mine     bool   `json:"mine"`
	// CanEdit is a right to change it, and CanManage to share and delete it.
	CanEdit   bool `json:"can_edit"`
	CanManage bool `json:"can_manage"`
	// Who is who can open it, as far as the caller may know.
	Who *whocan.Answer `json:"who"`
}

// open is the collection of the request for a caller who can open it. It
// answers the request itself and returns nil otherwise.
func (a *api) open(w http.ResponseWriter, r *http.Request) (*portaldomain.Collection, *access.User) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil, nil
	}
	coll, err := a.cfg.Collections.Get(r.Context(), r.PathValue("id"))
	if err != nil || coll == nil || coll.DeletedAt != nil || !a.access.OpensCollection(r.Context(), coll, user) {
		httpjson.WriteError(w, http.StatusNotFound, notHere)
		return nil, nil
	}
	return coll, user
}

// page handles GET /api/v1/portal/collections/{id}/page.
//
// @Summary      The page of a collection
// @Description  A collection with its sections and how many assets each holds, who changed it last, what the caller may do with it and who can open it as far as they may know (#3361). The assets are read a page at a time from /assets/list. An administrator can read every collection. A collection that is not there and one the caller cannot open answer 404.
// @Tags         Collections
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {object}  Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/page [get]
func (a *api) page(w http.ResponseWriter, r *http.Request) {
	if coll, user := a.open(w, r); coll != nil {
		a.answer(w, r, coll, user)
	}
}

// answer writes a collection for a caller who can open it.
func (a *api) answer(w http.ResponseWriter, r *http.Request, coll *portaldomain.Collection, user *access.User) {
	out := Page{
		ID: coll.ID, Name: coll.Name, Description: coll.Description, Config: coll.Config, OwnerID: coll.OwnerID, OwnerEmail: coll.OwnerEmail,
		CreatedAt: coll.CreatedAt, UpdatedAt: coll.UpdatedAt, Sections: make([]Section, len(coll.Sections)),
		Mine: coll.OwnerID == user.UserID, CanManage: a.access.CanManage(coll.OwnerID, user), CanEdit: a.access.CanEditCollection(r.Context(), coll, user),
	}
	for i, s := range coll.Sections {
		out.Sections[i] = Section{ID: s.ID, Title: s.Title, Description: s.Description, Assets: len(s.Items)}
		out.Assets += len(s.Items)
	}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() error {
		who, err := a.cfg.Who.Collection(ctx, coll.ID, coll.OwnerEmail, user.Email, out.CanManage)
		if err != nil {
			return fmt.Errorf("reading who can open a collection: %w", err)
		}
		out.Who = who.For(out.CanManage, out.CanEdit)
		return nil
	})
	g.Go(func() (err error) {
		out.UpdatedBy, out.SharedBy, err = a.people(ctx, coll.ID, user, out.Mine)
		out.UpdatedBy = access.Told(a.access.Portal(user).External, out.UpdatedBy, coll.OwnerEmail, out.SharedBy, user.Email)
		return err
	})
	if err := g.Wait(); err != nil {
		failed(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// people reads who changed a collection last and who shared it with user.
func (a *api) people(ctx context.Context, id string, user *access.User, mine bool) (changed, shared string, err error) {
	err = a.cfg.DB.QueryRowContext(ctx, `SELECT pc.updated_by, COALESCE((SELECT ps.created_by FROM portal_shares ps
			WHERE ps.collection_id = pc.id AND NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW()) AND NOT $4
				AND ((ps.shared_with_user_id <> '' AND ps.shared_with_user_id = $2) OR (ps.shared_with_email <> '' AND LOWER(ps.shared_with_email) = LOWER($3))
					OR (ps.shared_with_persona <> '' AND ps.shared_with_persona = ANY(string_to_array($5, '+'))))
			ORDER BY ps.shared_with_persona <> '', ps.created_at DESC LIMIT 1), '')
		FROM portal_collections pc WHERE pc.id = $1`, id, user.UserID, user.Email, mine, portaldomain.CallerPersona(ctx)).Scan(&changed, &shared)
	if err != nil {
		return "", "", fmt.Errorf("reading who changed a collection: %w", err)
	}
	return changed, shared, nil
}

// Assets is a page of the assets of a collection.
type Assets struct {
	Items   []assetlist.Item `json:"items"`
	Total   int              `json:"total" example:"140"`
	Page    int              `json:"page" example:"1"`
	PerPage int              `json:"per_page" example:"100"`
}

// assets handles GET /api/v1/portal/collections/{id}/assets/list.
//
// @Summary      The assets of a collection
// @Description  The assets of a collection in its order, 100 a page, of one section or of all (#3361). An item without asset is one that was deleted or that the caller cannot open; its name is not told. q finds words in the names and descriptions of the assets the caller can open. everyone=true shows an administrator every asset.
// @Tags         Collections
// @Produce      json
// @Param        id        path   string  true   "Collection ID"
// @Param        section   query  string  false  "A section's id"
// @Param        q         query  string  false  "Words to find, at most 200 characters"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Assets a page, at most 200 (default 100)"
// @Param        everyone  query  bool    false  "Every asset; administrators only"
// @Success      200  {object}  Assets
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/assets/list [get]
func (a *api) assets(w http.ResponseWriter, r *http.Request) {
	coll, _ := a.open(w, r)
	if coll == nil {
		return
	}
	caller, ok := assetlist.CallerOf(w, r, a.access)
	if !ok {
		return
	}
	q := r.URL.Query()
	in := assetlist.Contents{
		Collection: coll.ID, Section: q.Get("section"), Query: strings.TrimSpace(q.Get("q")),
		Page: number(q, "page", 1), PerPage: min(number(q, "per_page", defaultPerPage), maxPerPage),
	}
	if utf8.RuneCountInString(in.Query) > maxSearch {
		httpjson.WriteError(w, http.StatusBadRequest, "Enter up to 200 characters.")
		return
	}
	items, total, err := a.cfg.Lists.Items(r.Context(), caller, in)
	if err != nil {
		failed(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Assets{Items: items, Total: total, Page: in.Page, PerPage: in.PerPage})
}

// maxNumber is past any page there is.
const maxNumber = 1_000_000

// number reads a positive number, otherwise when it is none.
func number(q url.Values, name string, otherwise int) int {
	n, err := strconv.Atoi(q.Get(name))
	if err != nil || n < 1 || n > maxNumber {
		return otherwise
	}
	return n
}

// remove handles DELETE /api/v1/portal/collections/{id}/items/{item}.
//
// @Summary      Take an asset out of a collection
// @Description  Removes one item from a collection and answers the collection as it is now (#3360). The asset itself stays. Someone who can change the collection.
// @Tags         Collections
// @Param        id    path  string  true  "Collection ID"
// @Param        item  path  string  true  "Item ID, not the asset's"
// @Success      200  {object}  Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/items/{item} [delete]
func (a *api) remove(w http.ResponseWriter, r *http.Request) {
	coll, user := a.open(w, r)
	if coll == nil {
		return
	}
	if !a.access.CanEditCollection(r.Context(), coll, user) {
		httpjson.WriteError(w, http.StatusForbidden, "you do not have permission to edit this collection")
		return
	}
	err := collitems.RemoveItem(r.Context(), a.cfg.DB, coll.ID, r.PathValue("item"))
	switch {
	case err == nil:
		if coll, user = a.open(w, r); coll != nil {
			a.answer(w, r, coll, user)
		}
	case errors.Is(err, collitems.ErrItemNotFound), errors.Is(err, collitems.ErrCollectionNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "this item is not in the collection")
	default:
		failed(w, r, err)
	}
}

func failed(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "a collection could not be answered for", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "the collection could not be read; try again")
}
