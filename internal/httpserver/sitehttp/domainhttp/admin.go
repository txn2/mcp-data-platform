package domainhttp

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitenames"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// adminBase is the administrators' domains.
const adminBase = "/api/v1/admin/sites/domains"

// Admin is what the administrators' routes read (#3453).
type Admin struct {
	Deps
	// Author is the administrator who asks.
	Author func(*http.Request) string
}

// RegisterAdmin mounts the administrators' routes behind wrap.
func RegisterAdmin(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Admin) {
	mux.Handle("GET "+adminBase+"/list", wrap(http.HandlerFunc(d.page)))
	mux.Handle("GET "+adminBase+"/check", wrap(http.HandlerFunc(d.free)))
	mux.Handle("POST "+adminBase+"/add", wrap(http.HandlerFunc(d.addAny)))
	mux.Handle("POST "+adminBase+"/{hostname}/remove", wrap(http.HandlerFunc(d.removeAny)))
	mux.Handle("POST "+adminBase+"/{hostname}/check", wrap(http.HandlerFunc(d.checkAgain)))
	mux.Handle("POST "+adminBase+"/{hostname}/connect", wrap(http.HandlerFunc(d.connect)))
}

func (d Admin) actor(r *http.Request) sitesvc.Actor {
	return sitesvc.Actor{Email: d.Author(r), Admin: true}
}

// page handles GET /api/v1/admin/sites/domains/list.
//
// @Summary      Domains of all sites and applications, one page at a time
// @Description  Every domain with whether it works and what is missing, who can open it, its certificate, the domains that redirect to it, the DNS records it needs and who added it (#3453). view=addresses lists the addresses sites have by themselves. Filters: f.status, f.attention (yes or no), f.opens (site, application), f.access (anyone, sign_in, endpoints), f.environment, f.added_by and f.added (a time). Without sort the most serious problems come first. The search looks through the domain, the site or application, the environment, who added it, and the name of the status.
// @Tags         Sites
// @Produce      json
// @Param        view      query  string  false  "domains or addresses"  Enums(domains, addresses)
// @Param        q         query  string  false  "Search"
// @Param        sort      query  string  false  "hostname, opens, status, access, certificate, added_by or added; - in front for descending"
// @Param        page      query  int     false  "From 1"
// @Param        per_page  query  int     false  "At most 200"
// @Success      200  {object}  sitedomain.AdminList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/list [get]
func (d Admin) page(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, sitedomain.AdminFields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	domains, addresses, err := d.everything(r.Context())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	shown := domains
	if r.URL.Query().Get("view") == "addresses" {
		shown = addresses
	}
	emails := make([]string, 0, len(shown))
	for i := range shown {
		emails = append(emails, shown[i].AddedBy)
	}
	names, err := sitenames.Of(r.Context(), d.Runtime.People, emails)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out := sitedomain.AdminList{
		Domains: len(domains), NeedAttention: sitedomain.Attention(domains), Addresses: len(addresses),
		RecordKnown: d.recordKnown(), AddressesKnown: len(d.Domains.Addresses()) > 0,
	}
	out.Items, out.Counts = sitedomain.AdminPage(shown, names, req)
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// everything is every domain with its state, and every address a site has by
// itself.
func (d Admin) everything(ctx context.Context) (domains, addresses []sitedomain.Listed, err error) {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		all, err := d.Runtime.Store.Domains(gctx)
		if err == nil {
			all = d.Runtime.Certificates.Decorate(gctx, d.Runtime.Routing.Domains(gctx, true, all))
			domains = d.Domains.Listing(all, time.Now())
		}
		return err
	})
	g.Go(func() error {
		sites, err := d.Runtime.Store.List(gctx)
		addresses = sitedomain.AddressListing(sites, d.Runtime.Live.Get().PagesDomain)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, nil, fmt.Errorf("reading the domains of every site: %w", err)
	}
	return domains, addresses, nil
}

