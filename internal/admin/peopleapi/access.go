//nolint:revive // max-public-structs: one cohesive access report (what the platform registers, a person's effective access with its rows, portal rows and what each persona adds, and a persona's people), not a heap of unrelated types.
package peopleapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Inventory is what the deployment serves, read when a person's access is.
type Inventory struct {
	// Tools are the registered tool names.
	Tools func() []string
	// Connections are the connection names.
	Connections func(ctx context.Context) []string
}

// Why a persona held does not grant something.
const (
	WhyDenies     = "denies"
	WhyNotAllowed = "not_allowed"
)

// NotGranted says why one persona held does not grant a row.
type NotGranted struct {
	Persona string `json:"persona"`
	Why     string `json:"why" enums:"denies,not_allowed"`
	Rule    string `json:"rule,omitempty"`
}

// AccessRow is one tool or connection and the personas that grant it.
type AccessRow struct {
	Name      string       `json:"name"`
	GrantedBy []string     `json:"granted_by"`
	Rule      string       `json:"rule,omitempty"`
	Not       []NotGranted `json:"not_granted"`
}

// PortalRow is one portal area, its level and the personas giving it.
type PortalRow struct {
	Area      string   `json:"area"`
	Level     string   `json:"level"`
	GrantedBy []string `json:"granted_by"`
}

// Split is a call no persona allows although the person holds the tool and
// the connection, each through a different persona.
type Split struct {
	Tool           string `json:"tool"`
	Connection     string `json:"connection"`
	ToolFrom       string `json:"tool_from"`
	ConnectionFrom string `json:"connection_from"`
}

// AccessReport is a person's access and which persona grants it.
type AccessReport struct {
	Email       string       `json:"email"`
	Personas    []PersonaRef `json:"personas"`
	Combined    bool         `json:"combined"`
	Tools       []AccessRow  `json:"tools"`
	Connections []AccessRow  `json:"connections"`
	Portal      []PortalRow  `json:"portal"`
	Split       *Split       `json:"split,omitempty"`
}

