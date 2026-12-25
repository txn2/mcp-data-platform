// Package peopleapi is the admin REST surface for people (#2269, #2882,
// #2883): Admin > Users and a person's page. It lists people with the
// personas they hold and where those come from, adds a person before their
// first sign-in, assigns personas in the platform or returns a person to
// their identity provider roles, sets and clears No access, and adds,
// removes and makes primary the addresses that sign in as a person. Every
// change is recorded in the audit log.
package peopleapi //nolint:revive // max-public-structs: the exported types are the request and answer bodies of one admin surface (a person, their row and detail, the counts, the inputs each change takes and the refusal it can answer with), not a heap of unrelated types.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Routes, and the path values and parameters they carry.
const (
	methodGet    = "GET "
	methodPut    = "PUT "
	methodDelete = "DELETE "
	pathEmail    = "email"
	keyAddress   = "address"
	peoplePath   = "/api/v1/admin/people"
	personPath   = peoplePath + "/{email}"
	settingsPath = "/api/v1/admin/settings/personas"
)

// Where a person's personas come from.
const (
	SourceAssigned = "assigned"
	SourceIDP      = "identity_provider"
	SourceNoAccess = "no_access"
)

// List filters.
const (
	FilterAll         = "all"
	FilterAssigned    = "assigned"
	FilterIDP         = "identity_provider"
	FilterNotSignedIn = "not_signed_in"
	FilterNoAccess    = "no_access"
)

const maxBody = 64 << 10

