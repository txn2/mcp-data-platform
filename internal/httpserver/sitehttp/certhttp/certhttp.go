// Package certhttp serves Check again on a site domain's certificate (#3114).
package certhttp

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// errNone answers a check where the deployment reads no certificates.
var errNone = &sitesvc.RefusedError{Msg: "certificate checks are not available on this deployment"}

// Deps is what the route reads.
type Deps struct {
	// Certificates is what checks, read on each request; nil refuses.
	Certificates func() *sitecert.Service
	Service      *sitesvc.Service
	// Belongs reports whether the hostname is a domain of the named site.
	Belongs func(ctx context.Context, site, hostname string) error
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Register mounts the route under the portal's sites path.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("POST /api/v1/portal/sites/{site}/domains/{hostname}/check", d.check)
}

// check handles POST /api/v1/portal/sites/{site}/domains/{hostname}/check.
//
// @Summary      Check a domain's certificate again
// @Description  Reads the certificate the domain serves now (#3114): one TLS handshake to the name on port 443, sending the name and nothing else. A name that resolves to a private, loopback or link-local address gets no connection and is answered as such. A second check within a minute of the last answers the last result, with checked false and next_check_at. For whoever may edit the site.
// @Tags         Sites
// @Produce      json
// @Param        site      path      string  true  "Site name or id"
// @Param        hostname  path      string  true  "Hostname"
// @Success      200       {object}  sitecert.CheckResult
// @Failure      403       {object}  httpjson.ProblemDetail
// @Failure      404       {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname}/check [post]
func (d Deps) check(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	siteRef, host := r.PathValue("site"), r.PathValue("hostname")
	res, err := d.checkAgain(r.Context(), c, siteRef, host)
	c.Record(r.Context(), "domains", map[string]any{"site": siteRef, "hostname": host}, err)
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, res)
}

func (d Deps) checkAgain(ctx context.Context, c teamhttp.Caller, siteRef, host string) (*sitecert.CheckResult, error) {
	if err := d.Belongs(ctx, siteRef, host); err != nil {
		return nil, err
	}
	certs := d.Certificates()
	if certs == nil {
		return nil, errNone
	}
	dom, err := sitecert.Managed(ctx, d.Service, c.Actor, host)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return certs.CheckAgain(ctx, dom.Hostname) //nolint:wrapcheck // answered by Fail
}
