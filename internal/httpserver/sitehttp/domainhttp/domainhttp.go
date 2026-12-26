// Package domainhttp serves the Domains page of a site (#3397) and the list of
// every domain for administrators (#3453).
package domainhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// paramHost is a domain, in an address and in the record of a change, and
// paramSite the site in the record.
const (
	paramHost = "hostname"
	paramSite = "site"
)

// Deps is what the portal routes read.
type Deps struct {
	sitereq.Deps
	Domains  *sitedomain.Service
	Runtime  *sitewire.Runtime
	Requests *siterequests.Service
}

// Register mounts the routes of a site's Domains page.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+base+"/domains/list", d.list)
	mux.HandleFunc("GET "+base+"/domains/check", d.check)
	mux.HandleFunc("POST "+base+"/domains/add", d.add)
	mux.HandleFunc("POST "+base+"/domains/{hostname}/change", d.change)
	mux.HandleFunc("POST "+base+"/domains/{hostname}/move", d.move)
	mux.HandleFunc("POST "+base+"/domains/{hostname}/remove", d.remove)
}

// View is one domain of a site.
type View struct {
	Hostname    string `json:"hostname" example:"stores.example.com"`
	Environment string `json:"environment" example:"prod"`
	Public      bool   `json:"public"`
	Primary     bool   `json:"primary"`
	Mode        string `json:"mode" enums:"serve,redirect"`
	RedirectsTo string `json:"redirects_to,omitempty"`
	// State says whether it works and what is missing. What the name leads to
	// is told to the people who manage the site.
	State   sitedomain.State    `json:"state"`
	Records []sitedomain.Record `json:"records"`
	Routing *site.Routing       `json:"routing,omitempty"`
	// Request is the wish to make it public, while it waits or is approved
	// and not carried out.
	Request *siterequests.Request `json:"request,omitempty"`
	AddedBy string                `json:"added_by"`
	AddedAt time.Time             `json:"added_at"`
}

// List is a site's domains and what a new one needs.
type List struct {
	Items []View `json:"items"`
	// NeedAttention is how many do not work yet or any more.
	NeedAttention int `json:"need_attention"`
	Max           int `json:"max" example:"50"`
	// RecordKnown is whether an administrator saved where domains point.
	RecordKnown bool `json:"record_known"`
}

