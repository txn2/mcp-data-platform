package peopleapi

import (
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Self is a signed-in person's own account: what the account menu and
// Settings > Your addresses show.
type Self struct {
	Email    string       `json:"email"`
	Primary  string       `json:"primary_email"`
	Personas []PersonaRef `json:"personas"`
	// Source is assigned or identity_provider.
	Source    string           `json:"source" enums:"assigned,identity_provider"`
	Addresses []people.Address `json:"addresses"`
	NotifyTo  string           `json:"notify_to"`
}

// SelfConfig carries what the self routes read.
type SelfConfig struct {
	Service *people.Service
	// Caller is the signed-in person's record address and roles; empty when
	// nobody is signed in.
	Caller func(*http.Request) (email string, roles []string)
}

// RegisterSelf mounts the signed-in person's own routes on the portal's
// authenticated mux.
func RegisterSelf(mux *http.ServeMux, cfg SelfConfig) {
	if cfg.Service == nil || cfg.Caller == nil {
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
// @Description  The personas you hold and whether an administrator assigned them or your identity provider roles give them, the addresses that sign in to your account, and which of them your notifications go to.
// @Tags         People
// @Produce      json
// @Success      200  {object}  Self
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me/account [get]
func (s *self) get(w http.ResponseWriter, r *http.Request) {
	email, roles := s.cfg.Caller(r)
	if email == "" {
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
	record := svc.Resolver.RecordOf(email)
	// The caller's roles are what this request presents, so what is assigned
	// is among them only where it applies.
	held := namesOf(svc.Registry.HeldForRoles(roles))
	out := Self{
		Email: record, Primary: svc.Resolver.PrimaryOf(record), Personas: s.h.refs(held),
		Source: SourceIDP, Addresses: []people.Address{},
	}
	if slices.ContainsFunc(roles, persona.IsAssignedRole) {
		out.Source = SourceAssigned
	}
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
	if len(entries) == 1 && entries[0].NotifyTo != "" {
		out.NotifyTo = entries[0].NotifyTo
	}
	return out, nil
}
