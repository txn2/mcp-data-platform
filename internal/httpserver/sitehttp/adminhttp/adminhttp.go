// Package adminhttp serves what administrators see and set of all sites: the
// domains, the settings, how releases are cleaned up, and the traffic of each
// replica.
package adminhttp

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/reqlog"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/dnshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/domainhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteaddr"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/siteprune"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
)

const (
	adminDomains  = "/api/v1/admin/sites/domains"
	adminSettings = "/api/v1/admin/settings/sites"
	// adminRetention is release retention (#2602): the limits in force, the
	// recent sweeps, and a sweep run now.
	adminRetention = "/api/v1/admin/sites/retention"
)

// Deps is what the routes read and change.
type Deps struct {
	Runtime *sitewire.Runtime
	// Author is the administrator a request is from.
	Author func(*http.Request) string
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Register mounts the routes behind wrap, the administrators' sign-in.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	mux.Handle("GET "+adminDomains, wrap(http.HandlerFunc(d.domains)))
	mux.Handle("POST "+adminDomains, wrap(http.HandlerFunc(d.addDomain)))
	mux.Handle("DELETE "+adminDomains+"/{hostname}", wrap(http.HandlerFunc(d.removeDomain)))
	if d.Runtime.Domains != nil {
		domainhttp.RegisterAdmin(mux, wrap, domainhttp.Admin{Deps: domainhttp.Deps{Deps: sitereq.Deps{Sites: d.Runtime.Service, Fail: d.Fail}, Domains: d.Runtime.Domains, Runtime: d.Runtime}, Author: d.Author})
	}
	dnshttp.RegisterAdmin(mux, wrap, dnshttp.Deps{Live: d.Runtime.Live})
	mux.Handle("GET "+adminSettings, wrap(http.HandlerFunc(d.settings)))
	mux.Handle("PUT "+adminSettings, wrap(http.HandlerFunc(d.saveSettings)))
	mux.Handle("GET "+adminRetention, wrap(http.HandlerFunc(d.retention)))
	mux.Handle("POST "+adminRetention+"/run", wrap(http.HandlerFunc(d.runSweep)))
	mux.Handle("GET /api/v1/admin/sites/traffic/replicas", wrap(http.HandlerFunc(d.replicas)))
}

func (d Deps) actor(r *http.Request) sitesvc.Actor {
	return sitesvc.Actor{Email: d.Author(r), Admin: true}
}

// domains handles GET /api/v1/admin/sites/domains.
//
// @Summary      Every site address and domain
// @Description  Each hostname the deployment answers on for a site or an application: a site's own address and every domain added, each domain with the certificate it serves as last checked (#3114). A system administrator adds an ingress rule for each.
// @Tags         Sites
// @Produce      json
// @Success      200  {object}  siteaddr.AddressList
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains [get]
func (d Deps) domains(w http.ResponseWriter, r *http.Request) {
	domains, err := d.Runtime.Store.Domains(r.Context())
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	sites, err := d.Runtime.Store.List(r.Context())
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	cfg := d.Runtime.Live.Get()
	decorated := d.Runtime.Certificates.Decorate(r.Context(), domains)
	out := siteaddr.List(decorated, sites, cfg.PagesDomain)
	out.Managers = sitedns.ForManagers(d.Runtime.Service.DNSFor, cfg.DomainAddresses, decorated)
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// AdminDomainBody maps a hostname to a site environment or an application.
type AdminDomainBody struct {
	Hostname    string `json:"hostname" example:"shop.example.com"`
	Site        string `json:"site,omitempty"`
	Environment string `json:"environment,omitempty"`
	Application string `json:"application,omitempty"`
	// Public opens a site's domain to anyone (#2619); private otherwise.
	Public bool `json:"public,omitempty"`
}

// addDomain handles POST /api/v1/admin/sites/domains.
//
// @Summary      Map a hostname
// @Description  Maps a hostname to a site environment or to an application. It routes as soon as it is added.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      AdminDomainBody  true  "The domain"
// @Success      201   {object}  sitesvc.DomainResult
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains [post]
func (d Deps) addDomain(w http.ResponseWriter, r *http.Request) {
	var in AdminDomainBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	added, err := d.Runtime.Service.AddDomain(r.Context(), d.actor(r), sitesvc.DomainRequest{
		Hostname: in.Hostname, Site: in.Site, Environment: in.Environment, Application: in.Application,
		Public: in.Public,
	})
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusCreated, added)
}