// list handles GET /api/v1/portal/sites/{site}/domains/list.
//
// @Summary      A site's domains
// @Description  Each domain with whether it works and what is missing, the DNS records it needs, who can open it, and the request to make it public that waits (#3397). Someone who does not manage the site sees the domains of the environments they can open, without what the names lead to.
// @Tags         Sites
// @Produce      json
// @Param        site  path  string  true  "Site name or id"
// @Success      200  {object}  List
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/list [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Scope(w, r)
	if !ok {
		return
	}
	out, err := d.read(r.Context(), s)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

func (d Deps) read(ctx context.Context, s *sitereq.Scope) (*List, error) {
	domains, err := d.Runtime.Store.SiteDomains(ctx, s.Site.ID)
	if err != nil {
		return nil, err
	}
	wishes, err := d.wishes(ctx, s)
	if err != nil {
		return nil, err
	}
	domains = d.Runtime.Certificates.DecorateFor(ctx, d.Runtime.Routing.Domains(ctx, s.Actor.Admin, domains), true)
	now := time.Now()
	out := &List{Items: []View{}, Max: site.MaxDomains, RecordKnown: d.recordKnown()}
	for i := range domains {
		one := &domains[i]
		if !s.Sees(one.Environment) {
			continue
		}
		v := View{
			Hostname: one.Hostname, Environment: one.Environment, Public: one.Public, Primary: one.Primary, Mode: one.Mode, RedirectsTo: one.RedirectsTo,
			State: sitedomain.Of(one, now), Records: []sitedomain.Record{}, AddedBy: one.CreatedBy, AddedAt: one.CreatedAt,
		}
		if s.Perms.Manage {
			v.Records, v.Routing, v.Request = d.Domains.Records(one.Hostname), one.Routing, wishes[one.Hostname]
		} else {
			v.State.Addresses, v.State.Detail = []string{}, ""
		}
		if v.State.Kind != sitedomain.StateOK {
			out.NeedAttention++
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// recordKnown is whether an administrator saved what a DNS record points at.
func (d Deps) recordKnown() bool { return d.Domains.Target() != "" || len(d.Domains.Addresses()) > 0 }

// wishes are the open requests to make a domain public, by domain.
func (d Deps) wishes(ctx context.Context, s *sitereq.Scope) (map[string]*siterequests.Request, error) {
	out := map[string]*siterequests.Request{}
	if !s.Perms.Manage {
		return out, nil
	}
	all, err := d.Requests.Open(ctx, s.Site, s.Actor.Email)
	for i := range all {
		if all[i].Kind == siterequests.KindPublic {
			out[all[i].Domain] = &all[i]
		}
	}
	return out, err
}

// Check says whether a domain can be added.
type Check struct {
	// Hostname is the domain in what was typed or pasted.
	Hostname  string              `json:"hostname"`
	Available bool                `json:"available"`
	Reason    string              `json:"reason,omitempty"`
	Records   []sitedomain.Record `json:"records"`
}

// check handles GET /api/v1/portal/sites/{site}/domains/check.
//
// @Summary      Whether a domain can be added
// @Description  Takes a domain or a pasted web address, and says by the rules of adding it whether it is free. When another site has it, the reason names that site and its owner to a caller who can open some of that site, and says only that it is in use to anyone else. For someone who manages the site.
// @Tags         Sites
// @Produce      json
// @Param        site      path   string  true  "Site name or id"
// @Param        hostname  query  string  true  "Domain or web address"
// @Success      200  {object}  Check
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/check [get]
func (d Deps) check(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	d.checked(w, r, s.Actor, s.Site.ID)
}

func (d Deps) checked(w http.ResponseWriter, r *http.Request, actor sitesvc.Actor, siteID string) {
	host := sitedomain.HostOf(r.URL.Query().Get(paramHost))
	err := d.Domains.Check(r.Context(), actor, siteID, host)
	reason := reasonOf(err)
	if err != nil && reason == "" {
		d.Refuse(w, r, err)
		return
	}
	out := Check{Hostname: host, Records: []sitedomain.Record{}, Available: err == nil, Reason: reason}
	if out.Available {
		out.Records = d.Domains.Records(host)
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// reasonOf is why a domain cannot be added, "" for a failure that says nothing
// about the domain.
func reasonOf(err error) string {
	if refused, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		return refused.Msg
	}
	if taken, ok := errors.AsType[*sitedomain.TakenError](err); ok {
		return taken.Error()
	}
	return ""
}

// AddBody adds a domain.
type AddBody struct {
	// Hostname is a domain, or a web address it is taken from.
	Hostname    string `json:"hostname" example:"stores.example.com"`
	Environment string `json:"environment" example:"prod"`
	// After is the environment a new one comes after.
	After string `json:"after,omitempty"`
	// Primary makes it the main domain, and Mode is serve or redirect.
	Primary *bool  `json:"primary,omitempty"`
	Mode    string `json:"mode,omitempty" enums:"serve,redirect"`
	Public  bool   `json:"public,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// maxReason bounds the reason for making a domain public.
const maxReason = 1000

// add handles POST /api/v1/portal/sites/{site}/domains/add.
//
// @Summary      Add a domain
// @Description  Adds a domain, or the domain of a pasted web address, to an environment, which is created when the site has none of that name (#3397). It can be the main domain, redirect to it, and be public, which is the owner's or an administrator's to choose and waits for an approval where the environment needs one. The answer has the DNS records to create and an undo id. A site has at most 50 domains.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string   true  "Site name or id"
// @Param        body  body  AddBody  true  "The domain"
// @Success      201  {object}  sitedomain.Result
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/add [post]
func (d Deps) add(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in AddBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	req := sitesvc.DomainRequest{Hostname: in.Hostname, Site: s.Site.ID, Environment: in.Environment, Public: in.Public, Reason: in.Reason}
	if in.After != "" && s.Site.Environment(in.Environment) == nil {
		req.Place = &site.Place{After: in.After}
	}
	out, err := addDomain(r.Context(), d.Domains, s.Actor, req, siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode})
	s.Record(r.Context(), "add_domain", map[string]any{paramSite: s.Site.Name, paramHost: sitedomain.HostOf(in.Hostname), "environment": in.Environment, "public": in.Public}, err)
	d.answer(w, r, http.StatusCreated, out, err)
}

func addDomain(ctx context.Context, svc *sitedomain.Service, actor sitesvc.Actor, req sitesvc.DomainRequest, role siteenv.DomainRole) (*sitedomain.Result, error) {
	if err := sitereq.CheckText("The reason", req.Reason, maxReason); err != nil {
		return nil, err
	}
	return svc.Add(ctx, actor, req, role)
}

// ChangeBody changes a domain; what is left out stays.
type ChangeBody struct {
	Public  *bool  `json:"public,omitempty"`
	Primary *bool  `json:"primary,omitempty"`
	Mode    string `json:"mode,omitempty" enums:"serve,redirect"`
	Reason  string `json:"reason,omitempty"`
}

// change handles POST /api/v1/portal/sites/{site}/domains/{hostname}/change.
//
// @Summary      Change a domain
// @Description  Makes a domain public or asks people to sign in, makes it the main domain, or has it redirect to the main domain or open the website itself. The answer has an undo id when the caller could also make the opposite change: requiring a sign-in where public needs an approval has none.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path  string      true  "Site name or id"
// @Param        hostname  path  string      true  "Domain"
// @Param        body      body  ChangeBody  true  "The change"
// @Success      200  {object}  sitedomain.Result
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname}/change [post]
func (d Deps) change(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.managedDomain(w, r)
	if !ok {
		return
	}
	var in ChangeBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	host := r.PathValue(paramHost)
	err := sitereq.CheckText("The reason", in.Reason, maxReason)
	var out *sitedomain.Result
	if err == nil {
		out, err = d.Domains.Set(r.Context(), s.Actor, host, siteenv.DomainChange{Public: in.Public, Reason: in.Reason, Role: siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode}})
	}
	s.Record(r.Context(), "set_domain", map[string]any{paramSite: s.Site.Name, paramHost: host, "public": in.Public, "primary": in.Primary, "mode": in.Mode}, err)
	d.answer(w, r, http.StatusOK, out, err)
}

// MoveBody names the environment a domain opens next.
type MoveBody struct {
	Environment string `json:"environment" example:"prod"`
}

// move handles POST /api/v1/portal/sites/{site}/domains/{hostname}/move.
//
// @Summary      Move a domain to another environment
// @Description  Has a domain open another environment at once, keeping who can open it. It becomes the main domain of an environment that has none. Refused for a domain others redirect to, for a public one moved by someone who does not own the site, and into or out of an environment that needs approvals as making it public or removing it there is.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site      path  string    true  "Site name or id"
// @Param        hostname  path  string    true  "Domain"
// @Param        body      body  MoveBody  true  "Where to"
// @Success      200  {object}  sitedomain.Result
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname}/move [post]
func (d Deps) move(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.managedDomain(w, r)
	if !ok {
		return
	}
	var in MoveBody
	if !sitereq.Decode(w, r, &in) {
		return
	}
	host := r.PathValue(paramHost)
	out, err := d.Domains.Move(r.Context(), s.Actor, host, in.Environment)
	s.Record(r.Context(), "set_domain", map[string]any{paramSite: s.Site.Name, paramHost: host, "environment": in.Environment}, err)
	d.answer(w, r, http.StatusOK, out, err)
}

// remove handles POST /api/v1/portal/sites/{site}/domains/{hostname}/remove.
//
// @Summary      Remove a domain with a way back
// @Description  Stops the site answering at a domain. The domains that redirect to it open the website themselves. The answer has an undo id, except where the caller could not add the domain again as it was.
// @Tags         Sites
// @Produce      json
// @Param        site      path  string  true  "Site name or id"
// @Param        hostname  path  string  true  "Domain"
// @Success      200  {object}  sitedomain.Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/domains/{hostname}/remove [post]
func (d Deps) remove(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.managedDomain(w, r)
	if !ok {
		return
	}
	host := r.PathValue(paramHost)
	out, err := d.Domains.Remove(r.Context(), s.Actor, host)
	s.Record(r.Context(), "remove_domain", map[string]any{paramSite: s.Site.Name, paramHost: host}, err)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// managedDomain is Managed for a request about a domain of the site.
func (d Deps) managedDomain(w http.ResponseWriter, r *http.Request) (*sitereq.Scope, *http.Request, bool) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return nil, nil, false
	}
	dom, err := d.Runtime.Store.Domain(r.Context(), site.NormalizeHost(r.PathValue(paramHost)))
	if err == nil && dom.SiteID != s.Site.ID {
		err = site.ErrNoDomain
	}
	if err != nil {
		d.Refuse(w, r, err)
		return nil, nil, false
	}
	return s, r, true
}

func (d Deps) answer(w http.ResponseWriter, r *http.Request, status int, out *sitedomain.Result, err error) {
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, status, out)
}

// Back is a check or a restore of a change of a site, made as an actor.
type Back func(ctx context.Context, actor sitesvc.Actor, siteID string, before json.RawMessage) error

// Undoer is who takes a change back, the person the request is from, and ctx
// carrying them as a route of the site does: a folder is judged by it.
type Undoer func(ctx context.Context) (context.Context, sitesvc.Actor, bool)

// As runs back for the caller of ctx, and refuses when nobody is signed in.
func As(who Undoer, back Back) func(ctx context.Context, by, siteID string, before json.RawMessage) error {
	return func(ctx context.Context, _, siteID string, before json.RawMessage) error {
		ctx, actor, ok := who(ctx)
		if !ok {
			return undo.ErrNotAllowed
		}
		return back(ctx, actor, siteID, before)
	}
}