// access handles GET /api/v1/admin/people/{email}/access.
//
// @Summary      Read a person's access
// @Description  Every tool and connection, which of the personas the person holds grants each and the rule that does, and why each other persona does not; every portal area's level and the personas giving it. A call is allowed only when one persona allows the tool, the connection and the route together; split names one call the person cannot make although they hold the tool and the connection through different personas.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "The person's address"
// @Success      200  {object}  AccessReport
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/access [get]
func (h *handler) access(w http.ResponseWriter, r *http.Request) {
	detail, err := h.detail(r, r.PathValue("email"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	names := make([]string, len(detail.Personas))
	for i, p := range detail.Personas {
		names[i] = p.Name
	}
	httpjson.WriteJSON(w, http.StatusOK, h.report(r.Context(), detail.Email, names))
}

func (h *handler) report(ctx context.Context, email string, names []string) AccessReport {
	reg := h.cfg.Service.Registry
	held := make([]*persona.Persona, 0, len(names))
	for _, n := range names {
		if p, ok := reg.Get(n); ok {
			held = append(held, p)
		}
	}
	out := AccessReport{
		Email: email, Personas: h.refs(names), Combined: len(held) > 1,
		Tools: []AccessRow{}, Connections: []AccessRow{}, Portal: []PortalRow{},
	}
	filter := persona.NewToolFilter(reg)
	var tools, conns []string
	if h.cfg.Access.Tools != nil {
		tools = h.cfg.Access.Tools()
	}
	if h.cfg.Access.Connections != nil {
		conns = h.cfg.Access.Connections(ctx)
	}
	for _, t := range tools {
		out.Tools = append(out.Tools, row(t, held, func(p *persona.Persona, n string) persona.AccessDecision {
			return filter.WhyAllowed(p, n)
		}))
	}
	for _, c := range conns {
		out.Connections = append(out.Connections, row(c, held, filter.WhyConnectionAllowed))
	}
	out.Portal = portalRows(reg, held, tools)
	out.Split = split(out.Tools, out.Connections)
	return out
}

func row(name string, held []*persona.Persona, why func(*persona.Persona, string) persona.AccessDecision) AccessRow {
	r := AccessRow{Name: name, GrantedBy: []string{}, Not: []NotGranted{}}
	for _, p := range held {
		d := why(p, name)
		switch {
		case d.Allowed:
			r.GrantedBy = append(r.GrantedBy, p.Name)
			if r.Rule == "" {
				r.Rule = d.MatchedPattern
			}
		case d.Source == persona.AccessSourceDeny:
			r.Not = append(r.Not, NotGranted{Persona: p.Name, Why: WhyDenies, Rule: d.MatchedPattern})
		default:
			r.Not = append(r.Not, NotGranted{Persona: p.Name, Why: WhyNotAllowed})
		}
	}
	return r
}

// portalRows reads each persona's portal access from the tools it grants on
// its own, and gives each area the highest level among them with the
// personas at that level.
func portalRows(reg *persona.Registry, held []*persona.Persona, tools []string) []PortalRow {
	if len(held) == 0 {
		return []PortalRow{}
	}
	own := make([]map[string]any, len(held))
	for i, p := range held {
		own[i] = areas(p.PortalPermissions(persona.NewToolFilter(nil).FilterTools(p, tools)))
	}
	combined := own[0]
	if len(held) > 1 {
		combined = areas(combinedOf(reg, held).PortalPermissions(tools))
	}
	keys := make([]string, 0, len(combined))
	for k := range combined {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []PortalRow{}
	for _, area := range keys {
		level := levelOf(combined[area])
		if level == "" {
			continue
		}
		pr := PortalRow{Area: area, Level: level, GrantedBy: []string{}}
		for i, p := range held {
			if levelOf(own[i][area]) == level {
				pr.GrantedBy = append(pr.GrantedBy, p.Name)
			}
		}
		out = append(out, pr)
	}
	return out
}

// combinedOf is the persona the registry builds from held: personas named
// by assigned roles always combine.
func combinedOf(reg *persona.Registry, held []*persona.Persona) *persona.Persona {
	roles := make([]string, 0, len(held))
	for _, p := range held {
		roles = append(roles, persona.AssignedRole(p.Name))
	}
	got, _ := reg.GetForRoles(roles)
	return got
}

func areas(p persona.PortalAccess) map[string]any {
	raw, _ := json.Marshal(p)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

// levelOf is an area's value as a level: the level itself, "on" for a switch
// turned on, and empty for none or off.
func levelOf(v any) string {
	switch x := v.(type) {
	case string:
		if x == persona.PortalNone {
			return ""
		}
		return x
	case bool:
		if x {
			return "on"
		}
	}
	return ""
}

// split finds one tool held through one persona alone and one connection
// held through another alone.
func split(tools, conns []AccessRow) *Split {
	for _, t := range tools {
		if len(t.GrantedBy) != 1 {
			continue
		}
		for _, c := range conns {
			if len(c.GrantedBy) == 1 && c.GrantedBy[0] != t.GrantedBy[0] && !slices.Contains(c.GrantedBy, t.GrantedBy[0]) {
				return &Split{Tool: t.Name, Connection: c.Name, ToolFrom: t.GrantedBy[0], ConnectionFrom: c.GrantedBy[0]}
			}
		}
	}
	return nil
}

// PersonaPeople is who holds one persona.
type PersonaPeople struct {
	Persona  string   `json:"persona"`
	Assigned []string `json:"assigned"`
	// Roles are the identity provider roles that give the persona, and
	// SignedInWith how many people's roles at their last sign-in did.
	Roles        []string     `json:"roles"`
	SignedInWith int          `json:"signed_in_with"`
	HeldWith     []HeldWithAs `json:"held_with"`
}

// HeldWithAs is a person holding the persona together with others.
type HeldWithAs struct {
	Email string   `json:"email"`
	Also  []string `json:"also"`
}

// personaPeople handles GET /api/v1/admin/personas/{name}/people.
//
// @Summary      Who holds a persona
// @Description  The people a persona is assigned to in the platform, the identity provider roles that give it and how many people signed in with one last, and the people holding it together with another persona, whose access a change to it changes too.
// @Tags         People
// @Produce      json
// @Param        name  path  string  true  "Persona name"
// @Success      200  {object}  PersonaPeople
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/people [get]
func (h *handler) personaPeople(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, ok := h.cfg.Service.Registry.Get(name)
	if !ok || p.Combined() {
		httpjson.WriteError(w, http.StatusNotFound, "no such persona")
		return
	}
	entries, err := h.cfg.Service.Store.Directory(r.Context(), "")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := PersonaPeople{Persona: name, Assigned: []string{}, Roles: nonNil(p.Roles), HeldWith: []HeldWithAs{}}
	svc := h.cfg.Service
	for _, e := range entries {
		if e.NoAccess {
			continue
		}
		if slices.Contains(svc.Resolver.Assigned(e.Email), name) {
			out.Assigned = append(out.Assigned, e.Email)
		}
		if slices.Contains(namesOf(svc.Registry.HeldForRoles(e.Roles)), name) {
			out.SignedInWith++
		}
		held, _ := svc.Effective(e.Person())
		if slices.Contains(held, name) && len(held) > 1 {
			out.HeldWith = append(out.HeldWith, HeldWithAs{
				Email: e.Email,
				Also:  slices.DeleteFunc(slices.Clone(held), func(n string) bool { return n == name }),
			})
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
