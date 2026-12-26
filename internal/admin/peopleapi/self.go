package peopleapi

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// HeldPersona is a persona somebody has.
type HeldPersona struct {
	Name        string `json:"name" example:"data-engineer"`
	DisplayName string `json:"display_name" example:"Data engineer"`
	Priority    int    `json:"priority" example:"80"`
	// External is one for people outside the company, who have only that one.
	External bool `json:"external"`
}

// Self is a signed-in person's own account: what the account menu and
// Settings > Your addresses show.
type Self struct {
	Email    string        `json:"email"`
	Primary  string        `json:"primary_email"`
	Personas []SelfPersona `json:"personas"`
	// Source is assigned or identity_provider.
	Source string `json:"source" enums:"assigned,identity_provider"`
	// SignedInWith is how this request signed in: account is the sign-in of
	// the organization, api_key a key, and unknown anything else.
	SignedInWith string           `json:"signed_in_with" enums:"account,api_key,unknown"`
	Addresses    []people.Address `json:"addresses"`
	NotifyTo     string           `json:"notify_to"`
}

// SelfPersona is a persona the caller holds, with what it gives them (#3434).
type SelfPersona struct {
	PersonaRef
	// Description is the sentence an administrator wrote about it.
	Description string `json:"description,omitempty" example:"Reads the warehouse and makes assets."`
	// Sections are the parts of the portal it opens.
	Sections []accessreq.Section `json:"sections"`
	// Source is where it comes from: an administrator, who gave the persona or a
	// role that has it, the sign-in of the organization, the API key of the
	// request, or everybody has it. It is the first of Sources.
	Source string `json:"source" enums:"assigned,identity_provider,api_key,default"`
	// Sources are all of them: one that an administrator gave can come from the
	// sign-in as well, and stays when either is taken away.
	Sources []string `json:"sources" enums:"assigned,identity_provider,api_key,default" example:"assigned,identity_provider"`
}

// The sources of one persona beside those of an account.
const (
	sourceKey     = "api_key"
	sourceDefault = "default"
)

// SelfConfig carries what the self routes read.
type SelfConfig struct {
	Service *people.Service
	// Caller is the signed-in person's record address and roles; empty when
	// nobody is signed in.
	Caller func(*http.Request) (email string, roles []string)
	// SignedInWith is how the caller signed in, one of Self's values.
	SignedInWith func(*http.Request) string
	// Opens is what a persona gives of the portal.
	Opens func(*persona.Persona) persona.PortalAccess
}

// RegisterSelf mounts the signed-in person's own routes on the portal's
// authenticated mux.
func RegisterSelf(mux *http.ServeMux, cfg SelfConfig) {
	if cfg.Service == nil || cfg.Caller == nil || cfg.SignedInWith == nil || cfg.Opens == nil {
		return
	}
	s := &self{cfg: cfg, h: &handler{cfg: Config{Service: cfg.Service}}}
	mux.HandleFunc("GET /api/v1/portal/me/account", s.get)
	mux.HandleFunc("PUT /api/v1/portal/me/notify-to", s.notifyTo)
}

type self struct {
	cfg SelfConfig
	h   *handler
}

