package peopleapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// SettingsStore reads and writes the personas settings section.
type SettingsStore interface {
	// Get returns the saved mode, who saved it and when; an empty Combine
	// when it was never saved.
	Get(ctx context.Context) (PersonasSettings, error)
	Set(ctx context.Context, mode, by string) error
}

// PersonasSettings is Admin > Settings > Personas.
type PersonasSettings struct {
	// Combine is the mode applied now.
	Combine   string     `json:"combine" enums:"priority,all"`
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// SettingsInput changes personas.combine.
type SettingsInput struct {
	Combine string `json:"combine" enums:"priority,all"`
}

// Change is one person whose access a switch would change.
type Change struct {
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Personas []string `json:"personas"`
	// GainsConnections are connections they would reach and do not now;
	// LosesConnections the reverse. The tool counts are the same for tools.
	GainsConnections []string `json:"gains_connections"`
	LosesConnections []string `json:"loses_connections"`
	GainsTools       int      `json:"gains_tools"`
	LosesTools       int      `json:"loses_tools"`
	// GainsToolNames and LosesToolNames are those tools.
	GainsToolNames []string `json:"gains_tool_names" example:"search_reviews"`
	LosesToolNames []string `json:"loses_tool_names"`
	// Now and Then are the personas they have and would have, the one of the
	// highest priority first (#3526).
	Now  []HeldPersona `json:"now"`
	Then []HeldPersona `json:"then"`
}

// Preview is who a switch to Combine would change, from the roles recorded
// at each person's last sign-in.
type Preview struct {
	Combine string   `json:"combine"`
	Changes []Change `json:"changes"`
	// More and Less are how many people could do something they cannot do now,
	// and could no longer do something. One person can be in both.
	More int `json:"more" example:"4"`
	Less int `json:"less" example:"1"`
}

// getSettings handles GET /api/v1/admin/settings/personas.
//
// @Summary      Read the personas settings
// @Description  How a person whose identity provider roles grant more than one persona is resolved: priority gives them the one with the highest priority, all gives them every one. Personas assigned in the platform are added to that either way.
// @Tags         People
// @Produce      json
// @Success      200  {object}  PersonasSettings
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/personas [get]
func (h *handler) getSettings(w http.ResponseWriter, r *http.Request) {
	out := PersonasSettings{Combine: h.cfg.Service.Registry.Combine()}
	if h.cfg.Settings != nil {
		if saved, err := h.cfg.Settings.Get(r.Context()); err == nil {
			out.UpdatedBy, out.UpdatedAt = saved.UpdatedBy, saved.UpdatedAt
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// putSettings handles PUT /api/v1/admin/settings/personas.
//
// @Summary      Change the personas settings
// @Description  Switches personas.combine on every replica. The change is recorded in the activity log.
// @Tags         People
// @Accept       json
// @Produce      json
// @Param        body  body  SettingsInput  true  "The mode"
// @Success      200  {object}  PersonasSettings
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/personas [put]
func (h *handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in SettingsInput
	if !decode(w, r, &in) {
		return
	}
	if in.Combine != persona.CombinePriority && in.Combine != persona.CombineAll {
		httpjson.WriteError(w, http.StatusBadRequest, "combine is priority or all")
		return
	}
	if h.cfg.Settings == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "settings need a database")
		return
	}
	err := h.cfg.Service.KeepAnAdmin(r.Context(), people.Change{
		Personas: func(reg *persona.Registry) { reg.SetCombine(in.Combine) },
	}, func(ctx context.Context) error { return h.cfg.Settings.Set(ctx, in.Combine, h.author(r)) })
	h.record(r, "personas.set_combine", "", map[string]any{"combine": in.Combine}, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.getSettings(w, r)
}

// preview handles GET /api/v1/admin/settings/personas/preview.
//
// @Summary      Preview a personas settings change
// @Description  The people whose access switching to combine would change, from the identity provider roles recorded at their last sign-in: the personas they have now and then, and the connections and tools they would gain or lose, by name, with how many people could do more and how many less. Personas assigned in the platform stay either way, and people set to No access are not changed by it.
// @Tags         People
// @Produce      json
// @Param        combine  query  string  true  "priority or all"
// @Success      200  {object}  Preview
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/personas/preview [get]
func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("combine")
	if mode != persona.CombinePriority && mode != persona.CombineAll {
		httpjson.WriteError(w, http.StatusBadRequest, "combine is priority or all")
		return
	}
	entries, err := h.cfg.Service.Store.Directory(r.Context(), "")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reg := h.cfg.Service.Registry
	current := reg.Combine()
	out := Preview{Combine: mode, Changes: []Change{}}
	var tools, conns []string
	if h.cfg.Access.Tools != nil {
		tools = h.cfg.Access.Tools()
	}
	if h.cfg.Access.Connections != nil {
		conns = h.cfg.Access.Connections(r.Context())
	}
	for _, e := range entries {
		if e.NoAccess {
			continue
		}
		roles := h.cfg.Service.RolesOf(e.Person())
		before, after := reg.HeldForRolesIf(roles, current), reg.HeldForRolesIf(roles, mode)
		if !sameNames(before, after) {
			c := Change{Email: e.Email, Name: fullName(e.FirstName, e.LastName)}
			c.compare(reg, before, after, tools, conns)
			out.add(c)
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (p *Preview) add(c Change) {
	if c.GainsTools+len(c.GainsConnections) > 0 {
		p.More++
	}
	if c.LosesTools+len(c.LosesConnections) > 0 {
		p.Less++
	}
	p.Changes = append(p.Changes, c)
}

// compare fills in what the person could use more and less with the personas
// after.
func (c *Change) compare(reg *persona.Registry, before, after []*persona.Persona, tools, conns []string) {
	c.Personas, c.Now, c.Then = namesOf(after), heldBy(before), heldBy(after)
	c.GainsConnections, c.LosesConnections = diff(reg, before, after, conns, true)
	c.GainsToolNames, c.LosesToolNames = diff(reg, before, after, tools, false)
	c.GainsTools, c.LosesTools = len(c.GainsToolNames), len(c.LosesToolNames)
}

// diff returns the items after allows and before does not, and the reverse.
func diff(reg *persona.Registry, before, after []*persona.Persona, items []string, connections bool) (gains, losses []string) {
	filter := persona.NewToolFilter(reg)
	b, a := combinedOf(reg, before), combinedOf(reg, after)
	allowed := func(p *persona.Persona, item string) bool {
		if p == nil {
			return false
		}
		if connections {
			return filter.IsConnectionAllowed(p, item)
		}
		return filter.IsAllowed(p, item)
	}
	gains, losses = []string{}, []string{}
	for _, item := range items {
		was, will := allowed(b, item), allowed(a, item)
		switch {
		case will && !was:
			gains = append(gains, item)
		case was && !will:
			losses = append(losses, item)
		}
	}
	return gains, losses
}

func sameNames(a, b []*persona.Persona) bool {
	return slices.Equal(namesOf(a), namesOf(b))
}

func namesOf(held []*persona.Persona) []string {
	out := make([]string, 0, len(held))
	for _, p := range held {
		out = append(out, p.Name)
	}
	return out
}

func heldBy(held []*persona.Persona) []HeldPersona {
	out := make([]HeldPersona, 0, len(held))
	for _, p := range held {
		out = append(out, HeldPersona{Name: p.Name, DisplayName: cmp.Or(p.DisplayName, p.Name), Priority: p.Priority, External: p.External})
	}
	return out
}

func fullName(first, last string) string {
	switch {
	case first == "":
		return last
	case last == "":
		return first
	default:
		return first + " " + last
	}
}