// removeDomain handles DELETE /api/v1/admin/sites/domains/{hostname}.
//
// @Summary      Remove a hostname
// @Description  Stops routing a hostname. The domains that redirect to a removed primary serve the site themselves (#3453).
// @Tags         Sites
// @Param        hostname  path  string  true  "Hostname"
// @Success      204
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/{hostname} [delete]
func (d Deps) removeDomain(w http.ResponseWriter, r *http.Request) {
	if err := siteenv.New(d.Runtime.Service).RemoveDomain(r.Context(), d.actor(r), r.PathValue("hostname")); err != nil {
		d.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SiteSettings is the Sites section of the settings page.
type SiteSettings struct {
	siteconfig.Settings
	UpdatedBy string `json:"updated_by,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// settings handles GET /api/v1/admin/settings/sites.
//
// @Summary      The sites settings
// @Description  The pages domain, the limits a release is held to, and how many releases each environment keeps by default and whether the daily sweep deletes or only reports (releases_keep, releases_mode), as saved, or the configuration file's where none are.
// @Tags         Sites
// @Produce      json
// @Success      200  {object}  SiteSettings
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sites [get]
func (d Deps) settings(w http.ResponseWriter, r *http.Request) {
	out := SiteSettings{Settings: d.Runtime.Config.Settings()}
	stored, err := d.Runtime.Settings.Get(r.Context())
	switch {
	case errors.Is(err, settingsjson.ErrNotFound):
	case err != nil:
		reqlog.Failed(r, "sites: reading the settings failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the settings could not be read")
		return
	default:
		// The values in force: a section saved before a setting existed (the
		// release limit, #2602) reads as the file's value for it.
		out = SiteSettings{Settings: d.Runtime.Config.With(stored.Value).Settings(), UpdatedBy: stored.UpdatedBy, UpdatedAt: stored.UpdatedAt.UTC().Format(siteaddr.TimeLayout)}
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// saveSettings handles PUT /api/v1/admin/settings/sites.
//
// @Summary      Save the sites settings
// @Description  Applies on every replica without a restart. A pages domain holding the portal's own host, or under its session cookie's domain, is refused, and so are DNS instructions over 4,000 characters (#3045). A limit is refused outside its range: 1 to 1,000,000 files, 1 to 100,000 copied pages and kept releases, up to 1 TB for a file and 10 TB for a release; 0 is the usual value (#3517). A save that leaves dns_instructions out keeps what is saved, and an empty one clears it.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      siteconfig.Settings  true  "The settings"
// @Success      200   {object}  SiteSettings
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sites [put]
func (d Deps) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in siteconfig.Settings
	if !sitereq.Decode(w, r, &in) {
		return
	}
	in.PagesDomain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.PagesDomain)), ".")
	if err := d.Runtime.Save(r.Context(), in, d.Author(r)); err != nil {
		d.Fail(w, r, err)
		return
	}
	d.settings(w, r)
}

// recentSweeps is how many sweeps the retention view lists.
const recentSweeps = 20

// RetentionView is release retention as it stands (#2602).
type RetentionView struct {
	// KeepDefault is how many releases an environment with no limit of its
	// own keeps; 0 keeps every release.
	KeepDefault int `json:"keep_default" example:"50"`
	// Mode is "delete" or "report".
	Mode string `json:"mode" example:"delete"`
	// OrphanGrace is how old an object no release names must be before a
	// sweep deletes it, and Every how often the sweep runs.
	OrphanGrace string            `json:"orphan_grace" example:"24h0m0s"`
	Every       string            `json:"every" example:"24h0m0s"`
	Sweeps      []sitestore.Sweep `json:"sweeps"`
}

// SweepBody asks for one sweep.
type SweepBody struct {
	// Mode is "report", which deletes nothing, or "delete".
	Mode string `json:"mode" example:"report"`
	// Site, when set, sweeps that site alone, by name.
	Site string `json:"site,omitempty"`
}

// retention handles GET /api/v1/admin/sites/retention.
//
// @Summary      Release retention
// @Description  How many releases each environment keeps by default, whether the daily sweep deletes or only reports, the grace before an object no release names is removed, and the most recent sweeps with what each removed (counts only).
// @Tags         Sites
// @Produce      json
// @Success      200  {object}  RetentionView
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/retention [get]
func (d Deps) retention(w http.ResponseWriter, r *http.Request) {
	cfg := d.Runtime.Live.Get().Releases
	sweeps, err := d.Runtime.Store.Sweeps(r.Context(), recentSweeps)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, RetentionView{
		KeepDefault: cfg.Keep(), Mode: cfg.SweepMode(), OrphanGrace: cfg.Grace().String(), Every: cfg.Interval().String(), Sweeps: sweeps,
	})
}

// runSweep handles POST /api/v1/admin/sites/retention/run.
//
// @Summary      Run a release sweep now
// @Description  Sweeps one site, or every site, now. In report mode it decides exactly as delete mode does and deletes nothing, answering which releases it would remove, how many files and bytes that frees, and the orphans past the grace; in delete mode it removes them. A release an environment keeps, an application release pins or a pending approval names is never removed. One sweep runs at a time across replicas.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      SweepBody  true  "The sweep"
// @Success      200   {object}  siteprune.Report
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/retention/run [post]
func (d Deps) runSweep(w http.ResponseWriter, r *http.Request) {
	var in SweepBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	if in.Mode != siteconfig.ModeDelete && in.Mode != siteconfig.ModeReport {
		httpjson.WriteError(w, http.StatusBadRequest, `mode: "report" or "delete"`)
		return
	}
	rep, err := d.Runtime.Prune.Run(r.Context(), siteprune.Request{Mode: in.Mode, Site: in.Site, RunBy: d.Author(r)})
	switch {
	case errors.Is(err, siteprune.ErrBusy):
		httpjson.WriteError(w, http.StatusConflict, "another sweep is running; try again when it has finished")
	case errors.Is(err, site.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "no such site")
	case err != nil:
		d.Fail(w, r, err)
	default:
		sitereq.WriteJSON(w, http.StatusOK, rep)
	}
}

// ReplicaTraffic is one replica's figures across every site.
type ReplicaTraffic struct {
	Instance string `json:"instance" example:"platform-7d9f-abc:8080"`
	sitetraffic.Totals
}

// ReplicasView is each replica's traffic over a range.
type ReplicasView struct {
	Range     string           `json:"range" example:"24h"`
	Recording bool             `json:"recording"`
	Replicas  []ReplicaTraffic `json:"replicas"`
}

// replicas handles GET /api/v1/admin/sites/traffic/replicas.
//
// @Summary      Read each replica's site traffic
// @Description  Each replica's requests and latency across every site over a range, named by the X-Platform-Instance it answers as, so a slow replica stands out beside the others (#2647). Administrators only.
// @Tags         Sites
// @Produce      json
// @Param        range  query  string  false  "1h, 24h (default), 7d or 30d"
// @Success      200  {object}  ReplicasView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/traffic/replicas [get]
func (d Deps) replicas(w http.ResponseWriter, r *http.Request) {
	rg, err := sitetraffic.RangeOf(r.URL.Query().Get("range"))
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out := ReplicasView{Range: rg.Name, Recording: d.Runtime.Live.Get().Traffic.IsEnabled(), Replicas: []ReplicaTraffic{}}
	if d.Runtime.TrafficStore != nil {
		by, order, err := d.Runtime.TrafficStore.Replicas(r.Context(), rg.Grain, rg.Since(time.Now()))
		if err != nil {
			d.Fail(w, r, err)
			return
		}
		for _, name := range order {
			out.Replicas = append(out.Replicas, ReplicaTraffic{Instance: name, Totals: sitetraffic.TotalsOf(by[name])})
		}
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}