// get handles GET /api/v1/portal/me/account.
//
// @Summary      Read your account
// @Description  The personas you hold, each with its description, the sections of the portal it opens and everywhere it comes from (#3434): an administrator, the sign-in of the organization, the API key, or everybody has it. Also the addresses that sign in to your account, and which of them your notifications go to.
// @Tags         People
// @Produce      json
// @Success      200  {object}  Self
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/account [get]
func (s *self) get(w http.ResponseWriter, r *http.Request) {
	email, roles := s.cfg.Caller(r)
	if email == "" && len(roles) == 0 {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to read your account")
		return
	}
	out, err := s.read(r, email, roles)
	if err != nil {
		s.h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// NotifyInput chooses where notifications go.
type NotifyInput struct {
	Address string `json:"address"`
}

// notifyTo handles PUT /api/v1/portal/me/notify-to.
//
// @Summary      Choose where your notifications go
// @Description  Sends your notifications to one of the addresses that sign in to your account; your primary address unless you choose another.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  NotifyInput  true  "One of your addresses"
// @Success      200  {object}  Self
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/notify-to [put]
func (s *self) notifyTo(w http.ResponseWriter, r *http.Request) {
	email, roles := s.cfg.Caller(r)
	if email == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to choose where your notifications go")
		return
	}
	var in NotifyInput
	if !decode(w, r, &in) {
		return
	}
	if err := s.cfg.Service.ChooseNotifyTo(r.Context(), email, in.Address); err != nil {
		s.h.fail(w, r, err)
		return
	}
	out, err := s.read(r, email, roles)
	if err != nil {
		s.h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (s *self) read(r *http.Request, email string, roles []string) (Self, error) {
	svc := s.cfg.Service
	out := Self{Source: SourceIDP, SignedInWith: s.cfg.SignedInWith(r), Addresses: []people.Address{}}
	if slices.ContainsFunc(roles, persona.IsAssignedRole) {
		out.Source = SourceAssigned
	}
	// The caller's roles are what this request presents, so what is assigned
	// is among them only where it applies.
	held := svc.Registry.HeldForRoles(roles)
	if email == "" {
		// Whoever signed in without an address has personas and no record.
		out.Personas = s.personas(held, given{own: roles}, out.SignedInWith)
		return out, nil
	}
	record := svc.Resolver.RecordOf(email)
	out.Email, out.Primary = record, svc.Resolver.PrimaryOf(record)
	addrs, err := svc.Store.Addresses(r.Context(), record)
	if err != nil {
		return Self{}, err
	}
	out.Addresses = addrs
	entries, err := svc.Store.Directory(r.Context(), record)
	if err != nil {
		return Self{}, err
	}
	out.NotifyTo = out.Primary
	var entry people.Entry
	if len(entries) == 1 {
		entry = entries[0]
		out.NotifyTo = cmp.Or(entry.NotifyTo, out.Primary)
	}
	var assigned []string
	if out.SignedInWith != sourceKey { // a key presents its roles as its own
		assigned = svc.Resolver.Roles(record)
	}
	out.Personas = s.personas(held, splitRoles(roles, assigned, entry), out.SignedInWith)
	return out, nil
}

// given is the roles of a request by who gave them: an administrator in the
// platform, and the way the caller signed in.
type given struct{ admin, own []string }

// splitRoles tells the roles a person presents apart. The platform adds those it
// assigned to what the sign-in brought, and what the sign-in brought is on the
// person's record; an address that is not verified gets nothing added.
func splitRoles(roles, assigned []string, e people.Entry) given {
	if e.EmailVerified != nil && !*e.EmailVerified {
		return given{own: roles}
	}
	var out given
	for _, role := range roles {
		added := persona.IsAssignedRole(role) || slices.Contains(assigned, role)
		if added {
			out.admin = append(out.admin, role)
		}
		if !added || slices.Contains(e.Roles, role) {
			out.own = append(out.own, role)
		}
	}
	return out
}

func (s *self) personas(held []*persona.Persona, from given, signedInWith string) []SelfPersona {
	refs := s.h.refs(namesOf(held))
	out := make([]SelfPersona, 0, len(held))
	for i, p := range held {
		one := SelfPersona{
			PersonaRef: refs[i], Description: p.Description, Sections: accessreq.Sections(s.cfg.Opens(p)), Sources: sourcesOf(p, from, signedInWith),
		}
		one.Source = one.Sources[0]
		out = append(out, one)
	}
	return out
}

// sourcesOf is everywhere a persona comes from, and that everybody has it when
// it comes from nowhere else.
func sourcesOf(p *persona.Persona, from given, signedInWith string) []string {
	gives := func(roles []string) bool {
		return slices.ContainsFunc(roles, func(role string) bool {
			return role == persona.AssignedRole(p.Name) || slices.Contains(p.Roles, role)
		})
	}
	var out []string
	if gives(from.admin) {
		out = append(out, SourceAssigned)
	}
	if gives(from.own) {
		own := SourceIDP
		if signedInWith == sourceKey {
			own = sourceKey
		}
		out = append(out, own)
	}
	if len(out) == 0 {
		out = append(out, sourceDefault)
	}
	return out
}
