package usersapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Why one persona does not let somebody use something.
const (
	WhyDenies   = "denies"
	WhyNoRule   = "no_rule"
	WhyExternal = "external"
	WhyOff      = "off"
)

// Decider is a persona that allows something, and the rule it does it by.
type Decider struct {
	Ref
	Rule string `json:"rule,omitempty" example:"trino_*"`
}

// Refuser is a persona that does not, and why: denies with the rule, no_rule,
// external for a persona without any tools, or off for a part of the portal.
type Refuser struct {
	Decider
	Why string `json:"why" example:"denies"`
}

// Some is how many of all there are can be used.
type Some struct {
	Can int `json:"can" example:"41"`
	Of  int `json:"of" example:"62"`
}

// Line is one tool, connection or part of the portal.
type Line struct {
	Name  string `json:"name" example:"trino_query"`
	Title string `json:"title" example:"Run a query"`
	// Kind is a tool's or a connection's, such as trino.
	Kind string `json:"kind,omitempty" example:"trino"`
	Can  bool   `json:"can"`
	// Level is how far it goes, for a part of the portal.
	Level string    `json:"level,omitempty" example:"own"`
	By    []Decider `json:"by"`
	Not   []Refuser `json:"not"`
	// ToolBy is set for a tool that a persona allows without a connection to
	// use it on. Connection is one that another persona allows, by
	// ConnectionBy: one persona has to allow both. Without ConnectionBy no
	// persona allows a connection for it, Connection being the only one it
	// works with, if there is only one.
	ToolBy       []Decider `json:"tool_by,omitempty"`
	Connection   string    `json:"connection,omitempty" example:"warehouse"`
	ConnectionBy *Decider  `json:"connection_by,omitempty"`
}

// Use is what somebody can use, and why, or why not.
type Use struct {
	Email string `json:"email" example:"dana@example.com"`
	// Access is as in the list: without has_persona nothing can be used.
	Access      string `json:"access" example:"has_persona"`
	Personas    []Held `json:"personas"`
	Tools       []Line `json:"tools"`
	Connections []Line `json:"connections"`
	// Portal are the parts of the portal, by the names a persona's portal
	// settings have, and sharing and messages.
	Portal []Line `json:"portal"`
}

