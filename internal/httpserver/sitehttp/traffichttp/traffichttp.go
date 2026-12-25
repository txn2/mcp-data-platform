// Package traffichttp serves a site's Traffic page (#3395).
package traffichttp

import (
	"fmt"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the route reads.
type Deps struct {
	sitereq.Deps
	Store     *sitetraffic.Store
	Recording func() bool
}

// Register mounts the route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/traffic/figures", d.figures)
}

// figures handles GET /api/v1/portal/sites/{site}/traffic/figures.
//
// @Summary      The figures of a site's Traffic page
// @Description  Requests by result and the time until the answer, for the last hour, 24 hours, 7 or 30 days, or for own days up to 90 days back: the totals, the same for the time before, every step (five minutes, an hour, or a day in the reader's time zone), the steps in which nothing was measured, and the environment and release in which many requests began to fail. Someone who does not manage the site has the figures of the environments they can open.
// @Tags         Sites
// @Produce      json
// @Param        site         path   string  true   "Site name or id"
// @Param        range        query  string  false  "1h, 24h (default), 7d or 30d"
// @Param        from         query  string  false  "First day, such as 2026-12-01, in place of range"
// @Param        to           query  string  false  "Last day"
// @Param        environment  query  string  false  "One environment; absent for all the caller can open"
// @Param        tz           query  string  false  "Time zone of the days, such as Europe/Berlin; UTC when absent"
// @Success      200  {object}  sitetraffic.Figures
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/traffic/figures [get]
func (d Deps) figures(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	period, err := periodOf(r)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	env, _ := site.CanonicalEnvironment(r.URL.Query().Get("environment"))
	if env != "" && !s.Sees(env) {
		d.Refuse(w, r, fmt.Errorf("environment %q: %w", env, site.ErrNoEnvironment))
		return
	}
	out, err := d.Store.Figures(r.Context(), sitetraffic.FiguresQuery{
		Subject: s.Site.ID, Environments: s.Open, Environment: env, Period: period, Created: s.Site.CreatedAt, Recording: d.Recording(),
	})
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

func periodOf(r *http.Request) (sitetraffic.Period, error) {
	q := r.URL.Query()
	req, err := listquery.Read(r, listquery.Fields{}) // its time zone, read as a list's
	if err != nil {
		return sitetraffic.Period{}, err
	}
	name := q.Get("range")
	if name == "" && q.Get("from") == "" && q.Get("to") == "" {
		name = "24h"
	}
	return sitetraffic.PeriodOf(name, q.Get("from"), q.Get("to"), req.Zone, time.Now())
}
