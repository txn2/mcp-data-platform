// Package duplicates serves the page of possible duplicates (#3356): the
// groups a page at a time, and what moving copies to Trash means for others.
package duplicates

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/itemuses"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	perPage    = 20
	maxPerPage = 100
	// maxCopies bounds one question about copies.
	maxCopies = 50
	atOnce    = 4
	errFailed = "The possible duplicates could not be loaded. Try again."
)

// Config is what the page reads from.
type Config struct {
	Library *library.Store
	Assets  portaldomain.AssetStore
	DB      *sql.DB
	Who     whocan.Reader
}

type api struct {
	cfg    Config
	access *access.Checker
}

// Mount adds the page's routes.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		a := &api{cfg: cfg, access: checker}
		mux.HandleFunc("GET /api/v1/portal/duplicates/list", a.list)
		mux.HandleFunc("GET /api/v1/portal/duplicates/effect", a.effect)
	}
}

// list handles GET /api/v1/portal/duplicates/list.
//
// @Summary      List possible duplicates a page at a time
// @Description  Groups of the caller's assets with nearly the same name, description and tags, the most alike first (#3356). The content is not compared. dismissed=true lists the groups the caller marked as not duplicates, which DELETE /portal/duplicates/dismissals/{digest} shows again. assets and compared say how many assets there are and how many were compared.
// @Tags         Library
// @Produce      json
// @Param        dismissed  query  bool  false  "Those marked as not duplicates"
// @Param        everyone   query  bool  false  "Every owner's groups (administrators)"
// @Param        page       query  int   false  "Page, from 1"
// @Param        per_page   query  int   false  "Groups a page, at most 100 (default 20)"
// @Success      200  {object}  library.Copies
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/duplicates/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request) {
	user, scope, ok := libraryapi.ScopeOf(w, r, a.access)
	if !ok {
		return
	}
	page, pageOK := number(r, "page", 1, 1<<20)
	per, perOK := number(r, "per_page", perPage, maxPerPage)
	if !pageOK || !perOK {
		httpjson.WriteError(w, http.StatusBadRequest, "page and per_page are numbers from 1")
		return
	}
	dismissed, _ := strconv.ParseBool(r.URL.Query().Get("dismissed"))
	out, err := a.cfg.Library.Copies(r.Context(), library.UserKey(user.UserID, user.Email), scope,
		library.CopiesPage{Dismissed: dismissed, Page: page, PerPage: per})
	answer(w, r, out, err)
}

// number is a parameter from 1 to most, def when it is not there.
func number(r *http.Request, name string, def, most int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	return min(n, most), err == nil && n > 0
}

// Effect is what moving copies to Trash means for others.
type Effect struct {
	// People is how many can open one of the copies and not the asset kept.
	People int `json:"people" example:"3"`
	// Everyone is whether a copy is open to everyone who signs in, or through
	// a public link, and the asset kept is not.
	Everyone bool `json:"everyone"`
	// Links is how many items link to one of the copies.
	Links int `json:"links" example:"2"`
}

// effect handles GET /api/v1/portal/duplicates/effect.
//
// @Summary      What moving copies to Trash means for others
// @Description  How many people can open one of the copies and not the asset that is kept, and how many items link to a copy (#3356). Nothing is changed. Every asset must be the caller's, or the caller an administrator.
// @Tags         Library
// @Produce      json
// @Param        keep  query  string    true  "The asset that is kept"
// @Param        id    query  []string  true  "The copies, at most 50"  collectionFormat(multi)
// @Success      200  {object}  Effect
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/duplicates/effect [get]
func (a *api) effect(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	keep, copies := r.URL.Query().Get("keep"), r.URL.Query()["id"]
	if keep == "" || len(copies) == 0 || len(copies) > maxCopies || slices.Contains(copies, keep) {
		httpjson.WriteError(w, http.StatusBadRequest, "name the asset to keep and up to 50 others")
		return
	}
	found, err := a.cfg.Assets.GetByIDs(r.Context(), append([]string{keep}, copies...))
	if err != nil {
		answer(w, r, nil, err)
		return
	}
	if !a.manages(user, found, append([]string{keep}, copies...)) {
		httpjson.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	out, err := a.cfg.effectOf(r.Context(), found, keep, copies, user.Email)
	answer(w, r, out, err)
}

// manages reports whether every one of ids is there and the user's to manage.
func (a *api) manages(user *access.User, found map[string]*portaldomain.Asset, ids []string) bool {
	for _, id := range ids {
		if asset := found[id]; asset == nil || asset.DeletedAt != nil || !a.access.CanManageAsset(asset, user) {
			return false
		}
	}
	return true
}

func (c Config) effectOf(ctx context.Context, found map[string]*portaldomain.Asset, keep string, copies []string, asks string) (*Effect, error) {
	out := &Effect{}
	opens := map[string]*whocan.Answer{}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	g.Go(func() (err error) { out.Links, err = itemuses.CountUsers(gctx, c.DB, copies); return err })
	for _, id := range append([]string{keep}, copies...) {
		g.Go(func() error {
			who, err := c.Who.Asset(gctx, id, found[id].OwnerEmail, asks, true)
			mu.Lock()
			defer mu.Unlock()
			opens[id] = who
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading who can open the copies: %w", err)
	}
	lose := map[string]bool{}
	for _, id := range copies {
		out.Everyone = out.Everyone || (!toAll(opens[keep]) && toAll(opens[id]))
		for _, p := range opens[id].People {
			if !admits(opens[keep], p) {
				lose[p.Email] = true
			}
		}
	}
	out.People = len(lose)
	return out, nil
}

// toAll reports whether an asset is open to everyone, or by a public link.
func toAll(who *whocan.Answer) bool { return who.Everyone || who.Link }

// admits reports whether p can open the asset as somebody who signs in.
func admits(who *whocan.Answer, p whocan.Person) bool {
	return who.Everyone || slices.ContainsFunc(who.People, func(k whocan.Person) bool { return k.Email == p.Email })
}

func answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err != nil {
		reqlog.Failed(r, "possible duplicates", err)
		httpjson.WriteError(w, http.StatusInternalServerError, errFailed)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