// Config carries the service and the parent-owned helpers.
type Config struct {
	// Service carries out the changes. nil mounts nothing.
	Service *people.Service
	// Author resolves the acting administrator's address.
	Author func(*http.Request) string
	// Audit records each change; nil records nothing.
	Audit middleware.AuditLogger
	// Notify tells a person an address was added to their account; nil
	// sends nothing.
	Notify func(r *http.Request, primary, address, by string)
	// Access reads what the deployment serves, for a person's access.
	Access Inventory
	// Settings reads and writes personas.combine; nil serves no settings.
	Settings SettingsStore
	// RoleAutomations names the automations granted to a role, for the
	// check before a role is assigned (#2902); nil names none.
	RoleAutomations func(ctx context.Context, role string) ([]string, error)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// PersonaRef is a persona as a list shows it.
type PersonaRef struct {
	Name        string `json:"name" example:"sales"`
	DisplayName string `json:"display_name" example:"Sales"`
	External    bool   `json:"external,omitempty"`
}

// NoAccess says who set No access and when.
type NoAccess struct {
	By string     `json:"by"`
	At *time.Time `json:"at,omitempty"`
}

// PersonRow is one person in Admin > Users.
type PersonRow struct {
	Email     string   `json:"email" example:"dana@example.com"`
	Primary   string   `json:"primary_email" example:"dana@example.com"`
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Aliases   []string `json:"aliases"`
	// Personas are the ones the person holds now, from every source.
	Personas []PersonaRef `json:"personas"`
	// AssignedPersonas are the ones assigned to them in the platform. One
	// that is not in Personas does not apply: see EmailVerified.
	AssignedPersonas []PersonaRef `json:"assigned_personas"`
	// FromIDP are the personas their identity provider roles grant, at the
	// last sign-in.
	FromIDP []PersonaRef `json:"identity_provider_personas"`
	// EmailVerified is whether the identity provider said the address is
	// verified at the last sign-in, absent until a sign-in records it. While
	// it is false, nothing assigned in the platform applies (#3561).
	EmailVerified *bool `json:"email_verified,omitempty"`
	// Source is assigned for a person with personas assigned in the
	// platform, else identity_provider, or no_access.
	Source     string     `json:"source" enums:"assigned,identity_provider,no_access"`
	Roles      []string   `json:"identity_provider_roles"`
	SignedIn   bool       `json:"signed_in"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	NoAccess   *NoAccess  `json:"no_access,omitempty"`
}

// Counts are the people each filter holds.
type Counts struct {
	All         int `json:"all"`
	Assigned    int `json:"assigned"`
	IDP         int `json:"identity_provider"`
	NotSignedIn int `json:"not_signed_in"`
	NoAccess    int `json:"no_access"`
}

// PeopleList is the list response.
type PeopleList struct {
	People  []PersonRow `json:"people"`
	Total   int         `json:"total"`
	Counts  Counts      `json:"counts"`
	Combine string      `json:"combine" enums:"priority,all"`
}

// RoleGrant is one role the person presents and the persona it gives.
type RoleGrant struct {
	Role    string `json:"role"`
	Persona string `json:"persona,omitempty"`
	// Assigned is set for a role assigned in the platform (#2902).
	Assigned bool `json:"assigned,omitempty"`
}

// PersonDetail is a person's page.
type PersonDetail struct {
	PersonRow
	// Addresses are the aliases with when each was added and signed in.
	Addresses []people.Address `json:"addresses"`
	// NotifyTo is where the person's notifications go.
	NotifyTo string `json:"notify_to"`
	// RoleGrants say which role gives which persona: the identity provider's
	// at the last sign-in, then the ones assigned in the platform.
	RoleGrants []RoleGrant `json:"role_grants"`
	// PersonaAssignments say who assigned each persona and when.
	PersonaAssignments []people.AssignedPersona `json:"persona_assignments"`
	// AssignedRoles are the roles assigned to the person in the platform
	// (#2902), presented on every request beside their identity provider
	// roles.
	AssignedRoles []people.AssignedRole `json:"assigned_roles"`
}

// PersonaInput assigns personas.
type PersonaInput struct {
	Personas []string `json:"personas"`
}

// AddPersonInput adds a person before their first sign-in.
type AddPersonInput struct {
	Email     string   `json:"email" validate:"required"`
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Personas  []string `json:"personas"`
}

// AddressInput names an address.
type AddressInput struct {
	Address string `json:"address"`
}

type handler struct{ cfg Config }

// Register mounts the people routes, each behind wrap, the admin API's
// authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Service == nil {
		return
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	for pattern, fn := range map[string]http.HandlerFunc{
		methodGet + peoplePath:                             h.list,
		"POST " + peoplePath:                               h.add,
		methodGet + personPath:                             h.get,
		methodPut + personPath + "/personas":               h.assign,
		methodDelete + personPath + "/personas":            h.returnToIDP,
		methodPut + personPath + "/no-access":              h.setNoAccess,
		methodDelete + personPath + "/no-access":           h.clearNoAccess,
		"POST " + personPath + "/addresses":                h.addAddress,
		methodGet + personPath + "/addresses/check":        h.checkAddress,
		methodDelete + personPath + "/addresses/{address}": h.removeAddress,
		methodPut + personPath + "/primary":                h.makePrimary,
		methodGet + personPath + "/access":                 h.access,
		"POST " + personPath + "/roles":                    h.addRole,
		methodGet + personPath + "/roles/check":            h.checkRole,
		methodDelete + personPath + "/roles/{role}":        h.removeRole,
		methodGet + "/api/v1/admin/personas/{name}/people": h.personaPeople,
		methodGet + settingsPath:                           h.getSettings,
		methodPut + settingsPath:                           h.putSettings,
		methodGet + settingsPath + "/preview":              h.preview,
	} {
		mux.Handle(pattern, wrap(fn))
	}
}

// list handles GET /api/v1/admin/people.
//
// @Summary      List people
// @Description  Every person who has signed in or an administrator added, with the personas they hold now, which of them are assigned in the platform and which their identity provider roles grant, whether their address was verified at the last sign-in, the addresses that sign in as them, and the people each filter holds. filter is all, assigned, identity_provider, not_signed_in or no_access; q matches a name or address.
// @Tags         People
// @Produce      json
// @Param        filter  query  string  false  "all, assigned, identity_provider, not_signed_in, no_access"
// @Param        q       query  string  false  "Name or address"
// @Param        limit   query  int     false  "Page size (default 50, at most 500)"
// @Param        offset  query  int     false  "Rows to skip"
// @Success      200  {object}  PeopleList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	entries, err := h.cfg.Service.Store.Directory(r.Context(), "")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	filter := r.URL.Query().Get("filter")
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := PeopleList{People: []PersonRow{}, Combine: h.cfg.Service.Registry.Combine()}
	for _, e := range entries {
		row := h.row(e)
		count(&out.Counts, row)
		if matches(row, filter, q) {
			out.People = append(out.People, row)
		}
	}
	out.Total = len(out.People)
	limit, offset := page(r)
	out.People = out.People[min(offset, len(out.People)):min(offset+limit, len(out.People))]
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// get handles GET /api/v1/admin/people/{email}.
//
// @Summary      Read a person
// @Description  A person's page: the personas they hold, which role gives which persona, who assigned each assigned persona, whether assigned personas apply (they do once the identity provider says the address is verified), their addresses with when each was added and last signed in, where their notifications go, and No access.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Success      200  {object}  PersonDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	detail, err := h.detail(r, r.PathValue(pathEmail))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, detail)
}

// add handles POST /api/v1/admin/people.
//
// @Summary      Add a person
// @Description  Adds someone who has not signed in yet. With personas, they get those personas on their first sign-in through this address once the identity provider says it is verified; with none, they are added only so people can share with them. An address that already signs in as someone is refused.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  AddPersonInput  true  "The person"
// @Success      201  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people [post]
func (h *handler) add(w http.ResponseWriter, r *http.Request) {
	var in AddPersonInput
	if !decode(w, r, &in) {
		return
	}
	err := h.cfg.Service.AddPerson(r.Context(), people.NewPerson{
		Email: in.Email, FirstName: in.FirstName, LastName: in.LastName, Personas: in.Personas, By: h.author(r),
	})
	h.record(r, "people.add", in.Email, map[string]any{"personas": in.Personas}, err)
	h.answer(w, r, in.Email, http.StatusCreated, err)
}

// assign handles PUT /api/v1/admin/people/{email}/personas.
//
// @Summary      Assign personas
// @Description  Makes these the personas assigned to the person in the platform, in place of the ones assigned before. Assigned personas are added to what the person's identity provider roles grant and always combine with it; they never take access away, which is what No access is for. They apply to a sign-in whose address the identity provider says is verified, from the person's next request. Refused for an external persona, an unknown persona, an empty list (remove the assigned personas instead), and a change that would leave nobody able to reach the administrator persona.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        email  path  string        true  "The person's address"
// @Param        body   body  PersonaInput  true  "The personas"
// @Success      200  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/personas [put]
func (h *handler) assign(w http.ResponseWriter, r *http.Request) {
	var in PersonaInput
	if !decode(w, r, &in) {
		return
	}
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.AssignPersonas(r.Context(), email, in.Personas, h.author(r))
	h.record(r, "people.assign_personas", email, map[string]any{"personas": in.Personas}, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// returnToIDP handles DELETE /api/v1/admin/people/{email}/personas.
//
// @Summary      Remove assigned personas
// @Description  Removes every persona assigned to the person in the platform. From their next request they hold what their identity provider roles grant. Refused when it would leave nobody able to reach the administrator persona.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Success      200  {object}  PersonDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/personas [delete]
func (h *handler) returnToIDP(w http.ResponseWriter, r *http.Request) {
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.ReturnToIdentityProvider(r.Context(), email)
	h.record(r, "people.return_to_identity_provider", email, nil, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// setNoAccess handles PUT /api/v1/admin/people/{email}/no-access.
//
// @Summary      Set No access
// @Description  Refuses every request from the person on their next one, whatever their identity provider says: the portal, agents, the admin API, keys bound to them and runs of their automations. Nothing they own is deleted or moved. Refused when it would leave nobody able to reach the administrator persona.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Success      200  {object}  PersonDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/no-access [put]
func (h *handler) setNoAccess(w http.ResponseWriter, r *http.Request) {
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.SetNoAccess(r.Context(), email, true, h.author(r))
	h.record(r, "people.set_no_access", email, nil, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// clearNoAccess handles DELETE /api/v1/admin/people/{email}/no-access.
//
// @Summary      Clear No access
// @Description  Restores the person's access on their next request.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Success      200  {object}  PersonDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/no-access [delete]
func (h *handler) clearNoAccess(w http.ResponseWriter, r *http.Request) {
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.SetNoAccess(r.Context(), email, false, h.author(r))
	h.record(r, "people.clear_no_access", email, nil, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// addAddress handles POST /api/v1/admin/people/{email}/addresses.
//
// @Summary      Add an address
// @Description  Adds an address that signs in as the person, matched only when the identity provider says it is verified. What is addressed to it follows the person in the same transaction: its active shares, view shares and site grants, and a directory entry an administrator added for it that never signed in, whose assigned personas are dropped. It is refused only for an address someone signed in with, which is a person of its own, and for one that is already another person's. The person is emailed at their primary address.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        email  path  string        true  "The person's address"
// @Param        body   body  AddressInput  true  "The address"
// @Success      200  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/addresses [post]
func (h *handler) addAddress(w http.ResponseWriter, r *http.Request) {
	var in AddressInput
	if !decode(w, r, &in) {
		return
	}
	email := r.PathValue(pathEmail)
	moves, err := h.cfg.Service.AddAlias(r.Context(), email, in.Address, h.author(r))
	h.record(r, "people.add_address", email, map[string]any{keyAddress: in.Address, "moved": moves}, err)
	if err == nil && h.cfg.Notify != nil {
		h.cfg.Notify(r, h.cfg.Service.Resolver.PrimaryOf(email), in.Address, h.author(r))
	}
	h.answer(w, r, email, http.StatusOK, err)
}

// AddressCheck is what adding an address would do: what moves to the person,
// or the refusal it meets.
type AddressCheck struct {
	Address string            `json:"address"`
	Moves   people.AliasMoves `json:"moves"`
	// Refused is the refusal an add would meet, absent when it would be added.
	Refused *Refused `json:"refused,omitempty"`
}

// checkAddress handles GET /api/v1/admin/people/{email}/addresses/check.
//
// @Summary      Check an address before adding it
// @Description  What adding the address would do, changing nothing: what is addressed to it and would follow the person (shares, view shares, site grants, the addresses and directory entry it brings), or the refusal the add would meet.
// @Tags         People
// @Produce      json
// @Param        email    path   string  true  "The person's address"
// @Param        address  query  string  true  "The address to add"
// @Success      200  {object}  AddressCheck
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/addresses/check [get]
func (h *handler) checkAddress(w http.ResponseWriter, r *http.Request) {
	address := r.URL.Query().Get(keyAddress)
	moves, err := h.cfg.Service.CheckAlias(r.Context(), r.PathValue(pathEmail), address)
	out := AddressCheck{Address: strings.ToLower(strings.TrimSpace(address)), Moves: moves}
	var refusal *people.RefusalError
	switch {
	case errors.As(err, &refusal):
		body := refusedBody(refusal)
		out.Refused = &body
	case err != nil:
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// removeAddress handles DELETE /api/v1/admin/people/{email}/addresses/{address}.
//
// @Summary      Remove an address
// @Description  The address no longer signs in as the person. The primary address cannot be removed: make another primary first.
// @Tags         People
// @Produce      json
// @Param        email    path  string  true  "The person's address"
// @Param        address  path  string  true  "The address to remove"
// @Success      200  {object}  PersonDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/addresses/{address} [delete]
func (h *handler) removeAddress(w http.ResponseWriter, r *http.Request) {
	email, address := r.PathValue(pathEmail), r.PathValue(keyAddress)
	err := h.cfg.Service.RemoveAlias(r.Context(), email, address)
	h.record(r, "people.remove_address", email, map[string]any{keyAddress: address}, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// makePrimary handles PUT /api/v1/admin/people/{email}/primary.
//
// @Summary      Make an address primary
// @Description  The address the platform shows and emails for the person. The previous primary keeps signing in to the same account, and everything the person owns and everything shared with them stays with them.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        email  path  string        true  "The person's address"
// @Param        body   body  AddressInput  true  "The address"
// @Success      200  {object}  PersonDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/primary [put]
func (h *handler) makePrimary(w http.ResponseWriter, r *http.Request) {
	var in AddressInput
	if !decode(w, r, &in) {
		return
	}
	email := r.PathValue(pathEmail)
	err := h.cfg.Service.MakePrimary(r.Context(), email, in.Address)
	h.record(r, "people.make_primary", email, map[string]any{keyAddress: in.Address}, err)
	h.answer(w, r, email, http.StatusOK, err)
}

// row builds a person's list entry.
func (h *handler) row(e people.Entry) PersonRow {
	svc := h.cfg.Service
	held, assigned := svc.Effective(e.Person())
	row := PersonRow{
		Email: e.Email, Primary: svc.Resolver.PrimaryOf(e.Email), FirstName: e.FirstName, LastName: e.LastName,
		Aliases: svc.Resolver.AliasesOf(e.Email), Personas: h.refs(held), Source: SourceIDP,
		Roles: nonNil(e.Roles), SignedIn: e.Confirmed, LastSeenAt: e.LastSeenAt,
		AssignedPersonas: h.refs(svc.Resolver.Assigned(e.Email)), FromIDP: h.refs(namesOf(svc.Registry.HeldForRoles(e.Roles))),
		EmailVerified: e.EmailVerified,
	}
	switch {
	case e.NoAccess:
		row.Source = SourceNoAccess
		row.NoAccess = &NoAccess{By: e.NoAccessBy, At: e.NoAccessAt}
	case assigned:
		row.Source = SourceAssigned
	}
	return row
}

func (h *handler) detail(r *http.Request, email string) (PersonDetail, error) {
	// An alias opens the person it signs in as.
	address := h.cfg.Service.Resolver.RecordOf(email)
	entries, err := h.cfg.Service.Store.Directory(r.Context(), address)
	if err != nil {
		return PersonDetail{}, err
	}
	if len(entries) == 0 {
		return PersonDetail{}, people.ErrNoPerson
	}
	e := entries[0]
	addrs, err := h.cfg.Service.Store.Addresses(r.Context(), e.Email)
	if err != nil {
		return PersonDetail{}, err
	}
	d := PersonDetail{PersonRow: h.row(e), Addresses: addrs, NotifyTo: e.NotifyTo, RoleGrants: []RoleGrant{}}
	if d.NotifyTo == "" {
		d.NotifyTo = d.Primary
	}
	if d.AssignedRoles, err = h.cfg.Service.Store.AssignedRoles(r.Context(), e.Email); err != nil {
		return PersonDetail{}, err
	}
	if d.PersonaAssignments, err = h.cfg.Service.Store.AssignedPersonas(r.Context(), e.Email); err != nil {
		return PersonDetail{}, err
	}
	for _, role := range e.Roles {
		d.RoleGrants = append(d.RoleGrants, h.grant(role, false))
	}
	for _, a := range d.AssignedRoles {
		d.RoleGrants = append(d.RoleGrants, h.grant(a.Role, true))
	}
	return d, nil
}

// grant is the persona role gives on its own.
func (h *handler) grant(role string, assigned bool) RoleGrant {
	g := RoleGrant{Role: role, Assigned: assigned}
	if held := h.cfg.Service.Registry.HeldForRolesIf([]string{role}, persona.CombinePriority); len(held) > 0 {
		g.Persona = held[0].Name
	}
	return g
}

func (h *handler) refs(names []string) []PersonaRef {
	out := make([]PersonaRef, 0, len(names))
	for _, n := range names {
		ref := PersonaRef{Name: n, DisplayName: n}
		if p, ok := h.cfg.Service.Registry.Get(n); ok {
			ref.External = p.External
			if p.DisplayName != "" {
				ref.DisplayName = p.DisplayName
			}
		}
		out = append(out, ref)
	}
	return out
}

func count(c *Counts, row PersonRow) {
	c.All++
	switch row.Source {
	case SourceNoAccess:
		c.NoAccess++
	case SourceAssigned:
		c.Assigned++
	default:
		c.IDP++
	}
	if !row.SignedIn {
		c.NotSignedIn++
	}
}

func matches(row PersonRow, filter, q string) bool {
	switch filter {
	case FilterAssigned:
		if row.Source != SourceAssigned {
			return false
		}
	case FilterIDP:
		if row.Source != SourceIDP {
			return false
		}
	case FilterNoAccess:
		if row.Source != SourceNoAccess {
			return false
		}
	case FilterNotSignedIn:
		if row.SignedIn {
			return false
		}
	}
	if q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join(append([]string{row.Email, row.Primary, row.FirstName, row.LastName}, row.Aliases...), " "))
	return strings.Contains(hay, q)
}

// defaultPageSize and maxPageSize bound a list page.
const (
	defaultPageSize = 50
	maxPageSize     = 500
)

func page(r *http.Request) (limit, offset int) {
	limit, offset = defaultPageSize, 0
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 {
		limit = min(v, maxPageSize)
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v > 0 {
		offset = v
	}
	return limit, offset
}

// answer writes the person's page after a change, or the change's refusal.
func (h *handler) answer(w http.ResponseWriter, r *http.Request, email string, status int, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	address := h.cfg.Service.Resolver.RecordOf(email)
	detail, err := h.detail(r, address)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, status, detail)
}

// Refused is a refusal's body: the rule, its sentence, and for an address
// refused what the platform found.
type Refused struct {
	httpjson.ProblemDetail
	Code string       `json:"code"`
	Seen *people.Seen `json:"seen,omitempty"`
	// Alias is what was found for an address refused as an alias.
	Alias *people.AliasCheck `json:"alias,omitempty"`
}

// refusedBody is the body a refusal is answered with.
func refusedBody(refusal *people.RefusalError) Refused {
	status := http.StatusConflict
	if refusal.Code == people.RefusedNotAnAddress || refusal.Code == people.RefusedUnknownPersona ||
		refusal.Code == people.RefusedNoPersonas || refusal.Code == people.RefusedExternalPersona ||
		refusal.Code == people.RefusedReservedRole || refusal.Code == people.RefusedRoleShape ||
		refusal.Code == people.RefusedRoleNotHeld {
		status = http.StatusBadRequest
	}
	return Refused{
		Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: refusal.Message,
		Code: refusal.Code, Seen: refusal.Seen, Alias: refusal.Alias,
	}
}

func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var refusal *people.RefusalError
	switch {
	case errors.As(err, &refusal):
		body := refusedBody(refusal)
		httpjson.WriteJSON(w, body.Status, body)
	case errors.Is(err, people.ErrNoPerson):
		httpjson.WriteError(w, http.StatusNotFound, "no such person")
	default:
		reqlog.Failed(r, "people admin API failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "people could not be read or changed")
	}
}

func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}

// record writes one admin audit row for a change, refused or made.
func (h *handler) record(r *http.Request, tool, email string, params map[string]any, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	actor := h.author(r)
	if params == nil {
		params = map[string]any{}
	}
	params["person"] = strings.ToLower(strings.TrimSpace(email))
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: h.cfg.Now().UTC(), ToolName: tool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor, Parameters: params,
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := h.cfg.Audit.Log(r.Context(), ev); err != nil {
		slog.WarnContext(r.Context(), "people change audit failed", "tool", tool, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return slices.Clone(v)
}