// free handles GET /api/v1/admin/sites/domains/check.
//
// @Summary      Whether a domain can be added to any site
// @Description  Takes a domain or a pasted web address and says by the rules of adding it whether it is free, and which site or application has it when it is not.
// @Tags         Sites
// @Produce      json
// @Param        hostname  query  string  true  "Domain or web address"
// @Success      200  {object}  Check
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/check [get]
func (d Admin) free(w http.ResponseWriter, r *http.Request) { d.checked(w, r, d.actor(r), "") }

// AdminAddBody adds a domain to a site or to an application.
type AdminAddBody struct {
	AddBody
	Site        string `json:"site,omitempty"`
	Application string `json:"application,omitempty"`
}

// addAny handles POST /api/v1/admin/sites/domains/add.
//
// @Summary      Add a domain to a site or an application
// @Description  As adding one on the site's own page: with its role, public or not, and an undo id for a site's (#3453). An application's domain has no role and no public setting.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body  AdminAddBody  true  "The domain"
// @Success      201  {object}  sitedomain.Result
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/add [post]
func (d Admin) addAny(w http.ResponseWriter, r *http.Request) {
	var in AdminAddBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	req := sitesvc.DomainRequest{Hostname: in.Hostname, Site: in.Site, Environment: in.Environment, Application: in.Application, Public: in.Public, Reason: in.Reason}
	out, err := addDomain(r.Context(), d.Domains, d.actor(r), req, siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode})
	d.answer(w, r, http.StatusCreated, out, err)
}

// removeAny handles POST /api/v1/admin/sites/domains/{hostname}/remove.
//
// @Summary      Remove any domain with a way back
// @Description  Stops the portal answering at a domain. The domains that redirect to it open the website themselves. The answer has an undo id, for the domain of a site and of an application.
// @Tags         Sites
// @Produce      json
// @Param        hostname  path  string  true  "Domain"
// @Success      200  {object}  sitedomain.Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/{hostname}/remove [post]
func (d Admin) removeAny(w http.ResponseWriter, r *http.Request) {
	out, err := d.Domains.Remove(r.Context(), d.actor(r), r.PathValue(paramHost))
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// checkAgain handles POST /api/v1/admin/sites/domains/{hostname}/check.
//
// @Summary      Check any domain again
// @Description  Looks up the domain and reads the certificate it serves now, at most once a minute for each domain: a second check within the minute answers the last result with checked false and next_check_at. The portal connects to no private address.
// @Tags         Sites
// @Produce      json
// @Param        hostname  path  string  true  "Domain"
// @Success      200  {object}  sitecert.CheckResult
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/{hostname}/check [post]
func (d Admin) checkAgain(w http.ResponseWriter, r *http.Request) {
	var out *sitecert.CheckResult
	dom, err := d.Runtime.Store.Domain(r.Context(), site.NormalizeHost(r.PathValue(paramHost)))
	if err == nil {
		out, err = d.Runtime.Certificates.CheckAgain(r.Context(), dom.Hostname)
	}
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// connect handles POST /api/v1/admin/sites/domains/{hostname}/connect.
//
// @Summary      Run the script that connects a domain again
// @Description  Starts the Site routing script at once (#3453), which connects every site's domains, for a domain it could not connect.
// @Tags         Sites
// @Produce      json
// @Param        hostname  path  string  true  "Domain"
// @Success      202  {object}  site.RoutingRetry
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/domains/{hostname}/connect [post]
func (d Admin) connect(w http.ResponseWriter, r *http.Request) {
	dom, err := d.Runtime.Store.Domain(r.Context(), site.NormalizeHost(r.PathValue(paramHost)))
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	// An administrator's run is of every site, so it needs none named.
	if err := d.Runtime.Routing.Retry(r.Context(), true, nil, nil); err != nil {
		status, msg := d.Runtime.Routing.Refusal(err)
		httpjson.WriteError(w, status, msg)
		return
	}
	sitereq.WriteJSON(w, http.StatusAccepted, site.RoutingRetry{Site: dom.Site, Retried: true})
}
