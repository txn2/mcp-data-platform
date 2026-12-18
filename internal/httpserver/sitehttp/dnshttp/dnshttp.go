// Package dnshttp serves the DNS instructions filled in for a hostname
// (#3136): to a site's managers as they type a domain into Add domain, and to
// administrators as Admin > Domains and the settings preview show them.
package dnshttp

import (
	"encoding/json"
	"net/http"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds a preview request: the text is at most 4,000 characters.
const maxBody = 64 << 10

// Deps is what the routes read.
type Deps struct {
	Service *sitesvc.Service
	// Live is the configuration in force, for the administrators' preview.
	Live *siteconfig.Live
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool)
	// Fail answers an error from the site service.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Register mounts the portal route.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET /api/v1/portal/sites/{site}/dns-instructions", d.forSite)
}

// RegisterAdmin mounts the administrators' preview, wrapped in their
// authorization; it reads only Live.
func RegisterAdmin(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	mux.Handle("POST /api/v1/admin/sites/dns-instructions", wrap(http.HandlerFunc(d.preview)))
}

// forSite handles GET /api/v1/portal/sites/{site}/dns-instructions.
//
// @Summary      DNS instructions for a domain
// @Description  The administrator's DNS instructions filled in for the hostname given (#3136), as the Add domain dialog shows them while a person types, and the prompt for a DNS provider's assistant. A hostname that is not valid yet fills the placeholders with plain words and has no prompt. For someone who manages the site; empty when no instructions are saved.
// @Tags         Sites
// @Produce      json
// @Param        site      path      string  true   "Site name or id"
// @Param        hostname  query     string  false  "The hostname being added"
// @Success      200       {object}  sitedns.Guide
// @Failure      403       {object}  httpjson.ProblemDetail
// @Failure      404       {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/dns-instructions [get]
func (d Deps) forSite(w http.ResponseWriter, r *http.Request) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return
	}
	st, err := d.Service.Find(r.Context(), r.PathValue("site"))
	if err == nil {
		err = d.Service.MayEdit(r.Context(), c.Actor, st)
	}
	if err != nil {
		d.Fail(w, r, err)
		return
	}
	write(w, d.Service.DNSFor(r.URL.Query().Get("hostname")))
}

// PreviewBody asks for DNS instructions filled in for one hostname: the saved
// ones, or the text and addresses given, which the settings page sends before
// they are saved.
type PreviewBody struct {
	Hostname        string   `json:"hostname" example:"shop.example.com"`
	Text            *string  `json:"text,omitempty"`
	DomainAddresses []string `json:"domain_addresses,omitempty" example:"198.51.100.20"`
}

// preview handles POST /api/v1/admin/sites/dns-instructions.
//
// @Summary      Fill DNS instructions for a hostname
// @Description  The DNS instructions filled in for a hostname (#3136), and the prompt for a DNS provider's assistant: the saved instructions and Domain addresses, or the text and addresses given, as Admin > Domains' Add domain dialog and the settings page's preview show them. Nothing is saved. A hostname that is not valid yet fills the placeholders with plain words and has no prompt.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        body  body      PreviewBody  true  "The hostname, and optionally unsaved text and addresses"
// @Success      200   {object}  sitedns.Guide
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      422   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/sites/dns-instructions [post]
func (d Deps) preview(w http.ResponseWriter, r *http.Request) {
	var in PreviewBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return
	}
	cfg := d.Live.Get()
	text, addrs := cfg.DNSInstructions, cfg.DomainAddresses
	if in.Text != nil {
		text = *in.Text
	}
	if in.DomainAddresses != nil {
		addrs = in.DomainAddresses
	}
	if utf8.RuneCountInString(text) > siteconfig.MaxDNSInstructions {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, siteconfig.ErrDNSInstructionsTooLong.Error())
		return
	}
	write(w, sitedns.Fill(text, in.Hostname, addrs))
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, v)
}