// use handles GET /api/v1/admin/people/{email}/use.
//
// @Summary      What a user can use, and why
// @Description  Every tool, connection and part of the portal: whether the user can use it, which of their personas allows it and by which rule, or why not. It is decided by what decides a call, so a tool that one persona allows and whose connection only another one allows cannot be used, and says so.
// @Tags         People
// @Produce      json
// @Param        email  path  string  true  "An address of the user"
// @Success      200  {object}  Use
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/people/{email}/use [get]
func (h *handler) use(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	e, err := h.one(ctx, r.PathValue(pathEmail))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v := &view{draft: h.cfg.People.Draft(ctx, people.Change{})}
	u := h.user(v, e)
	out := h.usable(ctx, v.draft, e.Person(), h.cfg.Inventory(ctx))
	out.Email, out.Access, out.Personas = u.Email, u.Access, u.Personas
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// one persona of somebody, and what it reaches on its own.
type reach struct {
	p      *persona.Persona
	report personaaccess.Report
	portal map[string]string
}

// usable asks the function that decides a call about each persona somebody
// holds: a call is allowed when one of them allows all of it.
func (h *handler) usable(ctx context.Context, d people.Draft, person people.Person, inv personaaccess.Inventory) Use {
	titles := h.cfg.Titles(ctx)
	holds := d.Holds(person)
	all := make([]reach, 0, len(holds))
	for _, p := range holds {
		admin := p.Name == h.cfg.AdminPersona && !p.External
		report := personaaccess.Evaluate(personaaccess.Subject{Persona: p, Admin: admin}, inv)
		portal := personaaccess.Areas(report.Portal.Effective)
		delete(portal, "external")
		portal["sharing"], portal["messages"] = level(report.Sharing), level(report.MessagePeople)
		all = append(all, reach{p: p, report: report, portal: portal})
	}
	out := Use{Tools: []Line{}, Connections: []Line{}, Portal: []Line{}}
	for i, t := range inv.Tools {
		line := toolLine(all, i, inv)
		line.Name, line.Title, line.Kind = t.Name, t.Name, t.Kind
		if title := titles[t.Name]; title != "" {
			line.Title = title
		}
		out.Tools = append(out.Tools, line)
	}
	for i, c := range inv.Connections {
		line := Line{Name: c.Name, Title: c.Name, Kind: c.Kind, By: []Decider{}, Not: []Refuser{}}
		for _, r := range all {
			item := r.report.Connections.Items[i]
			line.decide(r.p, item.Decision, item.Matched)
		}
		out.Connections = append(out.Connections, line.settled())
	}
	out.Portal = h.portalLines(d, person, all, inv)
	return out
}

func level(on bool) string {
	if on {
		return personaaccess.LevelOn
	}
	return ""
}

// decide adds what one persona says of something.
func (l *Line) decide(p *persona.Persona, decision, rule string) {
	by := Decider{Ref: refOf(p), Rule: rule}
	switch decision {
	case personaaccess.DecisionAllow:
		l.By = append(l.By, by)
	case personaaccess.DecisionDeny:
		l.Not = append(l.Not, Refuser{Decider: by, Why: WhyDenies})
	case personaaccess.DecisionExternal:
		l.Not = append(l.Not, Refuser{Decider: by, Why: WhyExternal})
	default:
		l.Not = append(l.Not, Refuser{Decider: by, Why: WhyNoRule})
	}
}

func (l Line) settled() Line {
	l.Can = len(l.By) > 0
	return l
}

func toolLine(all []reach, i int, inv personaaccess.Inventory) Line {
	line := Line{By: []Decider{}, Not: []Refuser{}}
	allowed := []Decider{}
	for _, r := range all {
		item := r.report.Tools.Items[i]
		if item.Decision == personaaccess.DecisionAllow && !item.Callable {
			allowed = append(allowed, Decider{Ref: refOf(r.p), Rule: item.Matched})
			continue
		}
		line.decide(r.p, item.Decision, item.Matched)
	}
	line = line.settled()
	if line.Can || len(allowed) == 0 {
		return line
	}
	line.ToolBy = allowed
	if one := all[0].report.Tools.Items[i].Connections; len(one) == 1 {
		line.Connection = one[0].Name
	}
	if name, by := connectionOnly(all, i, inv); by != nil {
		line.Connection, line.ConnectionBy = name, by
	}
	return line
}

// connectionOnly is a connection of the tool that a persona allows without
// allowing the tool.
func connectionOnly(all []reach, i int, inv personaaccess.Inventory) (string, *Decider) {
	for _, r := range all {
		for _, c := range r.report.Tools.Items[i].Connections {
			if !c.Allowed {
				continue
			}
			at := slices.IndexFunc(inv.Connections, func(o personaaccess.Connection) bool { return o.Name == c.Name })
			if at >= 0 {
				return c.Name, &Decider{Ref: refOf(r.p), Rule: r.report.Connections.Items[at].Matched}
			}
		}
	}
	return "", nil
}

// portalLines are the parts of the portal with the level the user has in
// each: of several personas the highest, which the registry decides.
func (h *handler) portalLines(d people.Draft, person people.Person, all []reach, inv personaaccess.Inventory) []Line {
	out := []Line{}
	if len(all) == 0 {
		return out
	}
	areas := all[0].portal
	if len(all) > 1 {
		areas = h.combined(d, person, all, inv)
	}
	for area, now := range areas {
		line := Line{Name: area, Title: area, Can: now != "", Level: now, By: []Decider{}, Not: []Refuser{}}
		if now == personaaccess.LevelOn {
			line.Level = ""
		}
		for _, r := range all {
			switch r.portal[area] {
			case "":
				line.Not = append(line.Not, Refuser{Ref: refOf(r.p), Why: WhyOff})
			case now:
				line.By = append(line.By, Decider{Ref: refOf(r.p)})
			}
		}
		out = append(out, line)
	}
	slices.SortFunc(out, func(a, b Line) int { return cmpString(a.Name, b.Name) })
	return out
}

func (*handler) combined(d people.Draft, person people.Person, all []reach, inv personaaccess.Inventory) map[string]string {
	for _, r := range all {
		if r.report.IsAdmin {
			return r.portal
		}
	}
	names := make([]string, 0, len(inv.Tools))
	for _, t := range inv.Tools {
		names = append(names, t.Name)
	}
	whole, ok := d.Registry().GetForRoles(d.Roles(person))
	if !ok {
		return all[0].portal
	}
	areas := personaaccess.Areas(whole.PortalPermissions(names))
	delete(areas, "external")
	areas["sharing"], areas["messages"] = level(whole.SharingAllowed()), level(whole.MessagingAllowed())
	return areas
}

// names are those of the lines that can be used.
func names(lines []Line) []string {
	out := []string{}
	for _, l := range lines {
		if l.Can {
			out = append(out, l.Name)
		}
	}
	return out
}
