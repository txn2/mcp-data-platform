// Package tilehttp serves the picture of a site environment's start page
// (#2658) and has a new one drawn when a person asks (#3706).
package tilehttp

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/objectobs"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// Objects reads the pictures.
type Objects interface {
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
}

// Looked is a site a request names, as the caller may know it.
type Looked struct {
	Site *site.Site
	// Sees reports whether the caller may know of an environment, and Manages
	// whether they manage the site.
	Sees    func(environment string) bool
	Manages bool
	// Record writes a request for a new tile to the audit log.
	Record func(ctx context.Context, environment string, err error)
}

// Deps is what the routes read.
type Deps struct {
	// Look is the site the request names; on a refusal it has answered the
	// request itself.
	Look func(w http.ResponseWriter, r *http.Request) (*Looked, *http.Request, bool)
	Fail func(w http.ResponseWriter, r *http.Request, err error)
	// Tiles is the store, nil on a deployment that keeps none.
	Tiles   func() *sitetile.Store
	Objects Objects
	Bucket  string
	// Draws reports whether a renderer is there to draw one.
	Draws func() bool
}

const (
	// errNoTile answers an environment with no tile to show: none drawn yet
	// for the release it serves, none it may have, or one the caller may not
	// open.
	errNoTile   = "this environment has no tile to show"
	errNoDrawer = "This deployment has no renderer running, so no preview can be created."
	errNoPage   = "This environment is not online with a release, so there is no page to show."
)

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	const path = "/api/v1/portal/sites/{site}/environments/{name}/tile"
	mux.HandleFunc("GET "+path, d.tile)
	mux.HandleFunc("POST "+path, d.ask)
}

// tile serves an environment's tile.
//
// @Summary      An environment's tile
// @Description  The picture of the release an environment serves (#2658): what `manage_site capture` draws of its start page, made by the tile worker and redrawn when the release changes. Until the environment has its own, it is the picture another environment has of the same release, if the caller may open that one (#3706). Answered only to someone who may open the environment, by the rule its addresses apply; an environment with no release, offline or redirecting, or with no picture of its current release, answers 404, which the portal shows as a placeholder.
// @Tags         Sites
// @Produce      png
// @Param        site  path  string  true  "Site name or id"
// @Param        name  path  string  true  "Environment"
// @Success      200
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/tile [get]
func (d Deps) tile(w http.ResponseWriter, r *http.Request) {
	in, r, ok := d.Look(w, r)
	if !ok {
		return
	}
	body, ok := d.picture(r.Context(), in, r.PathValue("name"))
	if !ok {
		httpjson.WriteError(w, http.StatusNotFound, errNoTile)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(body) // #nosec G705 -- a PNG the tile worker drew, served as image/png with nosniff
}

// ask has a new tile drawn.
//
// @Summary      Create an environment's tile again
// @Description  Has the picture of an environment's start page drawn again, without a new release (#3706). The one there is stays until the new one is stored: the site's tile_asked is true until then, and tile_drawn_at is when the picture there is was drawn. The people who manage the site only.
// @Tags         Sites
// @Param        site  path  string  true  "Site name or id"
// @Param        name  path  string  true  "Environment"
// @Success      204
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/environments/{name}/tile [post]
func (d Deps) ask(w http.ResponseWriter, r *http.Request) {
	in, r, ok := d.Look(w, r)
	if !ok {
		return
	}
	env := in.environment(r.PathValue("name"))
	switch {
	case env == nil:
		d.Fail(w, r, site.ErrNoEnvironment)
	case !in.Manages:
		d.Fail(w, r, site.ErrNotAllowed)
	case d.Tiles() == nil || d.Draws == nil || !d.Draws():
		httpjson.WriteError(w, http.StatusUnprocessableEntity, errNoDrawer)
	case !shows(env):
		httpjson.WriteError(w, http.StatusUnprocessableEntity, errNoPage)
	default:
		err := d.Tiles().Ask(r.Context(), in.Site.ID, env.Name)
		in.Record(r.Context(), env.Name, err)
		if err != nil {
			d.Fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// environment is the one raw names, nil for one the caller may not know of.
func (in *Looked) environment(raw string) *site.Environment {
	name, _ := site.CanonicalEnvironment(raw)
	if env := in.Site.Environment(name); env != nil && in.Sees(name) {
		return env
	}
	return nil
}

// shows reports whether visitors of env get a page of a release.
func shows(env *site.Environment) bool { return env.Release != 0 && env.Online() }

// picture is the tile of the environment the caller names, when they may open
// it and there is one of the release it serves now: its own, or that of the
// nearest environment before or after it they may open too (#3706). A tile of
// another release is not shown: the portal says it is being drawn rather than
// show a picture of what the environment no longer serves.
func (d Deps) picture(ctx context.Context, in *Looked, raw string) ([]byte, bool) {
	env := in.environment(raw)
	if env == nil || !shows(env) || d.Tiles() == nil {
		return nil, false
	}
	tiles, err := d.Tiles().Tiles(ctx, in.Site.ID)
	if err != nil {
		slog.WarnContext(ctx, "sites: reading tiles failed", "site", in.Site.ID, "error", logsan.SanitizeForLog(err.Error()))
		return nil, false
	}
	for _, name := range in.nearest(env.Name) {
		if t, ok := tiles[name]; ok && t.Release == env.Release {
			if body, ok := d.read(ctx, in.Site.ID, name, t.Key); ok {
				return body, true
			}
		}
	}
	return nil, false
}

// nearest is the environments the caller may open, from the one named outward,
// the one before it first.
func (in *Looked) nearest(name string) []string {
	envs := in.Site.Environments
	at := slices.IndexFunc(envs, func(e site.Environment) bool { return e.Name == name })
	out := []string{name}
	for by := 1; by < len(envs); by++ {
		for _, i := range []int{at - by, at + by} {
			if i >= 0 && i < len(envs) && in.Sees(envs[i].Name) {
				out = append(out, envs[i].Name)
			}
		}
	}
	return out
}

// read reads a recorded tile. One whose object is gone is forgotten, so the
// worker draws it again rather than the portal saying "not drawn yet" until the
// release changes (#2701); any other failure is logged and the row kept.
func (d Deps) read(ctx context.Context, siteID, environment, key string) ([]byte, bool) {
	body, _, err := d.Objects.GetObject(ctx, d.Bucket, key)
	if err == nil {
		return body, true
	}
	if objectobs.Reason(err) == observability.StorageReasonNotFound {
		err = d.Tiles().Forget(ctx, siteID, environment, key)
	}
	if err != nil {
		slog.WarnContext(ctx, "sites: reading a tile failed", "site", siteID,
			"environment", logsan.SanitizeForLog(environment), "error", logsan.SanitizeForLog(err.Error()))
	}
	return nil, false
}
